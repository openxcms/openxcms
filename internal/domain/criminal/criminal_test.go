package criminal

import (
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
