package devserver

import (
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"openxcms/internal/devdata"
	"openxcms/internal/forms"
	"openxcms/internal/uigen"
)

func TestCaseListFilters(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	// A confidential case beyond the first unfiltered page, on both date bounds.
	index := listLimit + slices.IndexFunc(testData.Cases[listLimit:], func(c devdata.Case) bool { return c.Confidential })
	if index < listLimit {
		t.Fatal("fixture needs a confidential case beyond the first page")
	}
	c := testData.Cases[index]
	date := c.Opened.Format(time.DateOnly)
	q := "?" + url.Values{"judge": {c.Judge}, "county": {c.County}, "status": {c.State}, "filedFrom": {date}, "filedTo": {date}}.Encode()
	type row struct{ ID string }
	var rows []row
	if code := rosa.do("GET", "/case-lists/confidential/cases"+q, nil, &rows); code != 200 || !slices.Contains(rows, row{c.ID}) {
		t.Fatalf("filtered list missed %s: HTTP %d, %v", c.ID, code, rows)
	}
	for _, r := range rows {
		got := h.s.allRecords.cases[r.ID]
		if !got.Confidential || got.Judge != c.Judge || got.County != c.County || got.State != c.State || got.Opened.Format(time.DateOnly) != date {
			t.Fatalf("case %s does not match the filters", got.ID)
		}
	}
	type list struct {
		ID    string
		Count int
	}
	for _, tc := range []struct {
		who  *session
		want int
	}{{rosa, len(rows)}, {h.as(danielID), 0}} {
		var lists []list
		tc.who.do("GET", "/case-lists"+q, nil, &lists)
		if !slices.Contains(lists, list{"confidential", tc.want}) {
			t.Errorf("confidential count should be %d, got %v", tc.want, lists)
		}
	}
	var options map[string][]string
	if rosa.do("GET", "/case-filter-options", nil, &options) != 200 || !slices.Contains(options["judge"], c.Judge) || !slices.Contains(options["county"], c.County) || !slices.Contains(options["stateLabel"], c.State) {
		t.Fatalf("missing filter options: %v", options)
	}
	for _, path := range []string{"/case-lists", "/case-lists/recent/cases"} {
		if code := rosa.do("GET", path+"?filedFrom=2027-02-30", nil, nil); code != 400 {
			t.Errorf("invalid date on %s: HTTP %d", path, code)
		}
	}
}

func TestFilterByInitialFilingBeforeCaseOpens(t *testing.T) {
	h := newHarness(t, func(lib *forms.Library) {
		lib.Forms["GC-PETITION"].Confidential = true
		lib.Forms["GC-CITATION"].Confidential = true
	})
	// The court receives the petition late on March 15. The clerk accepts it the following day.
	var nextDay atomic.Bool
	h.s.cfg.Now = func() time.Time {
		day := 16
		if nextDay.Load() {
			day++
		}
		return time.Date(2027, 3, day, 2, 0, 0, 0, time.UTC)
	}
	rosa := h.as(rosaID)
	expect(t, "submit", rosa.run("filing.submit", "petition", nil, packetInput(t, "GC-PETITION-PACKET", false)), "committed")
	nextDay.Store(true)
	expect(t, "accept", rosa.run("filing.accept", "accept", map[string]string{"view": "queues", "list": "w-1"}, nil), "committed")
	q := url.Values{"judge": {judgeName}, "county": {intakeCounty}, "status": {"Open"}}
	for _, tc := range []struct {
		date  string
		count int
	}{{"2027-03-15", 1}, {"2027-03-16", 0}} {
		q.Set("filedFrom", tc.date)
		q.Set("filedTo", tc.date)
		var rows []struct{ ID string }
		code := rosa.do("GET", "/case-lists/gc/cases?"+q.Encode(), nil, &rows)
		if code != 200 || len(rows) != tc.count || len(rows) > 0 && rows[0].ID != "case-f1" {
			t.Errorf("initial filing date %s: HTTP %d, rows %v", tc.date, code, rows)
		}
	}
	daniel := h.as(danielID)
	var options map[string][]string
	if code := daniel.do("GET", "/case-filter-options", nil, &options); code != 200 || slices.Contains(options["judge"], judgeName) {
		t.Errorf("restricted case disclosed through filter options: HTTP %d, %v", code, options)
	}
}

func TestCaseFilterFieldRights(t *testing.T) {
	h := newHarness(t)
	// This judge can see case status and county only.
	h.s.cfg.Roles.Roles["judge"].Objects["court_case"] = uigen.ObjectRights{View: []string{"stateLabel", "county"}}
	clear(h.s.access.m)
	judge := h.as(celiaID)
	var options map[string][]string
	judge.do("GET", "/case-filter-options", nil, &options)
	if _, ok := options["judge"]; ok || len(options["county"]) == 0 {
		t.Fatalf("options do not reflect field rights: %v", options)
	}
	for _, path := range []string{"/case-lists?judge=X", "/case-lists/recent/cases?filedTo=2027-01-01"} {
		if code := judge.do("GET", path, nil, nil); code != 403 {
			t.Errorf("hidden field allowed on %s: HTTP %d", path, code)
		}
	}
}
