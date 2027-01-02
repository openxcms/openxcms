package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/intake"
	"openxcms/internal/ledger"
	"openxcms/ui/caselists"
)

// Case reads on the write path (roadmap step 4, ADR 0025): cases opened
// through the engine, their docket and hearings, from the replica, in the
// shapes the workspace reads. Court staff see cases; a case opened from a
// confidential filing only its filer and staff with the restricted role.
// Other cases are the stand-in's.

func (s *Server) caseRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/cases/{id}", s.handleCase)
	s.mux.HandleFunc("GET "+b+"/hearings/{id}", s.handleHearing)
	s.mux.HandleFunc("GET "+b+"/case-lists", s.handleCaseLists)
	s.mux.HandleFunc("GET "+b+"/case-lists/{id}/cases", s.handleCaseList)
	s.deadlineRoutes(b)
}

// ordinaryCase is the SQL condition for a case every member of staff reads
// as open: no open seal or expungement, and not opened from a confidential
// filing. It says nothing about any other case. Deciding it inside the query
// spares a list one function call per case (ADR 0066). case_disclosure stays
// the rule (ADR 0028): TestOrdinaryCasesFollowTheRule compares the two, so
// change them together.
const ordinaryCase = `($3 AND $1 <> ''
	AND NOT EXISTS (SELECT 1 FROM filing cf WHERE cf.filing_id = c.filing_id AND cf.confidential)
	AND NOT EXISTS (SELECT 1 FROM disclosure_restriction dr WHERE dr.case_id = c.case_id AND dr.target = 'case' AND dr.ended_event_id IS NULL))`

// The viewer's level for court_case c and the two conditions on it that
// reads use, for the viewer's args: the primary's case_disclosure rule, the
// same on every read path.
const (
	caseLevel    = `CASE WHEN ` + ordinaryCase + ` THEN 'open' ELSE case_disclosure(c.case_id, $1, $2, $3) END`
	visibleCases = `(` + ordinaryCase + ` OR case_disclosure(c.case_id, $1, $2, $3) <> 'hidden')`
	notSealed    = `(` + ordinaryCase + ` OR case_disclosure(c.case_id, $1, $2, $3) <> 'sealed')`
)

// CaseRules are the conditions above, for the test that compares them with
// case_disclosure.
var CaseRules = struct{ Level, Visible, NotSealed string }{caseLevel, visibleCases, notSealed}

const caseFrom = `FROM court_case c
	JOIN case_type_version t USING (case_type_version_id)` + caseJoins

const caseJoins = `
	LEFT JOIN filing f ON f.filing_id = c.filing_id
	LEFT JOIN case_number n ON n.case_id = c.case_id
	LEFT JOIN case_caption_current cap ON cap.case_id = c.case_id AND upper_inf(cap.valid_during)`

type caseRow struct {
	ID, Caption, Number, State, StateLabel, TypeLabel, Practice string
	Opened                                                      time.Time
	Confidential                                                bool
	Filed                                                       time.Time // the opening filing's receipt, or the opening
	Judge                                                       string    // the currently assigned presiding judge
	Disclosure                                                  string    // the viewer's level: open, confidential, or sealed
	FullCaption                                                 string    // the caption, even of a sealed case (Caption is masked)
}

const caseColumns = caseColumnsStart + `
	COALESCE((SELECT s->>'name' FROM jsonb_array_elements(t.definition->'states') s WHERE s->>'code' = c.state), c.state),
	t.definition->'caseType'->>'title'` + caseColumnsEnd

// A read of every case opens each case type's definition once, in the CTE
// caseTypes, instead of once per case. Its t has the same alias, so the
// columns differ only in where the labels come from.
const (
	caseTypes = `t AS MATERIALIZED (SELECT case_type_version_id, practice_area, definition->'caseType'->>'title' AS title,
		(SELECT jsonb_object_agg(s->>'code', s->>'name') FROM jsonb_array_elements(definition->'states') s WHERE s ? 'code') AS labels,
		ARRAY(SELECT s->>'code' FROM jsonb_array_elements(definition->'states') s WHERE COALESCE((s->>'terminal')::boolean, false)) AS terminal
		FROM case_type_version)`
	everyCaseColumns = caseColumnsStart + ` COALESCE(t.labels->>c.state, c.state), t.title` + caseColumnsEnd
	everyCaseFrom    = `FROM court_case c JOIN t USING (case_type_version_id)` + caseJoins
	// everyDisposed is olap.DisposedSQL over caseTypes.
	everyDisposed = `CASE WHEN c.state = ANY(t.terminal) THEN (SELECT e.occurred_at FROM case_event e WHERE e.case_id = c.case_id
		AND e.to_state = c.state AND e.from_state IS DISTINCT FROM e.to_state ORDER BY e.revision DESC LIMIT 1) END`
)

const caseColumnsStart = `c.case_id::text, COALESCE(cap.caption, ''), COALESCE(n.number, ''), c.state,`

const caseColumnsEnd = `, t.practice_area, c.opened_at, COALESCE(f.confidential, false), COALESCE(f.received_at, c.opened_at),
	COALESCE((SELECT u.display_name FROM judicial_assignment a JOIN app_user u ON u.user_id=a.judge_id WHERE a.case_id=c.case_id AND a.until_at IS NULL), ''), ` + caseLevel

// casesByID reads the cases of a list of hearings that the viewer may see.
func (s *Server) casesByID(ctx context.Context, v viewer, hearings []map[string]any) (map[string]caseRow, error) {
	ids := make([]string, len(hearings))
	for i, h := range hearings {
		ids[i] = h["caseId"].(string)
	}
	out := map[string]caseRow{}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT `+caseColumns+` `+caseFrom+` WHERE c.case_id = ANY($4::text[]::uuid[]) AND `+visibleCases, append(v.args(), ids)...)
	if err != nil {
		return nil, err
	}
	cs, err := pgx.CollectRows(rows, scanCase)
	for _, c := range cs {
		out[c.ID] = c
	}
	return out, err
}

func scanCase(r pgx.CollectableRow) (caseRow, error) {
	var c caseRow
	err := r.Scan(&c.ID, &c.Caption, &c.Number, &c.State, &c.StateLabel, &c.TypeLabel, &c.Practice, &c.Opened, &c.Confidential, &c.Filed, &c.Judge, &c.Disclosure)
	c.mask()
	return c, err
}

// Filtering and counting use the same visible rows and the filing date in the
// court's time zone. County is not yet a court-record attribute.
const listRows = `WITH ` + caseTypes + `, cases(id,caption,number,state,label,kind,practice,opened,confidential,filed,judge,disclosure,filed_day) AS (
 SELECT ` + everyCaseColumns + `, (COALESCE(f.received_at,c.opened_at) AT TIME ZONE ct.time_zone)::date ` + everyCaseFrom + `
 JOIN court ct ON ct.court_id=c.court_id WHERE ` + visibleCases + `
), filtered AS (SELECT * FROM cases WHERE ($4::date IS NULL OR filed_day >= $4)
 AND ($5::date IS NULL OR filed_day <= $5) AND ($6='' OR judge=$6)
 AND $7::text='' AND ($8='' OR label=$8)) `

func (f caseFilters) args(v viewer) []any {
	return append(v.args(), nullableDate(f.from), nullableDate(f.to), f.judge, f.county, f.status)
}
func nullableDate(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Server) handleCaseLists(w http.ResponseWriter, r *http.Request) {
	f, ok := parseCaseFilters(w, r)
	if !ok || !s.consistent(w, r) {
		return
	}
	var lists []map[string]any
	if !s.fallbackJSON(w, r, &lists) {
		return
	}
	if s.proxy == nil {
		for _, l := range caselists.Lists {
			lists = append(lists, map[string]any{"id": l.ID, "label": l.Label, "group": l.Group, "icon": l.Icon, "count": 0})
		}
	}
	v, err := s.viewer(r.Context(), r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	rows, err := s.cfg.Replica.Pool.Query(r.Context(), listRows+`SELECT practice, confidential, count(*) FROM filtered GROUP BY practice, confidential`, f.args(v)...)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var practice string
		var confidential bool
		var count int
		if err := rows.Scan(&practice, &confidential, &count); err != nil {
			s.readFailed(w, err)
			return
		}
		for _, l := range caselists.Lists {
			if l.Includes(practice, confidential) {
				counts[l.ID] += count
			}
		}
	}
	if err := rows.Err(); err != nil {
		s.readFailed(w, err)
		return
	}
	for _, l := range lists {
		id, _ := l["id"].(string)
		base, _ := l["count"].(float64)
		l["count"] = int(base) + counts[id]
	}
	writeJSON(w, http.StatusOK, lists)
}

func (s *Server) handleCaseList(w http.ResponseWriter, r *http.Request) {
	f, ok := parseCaseFilters(w, r)
	if !ok || !s.consistent(w, r) {
		return
	}
	id := r.PathValue("id")
	idx := slices.IndexFunc(caselists.Lists, func(l caselists.List) bool { return l.ID == id })
	if idx < 0 {
		s.notFound(w, r, "no such list")
		return
	}
	l := caselists.Lists[idx]
	var more []map[string]any
	if !s.fallbackJSON(w, r, &more) {
		return
	}
	v, err := s.viewer(r.Context(), r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	rows, err := s.cfg.Replica.Pool.Query(r.Context(), listRows+`SELECT id,caption,number,label,opened,filed_day::text,judge,confidential,disclosure FROM filtered
 WHERE ($9='' OR practice=$9) AND (NOT $10::boolean OR confidential)
 ORDER BY opened DESC,id LIMIT 200`, append(f.args(v), l.Practice, l.Restricted)...)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var c caseRow
		var day string
		if err := rows.Scan(&c.ID, &c.Caption, &c.Number, &c.StateLabel, &c.Opened, &day, &c.Judge, &c.Confidential, &c.Disclosure); err != nil {
			s.readFailed(w, err)
			return
		}
		c.mask()
		row := map[string]any{"id": c.ID, "caption": c.Caption, "caseNumber": c.Number, "stateLabel": c.StateLabel, "opened": c.Opened.Format(time.DateOnly), "filed": day, "judge": c.Judge, "confidential": c.Confidential}
		if slices.Contains(v.Roles, "clerk") {
			row["assignmentState"] = "ready"
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		s.readFailed(w, err)
		return
	}
	if err := s.markStanding(r.Context(), v, out); err != nil {
		s.readFailed(w, err)
		return
	}
	out = append(out, more...)
	slices.SortStableFunc(out, func(a, b map[string]any) int {
		ad, _ := a["opened"].(string)
		bd, _ := b["opened"].(string)
		return strings.Compare(bd, ad)
	})
	writeJSON(w, http.StatusOK, out[:min(len(out), 200)])
}

// markStanding marks the cases listed that have a warrant, bond, or
// protection order in effect, for the court's staff. A sealed case's row
// says nothing about it.
func (s *Server) markStanding(ctx context.Context, v viewer, rows []map[string]any) error {
	if !v.staff() || len(rows) == 0 {
		return nil
	}
	today, _, _, err := s.courtToday(ctx, s.cfg.Replica.Pool)
	if err != nil {
		return err
	}
	byID, ids := map[string]map[string]any{}, []string{}
	for _, row := range rows {
		id := row["id"].(string)
		byID[id], ids = row, append(ids, id)
	}
	found, err := s.cfg.Replica.Pool.Query(ctx, `SELECT o.case_id::text, o.kind FROM case_standing o
		WHERE o.case_id = ANY($4::text[]::uuid[]) AND o.kind IN ('warrant', 'bond', 'protection_order') AND o.ended_on IS NULL AND (o.until_on IS NULL OR o.until_on >= $5::text::date)
			AND case_disclosure(o.case_id, $1, $2, $3) NOT IN ('hidden', 'sealed')`, append(v.args(), ids, today.String())...)
	if err != nil {
		return err
	}
	return forRows(found, func(r pgx.Rows) error {
		var id, kind string
		if err := r.Scan(&id, &kind); err != nil {
			return err
		}
		byID[id][map[string]string{"warrant": "hasWarrant", "bond": "hasBond", "protection_order": "hasProtectionOrder"}[kind]] = true
		return nil
	})
}

// assignmentChoices supplies the clerk's select control from the replica.
func (s *Server) assignmentChoices(ctx context.Context, v viewer, detail map[string]any) error {
	if !slices.Contains(v.Roles, "clerk") {
		return nil
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT u.user_id::text,u.display_name FROM app_user u
 WHERE u.status='active' AND u.kind='staff' AND u.user_id IN (
 SELECT user_id FROM user_role WHERE role='judge'
 UNION SELECT ug.user_id FROM user_group ug JOIN group_role gr USING(group_id) WHERE gr.role='judge')
 ORDER BY u.display_name,u.user_id`)
	if err != nil {
		return err
	}
	judges, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]string, error) {
		var id, name string
		err := r.Scan(&id, &name)
		return map[string]string{"id": id, "name": name}, err
	})
	detail["judges"] = judges

	return err
}

// handleCase is a case's detail: its caption, number, type and state,
// participants, docket, and hearings.
func (s *Server) handleCase(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r, "no such case")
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
	c, err := pgx.CollectExactlyOneRow(mustQuery(s.cfg.Replica.Pool.Query(ctx, `SELECT `+caseColumns+` `+caseFrom+` WHERE c.case_id = $4 AND `+visibleCases, append(v.args(), id)...)), scanCase)
	if errors.Is(err, pgx.ErrNoRows) {
		s.notFound(w, r, "no such case")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	if audited(c.Disclosure) && !s.auditRead(w, r, v, c.ID, "caseId", "case", c.ID, c.Disclosure) {
		return
	}
	parties, err := s.caseParties(ctx, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	docket, err := s.caseDocket(ctx, v, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	hearings, err := s.caseHearings(ctx, "h.case_id = $1", id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var filed *time.Time
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT f.received_at FROM court_case c JOIN filing f ON f.filing_id = c.filing_id WHERE c.case_id = $1`, id).Scan(&filed)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.readFailed(w, err)
		return
	}
	deadlines, err := s.caseDeadlines(ctx, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	notes, err := s.recordNotes(ctx, v, "court_case", id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	annotations, err := s.recordAnnotations(ctx, "court_case", id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	open := []map[string]any{}
	for _, d := range deadlines {
		if d["status"] == "open" {
			open = append(open, d)
		}
	}
	var revision, version int
	if err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT revision, version FROM court_case JOIN case_type_version USING(case_type_version_id) WHERE case_id = $1`, id).Scan(&revision, &version); err != nil {
		s.readFailed(w, err)
		return
	}
	fees, err := s.caseMoney(ctx, v, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	orders, err := s.caseOrders(ctx, v, id, "")
	if err != nil {
		s.readFailed(w, err)
		return
	}
	notices, err := s.caseNotices(ctx, v, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var due ledger.Money
	for _, f := range fees {
		due.Amount += f.BalanceDue.Amount
		due.Currency = f.BalanceDue.Currency
	}
	if due.Currency == "" {
		due.Currency = "USD"
	}
	out := map[string]any{
		"id": c.ID, "caption": c.FullCaption, "caseNumber": c.Number, "caseType": c.TypeLabel, "definitionVersion": version,
		"sealed": c.Disclosure == levelSealed,
		"state":  c.State, "stateLabel": c.StateLabel, "opened": c.Opened.Format(time.DateOnly), "judge": c.Judge,
		"confidential": c.Confidential, "parties": parties, "docket": docket, "hearings": hearings, "revision": revision,
		"deadlines": deadlines, "openDeadlines": open, "notes": notes, "annotations": annotations,
		"fees": fees, "balanceDue": due, "orders": orders, "pendingOrders": pendingOrders(orders), "notices": notices,
	}
	if err := s.caseOverview(ctx, v, id, c.Practice, out); err != nil {
		s.readFailed(w, err)
		return
	}
	if err := s.assignmentChoices(ctx, v, out); err != nil {
		s.readFailed(w, err)
		return
	}
	if filed != nil {
		out["filed"] = filed.Format(time.DateOnly)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) caseParties(ctx context.Context, id uuid.UUID) ([]map[string]any, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT p.party_id::text, p.participant_key, COALESCE(pn.full_name, ''), p.role,
		(SELECT count(DISTINCT case_id) FROM case_participation o WHERE o.party_id = p.party_id)
		FROM case_participation p LEFT JOIN party_name_current pn ON pn.party_id = p.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
		WHERE p.case_id = $1 AND p.until_at IS NULL ORDER BY p.from_at, p.participant_key`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var pid, key, name, role string
		var n int
		err := r.Scan(&pid, &key, &name, &role, &n)
		return map[string]any{"partyId": pid, "key": key, "name": name, "role": strings.ReplaceAll(role, "_", " "), "cases": n}, err
	})
}

// caseDocket lists docket entries; one whose documents include a
// confidential filed document is shown only to those who may see it.
func (s *Server) caseDocket(ctx context.Context, v viewer, id uuid.UUID) ([]map[string]any, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT e.entry_number, e.entered_at, e.text,
		EXISTS (SELECT 1 FROM docket_entry_document dd JOIN filing_document fd USING (document_version_id) JOIN filing f USING (filing_id)
			WHERE dd.case_id = e.case_id AND dd.entry_number = e.entry_number AND fd.confidential AND NOT ($2 OR f.submitted_by::text = $1))
		FROM docket_entry e WHERE e.case_id = $3 ORDER BY e.entry_number`, v.ID, contains(v.Roles, intake.RestrictedRole), id)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var n int
		var at time.Time
		var text string
		var hidden bool
		err := r.Scan(&n, &at, &text, &hidden)
		if hidden {
			return nil, err
		}
		return map[string]any{"number": n, "entered": at.Format(time.DateOnly), "text": text}, err
	})
	out := []map[string]any{}
	for _, e := range all {
		if e != nil {
			out = append(out, e)
		}
	}
	return out, err
}

func (s *Server) caseHearings(ctx context.Context, where string, arg any) ([]map[string]any, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT h.hearing_id::text, h.case_id::text, cs.starts_at, h.purpose, cs.location, COALESCE(u.display_name, ''),
		COALESCE(o.outcome, '')
		FROM hearing h JOIN calendar_session cs USING (session_id) LEFT JOIN app_user u ON u.user_id = cs.judicial_officer
		LEFT JOIN hearing_outcome o USING (hearing_id) WHERE `+where+` ORDER BY cs.starts_at`, arg)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var id, caseID, purpose, room, officer, outcome string
		var start time.Time
		err := r.Scan(&id, &caseID, &start, &purpose, &room, &officer, &outcome)
		status := map[string]string{"": "Scheduled", "decided": "Decided", "continued": "Continued", "vacated": "Vacated", "held": "Held"}[outcome]
		state := outcome
		if state == "" {
			state = "scheduled"
		}
		return map[string]any{"id": id, "caseId": caseID, "start": start.Format(time.RFC3339), "hearingType": purpose,
			"courtroom": room, "officer": officer, "status": state, "statusLabel": status}, err
	})
}

// handleHearing is a hearing's detail, if the viewer may see its case.
func (s *Server) handleHearing(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r, "no such hearing")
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
	hs, err := s.caseHearings(ctx, "h.hearing_id = $1", id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if len(hs) == 0 {
		s.notFound(w, r, "no such hearing")
		return
	}
	h := hs[0]
	c, err := pgx.CollectExactlyOneRow(mustQuery(s.cfg.Replica.Pool.Query(ctx, `SELECT `+caseColumns+` `+caseFrom+` WHERE c.case_id = $4 AND `+visibleCases,
		append(v.args(), h["caseId"])...)), scanCase)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "no such hearing")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	if audited(c.Disclosure) && !s.auditRead(w, r, v, c.ID, "caseId", "hearing", id.String(), c.Disclosure) {
		return
	}
	h["caseCaption"], h["caseNumber"], h["matters"] = c.FullCaption, c.Number, []any{}
	if v.staff() {
		if h["case"], err = s.hearingCase(ctx, v, c, id.String()); err != nil {
			s.readFailed(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, h)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
