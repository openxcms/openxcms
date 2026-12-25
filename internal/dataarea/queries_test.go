package dataarea

import (
	"strings"
	"testing"

	"openxcms/internal/reports"
)

// Every report whose records are in the database starts from a full query.
func TestReportQueriesCoverTheReports(t *testing.T) {
	queries, err := reportQueries()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range reports.IDs {
		text, ok := queries[id]
		if ok == (id == "protectiveOrders") {
			t.Errorf("%s has a query: %v", id, ok)
		}
		if ok && (!strings.Contains(text, "JOIN ") || strings.Contains(text, "FROM "+id) || strings.Contains(text, "<no value>")) {
			t.Errorf("%s:\n%s", id, text)
		}
	}
}
