package devserver

import (
	"net/http"
	"strings"
	"time"

	"openxcms/internal/devdata"
	"openxcms/internal/reports"
)

// reportsView is the workspace view whose roles may run reports.
const reportsView = "reports"

// terminalStates are the generated practices' states that dispose of a case.
var terminalStates = map[string]bool{"Sentenced": true, "Dismissed": true, "Judgment entered": true, "Closed": true}

// reportFacts are the generated and session cases the viewer may see, with
// their hearings and protective orders, as of now. A generated case in a
// terminal state was disposed on its last docket entry (see disposedOn).
func (s *Server) reportFacts(viewer string, now time.Time) reports.Facts {
	f := reports.Facts{Cases: []reports.Case{}, Hearings: []reports.Hearing{}, Orders: []reports.Order{}}
	visible := map[string]bool{}
	for _, c := range s.cases.visible(viewer) {
		visible[c.ID] = true
		f.Cases = append(f.Cases, reports.Case{ID: c.ID, Number: c.Number, Caption: c.Caption, Practice: c.Practice, Type: c.TypeLabel,
			Status: "Open", Judge: c.Judge, County: intakeCounty, Filed: c.Filed, Confidential: c.access.confidential})
	}
	for _, c := range s.recordsFor(viewer).Cases {
		visible[c.ID] = true
		rc := reports.Case{ID: c.ID, Number: c.Number, Caption: c.Caption, Practice: c.Practice, Type: c.TypeLabel,
			Status: c.State, Judge: c.Judge, County: c.County, Filed: c.Opened, Confidential: c.Confidential}
		if terminalStates[c.State] {
			d := disposedOn(c, now)
			rc.Disposed = &d
		}
		f.Cases = append(f.Cases, rc)
	}
	byCase := make(map[string]*reports.Case, len(f.Cases))
	for i := range f.Cases {
		c := &f.Cases[i]
		c.Demo = true
		c.Court = "DEMO"
		byCase[c.ID] = c
	}
	s.mu.Lock()
	for _, fl := range s.filings {
		c := byCase[fl.CaseID]
		if c == nil || fl.State != "" || fl.Review == "" || !fl.access.permits(viewer) {
			continue
		}
		c.Reviews = append(c.Reviews, reports.Review{ID: fl.ID, Packet: fl.Packet.Code, Stage: fl.Review, Owner: fl.Assignee, Received: fl.Received.In(devdata.CourtZone).Format(time.DateOnly)})
	}
	s.mu.Unlock()
	all := s.allRecords.Data
	for _, h := range all.Hearings {
		if visible[h.CaseID] {
			f.Hearings = append(f.Hearings, reports.Hearing{ID: h.ID, CaseID: h.CaseID, Type: h.Type, Start: h.Start,
				Courtroom: h.Courtroom, Judge: h.Judge, Status: strings.ToLower(h.Status)})
		}
	}
	s.cases.mu.RLock()
	for caseID, hs := range s.cases.hearings {
		if !visible[caseID] {
			continue
		}
		for _, h := range hs {
			f.Hearings = append(f.Hearings, reports.Hearing{ID: h.ID, CaseID: caseID, Type: h.Type, Start: h.Start,
				Courtroom: h.Room, Judge: h.Officer, Status: strings.ToLower(h.Status)})
		}
	}
	s.cases.mu.RUnlock()
	for _, o := range all.ProtectiveOrders {
		if visible[o.CaseID] {
			f.Orders = append(f.Orders, reports.Order{Number: o.Number, CaseID: o.CaseID, Type: o.Type, Status: o.Status, Issued: o.Issued, Expires: o.Expires})
		}
	}
	return f
}

// mayReport reports whether the caller's roles open the Reports view; it
// is the stand-in's check for the facts read, which no pane names.
func (s *Server) mayReport(r *http.Request) bool {
	a := s.accessOf(s.current(r))
	return a == nil || a.role.AllowsView(reportsView)
}

// handleReportFacts gives the API (cmd/api) the stand-in's facts for the
// signed-in user, so its reports count the generated cases with the write
// path's. It is a development read, not part of the API's contract.
func (s *Server) handleReportFacts(w http.ResponseWriter, r *http.Request) {
	if !s.mayReport(r) {
		fail(w, http.StatusForbidden, "your role cannot run reports")
		return
	}
	writeJSON(w, 200, s.reportFacts(me(s, r), s.cfg.Now()))
}

// handleReport runs one report over the stand-in's facts, as the API does
// over the replica's and the stand-in's together.
func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	if !s.mayReport(r) {
		fail(w, http.StatusForbidden, "your role cannot run reports")
		return
	}
	limit, ok := reports.ParseLimit(r.URL.Query().Get("rows"))
	if !ok {
		fail(w, http.StatusBadRequest, "rows must be a number from 1 to 10000, or all")
		return
	}
	now := s.cfg.Now()
	res, ok := reports.Run(r.PathValue("id"), s.reportFacts(me(s, r), now), reports.Options{Now: now, Zone: devdata.CourtZone, Limit: limit})
	if !ok {
		fail(w, http.StatusNotFound, "no such report")
		return
	}
	writeJSON(w, 200, res)
}

// disposedOn is when a generated case in a terminal state was disposed: its
// latest docket entry on or before now. The generator dates some entries of
// recent cases after now; a case already in a terminal state was disposed
// by now all the same, on the filing date if no entry is earlier.
func disposedOn(c devdata.Case, now time.Time) time.Time {
	d := c.Opened
	for _, e := range c.Docket {
		if !e.Entered.After(now) && e.Entered.After(d) {
			d = e.Entered
		}
	}
	return d
}
