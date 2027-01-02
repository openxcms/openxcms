package criminal

import (
	"strings"
	"testing"

	"openxcms/internal/engine"
)

func TestPleaToDisposition(t *testing.T) {
	c := caseOf(count("d", 1), count("e", 1))
	order := map[string]any{"entryDate": "2027-04-30"}
	on := func(kv ...any) map[string]any {
		m := map[string]any{"defendant": "d", "count": int64(1)}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	for _, s := range []struct {
		name string
		uc   engine.UseCase
		in   map[string]any
		want string
	}{
		{"a plea to a count that is not there", RecordPlea{}, on("count", int64(2)), "no such count"},
		{"a plea in other words", RecordPlea{}, on("plea", "Guilty"), `"Guilty" is not a plea`},
		{"a plea before the offense", RecordPlea{}, on("plea", "guilty", "pleaDate", "2027-02-28"), "between the offense date and today"},
		{"a plea of not guilty", RecordPlea{}, on("plea", "not_guilty", "pleaDate", "2027-03-01"), ""},
		{"a conviction on that plea", RecordDisposition{}, on("disposition", "convicted_plea", "order", order), "needs a plea of guilty or no contest on count 1"},
		{"a disposition of no count", RecordDisposition{}, on("defendant", "z"), "no such count"},
		{"a disposition nobody knows", RecordDisposition{}, on("disposition", "pardoned"), `"pardoned" is not a disposition`},
		{"a dismissal without a reason", RecordDisposition{}, on("disposition", "nolle_prosequi", "order", order), "needs a reason"},
		{"an acquittal without its order", RecordDisposition{}, on("disposition", "acquitted"), "entry date"},
		{"the plea is changed", RecordPlea{}, on("plea", "no_contest", "pleaDate", "2027-04-01"), ""},
		{"now a conviction", RecordDisposition{}, on("disposition", "convicted_plea", "order", order), ""},
		{"a second disposition", RecordDisposition{}, on("disposition", "acquitted", "order", order), "already has a disposition"},
		{"a plea after it", RecordPlea{}, on("plea", "guilty", "pleaDate", "2027-04-01"), "already has a disposition"},
		{"an amendment after it", AmendCharge{}, on("changeKind", "amendment", "reason", "x"), "already has a disposition"},
		{"an amendment of no count", AmendCharge{}, on("count", int64(9)), "no such count"},
		{"an amendment that changes nothing", AmendCharge{}, on("defendant", "e", "changeKind", "correction", "reason", "x", "statute", "RC 1", "level", "felony"), "unchanged"},
		{"an amendment to no level", AmendCharge{}, on("defendant", "e", "changeKind", "correction", "reason", "x", "statute", "RC 1", "level", "Felony"), "statute and a level"},
		{"an arrest behind no count", RecordArrest{}, on("count", int64(9)), "no such count"},
		{"a payment on no count", PayCitation{}, on("count", int64(9)), "no such count"},
		{"the end of a period that is not there", EndExcludedTime{}, map[string]any{"period": "excluded-9"}, `no excluded time "excluded-9"`},
	} {
		t.Run(s.name, func(t *testing.T) {
			r := run(t, s.uc, c, s.in)
			if (r.Reject == "") != (s.want == "") || !strings.Contains(r.Reject, s.want) {
				t.Fatalf("%q, want %q", r.Reject, s.want)
			}
			for _, rec := range r.Records {
				c.Records[rec.Kind][rec.ID] = rec.Value
			}
		})
	}
	if n, _ := find(c, "d", 1); len(n.Pleas) != 2 || n.Pleas[0].Plea != "not_guilty" || !n.Convicted() {
		t.Errorf("%+v", n)
	}
	if r := run(t, CheckResolved{}, caseOf(), nil); !strings.Contains(r.Reject, "no counts") {
		t.Errorf("%q", r.Reject)
	}
}

func TestFiledCountWords(t *testing.T) {
	for name, tc := range map[string]struct{ statute, level, date, want string }{
		"an offense tomorrow":       {"RC 1", "felony", "2027-05-02", "offense date no later than today"},
		"a level in capitals":       {"RC 1", "FELONY", "2027-04-01", "a statute and a level"},
		"no statute":                {"", "infraction", "2027-04-01", "a statute and a level"},
		"a statute with its symbol": {"§ 9A.36.041", "misdemeanor", "2027-04-01", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := run(t, FileCounts{}, caseOf(), map[string]any{"counts": []any{map[string]any{"defendant": "d", "number": int64(1), "statute": tc.statute, "level": tc.level, "offenseDate": tc.date}}})
			if (r.Reject == "") != (tc.want == "") || !strings.Contains(r.Reject, tc.want) {
				t.Errorf("%q", r.Reject)
			}
		})
	}
	for name, tc := range map[string]struct {
		a  Arrest
		ok bool
	}{"a reason alone": {Arrest{NoArrestReason: "summons"}, true}, "a number without its agency": {Arrest{Number: "A-1"}, false}, "both": {Arrest{NoArrestReason: "x", Agency: "PD"}, false}} {
		t.Run("arrest: "+name, func(t *testing.T) {
			if got := tc.a.problem(); (got == "") != tc.ok {
				t.Errorf("%q", got)
			}
		})
	}
}

// The words and sums of a sentence.
func TestSentenceArithmetic(t *testing.T) {
	c := caseOf(count("d", 1), count("d", 2))
	order := map[string]any{"entryDate": "2027-04-30"}
	for i := int64(1); i <= 2; i++ {
		r := run(t, RecordDisposition{}, c, map[string]any{"defendant": "d", "count": i, "disposition": "convicted_trial", "order": order})
		if r.Reject != "" {
			t.Fatal(r.Reject)
		}
		c.Records[r.Records[0].Kind][r.Records[0].ID] = r.Records[0].Value
	}
	v1, v2 := engine.UseCase(RecordSentence{}), engine.UseCase(RecordSentenceV2{})
	for _, s := range []struct {
		name string
		uc   engine.UseCase
		in   map[string]any
		want string
	}{
		{"no such count", v2, map[string]any{"count": int64(9), "jailDays": int64(1)}, "no such count"},
		{"nothing imposed", v2, map[string]any{}, "A sentence imposes something."},
		{"a fine in words", v2, map[string]any{"fine": "two hundred dollars"}, "The fine is an amount like"},
		{"a fine with a comma", v2, map[string]any{"fine": "1,250.00 USD"}, "The fine is an amount like"},
		{"restitution below zero", v2, map[string]any{"restitution": "-5.00 USD"}, "The restitution is an amount like"},
		{"two currencies", v2, map[string]any{"fine": "5.00 USD", "restitution": "5.00 EUR"}, "in one currency"},
		{"a term that does not add up", v2, map[string]any{"jailDays": int64(90), "executedDays": int64(30), "suspendedDays": int64(59)}, "30 days to serve and 59 suspended do not add up to a jail term of 90 days"},
		{"more credit than days to serve", v2, map[string]any{"jailDays": int64(90), "executedDays": int64(30), "suspendedDays": int64(60), "creditDays": int64(31)}, "Credit of 31 days is more than the 30 days to serve"},
		{"consecutive to itself", v2, map[string]any{"probationMonths": int64(12), "consecutiveTo": "d-1"}, `"d-1" is not another count`},
		{"consecutive to no count, first version", v1, map[string]any{"probationMonths": int64(12), "consecutiveTo": "’"}, `"’" is not another convicted count`},
		{"a stayed term, first version", v1, map[string]any{"jailDays": int64(10), "jailStayed": true}, ""},
		{"a cent", v2, map[string]any{"fine": "0.01 USD"}, ""},
	} {
		t.Run(s.name, func(t *testing.T) {
			in := map[string]any{"defendant": "d", "count": int64(1)}
			for k, v := range s.in {
				in[k] = v
			}
			if r := run(t, s.uc, c, in); (r.Reject == "") != (s.want == "") || !strings.Contains(r.Reject, s.want) {
				t.Errorf("%q, want %q", r.Reject, s.want)
			}
		})
	}
	if r := run(t, RecordArrest{}, caseOf(count("e", 1)), map[string]any{"defendant": "e", "count": int64(1)}); !strings.HasPrefix(r.Reject, "Count 1: ") {
		t.Errorf("an empty arrest: %q", r.Reject)
	}
}
