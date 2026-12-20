package devserver

import (
	"testing"

	"openxcms/internal/reports"
)

// Reports run for the roles that open the Reports view, over the cases each
// user may see: the clerk assigned the confidential cases counts them, a
// judge does not, and the fiscal clerk may run none.
func TestReportsFollowRolesAndCaseAccess(t *testing.T) {
	const luciaID = "4d7f1a3c-8e2b-4b9d-a6c5-0f3e7d2a9c66" // fiscal clerk
	h := newHarness(t)
	rosa, celia, lucia := h.as(rosaID), h.as(celiaID), h.as(luciaID)

	var all, judge reports.Result
	if code := rosa.do("GET", "/reports/caseload", nil, &all); code != 200 {
		t.Fatalf("clerk caseload: HTTP %d", code)
	}
	if code := celia.do("GET", "/reports/caseload", nil, &judge); code != 200 {
		t.Fatalf("judge caseload: HTTP %d", code)
	}
	if all.Stats["confidential"].(float64) == 0 || judge.Stats["confidential"].(float64) != 0 {
		t.Errorf("confidential: clerk %v, judge %v", all.Stats["confidential"], judge.Stats["confidential"])
	}
	if all.Stats["active"].(float64) <= judge.Stats["active"].(float64) {
		t.Errorf("the clerk should count more active cases than the judge: %v vs %v", all.Stats["active"], judge.Stats["active"])
	}
	if all.Shown != reports.DefaultLimit || all.Total <= all.Shown {
		t.Errorf("listing: shown %d of %d", all.Shown, all.Total)
	}
	var full reports.Result
	rosa.do("GET", "/reports/caseload?rows=all", nil, &full)
	if full.Shown != full.Total || full.Total != all.Total {
		t.Errorf("a download returns every row: shown %d of %d (listing total %d)", full.Shown, full.Total, all.Total)
	}
	// A case in a terminal state is never listed as active, even where the
	// generator dated some of its docket entries after now.
	for _, row := range full.Rows {
		if terminalStates[row["status"].(string)] {
			t.Errorf("active caseload lists %v, which is %v", row["caseNumber"], row["status"])
			break
		}
	}

	for _, id := range reports.IDs {
		if code := rosa.do("GET", "/reports/"+id, nil, nil); code != 200 {
			t.Errorf("clerk %s: HTTP %d", id, code)
		}
	}
	for path, want := range map[string]int{
		"/reports/nope":            404,
		"/reports/caseload?rows=0": 400,
		"/reports/caseload?rows=x": 400,
	} {
		if code := rosa.do("GET", path, nil, nil); code != want {
			t.Errorf("GET %s: HTTP %d, want %d", path, code, want)
		}
	}
	// The fiscal clerk's role has no Reports view: no report and no facts.
	for _, path := range []string{"/reports/caseload", "/dev/report-facts"} {
		if code := lucia.do("GET", path, nil, nil); code != 403 {
			t.Errorf("fiscal clerk GET %s: HTTP %d, want 403", path, code)
		}
	}
	// The facts the API merges are the same cases the report counts.
	var facts reports.Facts
	if code := celia.do("GET", "/dev/report-facts", nil, &facts); code != 200 {
		t.Fatalf("judge facts: HTTP %d", code)
	}
	for _, c := range facts.Cases {
		if c.Confidential {
			t.Fatalf("the judge's facts hold the confidential case %s", c.Number)
		}
	}
	res, _ := reports.Run("caseload", facts, reports.Options{Now: h.s.cfg.Now()})
	if res.Total != judge.Total {
		t.Errorf("facts give %d active cases, the report %d", res.Total, judge.Total)
	}
}
