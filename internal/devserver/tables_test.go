package devserver

import (
	"testing"

	"openxcms/internal/reports"
)

// Table rows hold the open cases the reports count, joined by their keys.
func TestTableRowsMatchReportFacts(t *testing.T) {
	f := reports.Facts{
		Cases: []reports.Case{
			{ID: "a", Number: "GC-1", Type: "Conservatorship of the estate", Practice: "guardianship_conservatorship", Status: "Open", Judge: "Hon. A. Example"},
			{ID: "b", Number: "GC-2", Type: "Conservatorship of the estate", Practice: "guardianship_conservatorship", Status: "Closed", Judge: "Hon. A. Example"},
		},
		Hearings: []reports.Hearing{{ID: "h1", CaseID: "a", Status: "scheduled"}, {ID: "h2", CaseID: "b", Status: "held"}},
	}
	f.Cases[1].Disposed = &f.Cases[1].Filed
	got := standInTables(f)
	for table, want := range map[string]int{"court": 1, "court_case": 2, "case_type_version": 1, "case_number": 2, "case_caption": 2,
		"app_user": 1, "judicial_assignment": 2, "case_event": 1, "hearing": 2, "calendar_session": 2, "hearing_outcome": 1, "filing": 0} {
		if len(got[table]) != want {
			t.Errorf("%s has %d rows, want %d", table, len(got[table]), want)
		}
	}
	v := got["case_type_version"][0]
	if v["case_type_code"] != "GC-CONS-ESTATE" || got["court_case"][0]["case_type_version_id"] != v["case_type_version_id"] || len(v["definition"].(tableRow)["states"].([]tableRow)) != 2 {
		t.Errorf("case type %v", v)
	}
}
