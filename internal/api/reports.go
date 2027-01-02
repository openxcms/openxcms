package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/olap"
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
	s.mux.HandleFunc("GET "+b+"/table-rows", s.handleTableRows)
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
	consistent := r.Header.Get("X-Consistency-Token") != "" || r.URL.Query().Get("lsn") != ""
	if consistent {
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
	held, err := access.Resolve(ctx, s.cfg.Replica.Pool, v.Roles)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if !held.Role.AllowsView("reports") && (v.staff() || s.cfg.Fallback == nil) {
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
	now := time.Now
	if s.cfg.Now != nil {
		now = s.cfg.Now
	}
	asOf := now()
	facts := reports.Facts{}
	opt := reports.Options{Now: asOf, Zone: loc, Limit: limit, Mapping: s.cfg.ReportMapping}
	var included map[string]int
	var engine string
	if v.staff() {
		switch {
		case reports.Warehouse(id):
			engine = "postgresql"
			if s.cfg.OLAP != nil && !consistent {
				included, err = visibleRevisions(ctx, tx, v)
				if err == nil {
					read, cancel := context.WithTimeout(ctx, 2*time.Second)
					var queryErr error
					switch {
					case reports.CalendarReport(id):
						opt.Calendar, queryErr = s.cfg.OLAP.Calendar(read, id, included, asOf, loc)
					case id == "filingCohorts":
						opt.Flow, queryErr = s.cfg.OLAP.Cohorts(read, included, asOf, loc)
					default:
						opt.Flow, queryErr = s.cfg.OLAP.Flow(read, included, asOf, loc)
					}
					cancel()
					switch {
					case queryErr == nil:
						engine = "clickhouse"
						olapReads.Add(1)
					case errors.Is(queryErr, olap.ErrIncomplete):
						olapStale.Add(1)
					default:
						olapErrors.Add(1)
					}
				}
			}
			if engine == "postgresql" && err == nil {
				if reports.CalendarReport(id) {
					opt.Calendar, err = calendarCounts(ctx, tx, v, id, asOf, loc)
				} else {
					opt.Flow, err = flowCounts(ctx, tx, v, id, asOf, loc)
				}
			}
		case id == "nodsCases" || id == "cspCaseload" || id == "oversight" || id == "filingReviews":
			facts, err = classificationFacts(ctx, tx, v, id, asOf, limit)
		default:
			facts, err = reportFacts(ctx, tx, v, id, asOf)
		}
		if err != nil {
			s.readFailed(w, err)
			return
		}
	}
	// The stand-in's cases are read before the snapshot ends, to leave out
	// those the counts above already hold.
	var more reports.Facts
	if s.cfg.Fallback != nil {
		fr := r.Clone(ctx)
		fr.URL.Path = s.cfg.Base + "/api/v1/dev/report-facts"
		fr.URL.RawQuery = ""
		if !s.fallbackJSON(w, fr, &more) {
			return
		}
		if engine != "" {
			if included == nil {
				if included, err = visibleRevisions(ctx, tx, v, more.Cases...); err != nil {
					s.readFailed(w, err)
					return
				}
			}
			more.Cases = slices.DeleteFunc(more.Cases, func(c reports.Case) bool { return included[c.ID] != 0 })
		}
	}
	if err := tx.Commit(ctx); err != nil {
		s.readFailed(w, err)
		return
	}
	facts.Merge(more)
	res, _ := reports.Run(id, facts, opt)
	res.Engine = engine
	res.ReplayLSN = replay
	writeJSON(w, http.StatusOK, res)
}

// visibleRevisions reads the cases the viewer may see, or only those of the
// cases given, with their revisions.
func visibleRevisions(ctx context.Context, tx pgx.Tx, v viewer, of ...reports.Case) (map[string]int, error) {
	q, args := `SELECT c.case_id::text,c.revision FROM court_case c WHERE `+visibleCases, v.args()
	if len(of) > 0 {
		ids := make([]string, len(of))
		for i, c := range of {
			ids[i] = c.ID
		}
		q, args = q+` AND c.case_id IN (SELECT as_id(x) FROM unnest($4::text[]) x)`, append(args, ids)
	}
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	visible := map[string]int{}
	err = forRows(rows, func(row pgx.Rows) error {
		var id string
		var rev int
		if err := row.Scan(&id, &rev); err != nil {
			return err
		}
		visible[id] = rev
		return nil
	})
	return visible, err
}

// spans are windows as PostgreSQL compares them. It keeps instants to the
// microsecond, so each bound moves up to the first one it can hold.
func spans(windows []reports.Window) (from, to []time.Time) {
	up := func(t time.Time) time.Time {
		if t.Nanosecond()%1000 != 0 {
			t = t.Truncate(time.Microsecond).Add(time.Microsecond)
		}
		return t
	}
	for _, w := range windows {
		from, to = append(from, up(w.Start)), append(to, up(w.End))
	}
	return from, to
}

// flowCounts counts the visible cases filed and disposed in each window by
// practice, in the database: the same figures the warehouse gives.
func flowCounts(ctx context.Context, tx pgx.Tx, v viewer, id string, asOf time.Time, zone *time.Location) (reports.Flow, error) {
	windows, disposed := reports.FlowWindows(asOf, zone), `k.disposed >= w.a AND k.disposed < w.b`
	if id == "filingCohorts" { // disposed by now, in the month of filing
		windows, disposed = reports.CohortWindows(asOf, zone), `k.filed >= w.a AND k.filed < w.b AND k.disposed < ($5::timestamptz[])[13]`
	}
	from, to := spans(windows[:])
	rows, err := tx.Query(ctx, `WITH `+caseTypes+`, k AS MATERIALIZED (
			SELECT t.practice_area AS practice, COALESCE(f.received_at, c.opened_at) AS filed, `+everyDisposed+` AS disposed
			FROM court_case c JOIN t USING (case_type_version_id)
			LEFT JOIN filing f ON f.filing_id = c.filing_id WHERE `+visibleCases+`)
		SELECT k.practice, w.i::int, count(*) FILTER (WHERE k.filed >= w.a AND k.filed < w.b)::int, count(*) FILTER (WHERE `+disposed+`)::int
		FROM k CROSS JOIN unnest($4::timestamptz[], $5::timestamptz[]) WITH ORDINALITY w(a, b, i) GROUP BY k.practice, w.i`, append(v.args(), from, to)...)
	if err != nil {
		return nil, err
	}
	flow := reports.Flow{}
	return flow, forRows(rows, func(row pgx.Rows) error {
		var practice string
		var i int
		var n reports.Counts
		if err := row.Scan(&practice, &i, &n.Filed, &n.Disposed); err != nil {
			return err
		}
		cells := flow[practice]
		cells[i-1] = n
		flow[practice] = cells
		return nil
	})
}

// calendarCounts counts the visible hearing settings in each window by
// practice, including superseded dates, so a continuance and its
// replacement remain separate observations.
func calendarCounts(ctx context.Context, tx pgx.Tx, v viewer, id string, asOf time.Time, zone *time.Location) (reports.Calendar, error) {
	windows := reports.CalendarWindows(id, asOf, zone)
	from, to := spans(windows)
	rows, err := tx.Query(ctx, `SELECT t.practice_area, w.i::int,
			count(*) FILTER (WHERE o.outcome IN ('held', 'decided'))::int, count(*) FILTER (WHERE o.outcome = 'continued')::int,
			count(*) FILTER (WHERE o.outcome = 'vacated')::int, count(*) FILTER (WHERE o.outcome IS NULL)::int,
			count(DISTINCT c.case_id) FILTER (WHERE o.outcome IS NULL)::int
		FROM unnest($4::timestamptz[], $5::timestamptz[]) WITH ORDINALITY w(a, b, i)
			JOIN calendar_session cs ON cs.starts_at >= w.a AND cs.starts_at < w.b JOIN hearing h USING (session_id)
			JOIN court_case c ON c.case_id = h.case_id JOIN case_type_version t USING (case_type_version_id)
			LEFT JOIN hearing_outcome o USING (hearing_id)
		WHERE `+visibleCases+` GROUP BY t.practice_area, w.i`, append(v.args(), from, to)...)
	if err != nil {
		return nil, err
	}
	out := reports.Calendar{}
	return out, forRows(rows, func(row pgx.Rows) error {
		var practice string
		var i int
		var n reports.Settings
		if err := row.Scan(&practice, &i, &n.Held, &n.Continued, &n.Vacated, &n.Scheduled, &n.Cases); err != nil {
			return err
		}
		if id == "hearingDemand" { // it counts what is still set, the other what happened
			n.Held, n.Continued, n.Vacated = 0, 0, 0
		} else {
			n.Scheduled, n.Cases = 0, 0
		}
		if n == (reports.Settings{}) {
			return nil
		}
		if out[practice] == nil {
			out[practice] = make([]reports.Settings, len(windows))
		}
		out[practice][i-1] = n
		return nil
	})
}

// reportScope is the part of the record a report reads: conditions on a
// case k (filed, disposed, practice) and on a hearing's start, around the
// report's instant $4. Each is a day wider than the report, which applies
// its own exact rule to what is read. A report not listed reads everything.
var reportScope = map[string]struct{ cases, hearings string }{
	"caseload":          {cases: `k.disposed IS NULL OR k.disposed >= $4 - interval '31 days' OR k.filed >= $4 - interval '31 days'`, hearings: `false`},
	"filings":           {cases: `k.filed >= $4 - interval '2 years 1 day'`, hearings: `false`},
	"pendingAge":        {cases: `k.disposed IS NULL OR k.disposed > $4`, hearings: `false`},
	"timeToDisposition": {cases: `k.disposed >= $4 - interval '1 year 1 day'`, hearings: `false`},
	"hearingCertainty":  {hearings: `cs.starts_at BETWEEN $4 - interval '91 days' AND $4`},
	"upcomingHearings":  {hearings: `cs.starts_at BETWEEN $4 - interval '2 days' AND $4 + interval '16 days'`},
	"judgeWorkload":     {cases: `true`, hearings: `cs.starts_at BETWEEN $4 AND $4 + interval '31 days'`},
	"guardianship":      {cases: `k.practice = 'guardianship_conservatorship' AND (k.disposed IS NULL OR k.disposed > $4)`, hearings: `cs.starts_at >= $4`},
}

// reportFacts reads the write path's cases the viewer may see, by the same
// case_disclosure rule as every other read, with their hearings. A case is
// disposed when it reaches a state its case type marks terminal: at the
// latest event that entered that state. A sealed case counts, but its
// caption is masked as in any listing.
func reportFacts(ctx context.Context, tx pgx.Tx, v viewer, id string, asOf time.Time) (reports.Facts, error) {
	f := reports.Facts{Cases: []reports.Case{}, Hearings: []reports.Hearing{}, Orders: []reports.Order{}}
	scope := reportScope[id]
	if scope.hearings == "" {
		scope.hearings = `true`
	}
	if scope.cases == "" && scope.hearings != `true` { // a hearing report reads only the cases it lists
		scope.cases = `EXISTS (SELECT 1 FROM hearing h JOIN calendar_session cs USING (session_id) WHERE h.case_id = k.case_id AND ` + scope.hearings + `)`
	} else if scope.cases == "" {
		scope.cases = `true`
	}
	// The dates and the access rule choose the cases first; only those read
	// their captions, names, and judges.
	rows, err := tx.Query(ctx, `WITH `+caseTypes+`, k AS MATERIALIZED (
			SELECT c.case_id, t.practice_area AS practice, COALESCE(f.received_at, c.opened_at) AS filed, `+everyDisposed+` AS disposed
			FROM court_case c JOIN t USING (case_type_version_id)
			LEFT JOIN filing f ON f.filing_id = c.filing_id WHERE `+visibleCases+`)
		SELECT `+everyCaseColumns+`, k.disposed `+everyCaseFrom+` JOIN k ON k.case_id = c.case_id WHERE $4::timestamptz IS NOT NULL AND (`+scope.cases+`)`, append(v.args(), asOf)...)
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
		WHERE h.case_id = ANY($1::text[]::uuid[]) AND $2::timestamptz IS NOT NULL AND (`+strings.ReplaceAll(scope.hearings, "$4", "$2")+`) ORDER BY cs.starts_at, h.hearing_id`, ids, asOf)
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

// classificationFacts deliberately omits captions, party information,
// document contents, event outcomes and review notes. The same snapshot
// supplies both the visible case set and its requested child records.
func classificationFacts(ctx context.Context, tx pgx.Tx, v viewer, id string, asOf time.Time, limit int) (reports.Facts, error) {
	var f reports.Facts
	// Pick a single number even when the court assigned another series.
	rows, err := tx.Query(ctx, `SELECT c.case_id::text,ct.code,t.case_type_code,t.version,t.practice_area,
		t.definition->'caseType'->>'title',c.state,COALESCE(n.number,''),COALESCE(f.received_at,c.opened_at),
		COALESCE(first_entry.filed_on,(COALESCE(f.received_at,c.opened_at) AT TIME ZONE ct.time_zone)::date)::text,
		($4::timestamptz AT TIME ZONE ct.time_zone)::date::text,
		COALESCE(f.confidential,false) OR `+caseLevel+`<>'open'
		  OR EXISTS(SELECT 1 FROM disclosure_restriction dr WHERE dr.case_id=c.case_id AND dr.effective @> $4::timestamptz)
		FROM court_case c JOIN court ct USING(court_id) JOIN case_type_version t USING(case_type_version_id)
		LEFT JOIN filing f ON f.filing_id=c.filing_id
		LEFT JOIN LATERAL (SELECT number FROM case_number n WHERE n.case_id=c.case_id ORDER BY issued_at,series LIMIT 1) n ON true
		LEFT JOIN docket_entry first_entry ON first_entry.case_id=c.case_id AND first_entry.entry_number=1
		WHERE `+visibleCases+` AND COALESCE(f.received_at,c.opened_at) <= $4::timestamptz
		ORDER BY COALESCE(f.received_at,c.opened_at),c.case_id`, append(v.args(), asOf)...)
	if err != nil {
		return f, err
	}
	index := map[string]int{}
	ids := []string{}
	err = forRows(rows, func(row pgx.Rows) error {
		var c reports.Case
		if err := row.Scan(&c.ID, &c.Court, &c.TypeCode, &c.Version, &c.Practice, &c.Type, &c.StateCode, &c.Number, &c.Filed, &c.FiledOn, &c.Today, &c.Confidential); err != nil {
			return err
		}
		c.Status = c.StateCode
		ids = append(ids, c.ID)
		index[c.ID] = len(f.Cases)
		f.Cases = append(f.Cases, c)
		return nil
	})
	if err != nil || len(ids) == 0 {
		return f, err
	}
	// Only these keys passed case_disclosure in the repeatable-read snapshot.
	if id == "nodsCases" || id == "cspCaseload" {
		// The national lists sort by filing instant then ID, as above.
		// Only the displayed rows need child records. Merging additional
		// demo cases can only push these records down the list.
		ids = ids[:min(limit, len(ids))]
		rows, err = tx.Query(ctx, `SELECT e.case_id::text,e.event_code,e.to_state,(e.occurred_at AT TIME ZONE ct.time_zone)::date::text
			FROM case_event e JOIN court_case c USING(case_id) JOIN court ct USING(court_id)
			WHERE e.case_id = ANY($1::text[]::uuid[]) AND e.from_state IS DISTINCT FROM e.to_state ORDER BY e.case_id,e.revision`, ids)
		if err != nil {
			return f, err
		}
		err = forRows(rows, func(row pgx.Rows) error {
			var key string
			var e reports.Transition
			if err := row.Scan(&key, &e.Event, &e.State, &e.Date); err != nil {
				return err
			}
			c := &f.Cases[index[key]]
			c.Transitions = append(c.Transitions, e)
			return nil
		})
		if err != nil {
			return f, err
		}
	}
	if id == "nodsCases" {
		rows, err = tx.Query(ctx, `SELECT h.hearing_id::text,h.case_id::text,
			(cs.starts_at AT TIME ZONE ct.time_zone)::date::text,COALESCE(o.outcome,'scheduled')
			FROM hearing h JOIN calendar_session cs USING(session_id)
			JOIN court_case c ON c.case_id=h.case_id JOIN court ct ON ct.court_id=c.court_id
			LEFT JOIN hearing_outcome o USING(hearing_id)
			WHERE h.case_id = ANY($1::text[]::uuid[]) ORDER BY cs.starts_at,h.hearing_id`, ids)
		if err != nil {
			return f, err
		}
		f.Hearings, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (reports.Hearing, error) {
			var h reports.Hearing
			err := row.Scan(&h.ID, &h.CaseID, &h.LocalDate, &h.Status)
			return h, err
		})
		if err != nil {
			return f, err
		}
	}
	if id == "nodsCases" || id == "oversight" {
		rows, err = tx.Query(ctx, `SELECT case_id::text,deadline_id::text,rule,due::text,status='satisfied'
			FROM deadline WHERE status<>'superseded' AND case_id = ANY($1::text[]::uuid[])
			ORDER BY case_id,due,deadline_id`, ids)
		if err != nil {
			return f, err
		}
		err = forRows(rows, func(row pgx.Rows) error {
			var key string
			var d reports.Deadline
			if err := row.Scan(&key, &d.ID, &d.Rule, &d.Due, &d.Met); err != nil {
				return err
			}
			c := &f.Cases[index[key]]
			c.Duties = append(c.Duties, d)
			return nil
		})
		if err != nil {
			return f, err
		}
	}
	if id == "nodsCases" || id == "filingReviews" {
		status := "accepted"
		if id == "filingReviews" {
			status = "received"
		}
		// The example court uses receipt on accepted filings unless the
		// docket states a different effective date. Pending is not filed.
		rows, err = tx.Query(ctx, `SELECT f.case_id::text,f.filing_id::text,f.packet_code,f.review,
			(f.received_at AT TIME ZONE ct.time_zone)::date::text,COALESCE(u.display_name,''),
			CASE WHEN f.status='accepted' THEN COALESCE(
				(SELECT d.filed_on FROM filing_document fd
				 JOIN docket_entry_document link ON link.document_version_id=fd.document_version_id
				 JOIN docket_entry d USING(case_id,entry_number)
				 WHERE fd.filing_id=f.filing_id AND link.case_id=f.case_id AND d.filed_on IS NOT NULL
				 ORDER BY d.entry_number LIMIT 1),
				(f.received_at AT TIME ZONE ct.time_zone)::date)::text ELSE '' END
			FROM filing f JOIN court_case c ON c.case_id=f.case_id JOIN court ct USING(court_id)
			LEFT JOIN app_user u ON u.user_id=f.assignee
			WHERE f.case_id = ANY($4::text[]::uuid[]) AND f.status=$5 AND f.filing_id IS DISTINCT FROM c.filing_id
			AND `+visibleFilings+` ORDER BY f.case_id,f.received_at,f.filing_id`,
			append(v.args(), ids, status)...)
		if err != nil {
			return f, err
		}
		err = forRows(rows, func(row pgx.Rows) error {
			var key string
			var a reports.Review
			if err := row.Scan(&key, &a.ID, &a.Packet, &a.Stage, &a.Received, &a.Owner, &a.Filed); err != nil {
				return err
			}
			c := &f.Cases[index[key]]
			c.Reviews = append(c.Reviews, a)
			return nil
		})
	}
	return f, err
}
