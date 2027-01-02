package dataarea

import (
	"embed"
	"fmt"
	"strings"
	"text/template"
	"unicode/utf8"

	"openxcms/internal/reports"
)

// Each report's listing as a query over the database tables (ADR 0055), in
// the editor's SQLite dialect. A new report or integration starts from it,
// so any other column of the database can be added. parts.tmpl holds what
// several share. court_now() and court_date() are the worker's functions
// for the court's time and calendar day.
//
//go:embed queries
var queryFiles embed.FS

// maxSQL is the longest query that can be saved, in characters.
const maxSQL = 8192

// ReportQueries gives each report's query by its ID. A report whose records
// are not in the database yet, such as protective orders, has none: its
// query reads the listing the workspace computes.
func ReportQueries() (map[string]string, error) {
	all, err := template.ParseFS(queryFiles, "queries/*")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, t := range all.Templates() {
		id, ok := strings.CutSuffix(t.Name(), ".sql")
		if !ok {
			continue
		}
		var b strings.Builder
		if err := t.Execute(&b, reports.ExampleSQL()); err != nil {
			return nil, err
		}
		text := strings.TrimSpace(b.String())
		if !reports.Known(id) || !isQuery(text) || utf8.RuneCountInString(text) > maxSQL {
			return nil, fmt.Errorf("the query %s has no report or is too long", id)
		}
		out[id] = text
	}
	return out, nil
}
