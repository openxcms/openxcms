package reports

import (
	"fmt"
	"strings"
	"testing"
)

func TestReportWords(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		n        int
		ok       bool
	}{
		{"nothing asked", "", DefaultLimit, true},
		{"everything", "all", MaxLimit, true},
		{"everything in capitals", "ALL", 0, false},
		{"a plus sign is read", "+7", 7, true},
		{"none", "0", 0, false},
		{"one more than the most", fmt.Sprint(MaxLimit + 1), 0, false},
		{"spaces", " 7", 0, false},
		{"a decimal", "7.0", 0, false},
	} {
		t.Run("limit: "+tc.name, func(t *testing.T) {
			if n, ok := ParseLimit(tc.in); ok != tc.ok || (ok && n != tc.n) {
				t.Errorf("%d %v", n, ok)
			}
		})
	}
	for _, tc := range []struct{ name, got, want string }{
		{"a practice nobody named", practiceLabel("tax"), "tax"},
		{"a practice with a long code", practiceLabel("guardianship_conservatorship"), "Guardianship and conservatorship"},
		{"the last day of an age", ageBucket(365), "181 to 365 days"},
		{"the day after", ageBucket(366), "1 to 2 years"},
		{"older than any limit", ageBucket(1<<30 + 1), "Over 2 years"},
		{"a report as a line", Result{ID: "caseload", Shown: 2, Total: 9}.String(), "report caseload: 2 of 9 rows"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		name, a, b string
		n          int
		ok         bool
	}{
		{"across a leap day", "2028-02-28", "2028-03-01", 2, true},
		{"across the change of clocks", "2027-03-13", "2027-03-15", 2, true},
		{"backwards", "2027-03-02", "2027-03-01", -1, true},
		{"no first day", "", "2027-03-01", 0, false},
		{"no last day", "2027-03-01", "soon", 0, false},
	} {
		t.Run("days: "+tc.name, func(t *testing.T) {
			if n, ok := civilDays(tc.a, tc.b); n != tc.n || ok != tc.ok {
				t.Errorf("%d %v", n, ok)
			}
		})
	}
	t.Run("ties keep the order they came in, and the rest are Other", func(t *testing.T) {
		c := &counter{n: map[string]int{}}
		for _, l := range []string{"b", "a", "", "b", "a", "c"} {
			c.add(l)
		}
		if got := fmt.Sprint(c.top(2)); got != "[map[label:b value:2] map[label:a value:2] map[label:Other value:2]]" {
			t.Error(got)
		}
	})
}

// SQL written from the court's mapping: a name with a quote in it stays a
// name.
func TestReportSQLText(t *testing.T) {
	m := &Mapping{courts: []string{"O'Hara"}, states: map[string]map[string]string{"a": {"open": "pending", "won't": "closed"}, "b": {"open": "pending"}},
		types:   map[typeKey]classification{{Code: "GC-1", Version: 2}: {Category: "Pro'bate", Type: "G", Decision: "decide"}, {Code: "GC-1", Version: 1}: {Category: "Pro'bate", Type: "G"}},
		duties:  map[string]duty{"r1": {Type: "account", Due: "yearly"}, "r2": {Type: "account", Due: "once"}},
		packets: map[string]duty{"P-1": {Type: "account"}}}
	s := SQL{m}
	must := func(q string, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(q), " ")
	}
	for _, tc := range []struct{ name, got, want string }{
		{"quotes are doubled", quoted([]string{"it's", `a\b`, ""}), `'it''s', 'a\b', ''`},
		{"no values", quoted(nil), ""},
		{"answers in order, each value once", must(cases("x", map[string][]string{"B": {"2", "1", "2"}, "A": {"3"}}), nil), "CASE WHEN x IN ('3') THEN 'A' WHEN x IN ('1', '2') THEN 'B' END"},
		{"a court with a quote in its code", must(s.Type("category")), "CASE WHEN court.code NOT IN ('O''Hara') THEN NULL WHEN " + typeSQL + " IN ('GC-1 1', 'GC-1 2') THEN 'Pro''bate' END"},
		{"a state with a quote", must(s.State("st")), "CASE WHEN st IN ('won''t') THEN 'Disposed/closed' WHEN st IN ('open') THEN 'Open/pending' END"},
		{"only types with a decision", s.Decision("ev"), typeSQL + " || ' ' || ev IN ('GC-1 2 decide')"},
		{"two duties of one type", must(s.Duty("type"), nil), "CASE WHEN deadline.rule IN ('r1', 'r2') THEN 'account' END"},
		{"when duties fall due", must(s.Duty("due"), nil), "CASE WHEN deadline.rule IN ('r2') THEN 'once' WHEN deadline.rule IN ('r1') THEN 'yearly' END"},
		{"packets", must(s.Packet(), nil), "CASE WHEN filing.packet_code IN ('P-1') THEN 'account' END"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%s\nwant %s", tc.got, tc.want)
			}
		})
	}
	t.Run("a class nobody defined", func(t *testing.T) {
		if _, err := s.Type("color'"); err == nil || !strings.Contains(err.Error(), `"color'"`) {
			t.Error(err)
		}
	})
	t.Run("a state that means two things", func(t *testing.T) {
		two := SQL{&Mapping{states: map[string]map[string]string{"a": {"open": "pending"}, "b": {"open": "closed"}}}}
		if _, err := two.State("st"); err == nil {
			t.Error("accepted")
		}
		if _, err := two.Status(); err == nil {
			t.Error("accepted in the status")
		}
	})
	t.Run("the example court's own SQL closes what it opens", func(t *testing.T) {
		x := ExampleSQL()
		status, err := x.Status()
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{status, x.Practice(), x.Packet(), x.Duty("due")} {
			if strings.Count(q, "CASE\n")+strings.Count(q, "CASE ") != strings.Count(q, " END") || strings.Count(q, "'")%2 != 0 {
				t.Errorf("%s", q)
			}
		}
	})
	t.Run("the sample's labels name a type", func(t *testing.T) {
		if _, _, _, ok := StandInType("no such type"); ok {
			t.Error("found")
		}
		for label := range example.demo {
			if court, code, version, ok := StandInType(label); !ok || court == "" || code == "" || version < 1 {
				t.Errorf("%s: %s %s %d %v", label, court, code, version, ok)
			}
		}
	})
	t.Run("reports by name", func(t *testing.T) {
		if Known("nope") || !Known(IDs[0]) || !Warehouse("caseFlow") || !Warehouse("hearingDemand") || Warehouse("caseload") || asScheduled("Held") || !asScheduled("held") {
			t.Error("names")
		}
	})
}
