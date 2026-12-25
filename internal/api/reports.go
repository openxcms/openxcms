package api

import (
	"context"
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
	// Explicit read-your-write requests must stay on the workspace
	// replica. Ordinary dashboard loads use the reporting connection.
	db := s.cfg.Reporting
	if r.Header.Get("X-Consistency-Token") != "" {
		if !s.consistent(w, r) {
			return
		}
		db = s.cfg.Replica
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
	tx, err := db.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var replay string
	var zone string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(pg_last_wal_replay_lsn()::text,''), COALESCE((SELECT time_zone FROM court ORDER BY court_id LIMIT 1),'UTC')`).Scan(&replay, &zone); err != nil {
		s.readFailed(w, err)
		return
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	facts := reports.Facts{}
	if v.staff() {
		if facts, err = reportFacts(ctx, tx, v); err != nil {
			s.readFailed(w, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		s.readFailed(w, err)
		return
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
	now := time.Now
	if s.cfg.Now != nil {
		now = s.cfg.Now
	}
	res, _ := reports.Run(id, facts, reports.Options{Now: now(), Zone: loc, Limit: limit})
	res.ReplayLSN = replay
	writeJSON(w, http.StatusOK, res)
}

// reportFacts reads the write path's cases the viewer may see, by the same
// case_disclosure rule as every other read, with their hearings. A case is
// disposed when it reaches a state its case type marks terminal: at the
// latest event that entered that state. A sealed case counts, but its
// caption is masked as in any listing.
func reportFacts(ctx context.Context, tx pgx.Tx, v viewer) (reports.Facts, error) {
	f := reports.Facts{Cases: []reports.Case{}, Hearings: []reports.Hearing{}, Orders: []reports.Order{}}
	rows, err := tx.Query(ctx, `SELECT `+caseColumns+`,
		CASE WHEN EXISTS (SELECT 1 FROM jsonb_array_elements(t.definition->'states') st
			WHERE st->>'code' = c.state AND COALESCE((st->>'terminal')::boolean, false))
		THEN (SELECT e.occurred_at FROM case_event e WHERE e.case_id = c.case_id AND e.to_state = c.state AND e.from_state IS DISTINCT FROM e.to_state ORDER BY e.revision DESC LIMIT 1) END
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
	rows, err = tx.Query(ctx, `SELECT h.hearing_id::text, h.case_id::text, cs.starts_at, h.purpose, cs.location,
		COALESCE(u.display_name, ''), COALESCE(o.outcome, 'scheduled')
		FROM hearing h JOIN calendar_session cs USING (session_id)
		LEFT JOIN app_user u ON u.user_id = cs.judicial_officer LEFT JOIN hearing_outcome o USING (hearing_id)
		WHERE h.case_id::text = ANY($1) ORDER BY cs.starts_at, h.hearing_id`, ids)
	if err != nil {
		return f, err
	}
	f.Hearings, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (reports.Hearing, error) {
		var h reports.Hearing
		err := row.Scan(&h.ID, &h.CaseID, &h.Start, &h.Type, &h.Courtroom, &h.Judge, &h.Status)
		return h, err
	})
	return f, err
}
