package reports

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDemoMappingMustPointSomewhere(t *testing.T) {
	good, err := os.ReadFile("../../definitions/reporting/nods.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Fictional type ñ", ""} {
		var m map[string]any
		if err := json.Unmarshal(good, &m); err != nil {
			t.Fatal(err)
		}
		m["demo"].(map[string]any)[label] = map[bool]string{true: "CV-GENERAL", false: "NO-SUCH"}[label == ""]
		b, _ := json.Marshal(m)
		if _, err := ParseMapping(b); err == nil || !strings.Contains(err.Error(), "invalid demo mapping") {
			t.Errorf("%q: %v", label, err)
		}
	}
}

func TestOrderOfUnknownPractices(t *testing.T) {
	got := orderedPractices(map[string]int{"tribal": 1, "admiralty": 1, "civil": 1})
	n := len(practiceOrder)
	if !slices.Equal(got[:n], practiceOrder) || !slices.Equal(got[n:], []string{"admiralty", "tribal"}) {
		t.Error(got)
	}
}

func TestMergeKeepsEachHearingOnce(t *testing.T) {
	f := Facts{Hearings: []Hearing{{ID: "h1", Type: "first"}}}
	f.Merge(Facts{Hearings: []Hearing{{ID: "h1", Type: "again"}, {ID: "h2"}, {ID: "h2"}, {ID: "H1"}}})
	if len(f.Hearings) != 3 || f.Hearings[0].Type != "first" || f.Hearings[2].ID != "H1" {
		t.Errorf("%+v", f.Hearings)
	}
}

func TestTopLeavesOutZeros(t *testing.T) {
	c := newCounter()
	c.add("Ñ")
	c.add("Ñ")
	c.add("a")
	c.add("b")
	c.order = append(c.order, "never")
	got, _ := json.Marshal(c.top(1))
	if string(got) != `[{"label":"Ñ","value":2},{"label":"Other","value":2}]` {
		t.Error(string(got))
	}
	if got := c.top(9); len(got) != 3 {
		t.Error(got)
	}
}

func TestMonthOfAnEarlierDay(t *testing.T) {
	months := []time.Time{at(2027, 1, 1), at(2027, 2, 1)}
	if monthIndex(months, at(2026, 1, 1)) != 0 || monthIndex(months, at(2027, 2, 1)) != 1 || monthIndex(months, at(2027, 1, 31)) != 0 {
		t.Error("the wrong month")
	}
}

// Dates nobody can read are left out of the figures, not counted as late.
func TestUnreadableDatesAreNotCounted(t *testing.T) {
	c := Case{ID: "g", Number: "GC-1", Practice: "guardianship_conservatorship", Type: "Conservatorship of the estate", Status: "Under supervision", Demo: true, Court: "DEMO",
		Filed: at(2026, 1, 1),
		Duties: []Deadline{{ID: "d1", Rule: "inventory_due", Due: "2027-02-30"}, {ID: "d2", Rule: "inventory_due", Due: "2027-03-15"},
			{ID: "d3", Rule: "inventory_due", Due: "2027-03-01", Met: true}, {ID: "d4", Rule: "no_such_rule", Due: "2027-03-01"}},
		Reviews: []Review{{ID: "r1", Packet: "GC-ACCOUNT-PACKET", Stage: "pending", Received: "yesterday"}, {ID: "r2", Packet: "GC-ACCOUNT-PACKET", Stage: "pending", Received: "2027-03-17"},
			{ID: "r3", Packet: "GC-ACCOUNT-PACKET", Stage: "questioned", Received: "2027-03-06"}}}
	r := func(today string, run1 func(*run)) *run {
		c.Today = today
		x := &run{f: Facts{Cases: []Case{c}}, cases: map[string]Case{"g": c}, o: Options{Now: now, Zone: zone, Mapping: example}, res: Result{Stats: map[string]any{}, Series: map[string][]map[string]any{}}}
		run1(x)
		return x
	}
	// With the case's own date, and with the court's clock.
	for _, today := range []string{"2027-03-16", ""} {
		if rows := r(today, oversight).res.Rows; len(rows) != 1 || rows[0]["id"] != "d2" || rows[0]["daysLate"] != 1 {
			t.Errorf("deadlines with %q: %v", today, rows)
		}
		if rows := r(today, filingReviews).res.Rows; len(rows) != 1 || rows[0]["id"] != "r3" || rows[0]["ageDays"] != 10 {
			t.Errorf("reviews with %q: %v", today, rows)
		}
	}
}

func TestJudgesWithEqualWork(t *testing.T) {
	f := Facts{}
	for i, j := range []string{"Hon. Zed", "Hon. Ángel", "Hon. Abe"} {
		f.Cases = append(f.Cases, Case{ID: string(rune('a' + i)), Practice: "civil", Judge: j, Status: "Pending", Filed: at(2027, 1, 1)})
	}
	for range 5 {
		res, ok := Run("judgeWorkload", f, Options{Now: now, Zone: zone})
		if !ok || len(res.Rows) != 3 || res.Rows[0]["judge"] != "Hon. Abe" || res.Rows[1]["judge"] != "Hon. Zed" {
			t.Fatalf("%v", res.Rows)
		}
	}
}
