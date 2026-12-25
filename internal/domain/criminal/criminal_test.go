package criminal

import (
	"strings"
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

var today = calendar.MustDate("2027-05-01")

func caseOf(counts ...Count) *engine.Case {
	c := &engine.Case{Participants: []engine.Participant{{ID: "d", Role: "defendant"}, {ID: "e", Role: "defendant"}}, Records: map[string]map[string]any{CountKind: {}}}
	for _, n := range counts {
		c.Records[CountKind][n.ID] = n
	}
	return c
}

func run(t *testing.T, uc engine.UseCase, c *engine.Case, in map[string]any) engine.UseCaseResult {
	t.Helper()
	r, err := uc.Run(engine.UseCaseInput{Case: c, Input: in, Today: today})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func count(d string, n int) Count {
	ch := Charge{Statute: "RC 1", Level: "felony"}
	return Count{ID: countID(d, n), Defendant: d, Number: n, OffenseDate: calendar.MustDate("2027-03-01"), Original: ch, Current: ch}
}

func TestFileCountsNumbersEachDefendantFromOne(t *testing.T) {
	c := func(d string, n int64) any {
		return map[string]any{"defendant": d, "number": n, "statute": "RC 1", "level": "felony", "offenseDate": "2027-03-01"}
	}
	if r := run(t, FileCounts{}, caseOf(), map[string]any{"counts": []any{c("d", 1), c("e", 1), c("d", 2)}}); r.Reject != "" || len(r.Records) != 3 {
		t.Errorf("%+v", r)
	}
	for name, counts := range map[string][]any{"a gap": {c("d", 1), c("d", 3)}, "a stranger": {c("x", 1)}, "none": {}} {
		if r := run(t, FileCounts{}, caseOf(), map[string]any{"counts": counts}); r.Reject == "" {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAmendmentKeepsTheOriginalAndItsHistory(t *testing.T) {
	n := count("d", 1)
	in := map[string]any{"defendant": "d", "count": int64(1), "changeKind": "amendment", "statute": "RC 2", "level": "misdemeanor", "reason": "reduced"}
	r := run(t, AmendCharge{}, caseOf(n), in)
	got := r.Records[0].Value.(Count)
	if got.Original != n.Original || got.Current.Statute != "RC 2" || len(got.History) != 1 || got.History[0].From != n.Original {
		t.Fatalf("%+v", got)
	}
	if len(n.History) != 0 {
		t.Error("the stored count changed")
	}
	in["reason"] = ""
	if run(t, AmendCharge{}, caseOf(n), in).Reject == "" {
		t.Error("an amendment without a reason")
	}
}

func TestSentenceNeedsAConviction(t *testing.T) {
	n := count("d", 1)
	in := map[string]any{"defendant": "d", "count": int64(1), "probationMonths": int64(6)}
	if run(t, RecordSentence{}, caseOf(n), in).Reject == "" {
		t.Error("a sentence on an open count")
	}
	n.Disposition = &Disposition{Kind: "dismissed", On: today}
	if run(t, RecordSentence{}, caseOf(n), in).Reject == "" {
		t.Error("a sentence on a dismissed count")
	}
	n.Disposition.Kind = "convicted_trial"
	if r := run(t, RecordSentence{}, caseOf(n), in); r.Reject != "" || r.Records[0].Value.(Count).Sentence == nil {
		t.Errorf("%+v", r)
	}
	// Consecutive to another convicted count of the same defendant only.
	other := count("d", 2)
	other.Disposition = &Disposition{Kind: "convicted_plea", On: today}
	in["consecutiveTo"] = other.ID
	if r := run(t, RecordSentence{}, caseOf(n, other), in); r.Reject != "" {
		t.Errorf("%+v", r)
	}
	in["consecutiveTo"] = n.ID
	if run(t, RecordSentence{}, caseOf(n, other), in).Reject == "" {
		t.Error("consecutive to itself")
	}
}

func TestCloseNeedsEveryCountResolved(t *testing.T) {
	a, b := count("d", 1), count("e", 1)
	a.Disposition = &Disposition{Kind: "acquitted", On: today}
	if run(t, CheckResolved{}, caseOf(a, b), nil).Reject == "" {
		t.Error("closed with an open count of another defendant")
	}
	b.Disposition = &Disposition{Kind: "convicted_plea", On: today}
	if run(t, CheckResolved{}, caseOf(a, b), nil).Reject == "" {
		t.Error("closed with an unsentenced conviction")
	}
	b.Sentence = &Sentence{On: today, ProbationMonths: 6}
	if r := run(t, CheckResolved{}, caseOf(a, b), nil); r.Reject != "" {
		t.Errorf("%+v", r)
	}
}

func TestPayCitation(t *testing.T) {
	n := count("d", 1)
	in := map[string]any{"defendant": "d", "count": int64(1), "fine": "175.00 USD"}
	if run(t, PayCitation{}, caseOf(n), in).Reject == "" {
		t.Error("a felony paid without appearing")
	}
	n.Current.Level = "infraction"
	r := run(t, PayCitation{}, caseOf(n), in)
	got := r.Records[0].Value.(Count)
	if r.Reject != "" || !got.Convicted() || got.Sentence == nil || got.Sentence.FineMinor != 17500 {
		t.Fatalf("%+v", r)
	}
	if run(t, PayCitation{}, caseOf(got), in).Reject == "" {
		t.Error("a count paid twice")
	}
	in["fine"] = "0.00 USD"
	if run(t, PayCitation{}, caseOf(n), in).Reject == "" {
		t.Error("a fine of nothing")
	}
}

func TestArrestBehindACount(t *testing.T) {
	filed := func(extra map[string]any) engine.UseCaseResult {
		m := map[string]any{"defendant": "d", "number": int64(1), "statute": "RC 1", "level": "felony", "offenseDate": "2027-03-01"}
		for k, v := range extra {
			m[k] = v
		}
		return run(t, FileCountsV2{}, caseOf(), map[string]any{"counts": []any{m}})
	}
	if r := filed(nil); r.Reject != "" || len(r.Records[0].Value.(Count).Arrests) != 0 {
		t.Errorf("a count without an arrest can still be filed: %+v", r)
	}
	if r := filed(map[string]any{"arrestNumber": "A-1", "arrestingAgency": "RPD"}); r.Reject != "" || r.Records[0].Value.(Count).Arrests[0].Kind != "filed" {
		t.Errorf("%+v", r)
	}
	for name, extra := range map[string]map[string]any{
		"a number without an agency": {"arrestNumber": "A-1"},
		"an incident alone":          {"incidentNumber": "I-1"},
		"an arrest and no arrest":    {"arrestNumber": "A-1", "arrestingAgency": "RPD", "noArrestReason": "Summons"},
	} {
		if filed(extra).Reject == "" {
			t.Errorf("%s was accepted", name)
		}
	}

	n := count("d", 1)
	in := map[string]any{"defendant": "d", "count": int64(1), "arrestNumber": "A-1", "arrestingAgency": "RPD"}
	n = run(t, RecordArrest{}, caseOf(n), in).Records[0].Value.(Count)
	if len(n.Arrests) != 1 || n.Arrests[0].Kind != "added" || n.Arrests[0].On != today {
		t.Fatalf("%+v", n.Arrests)
	}
	if run(t, RecordArrest{}, caseOf(n), in).Reject == "" {
		t.Error("an unchanged arrest")
	}
	in["arrestNumber"] = "A-2"
	if run(t, RecordArrest{}, caseOf(n), in).Reject == "" {
		t.Error("a correction without a reason")
	}
	in["reason"] = "  "
	if run(t, RecordArrest{}, caseOf(n), in).Reject == "" {
		t.Error("a correction with a blank reason")
	}
	in["reason"] = "Digit misread"
	got := run(t, RecordArrest{}, caseOf(n), in).Records[0].Value.(Count)
	if len(got.Arrests) != 2 || got.Arrests[0].Number != "A-1" || got.Arrests[1].Kind != "correction" || got.Arrests[1].Reason != "Digit misread" {
		t.Errorf("%+v", got.Arrests)
	}
	if len(n.Arrests) != 1 {
		t.Error("the stored count changed")
	}
}

func TestSentencePartsAddUp(t *testing.T) {
	a, b := count("d", 1), count("d", 2)
	a.Disposition = &Disposition{Kind: "convicted_trial", On: today}
	b.Disposition = &Disposition{Kind: "convicted_trial", On: today}
	in := func(n int64, jail, serve, suspended, credit int64) map[string]any {
		return map[string]any{"defendant": "d", "count": n, "jailDays": jail, "executedDays": serve, "suspendedDays": suspended, "creditDays": credit}
	}
	r := run(t, RecordSentenceV2{}, caseOf(a, b), in(1, 90, 30, 60, 30))
	if r.Reject != "" {
		t.Fatal(r.Reject)
	}
	a = r.Records[0].Value.(Count)
	if a.Sentence.SuspendedDays != 60 || a.Sentence.JailStayed {
		t.Errorf("%+v", a.Sentence)
	}
	if s := run(t, RecordSentenceV2{}, caseOf(b), in(2, 90, 0, 90, 0)).Records[0].Value.(Count).Sentence; !s.JailStayed {
		t.Error("a term suspended as a whole is stayed")
	}
	for name, bad := range map[string]map[string]any{
		"parts that do not add up":        in(2, 90, 30, 30, 0),
		"a term without parts":            in(2, 90, 0, 0, 0),
		"credit beyond the days to serve": in(2, 90, 30, 60, 31),
		"a negative part":                 in(2, 90, 100, -10, 0),
	} {
		if run(t, RecordSentenceV2{}, caseOf(a, b), bad).Reject == "" {
			t.Errorf("%s was accepted", name)
		}
	}

	// Consecutive sentences follow one already imposed, so never a circle.
	first := count("d", 1)
	first.Disposition = b.Disposition
	next := in(1, 10, 10, 0, 0)
	next["consecutiveTo"] = b.ID
	if run(t, RecordSentenceV2{}, caseOf(first, b), next).Reject == "" {
		t.Error("consecutive to a count that has no sentence yet")
	}
	next = in(2, 10, 10, 0, 0)
	next["consecutiveTo"] = a.ID
	if r := run(t, RecordSentenceV2{}, caseOf(a, b), next); r.Reject != "" {
		t.Error(r.Reject)
	}
}

func TestCloseNamesEveryOpenItem(t *testing.T) {
	open, unsentenced, done := count("d", 1), count("d", 2), count("e", 1)
	unsentenced.Disposition = &Disposition{Kind: "convicted_plea", On: today}
	unsentenced.Arrests = []Arrest{{Number: "A-1", Agency: "RPD"}}
	done.Disposition = &Disposition{Kind: "dismissed", On: today}
	done.Arrests = []Arrest{{NoArrestReason: "Summons"}}
	why := run(t, CheckResolvedV2{}, caseOf(open, unsentenced, done), nil).Reject
	for _, want := range []string{"count 1 against d has no disposition", "count 1 against d has no arrest number", "count 2 against d is a conviction with no sentence"} {
		if !strings.Contains(why, want) {
			t.Errorf("%q does not say %q", why, want)
		}
	}
	if strings.Contains(why, "against e") {
		t.Error("a resolved count is listed")
	}
	if why := run(t, CheckResolvedV2{}, caseOf(done), nil).Reject; why != "" {
		t.Error(why)
	}
	if run(t, CheckResolvedV2{}, caseOf(), nil).Reject == "" {
		t.Error("a case without counts closed")
	}
}
