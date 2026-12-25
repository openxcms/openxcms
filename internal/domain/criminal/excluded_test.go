package criminal

import (
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

func excludedCase(ps ...Excluded) *engine.Case {
	c := caseOf(count("d", 1))
	c.Records[ExcludedKind] = map[string]any{}
	for _, p := range ps {
		c.Records[ExcludedKind][p.ID] = p
	}
	return c
}

func exclusion(over map[string]any) map[string]any {
	m := map[string]any{"defendant": "d", "firstDay": "2027-04-01", "reason": "competency", "requestedBy": "court",
		"order": map[string]any{"document": "dv-1", "entryDate": "2027-04-01"}}
	for k, v := range over {
		m[k] = v
	}
	return m
}

func TestExcludeTime(t *testing.T) {
	r := run(t, ExcludeTime{}, excludedCase(), exclusion(nil))
	if r.Reject != "" {
		t.Fatal(r.Reject)
	}
	p := r.Records[0].Value.(Excluded)
	if p.ID != "excluded-1" || !p.LastDay.IsZero() || p.Order != "dv-1" {
		t.Errorf("%+v", p)
	}
	for name, over := range map[string]map[string]any{
		"a stranger":               {"defendant": "x"},
		"no reason":                {"reason": " "},
		"no requester":             {"requestedBy": ""},
		"no first day":             {"firstDay": ""},
		"an end before the start":  {"lastDay": "2027-03-31"},
		"no order":                 {"order": nil},
		"an order from the future": {"order": map[string]any{"document": "dv-1", "entryDate": "2027-05-02"}},
		"the same period again":    nil,
	} {
		if run(t, ExcludeTime{}, excludedCase(p), exclusion(over)).Reject == "" {
			t.Errorf("%s was accepted", name)
		}
	}
	end := map[string]any{"period": "excluded-1", "lastDay": "2027-04-10"}
	ended := run(t, EndExcludedTime{}, excludedCase(p), end).Records[0].Value.(Excluded)
	if run(t, EndExcludedTime{}, excludedCase(ended), end).Reject == "" {
		t.Error("a period ended twice")
	}
	if run(t, VoidExcludedTime{}, excludedCase(ended), map[string]any{"period": "excluded-1"}).Reject == "" {
		t.Error("voided without a reason")
	}
	void := run(t, VoidExcludedTime{}, excludedCase(ended), map[string]any{"period": "excluded-1", "reason": "Wrong defendant"}).Records[0].Value.(Excluded)
	if void.VoidedOn != today || void.LastDay != ended.LastDay {
		t.Errorf("%+v", void)
	}
	if run(t, VoidExcludedTime{}, excludedCase(void), map[string]any{"period": "excluded-1", "reason": "Again"}).Reject == "" {
		t.Error("voided twice")
	}
	// A voided period can be entered again, under a new number.
	if r := run(t, ExcludeTime{}, excludedCase(void), exclusion(nil)); r.Reject != "" || r.Records[0].ID != "excluded-2" {
		t.Errorf("%+v", r)
	}
}

func TestExcludedDaysCountOnce(t *testing.T) {
	d := calendar.MustDate
	c := excludedCase(
		Excluded{ID: "excluded-1", Defendant: "d", FirstDay: d("2027-04-01"), LastDay: d("2027-04-10")},                            // 10 days
		Excluded{ID: "excluded-2", Defendant: "d", FirstDay: d("2027-04-08"), LastDay: d("2027-04-12")},                            // 2 more
		Excluded{ID: "excluded-3", Defendant: "d", FirstDay: d("2027-04-09"), LastDay: d("2027-04-09")},                            // inside both
		Excluded{ID: "excluded-4", Defendant: "d", FirstDay: d("2027-04-13"), LastDay: d("2027-04-30"), VoidedOn: d("2027-04-14")}, // voided
		Excluded{ID: "excluded-5", Defendant: "e", FirstDay: d("2027-04-01")},                                                      // the other defendant
		Excluded{ID: "excluded-6", Defendant: "d", FirstDay: d("2027-04-29")},                                                      // still running
	)
	for through, want := range map[string]int{"2027-03-31": 0, "2027-04-01": 1, "2027-04-20": 12, "2027-05-01": 15} {
		if n := ExcludedDays(c, "d", d(through)); n != want {
			t.Errorf("through %s: %d, want %d", through, n, want)
		}
	}
}
