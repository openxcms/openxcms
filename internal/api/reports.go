package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/reports"
)

// Reports (ADR 0042): each report is computed by internal/reports from the
// cases, hearings, and protective orders the viewer may see, read from the
// replica that plays the reporting role (ADR 0037), never the primary. The
// same answer serves the report's dashboard and its listing. In
// development the stand-in's generated cases are counted too: their facts
// come from the stand-in and are merged before the report is computed, so
// totals and medians cover both.

func (s *Server) reportRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/reports/{id}", s.handleReport)
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !reports.Known(id) {
		s.notFound(w, r, "no such report")
		return
	}
	limit, ok := reports.ParseLimit(r.URL.Query().Get("rows"))
	if !ok {
		fail(w, http.StatusBadRequest, "rows must be a number from 1 to 10000, or all")
		return
	}
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if !v.staff() && s.cfg.Fallback == nil {
		fail(w, http.StatusForbidden, "reports are for court staff")
		return
	}
	facts := reports.Facts{}
	if v.staff() {
		if facts, err = s.reportFacts(ctx, v); err != nil {
			s.readFailed(w, err)
			return
		}
	}
	if s.cfg.Fallback != nil {
		fr := r.Clone(ctx)
		fr.URL.Path = s.cfg.Base + "/api/v1/dev/report-facts"
		fr.URL.RawQuery = ""
		var more reports.Facts
		if !s.fallbackJSON(w, fr, &more) {
			return
		}
		facts.Merge(more)
	}
	loc, err := s.courtZone(ctx)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	now := time.Now
	if s.cfg.Now != nil {
		now = s.cfg.Now
	}
	res, _ := reports.Run(id, facts, reports.Options{Now: now(), Zone: loc, Limit: limit})
	writeJSON(w, http.StatusOK, res)
}

// courtZone is the court's time zone, for days and months.
func (s *Server) courtZone(ctx context.Context) (*time.Location, error) {
	zone := "UTC"
	if err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT time_zone FROM court ORDER BY court_id LIMIT 1`).Scan(&zone); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	return loc, nil
}

// reportFacts reads the write path's cases the viewer may see, by the same
// case_disclosure rule as every other read, with their hearings. A case is
// disposed when it reaches a state its case type marks terminal: at the
// latest event that entered that state. A sealed case counts, but its
// caption is masked as in any listing.
func (s *Server) reportFacts(ctx context.Context, v viewer) (reports.Facts, error) {
	f := reports.Facts{Cases: []reports.Case{}, Hearings: []reports.Hearing{}, Orders: []reports.Order{}}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT `+caseColumns+`,
		CASE WHEN EXISTS (SELECT 1 FROM jsonb_array_elements(t.definition->'states') st
			WHERE st->>'code' = c.state AND COALESCE((st->>'terminal')::boolean, false))
		THEN (SELECT max(e.occurred_at) FROM case_event e WHERE e.case_id = c.case_id AND e.to_state = c.state) END
		`+caseFrom+` WHERE `+visibleCases, v.args()...)
	if err != nil {
		return f, err
	}
	ids := []string{}
	err = forRows(rows, func(row pgx.Rows) error {
		var c caseRow
		var disposed *time.Time
		if err := row.Scan(&c.ID, &c.Caption, &c.Number, &c.State, &c.StateLabel, &c.TypeLabel, &c.Practice, &c.Opened,
			&c.Confidential, &c.Filed, &c.Judge, &c.Disclosure, &disposed); err != nil {
			return err
		}
		c.mask()
		ids = append(ids, c.ID)
		f.Cases = append(f.Cases, reports.Case{ID: c.ID, Number: c.Number, Caption: c.Caption, Practice: c.Practice, Type: c.TypeLabel,
			Status: c.StateLabel, Judge: c.Judge, Filed: c.Filed, Disposed: disposed, Confidential: c.Confidential || c.Disclosure != "open"})
		return nil
	})
	if err != nil || len(ids) == 0 {
		return f, err
	}
	hs, err := s.caseHearings(ctx, "h.case_id::text = ANY($1)", ids)
	if err != nil {
		return f, err
	}
	for _, h := range hs {
		start, _ := time.Parse(time.RFC3339, h["start"].(string))
		f.Hearings = append(f.Hearings, reports.Hearing{ID: h["id"].(string), CaseID: h["caseId"].(string), Type: h["hearingType"].(string),
			Start: start, Courtroom: h["courtroom"].(string), Judge: h["officer"].(string), Status: h["status"].(string)})
	}
	return f, nil
}
