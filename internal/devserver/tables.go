package devserver

import (
	"net/http"
	"time"

	"openxcms/internal/devdata"
	"openxcms/internal/reports"
)

// The generated cases as rows of the database's tables, so that a query in
// the data area (ADR 0055) covers the cases a report counts. Only the
// tables and columns the generator has facts for are filled.

type tableRow = map[string]any

func standInTables(f reports.Facts) map[string][]tableRow {
	out := map[string][]tableRow{}
	add := func(table string, row tableRow) { out[table] = append(out[table], row) }
	at := func(t time.Time) string { return t.In(devdata.CourtZone).Format(time.RFC3339) }
	day := func(t time.Time) string { return t.In(devdata.CourtZone).Format(time.DateOnly) }

	const court = "generated-court"
	code, _, _, _ := reports.StandInType("")
	add("court", tableRow{"court_id": court, "code": code, "name": "Generated cases (development)", "time_zone": devdata.CourtZone.String()})

	people := map[string]bool{}
	person := func(name string) any {
		if name == "" {
			return nil
		}
		id := "generated-user-" + name
		if !people[id] {
			people[id] = true
			add("app_user", tableRow{"user_id": id, "display_name": name, "status": "active", "kind": "staff"})
		}
		return id
	}

	// A generated case type's states are those its cases are in.
	type caseType struct {
		row    tableRow
		states map[string]bool
	}
	types := map[string]*caseType{}
	for _, c := range f.Cases {
		typeID := "generated-type-" + c.Practice + "-" + c.Type
		t := types[typeID]
		if t == nil {
			_, code, version, ok := reports.StandInType(c.Type)
			if !ok {
				code, version = c.Type, 1
			}
			t = &caseType{states: map[string]bool{}, row: tableRow{"case_type_version_id": typeID, "court_id": court, "case_type_code": code, "version": version,
				"practice_area": c.Practice, "definition": tableRow{"caseType": tableRow{"title": c.Type}, "states": []tableRow{}}}}
			types[typeID] = t
			add("case_type_version", t.row)
		}
		if !t.states[c.Status] {
			t.states[c.Status] = true
			definition := t.row["definition"].(tableRow)
			definition["states"] = append(definition["states"].([]tableRow), tableRow{"code": c.Status, "name": c.Status, "terminal": terminalStates[c.Status]})
		}
		add("court_case", tableRow{"case_id": c.ID, "court_id": court, "case_type_version_id": typeID, "state": c.Status, "revision": 1, "opened_at": at(c.Filed)})
		add("case_number", tableRow{"case_id": c.ID, "court_id": court, "series": "generated", "number": c.Number, "issued_at": at(c.Filed)})
		add("case_caption", tableRow{"case_caption_id": "generated-caption-" + c.ID, "case_id": c.ID, "caption": c.Caption,
			"valid_during": "[" + day(c.Filed) + ",)", "recorded_during": `["` + at(c.Filed) + `",)`})
		if judge := person(c.Judge); judge != nil {
			add("judicial_assignment", tableRow{"case_id": c.ID, "judge_id": judge, "assignment_role": "presiding", "from_at": at(c.Filed)})
		}
		if c.Disposed != nil {
			add("case_event", tableRow{"case_event_id": "generated-event-" + c.ID, "case_id": c.ID, "case_type_version_id": typeID, "revision": 1,
				"event_code": "dispose", "from_state": "Open", "to_state": c.Status, "occurred_at": at(*c.Disposed)})
		}
		for _, v := range c.Reviews {
			add("filing", tableRow{"filing_id": v.ID, "case_id": c.ID, "packet_code": v.Packet, "status": "received", "review": v.Stage,
				"received_at": v.Received, "assignee": person(v.Owner)})
		}
	}
	for _, h := range f.Hearings {
		session := "generated-session-" + h.ID
		add("calendar_session", tableRow{"session_id": session, "court_id": court, "starts_at": at(h.Start), "location": h.Courtroom, "judicial_officer": person(h.Judge)})
		add("hearing", tableRow{"hearing_id": h.ID, "session_id": session, "case_id": h.CaseID, "purpose": h.Type})
		if h.Status != "scheduled" {
			add("hearing_outcome", tableRow{"hearing_id": h.ID, "outcome": h.Status})
		}
	}
	return out
}

// handleTableRows answers for the tables asked for that hold generated
// cases, in the shape of the API's own answer (internal/api/tables.go). The
// API decides who may read a table; confidential cases are never given.
func (s *Server) handleTableRows(w http.ResponseWriter, r *http.Request) {
	if !s.mayReport(r) {
		fail(w, http.StatusForbidden, "your role cannot run reports")
		return
	}
	now := s.cfg.Now()
	f := s.reportFacts(me(s, r), now)
	open := map[string]bool{}
	cases := f.Cases[:0]
	for _, c := range f.Cases {
		if !c.Confidential {
			open[c.ID] = true
			cases = append(cases, c)
		}
	}
	f.Cases = cases
	hearings := f.Hearings[:0]
	for _, h := range f.Hearings {
		if open[h.CaseID] {
			hearings = append(hearings, h)
		}
	}
	f.Hearings = hearings
	all := standInTables(f)
	tables := map[string]any{}
	for _, name := range r.URL.Query()["table"] {
		rows := all[name]
		if rows == nil {
			rows = []tableRow{}
		}
		tables[name] = tableRow{"rows": rows, "allowed": true, "truncated": false, "withheld": []string{}}
	}
	writeJSON(w, http.StatusOK, map[string]any{"asOf": now, "tables": tables})
}
