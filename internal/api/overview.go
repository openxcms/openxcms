package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/calendar"
	"openxcms/internal/domain"
	"openxcms/internal/ledger"
)

// What a reader sees of a case at a glance (docs/requirements/ui.md): the
// practice's own facts, what needs attention, the parties' other cases, and
// the list of cases by their next deadline. All of it is read from the
// replica, under the same disclosure rule as the case.

// courtToday is the court's date and zone now.
func (s *Server) courtToday(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (calendar.Date, *time.Location, time.Time, error) {
	zone := "UTC"
	if err := q.QueryRow(ctx, `SELECT COALESCE((SELECT time_zone FROM court ORDER BY court_id LIMIT 1), 'UTC')`).Scan(&zone); err != nil {
		return calendar.Date{}, nil, time.Time{}, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return calendar.Date{}, nil, time.Time{}, err
	}
	now := time.Now()
	if s.cfg.Now != nil {
		now = s.cfg.Now()
	}
	return calendar.In(now, loc), loc, now, nil
}

// caseOverview adds to a case's detail what its practice records, what
// needs attention, and the parties' other cases.
func (s *Server) caseOverview(ctx context.Context, v viewer, id uuid.UUID, practice string, out map[string]any) error {
	tx, err := s.cfg.Replica.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	today, _, now, err := s.courtToday(ctx, tx)
	if err != nil {
		return err
	}
	names := map[string]string{}
	rows, err := tx.Query(ctx, `SELECT p.participant_key, COALESCE(pn.full_name, '') FROM case_participation p
		LEFT JOIN party_name_current pn ON pn.party_id = p.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
		WHERE p.case_id = $1`, id)
	if err != nil {
		return err
	}
	if err := forRows(rows, func(r pgx.Rows) error {
		var key, name string
		if err := r.Scan(&key, &name); err != nil {
			return err
		}
		names[key] = name
		return nil
	}); err != nil {
		return err
	}
	record, err := domain.View(ctx, tx, practice, id, func(key string) string {
		if n := names[key]; n != "" {
			return n
		}
		return humanize(key)
	}, today)
	if err != nil {
		return err
	}
	for k, v := range record {
		out[k] = v
	}
	if out["relatedCases"], err = relatedCases(ctx, tx, v, id); err != nil {
		return err
	}
	if out["sameName"], err = sameName(ctx, tx, v, id); err != nil {
		return err
	}
	attention(out, today, now)
	rows, err = tx.Query(ctx, `SELECT title FROM task WHERE case_id = $1 AND status = 'open' ORDER BY opened_event_id`, id)
	if err != nil {
		return err
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	out["beforeClosing"] = BeforeClosing(out, tasks)
	return nil
}

// BeforeClosing lists what is still open in a case, for whoever is about to
// close it: deadlines, hearings with no outcome, tasks, signed orders not
// entered, and money owed. It is a checklist: the case type's own guards
// decide whether the case may close.
func BeforeClosing(out map[string]any, tasks []string) []map[string]any {
	list := []map[string]any{}
	add := func(kind, what, date string) {
		list = append(list, map[string]any{"kind": kind, "what": what, "date": date})
	}
	rows := func(key string) []map[string]any { r, _ := out[key].([]map[string]any); return r }
	for _, d := range rows("deadlines") {
		if d["status"] == "open" {
			add("Deadline", fmt.Sprint(d["ruleLabel"]), fmt.Sprint(d["due"]))
		}
	}
	for _, h := range rows("hearings") {
		if h["status"] == "scheduled" {
			add("Hearing", fmt.Sprint(h["hearingType"]), strings.SplitN(fmt.Sprint(h["start"]), "T", 2)[0])
		}
	}
	for _, o := range rows("standingOrders") {
		if o["open"] == true && o["kind"] != "Protection order" { // which outlives the case
			add(fmt.Sprint(o["kind"]), fmt.Sprint(o["detail"]), fmt.Sprint(o["from"]))
		}
	}
	for _, t := range tasks {
		add("Task", t, "")
	}
	for _, o := range rows("pendingOrders") {
		add("Order to enter", fmt.Sprint(o["title"]), "")
	}
	if m, ok := out["balanceDue"].(ledger.Money); ok && m.Amount > 0 {
		add("Balance due", m.String(), "")
	}
	return list
}

// attention picks out of a case's detail what someone should act on: open
// deadlines past due, hearings that passed without an outcome, the next
// hearing, and the latest flags.
func attention(out map[string]any, today calendar.Date, now time.Time) {
	out["warrants"], out["unservedOrders"] = []map[string]any{}, []map[string]any{}
	if list, ok := out["standingOrders"].([]map[string]any); ok {
		out["warrants"] = slices.DeleteFunc(slices.Clone(list), func(o map[string]any) bool { return o["open"] != true || o["kind"] != "Warrant" })
		out["unservedOrders"] = slices.DeleteFunc(slices.Clone(list), func(o map[string]any) bool {
			return o["open"] != true || o["kind"] != "Protection order" || o["served"] != nil
		})
	}
	overdue := []map[string]any{}
	if list, ok := out["openDeadlines"].([]map[string]any); ok {
		for _, d := range list {
			if due, err := calendar.ParseDate(fmt.Sprint(d["due"])); err == nil && due.Before(today) {
				overdue = append(overdue, d)
			}
		}
	}
	unrecorded, next := []map[string]any{}, []map[string]any{}
	if list, ok := out["hearings"].([]map[string]any); ok {
		for _, h := range list {
			at, err := time.Parse(time.RFC3339, fmt.Sprint(h["start"]))
			if err != nil || h["status"] != "scheduled" {
				continue
			}
			if at.Before(now) {
				unrecorded = append(unrecorded, h)
			} else if len(next) == 0 {
				next = append(next, h)
			}
		}
	}
	flags := []threadNote{}
	if notes, ok := out["notes"].([]threadNote); ok {
		for _, n := range slices.Backward(notes) {
			if n.Tag != "" && len(flags) < 3 {
				flags = append(flags, n)
			}
		}
	}
	out["overdueDeadlines"], out["hearingsWithoutOutcome"], out["nextHearing"], out["flags"] = overdue, unrecorded, next, flags
}

// maxRelated bounds the cases listed as related. A party in more than
// maxPartyCases, such as an agency or a bank, relates nothing.
const (
	maxRelated    = 50
	maxPartyCases = 25
)

// relatedCases lists the other cases of a case's present parties, those the
// viewer may see, newest first, with the parties they share.
func relatedCases(ctx context.Context, tx pgx.Tx, v viewer, id uuid.UUID) ([]map[string]any, error) {
	rows, err := tx.Query(ctx, `WITH shared AS (
			SELECT o.case_id, string_agg(DISTINCT COALESCE(pn.full_name, '') || ' (' || replace(o.role, '_', ' ') || ')', ', ') AS parties
			FROM case_participation p JOIN case_participation o ON o.party_id = p.party_id AND o.case_id <> p.case_id
			LEFT JOIN party_name_current pn ON pn.party_id = p.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
			WHERE p.case_id = $4 AND p.until_at IS NULL
				AND (SELECT count(DISTINCT n.case_id) FROM case_participation n WHERE n.party_id = p.party_id) <= $5
			GROUP BY o.case_id)
		SELECT `+caseColumns+`, shared.parties `+caseFrom+` JOIN shared ON shared.case_id = c.case_id
		WHERE `+visibleCases+` ORDER BY c.opened_at DESC, c.case_id LIMIT $6`, append(v.args(), id, maxPartyCases, maxRelated)...)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	err = forRows(rows, func(r pgx.Rows) error {
		var c caseRow
		var parties string
		if err := r.Scan(&c.ID, &c.Caption, &c.Number, &c.State, &c.StateLabel, &c.TypeLabel, &c.Practice, &c.Opened, &c.Confidential, &c.Filed, &c.Judge, &c.Disclosure, &parties); err != nil {
			return err
		}
		c.mask()
		if c.Disclosure == levelSealed {
			parties = ""
		}
		out = append(out, map[string]any{"caseId": c.ID, "caseNumber": c.Number, "caption": c.Caption, "caseType": c.TypeLabel, "stateLabel": c.StateLabel, "parties": parties})
		return nil
	})
	return out, err
}

// sameName lists other cases with a different party record of the same legal
// name, for the court's staff to compare. It is a possible match and links
// nothing: only a person decides that two records are one person
// (docs/person-index.md).
func sameName(ctx context.Context, tx pgx.Tx, v viewer, id uuid.UUID) ([]map[string]any, error) {
	out := []map[string]any{}
	if !v.staff() {
		return out, nil
	}
	rows, err := tx.Query(ctx, `WITH mine AS (
			SELECT DISTINCT p.party_id, lower(pn.full_name) AS name FROM case_participation p
			JOIN party_name_current pn ON pn.party_id = p.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
			WHERE p.case_id = $4 AND p.until_at IS NULL),
		same AS (
			SELECT DISTINCT o.party_id, pn.full_name, o.case_id FROM mine
			JOIN party_name_current pn ON lower(pn.full_name) = mine.name AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
			JOIN case_participation o ON o.party_id = pn.party_id AND o.until_at IS NULL
			WHERE pn.party_id NOT IN (SELECT party_id FROM mine) AND o.case_id <> $4)
		SELECT same.party_id::text, same.full_name, `+caseColumns+` `+caseFrom+` JOIN same ON same.case_id = c.case_id
		WHERE `+visibleCases+` AND case_disclosure(c.case_id, $1, $2, $3) <> 'sealed' ORDER BY same.full_name, c.opened_at DESC, c.case_id LIMIT $5`, append(v.args(), id, maxRelated)...)
	if err != nil {
		return nil, err
	}
	err = forRows(rows, func(r pgx.Rows) error {
		var c caseRow
		var party, name string
		if err := r.Scan(&party, &name, &c.ID, &c.Caption, &c.Number, &c.State, &c.StateLabel, &c.TypeLabel, &c.Practice, &c.Opened, &c.Confidential, &c.Filed, &c.Judge, &c.Disclosure); err != nil {
			return err
		}
		c.mask()
		out = append(out, map[string]any{"partyId": party, "name": name, "caseId": c.ID, "caseNumber": c.Number, "caption": c.Caption, "stateLabel": c.StateLabel})
		return nil
	})
	return out, err
}

// hearingCase is what the bench needs of a hearing's case beside the
// hearing: its parties, the practice's facts, open deadlines, earlier and
// later hearings, the docket's last entries, and orders awaiting a judge or
// clerk, without the fields the viewer's roles hide on a case.
func (s *Server) hearingCase(ctx context.Context, v viewer, c caseRow, hearing string) (map[string]any, error) {
	id, err := uuid.Parse(c.ID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"id": c.ID, "caseType": c.TypeLabel, "stateLabel": c.StateLabel, "judge": c.Judge}
	if out["parties"], err = s.caseParties(ctx, id); err != nil {
		return nil, err
	}
	docket, err := s.caseDocket(ctx, v, id)
	if err != nil {
		return nil, err
	}
	slices.Reverse(docket)
	out["docket"] = docket[:min(len(docket), 10)]
	hearings, err := s.caseHearings(ctx, "h.case_id = $1", id)
	if err != nil {
		return nil, err
	}
	out["hearings"] = slices.DeleteFunc(hearings, func(h map[string]any) bool { return h["id"] == hearing })
	deadlines, err := s.caseDeadlines(ctx, id)
	if err != nil {
		return nil, err
	}
	out["openDeadlines"] = slices.DeleteFunc(deadlines, func(d map[string]any) bool { return d["status"] != "open" })
	if out["orders"], err = s.caseOrders(ctx, v, id, ""); err != nil {
		return nil, err
	}
	if out["notes"], err = s.recordNotes(ctx, v, "court_case", id); err != nil {
		return nil, err
	}
	if err := s.caseOverview(ctx, v, id, c.Practice, out); err != nil {
		return nil, err
	}
	delete(out, "nextHearing")
	delete(out, "beforeClosing")
	delete(out, "sameName")
	held, err := access.Resolve(ctx, s.cfg.Replica.Pool, v.Roles)
	if err != nil {
		return nil, err
	}
	return held.Redact("court_case", out), nil
}

// A deadline list holds the cases whose next open deadline falls in it.
type deadlineList struct{ ID, Label, Group, Icon, Practice string }

var deadlineLists = []deadlineList{
	{"overdue", "Overdue", "When due", "alert", ""},
	{"week", "Due in 7 days", "When due", "clock", ""},
	{"month", "Due in 30 days", "When due", "calendar", ""},
	{"later", "Later", "When due", "calendar", ""},
	{"gc", "Guardianship & conservatorship", "Overdue or due in 30 days", "folder", "guardianship_conservatorship"},
	{"pr", "Probate", "Overdue or due in 30 days", "folder", "probate"},
	{"fl", "Family", "Overdue or due in 30 days", "folder", "family"},
	{"cv", "Civil", "Overdue or due in 30 days", "folder", "civil"},
	{"cr", "Criminal", "Overdue or due in 30 days", "folder", "criminal"},
}

// DeadlineGroup is the heading a due date is listed under, and the lists it
// belongs to, on a court day.
func DeadlineGroup(today, due calendar.Date) (label, list string) {
	switch n := today.DaysUntil(due); {
	case n < -30:
		return "More than 30 days overdue", "overdue"
	case n < 0:
		return "Overdue", "overdue"
	case n <= 7:
		return "Due in 7 days", "week"
	case n <= 30:
		return "Due in 30 days", "month"
	default:
		return "Later", "later"
	}
}

func (l deadlineList) includes(practice, list string) bool {
	if l.Practice != "" {
		return l.Practice == practice && list != "later"
	}
	return l.ID == list
}

// deadlineRows are the cases the viewer may see with an open deadline, by
// the first one due.
func (s *Server) deadlineRows(ctx context.Context, v viewer) ([]map[string]any, error) {
	if !v.staff() {
		return nil, nil
	}
	today, _, _, err := s.courtToday(ctx, s.cfg.Replica.Pool)
	if err != nil {
		return nil, err
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT `+caseColumns+`, d.rule, d.due::text, COALESCE(d.responsible_role, ''), d.open
		`+caseFrom+` JOIN (SELECT DISTINCT ON (case_id) case_id, rule, due, responsible_role, count(*) OVER (PARTITION BY case_id) AS open
			FROM deadline WHERE status = 'open' ORDER BY case_id, due, rule) d ON d.case_id = c.case_id
		WHERE `+visibleCases+` ORDER BY d.due, c.case_id`, v.args()...)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	err = forRows(rows, func(r pgx.Rows) error {
		var c caseRow
		var rule, due, responsible string
		var open int
		if err := r.Scan(&c.ID, &c.Caption, &c.Number, &c.State, &c.StateLabel, &c.TypeLabel, &c.Practice, &c.Opened, &c.Confidential, &c.Filed, &c.Judge, &c.Disclosure, &rule, &due, &responsible, &open); err != nil {
			return err
		}
		c.mask()
		day, err := calendar.ParseDate(due)
		if err != nil {
			return err
		}
		group, list := DeadlineGroup(today, day)
		out = append(out, map[string]any{"id": c.ID, "caption": c.Caption, "caseNumber": c.Number, "practice": c.Practice, "ruleLabel": humanize(rule), "due": due,
			"responsible": humanize(responsible), "open": open, "group": group, "list": list, "overdue": list == "overdue", "confidential": c.Confidential})
		return nil
	})
	return out, err
}

func (s *Server) deadlineRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/deadline-lists", s.handleDeadlineLists)
	s.mux.HandleFunc("GET "+b+"/deadline-lists/{id}/cases", s.handleDeadlineList)
}

// handleDeadlineLists counts the cases with an open deadline in each list.
func (s *Server) handleDeadlineLists(w http.ResponseWriter, r *http.Request) {
	mine, ok := s.deadlinesOf(w, r)
	if !ok {
		return
	}
	var more []map[string]any
	if !s.fallbackJSON(w, r, &more) {
		return
	}
	base := map[any]int{}
	for _, m := range more {
		n, _ := m["count"].(float64)
		base[m["id"]] = int(n)
	}
	out := []map[string]any{}
	for _, l := range deadlineLists {
		n := base[l.ID]
		for _, d := range mine {
			if l.includes(d["practice"].(string), d["list"].(string)) {
				n++
			}
		}
		out = append(out, map[string]any{"id": l.ID, "label": l.Label, "group": l.Group, "icon": l.Icon, "count": n})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deadlinesOf(w http.ResponseWriter, r *http.Request) ([]map[string]any, bool) {
	if !s.consistent(w, r) {
		return nil, false
	}
	v, err := s.viewer(r.Context(), r)
	if err == nil {
		var rows []map[string]any
		if rows, err = s.deadlineRows(r.Context(), v); err == nil {
			return rows, true
		}
	}
	s.readFailed(w, err)
	return nil, false
}

// handleDeadlineList lists the cases of one deadline list, soonest due
// first: at most 500, as the work queues.
func (s *Server) handleDeadlineList(w http.ResponseWriter, r *http.Request) {
	i := slices.IndexFunc(deadlineLists, func(l deadlineList) bool { return l.ID == r.PathValue("id") })
	if i < 0 {
		s.notFound(w, r, "no such list")
		return
	}
	mine, ok := s.deadlinesOf(w, r)
	if !ok {
		return
	}
	var out []map[string]any
	if !s.fallbackJSON(w, r, &out) {
		return
	}
	for _, d := range mine {
		if deadlineLists[i].includes(d["practice"].(string), d["list"].(string)) {
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b map[string]any) int {
		x, y := fmt.Sprint(a["due"]), fmt.Sprint(b["due"])
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	})
	if out == nil {
		out = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, out[:min(len(out), 500)])
}
