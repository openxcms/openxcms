package office

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/ical"
)

// entry is one line of the office's calendar.
type entry struct {
	// Kind: event, deadline, task, or court (a hearing the court has set).
	Kind     string     `json:"kind"`
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	On       string     `json:"on"`
	Starts   *time.Time `json:"startsAt,omitempty"`
	Ends     *time.Time `json:"endsAt,omitempty"`
	Location string     `json:"location,omitempty"`
	Who      string     `json:"member,omitempty"`
	Matter   string     `json:"matterId,omitempty"`
	Number   string     `json:"matterNumber,omitempty"`
	Type     string     `json:"type,omitempty"`
	CaseID   string     `json:"caseId,omitempty"`
	// Clash: the same person has something else at that time.
	Clash bool `json:"clash,omitempty"`
}

// entries are the calendar from one day to another, for one member or, with
// no member, the office. Court hearings are the signed-in person's own: the
// court shows them only cases they appear in. Those of a sealed or
// confidential case are read by opening the case, which the court audits.
func (s *Server) entries(q *request, from, to calendar.Date, member string) ([]entry, error) {
	zone := s.zone()
	rows, err := q.tx.Query(q, `SELECT x.kind, x.id::text, x.title, x.due, x.starts, x.ends, COALESCE(x.location, ''), COALESCE(x.who::text, ''), m.record_id::text, m.number, x.type FROM (
			SELECT 'event' AS kind, record_id AS id, title, (starts_at AT TIME ZONE $3)::date AS due, starts_at AS starts, ends_at AS ends, location, attendee AS who, matter_id, kind AS type FROM office_event WHERE removed_at IS NULL
			UNION ALL SELECT 'deadline', record_id, title, due_on, NULL, NULL, NULL, assignee, matter_id, kind FROM office_deadline WHERE removed_at IS NULL AND status = 'open'
			UNION ALL SELECT 'task', record_id, title, due_on, NULL, NULL, NULL, assignee, matter_id, kind FROM office_task WHERE removed_at IS NULL AND status IN ('open', 'started') AND due_on IS NOT NULL
		) x JOIN office_matter m ON m.record_id = x.matter_id
		WHERE x.due BETWEEN $1 AND $2 AND office_sees(m.record_id) AND ($4 = '' OR x.who::text = $4 OR (x.who IS NULL AND EXISTS (
			SELECT 1 FROM office_assignment a WHERE a.matter_id = m.record_id AND a.member::text = $4 AND a.to_on IS NULL AND a.removed_at IS NULL)))`,
		from.String(), to.String(), zone.String(), member)
	out, err := collect(rows, err, func(row pgx.CollectableRow) (entry, error) {
		var e entry
		var on time.Time
		err := row.Scan(&e.Kind, &e.ID, &e.Title, &on, &e.Starts, &e.Ends, &e.Location, &e.Who, &e.Matter, &e.Number, &e.Type)
		e.On = on.Format(time.DateOnly)
		return e, err
	})
	if err != nil {
		return nil, err
	}
	if member == "" || member == q.me.UserID {
		linked := map[string][2]string{}
		mrows, err := q.rows(`SELECT jsonb_build_object('id', record_id, 'number', number, 'court', court_case_id) FROM office_matter m WHERE court_case_id IS NOT NULL AND removed_at IS NULL AND office_sees(record_id)`)
		if err != nil {
			return nil, err
		}
		for _, m := range mrows {
			linked[str(m["court"])] = [2]string{str(m["id"]), str(m["number"])}
		}
		cases, err := s.courtCases(q, q.me.UserID)
		if err != nil {
			return nil, err
		}
		// ponytail: one read per open case the person appears in. Give the
		// court one function over all of them if a calendar gets slow.
		for _, c := range cases {
			if c.Level != "open" {
				continue
			}
			hrows, err := s.cfg.Reader.External.Pool.Query(q, `SELECT hearing_id::text, starts_at, location, purpose FROM external_hearings($1::uuid, $2::uuid) WHERE outcome = ''`, q.me.UserID, c.CaseID)
			hs, err := collect(hrows, err, func(row pgx.CollectableRow) (entry, error) {
				e := entry{Kind: "court", CaseID: c.CaseID, Who: q.me.UserID, Matter: linked[c.CaseID][0], Number: linked[c.CaseID][1]}
				var at time.Time
				err := row.Scan(&e.ID, &at, &e.Location, &e.Type)
				e.Starts, e.Title, e.On = &at, strings.TrimSpace(c.Number+" "+c.Caption), at.In(zone).Format(time.DateOnly)
				return e, err
			})
			if err != nil {
				return nil, err
			}
			for _, h := range hs {
				if h.On >= from.String() && h.On <= to.String() {
					out = append(out, h)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.On != b.On {
			return a.On < b.On
		}
		if (a.Starts == nil) != (b.Starts == nil) {
			return a.Starts == nil
		}
		return a.Starts != nil && a.Starts.Before(*b.Starts)
	})
	clashes(out)
	return out, nil
}

// clashes marks what the same person cannot attend both of. Something with
// no end is taken to last an hour.
func clashes(list []entry) {
	end := func(e entry) time.Time {
		if e.Ends != nil {
			return *e.Ends
		}
		return e.Starts.Add(time.Hour)
	}
	for i := range list {
		for j := i + 1; j < len(list); j++ {
			a, b := &list[i], &list[j]
			if a.Starts != nil && b.Starts != nil && a.Who != "" && a.Who == b.Who && a.Starts.Before(end(*b)) && b.Starts.Before(end(*a)) {
				a.Clash, b.Clash = true, true
			}
		}
	}
}

func (s *Server) span(r *http.Request, days int) (from, to calendar.Date, err error) {
	from = s.today()
	if v := r.URL.Query().Get("from"); v != "" {
		if from, err = calendar.ParseDate(v); err != nil {
			return from, to, bad("invalid", "from")
		}
	}
	to = from.AddDays(days)
	if v := r.URL.Query().Get("to"); v != "" {
		if to, err = calendar.ParseDate(v); err != nil || to.Before(from) || from.DaysUntil(to) > 800 {
			return from, to, bad("invalid", "to")
		}
	}
	return from, to, nil
}

func (s *Server) handleCalendar(q *request) (any, error) {
	from, to, err := s.span(q.r, 31)
	if err != nil {
		return nil, err
	}
	out, err := s.entries(q, from, to, q.r.URL.Query().Get("member"))
	return map[string]any{"from": from, "to": to, "entries": out}, err
}

// handleICS is the calendar as a file other calendars open.
func (s *Server) handleICS(q *request) (any, error) {
	from, to, err := s.span(q.r, 366)
	if err != nil {
		return nil, err
	}
	list, err := s.entries(q, from, to, q.r.URL.Query().Get("member"))
	if err != nil {
		return nil, err
	}
	return file{"calendar.ics", "text/calendar", ics(list, s.cfg.Now())}, nil
}

func ics(list []entry, now time.Time) []byte {
	out := make([]ical.Event, len(list))
	for i, e := range list {
		out[i] = ical.Event{ID: e.ID, Title: strings.TrimSpace(e.Number + " " + e.Title), Location: e.Location, Starts: e.Starts, Ends: e.Ends, Day: e.On}
	}
	return ical.File("Attorney office", out, now)
}

// handleDay is what waits for the signed-in person today.
func (s *Server) handleDay(q *request) (any, error) {
	out := map[string]any{}
	today := s.today()
	var err error
	if out["calendar"], err = s.entries(q, today, today.AddDays(7), q.me.UserID); err != nil {
		return nil, err
	}
	const with = ` || jsonb_build_object('matter_number', m.number, 'matter_title', m.title)`
	lists := map[string]string{
		"overdue": `SELECT to_jsonb(t)` + with + ` FROM office_deadline t JOIN office_matter m ON m.record_id = t.matter_id
			WHERE t.removed_at IS NULL AND t.status = 'open' AND t.due_on < $1::date AND office_sees(m.record_id) AND (t.assignee = office_user() OR EXISTS (
				SELECT 1 FROM office_assignment a WHERE a.matter_id = m.record_id AND a.member = office_user() AND a.to_on IS NULL AND a.removed_at IS NULL)) ORDER BY t.due_on LIMIT 100`,
		"tasks": `SELECT to_jsonb(t)` + with + ` FROM office_task t JOIN office_matter m ON m.record_id = t.matter_id
			WHERE t.removed_at IS NULL AND t.status IN ('open', 'started') AND t.assignee = office_user() AND office_sees(m.record_id) AND $1::date IS NOT NULL ORDER BY t.due_on NULLS LAST, t.created_at LIMIT 100`,
		"finished": `SELECT to_jsonb(t)` + with + ` FROM office_task t JOIN office_matter m ON m.record_id = t.matter_id
			WHERE t.removed_at IS NULL AND t.status = 'done' AND t.created_by = office_user() AND t.updated_by <> office_user() AND t.done_at > $1::date - 7 AND office_sees(m.record_id) ORDER BY t.done_at DESC LIMIT 50`,
		"assigned": `SELECT jsonb_build_object('matter_id', m.record_id, 'matter_number', m.number, 'matter_title', m.title, 'role', a.role, 'from_on', a.from_on)
			FROM office_assignment a JOIN office_matter m ON m.record_id = a.matter_id
			WHERE a.member = office_user() AND a.created_by <> office_user() AND a.removed_at IS NULL AND a.to_on IS NULL AND a.from_on > $1::date - 7 AND office_sees(m.record_id) ORDER BY a.from_on DESC LIMIT 50`,
	}
	for name, sql := range lists {
		if out[name], err = q.rows(sql, today.String()); err != nil {
			return nil, err
		}
	}
	approvals := []record{}
	if q.me.may(attorneys) {
		for kind, title := range map[string]string{"task": "t.title", "expense": "t.payee", "evidence": "t.tag", "assessment": "t.override_reason"} {
			if q.kindOf(kind) == nil {
				continue
			}
			list, err := q.rows(`SELECT jsonb_build_object('kind', $1::text, 'record_id', t.record_id, 'revision', t.revision, 'title', `+title+`, 'matter_id', m.record_id, 'matter_number', m.number, 'created_by', t.created_by)
				FROM `+q.kindOf(kind).Table+` t JOIN office_matter m ON m.record_id = t.matter_id WHERE t.removed_at IS NULL AND t.approval = 'requested' AND office_sees(m.record_id) ORDER BY t.created_at LIMIT 100`, kind)
			if err != nil {
				return nil, err
			}
			approvals = append(approvals, list...)
		}
		if out["conflicts"], err = q.rows(`SELECT to_jsonb(t) FROM office_conflict t WHERE removed_at IS NULL AND decision = 'undecided' AND (matter IS NULL OR office_sees(matter)) ORDER BY created_at LIMIT 100`); err != nil {
			return nil, err
		}
	}
	out["approvals"] = approvals
	if q.me.Type == Supervision && q.me.may(caseworkers) {
		if out["attention"], err = s.attention(q); err != nil {
			return nil, err
		}
	}
	flags, err := q.rows(`SELECT to_jsonb(n) FROM office_note n WHERE kind = 'flag' AND created_by <> office_user() AND (flagged_to = '{}' OR office_user() = ANY(flagged_to))
		AND NOT EXISTS (SELECT 1 FROM office_note_seen s WHERE s.note_id = n.note_id AND s.user_id = office_user()) ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	shown := []record{}
	for _, f := range flags { // only about what the person may see now
		if _, err := s.about(q, str(f["about"]), str(f["rowId"])); err == nil {
			shown = append(shown, f)
		} else if _, ok := err.(problem); !ok {
			return nil, err
		}
	}
	out["flags"] = shown
	return out, nil
}

func (s *Server) handleSearch(q *request) (any, error) {
	x := strings.TrimSpace(q.r.URL.Query().Get("q"))
	out := map[string]any{"matters": []record{}, "contacts": []record{}, "documents": []record{}, "notes": []record{}}
	if len(x) < 2 {
		return out, nil
	}
	hide := ""
	if !q.me.may(victims) {
		hide = " AND NOT protected"
	}
	for name, sql := range map[string]string{
		"matters": `SELECT jsonb_build_object('record_id', m.record_id, 'number', number, 'title', title, 'status', status) FROM office_matter m
			WHERE removed_at IS NULL AND office_sees(record_id) AND (title ILIKE $1 OR number ILIKE $1 OR other_numbers ILIKE $1 OR summary ILIKE $1) ORDER BY number DESC LIMIT 30`,
		"contacts": `SELECT jsonb_build_object('record_id', record_id, 'name', name, 'kind', kind) FROM office_contact
			WHERE removed_at IS NULL AND (name ILIKE $1 OR aliases ILIKE $1 OR organization ILIKE $1 OR phone ILIKE $1 OR identifier ILIKE $1)` + hide + ` ORDER BY name LIMIT 30`,
		"documents": `SELECT jsonb_build_object('record_id', d.record_id, 'title', d.title, 'matter_id', m.record_id, 'matter_number', m.number) FROM office_document d JOIN office_matter m ON m.record_id = d.matter_id
			WHERE d.removed_at IS NULL AND office_sees(m.record_id) AND (d.title ILIKE $1 OR d.folder ILIKE $1 OR EXISTS (SELECT 1 FROM office_document_version v WHERE v.document = d.record_id AND v.file_name ILIKE $1)) ORDER BY d.title LIMIT 30`,
		"notes": `SELECT jsonb_build_object('record_id', n.note_id, 'title', left(n.body, 160), 'matter_id', m.record_id, 'matter_number', m.number) FROM office_note n JOIN office_matter m ON m.record_id = n.row_id
			WHERE n.about = 'matter' AND office_sees(m.record_id) AND (n.kind <> 'private' OR n.created_by = office_user()) AND n.body ILIKE $1 ORDER BY n.created_at DESC LIMIT 30`,
	} {
		list, err := q.rows(sql, like(x))
		if err != nil {
			return nil, err
		}
		out[name] = list
	}
	return out, nil
}

// handleBatch makes one change to many matters, all or none: new values,
// a caseload moved from one member to another, or the same task in each.
func (s *Server) handleBatch(q *request) (any, error) {
	k := q.kindOf("matter")
	if !q.me.may(k.Write) {
		return nil, errRole
	}
	var in struct {
		RequestID string         `json:"requestId"`
		MatterIDs []string       `json:"matterIds"`
		Values    map[string]any `json:"values"`
		From      string         `json:"from"`
		To        string         `json:"to"`
		Task      map[string]any `json:"task"`
	}
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	if len(in.MatterIDs) == 0 || len(in.MatterIDs) > 500 {
		return nil, bad("required", "matterIds")
	}
	if (in.From == "") != (in.To == "") || (in.From != "" && in.From == in.To) {
		return nil, bad("required", "to")
	}
	if len(in.Values) == 0 && in.To == "" && len(in.Task) == 0 {
		return nil, bad("nothingToChange", "")
	}
	done, _, _, err := q.once(in.RequestID, raw)
	if err != nil || done {
		return map[string]any{"changed": 0}, err
	}
	if err := q.log(act{action: "batch", kind: "matter", requestID: in.RequestID, content: raw}); err != nil {
		return nil, err
	}
	today := s.today().String()
	ids := slices.Compact(slices.Sorted(slices.Values(in.MatterIDs)))
	for _, id := range ids {
		m, err := q.get(k, id)
		if err != nil {
			return nil, err
		}
		if len(in.Values) > 0 {
			if err := s.over(q, k, m, in.Values); err != nil {
				return nil, err
			}
		}
		if in.To != "" {
			team := q.kindOf("assignment")
			held, err := q.rows(`SELECT to_jsonb(a) FROM office_assignment a WHERE matter_id = $1 AND member::text = $2 AND to_on IS NULL AND removed_at IS NULL`, id, in.From)
			if err != nil {
				return nil, err
			}
			for _, a := range held {
				if err := s.over(q, team, a, map[string]any{"toOn": today}); err != nil {
					return nil, err
				}
				_, _, err := s.create(q, team, id, map[string]any{"member": in.To, "role": a["role"]}, act{})
				if p, ok := err.(problem); ok && p.Code == "alreadyOnTeam" {
					continue
				} else if err != nil {
					return nil, err
				}
				// Their open work in the matter goes with it.
				for _, t := range []string{"office_task", "office_deadline"} {
					if _, err := q.tx.Exec(q, `UPDATE `+t+` SET assignee = $3, revision = revision + 1, updated_at = now(), updated_by = $4
						WHERE matter_id = $1 AND assignee::text = $2 AND status IN ('open', 'started') AND removed_at IS NULL`, id, in.From, in.To, q.me.UserID); err != nil {
						return nil, err
					}
				}
			}
		}
		if len(in.Task) > 0 {
			task := map[string]any{}
			for n, v := range in.Task {
				task[n] = v
			}
			if _, _, err := s.create(q, q.kindOf("task"), id, task, act{}); err != nil {
				return nil, err
			}
		}
	}
	return map[string]any{"changed": len(ids)}, nil
}

// over changes a record just read in this transaction.
func (s *Server) over(q *request, k *Kind, old record, vals map[string]any) error {
	var rev int
	if _, err := fmt.Sscan(str(old["revision"]), &rev); err != nil {
		return err
	}
	_, err := s.change(q, k, old, rev, vals, act{})
	return err
}

// ---------------------------------------------------------------- reports

type report struct {
	Name string `json:"name"`
	// Columns are the names of the figures. One that holds a choice says
	// which, as kind.field, so the page can name it in the reader's language.
	Columns []figure `json:"columns"`
	Dated   bool     `json:"dated"`
	roles   []string
	office  string // the type of office it is for; both if empty
	sql     string
}

type figure struct {
	Name   string `json:"name"`
	Choice string `json:"choice,omitempty"`
	Type   string `json:"type,omitempty"` // money
}

func cols(names ...string) []figure {
	var out []figure
	for _, n := range names {
		name, rest, _ := strings.Cut(n, ":")
		c := figure{Name: name}
		if rest == "money" {
			c.Type = rest
		} else {
			c.Choice = rest
		}
		out = append(out, c)
	}
	return out
}

// $1 and $2 are the period; $3 is today. Every report counts only matters
// the person asking may see.
var reports = []report{
	{Name: "caseload", roles: legal, Columns: cols("member", "role:member.role", "openMatters", "weight", "averageAge", "openTasks", "overdue"), sql: `
		SELECT o.display_name, o.role, count(m.record_id), COALESCE(sum(m.weight), 0), COALESCE(round(avg($3::date - m.opened_on)), 0),
			(SELECT count(*) FROM office_task t WHERE t.assignee = o.user_id AND t.status IN ('open', 'started') AND t.removed_at IS NULL AND office_sees(t.matter_id)),
			(SELECT count(*) FROM office_deadline d WHERE d.assignee = o.user_id AND d.status = 'open' AND d.due_on < $3::date AND d.removed_at IS NULL AND office_sees(d.matter_id))
		FROM office_member o LEFT JOIN office_assignment a ON a.member = o.user_id AND a.to_on IS NULL AND a.removed_at IS NULL
		LEFT JOIN office_matter m ON m.record_id = a.matter_id AND m.status IN ('intake', 'open') AND office_sees(m.record_id)
		WHERE o.active AND o.removed_at IS NULL AND $1::date <= $2::date GROUP BY o.record_id, o.user_id, o.display_name, o.role ORDER BY o.display_name`},
	{Name: "matters", office: Law, roles: everyone, Dated: true, Columns: cols("practice:matter.practice", "side:matter.side", "opened", "closed", "open", "averageDays"), sql: `
		SELECT practice, side, count(*) FILTER (WHERE opened_on BETWEEN $1::date AND $2::date), count(*) FILTER (WHERE closed_on BETWEEN $1::date AND $2::date),
			count(*) FILTER (WHERE status IN ('intake', 'open')), COALESCE(round(avg(closed_on - opened_on) FILTER (WHERE closed_on BETWEEN $1::date AND $2::date)), 0)
		FROM office_matter m WHERE removed_at IS NULL AND office_sees(record_id) AND $3::date IS NOT NULL GROUP BY practice, side ORDER BY practice, side`},
	{Name: "outcomes", roles: everyone, Dated: true, Columns: cols("practice:matter.practice", "outcome:matter.outcome", "matters"), sql: `
		SELECT practice, outcome, count(*) FROM office_matter m WHERE closed_on BETWEEN $1::date AND $2::date AND outcome IS NOT NULL AND removed_at IS NULL AND office_sees(record_id) AND $3::date IS NOT NULL
		GROUP BY practice, outcome ORDER BY practice, count(*) DESC`},
	{Name: "charging", office: Law, roles: legal, Dated: true, Columns: cols("referredBy", "level:charge.level", "referred", "filed", "declined", "waiting", "averageDays"), sql: `
		SELECT COALESCE(m.referred_by, ''), c.level, count(*), count(*) FILTER (WHERE decision IN ('accepted', 'changed', 'added')), count(*) FILTER (WHERE decision = 'declined'),
			count(*) FILTER (WHERE decision IN ('pending', 'held')), COALESCE(round(avg(decided_on - m.referred_on)), 0)
		FROM office_charge c JOIN office_matter m ON m.record_id = c.matter_id WHERE c.removed_at IS NULL AND office_sees(m.record_id) AND COALESCE(m.referred_on, m.opened_on) BETWEEN $1::date AND $2::date AND $3::date IS NOT NULL
		GROUP BY 1, 2 ORDER BY 1, 2`},
	{Name: "charges", office: Law, roles: everyone, Dated: true, Columns: cols("arrested", "filed", "final", "disposition:charge.disposition", "charges"), sql: `
		SELECT COALESCE(referred_as, statute), CASE WHEN decision IN ('declined', 'held', 'pending') THEN '' ELSE statute END, COALESCE(final_charge, ''), COALESCE(disposition, ''), count(*)
		FROM office_charge c JOIN office_matter m ON m.record_id = c.matter_id WHERE c.removed_at IS NULL AND office_sees(m.record_id) AND m.opened_on BETWEEN $1::date AND $2::date AND $3::date IS NOT NULL GROUP BY 1, 2, 3, 4 ORDER BY 5 DESC, 1`},
	{Name: "time", roles: attorneys, Dated: true, Columns: cols("member", "category:time.category", "minutes", "billable"), sql: `
		SELECT o.display_name, t.category, sum(t.minutes), COALESCE(sum(t.minutes) FILTER (WHERE t.billable), 0) FROM office_time t JOIN office_member o ON o.user_id = t.member
		WHERE t.removed_at IS NULL AND t.worked_on BETWEEN $1::date AND $2::date AND office_sees(t.matter_id) AND $3::date IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 3 DESC`},
	{Name: "timeByMatter", roles: attorneys, Dated: true, Columns: cols("number", "title", "practice:matter.practice", "minutes", "expenses:money"), sql: `
		SELECT m.number, m.title, m.practice, COALESCE((SELECT sum(minutes) FROM office_time t WHERE t.matter_id = m.record_id AND t.removed_at IS NULL AND worked_on BETWEEN $1::date AND $2::date), 0) AS spent,
			COALESCE((SELECT sum(amount) FROM office_expense e WHERE e.matter_id = m.record_id AND e.removed_at IS NULL AND approval = 'approved' AND incurred_on BETWEEN $1::date AND $2::date), 0) AS cost
		FROM office_matter m WHERE m.removed_at IS NULL AND office_sees(m.record_id) AND $3::date IS NOT NULL ORDER BY spent DESC, m.number LIMIT 1000`},
	{Name: "expenses", roles: attorneys, Dated: true, Columns: cols("category:expense.category", "funding", "approval:expense.approval", "count", "amount:money", "paid:money"), sql: `
		SELECT category, COALESCE(funding, ''), approval, count(*), sum(amount), COALESCE(sum(amount) FILTER (WHERE paid_on IS NOT NULL), 0) FROM office_expense e
		WHERE removed_at IS NULL AND incurred_on BETWEEN $1::date AND $2::date AND office_sees(matter_id) AND $3::date IS NOT NULL GROUP BY 1, 2, 3 ORDER BY 1, 2, 3`},
	{Name: "victimServices", roles: victims, Dated: true, Columns: cols("service:victimService.service", "people", "times", "referrals"), sql: `
		SELECT service, count(DISTINCT contact), count(*), count(*) FILTER (WHERE referral) FROM office_victim_service v
		WHERE removed_at IS NULL AND provided_on BETWEEN $1::date AND $2::date AND office_sees(matter_id) AND $3::date IS NOT NULL GROUP BY 1 ORDER BY 3 DESC`},
	{Name: "deadlines", roles: everyone, Dated: true, Columns: cols("dueOn", "number", "title", "kind:deadline.kind", "member", "status:deadline.status"), sql: `
		SELECT d.due_on::text, m.number, d.title, d.kind, COALESCE(o.display_name, ''), d.status FROM office_deadline d JOIN office_matter m ON m.record_id = d.matter_id LEFT JOIN office_member o ON o.user_id = d.assignee
		WHERE d.removed_at IS NULL AND d.due_on BETWEEN $1::date AND $2::date AND office_sees(m.record_id) AND $3::date IS NOT NULL ORDER BY d.due_on, m.number LIMIT 2000`},
	{Name: "withheld", office: Law, roles: legal, Dated: true, Columns: cols("number", "title", "kind:document.kind", "reason"), sql: `
		SELECT m.number, d.title, d.kind, COALESCE(d.withheld_reason, '') FROM office_document d JOIN office_matter m ON m.record_id = d.matter_id
		WHERE d.removed_at IS NULL AND (d.work_product OR d.discoverable = 'no') AND m.opened_on BETWEEN $1::date AND $2::date AND office_sees(m.record_id) AND $3::date IS NOT NULL ORDER BY m.number, d.title LIMIT 2000`},
	{Name: "statistics", roles: everyone, Dated: true, Columns: cols("field", "answer", "matters"), sql: `
		SELECT f.name, s.value, count(*) FROM office_statistic s JOIN office_statistic_field f ON f.record_id = s.field JOIN office_matter m ON m.record_id = s.matter_id
		WHERE s.removed_at IS NULL AND office_sees(m.record_id) AND m.opened_on BETWEEN $1::date AND $2::date AND $3::date IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 3 DESC`},
	{Name: "supervised", office: Supervision, roles: everyone, Dated: true, Columns: cols("practice:matter.practice", "level:matter.level", "opened", "closed", "open", "absconded", "averageDays"), sql: `
		SELECT practice, level, count(*) FILTER (WHERE opened_on BETWEEN $1::date AND $2::date), count(*) FILTER (WHERE closed_on BETWEEN $1::date AND $2::date),
			count(*) FILTER (WHERE status IN ('intake', 'open')), count(*) FILTER (WHERE status = 'absconded'), COALESCE(round(avg(closed_on - opened_on) FILTER (WHERE closed_on BETWEEN $1::date AND $2::date)), 0)
		FROM office_matter m WHERE removed_at IS NULL AND office_sees(record_id) AND $3::date IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 2`},
	{Name: "contactStandards", office: Supervision, roles: caseworkers, Columns: cols("member", "people", "standards", "onTime", "overdue", "percent"), sql: `
		SELECT o.display_name, count(DISTINCT m.record_id), count(*), count(*) FILTER (WHERE d.due_on >= $3::date), count(*) FILTER (WHERE d.due_on < $3::date), round(100.0 * count(*) FILTER (WHERE d.due_on >= $3::date) / count(*))
		FROM office_contacts_due() d JOIN office_matter m ON m.record_id = d.matter_id JOIN office_assignment a ON a.matter_id = m.record_id AND a.role = 'lead' AND a.to_on IS NULL AND a.removed_at IS NULL
		JOIN office_member o ON o.user_id = a.member WHERE office_sees(m.record_id) AND $1::date <= $2::date GROUP BY o.record_id, o.display_name ORDER BY 1`},
	{Name: "success", office: Supervision, roles: everyone, Dated: true, Columns: cols("practice:matter.practice", "closed", "successful", "percent", "revoked", "averageDays"), sql: `
		SELECT practice, count(*), count(*) FILTER (WHERE outcome IN ('successful', 'earlyDischarge')), round(100.0 * count(*) FILTER (WHERE outcome IN ('successful', 'earlyDischarge')) / count(*)),
			count(*) FILTER (WHERE outcome = 'revoked'), round(avg(closed_on - opened_on)) FROM office_matter m
		WHERE closed_on BETWEEN $1::date AND $2::date AND outcome NOT IN ('deceased', 'transferred') AND removed_at IS NULL AND office_sees(record_id) AND $3::date IS NOT NULL GROUP BY 1 ORDER BY 1`},
	{Name: "pretrial", office: Supervision, roles: caseworkers, Dated: true, Columns: cols("closed", "appeared", "appearancePercent", "noNewOffense", "safetyPercent", "successful", "successPercent", "averageDays"), sql: `
		SELECT count(*), count(*) FILTER (WHERE appeared), round(100.0 * count(*) FILTER (WHERE appeared) / count(*)), count(*) FILTER (WHERE safe), round(100.0 * count(*) FILTER (WHERE safe) / count(*)),
			count(*) FILTER (WHERE appeared AND safe AND NOT revoked), round(100.0 * count(*) FILTER (WHERE appeared AND safe AND NOT revoked) / count(*)), round(avg(days))
		FROM (SELECT closed_on - opened_on AS days, COALESCE(outcome = 'revoked', false) AS revoked,
				NOT EXISTS (SELECT 1 FROM office_violation v WHERE v.matter_id = m.record_id AND v.kind = 'failureToAppear' AND v.status <> 'unfounded' AND v.removed_at IS NULL) AS appeared,
				NOT EXISTS (SELECT 1 FROM office_violation v WHERE v.matter_id = m.record_id AND v.kind = 'newOffense' AND v.status <> 'unfounded' AND v.removed_at IS NULL) AS safe
			FROM office_matter m WHERE practice = 'pretrial' AND closed_on BETWEEN $1::date AND $2::date AND removed_at IS NULL AND office_sees(record_id) AND $3::date IS NOT NULL) x HAVING count(*) > 0`},
	{Name: "investigations", office: Supervision, roles: caseworkers, Dated: true, Columns: cols("kind:investigation.kind", "requested", "submitted", "onTime", "decided", "agreed", "percent"), sql: `
		SELECT i.kind, count(*), count(submitted_on), count(*) FILTER (WHERE submitted_on <= COALESCE(due_on, submitted_on)), count(decided_on), count(*) FILTER (WHERE decision = recommendation),
			COALESCE(round(100.0 * count(*) FILTER (WHERE decision = recommendation) / NULLIF(count(decision), 0)), 0)
		FROM office_investigation i WHERE requested_on BETWEEN $1::date AND $2::date AND removed_at IS NULL AND office_sees(matter_id) AND $3::date IS NOT NULL GROUP BY 1 ORDER BY 1`},
	{Name: "violations", office: Supervision, roles: caseworkers, Dated: true, Columns: cols("kind:violation.kind", "severity:violation.severity", "count", "pending", "handled", "reported", "revoked", "averageDays"), sql: `
		SELECT v.kind, severity, count(*), count(*) FILTER (WHERE disposition = 'pending'), count(*) FILTER (WHERE disposition = 'handled'), count(*) FILTER (WHERE disposition = 'reported'), count(*) FILTER (WHERE disposition = 'revoked'),
			COALESCE(round(avg((SELECT min(given_on) FROM office_response r WHERE r.violation = v.record_id AND r.removed_at IS NULL) - occurred_on)), 0)
		FROM office_violation v WHERE occurred_on BETWEEN $1::date AND $2::date AND status <> 'unfounded' AND removed_at IS NULL AND office_sees(matter_id) AND $3::date IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 2`},
	{Name: "responses", office: Supervision, roles: caseworkers, Dated: true, Columns: cols("practice:matter.practice", "incentives", "sanctions", "adjustments", "perSanction", "jailDays"), sql: `
		SELECT m.practice, count(*) FILTER (WHERE r.kind = 'incentive'), count(*) FILTER (WHERE r.kind = 'sanction'), count(*) FILTER (WHERE r.kind = 'adjustment'),
			COALESCE(round(count(*) FILTER (WHERE r.kind = 'incentive')::numeric / NULLIF(count(*) FILTER (WHERE r.kind = 'sanction'), 0), 1)::text, ''), sum(jail_days)
		FROM office_response r JOIN office_matter m ON m.record_id = r.matter_id WHERE given_on BETWEEN $1::date AND $2::date AND r.removed_at IS NULL AND office_sees(m.record_id) AND $3::date IS NOT NULL GROUP BY 1 ORDER BY 1`},
	{Name: "drugTests", office: Supervision, roles: caseworkers, Dated: true, Columns: cols("reason:drugTest.reason", "result:drugTest.result", "tests", "people"), sql: `
		SELECT reason, result, count(*), count(DISTINCT matter_id) FROM office_drug_test t WHERE collected_on BETWEEN $1::date AND $2::date AND removed_at IS NULL AND office_sees(matter_id) AND $3::date IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 3 DESC`},
	{Name: "programs", office: Supervision, roles: caseworkers, Dated: true, Columns: cols("service:referral.service", "provider", "referred", "enrolled", "completed", "discharged"), sql: `
		SELECT service, c.name, count(*), count(*) FILTER (WHERE status = 'enrolled'), count(*) FILTER (WHERE status = 'completed'), count(*) FILTER (WHERE status = 'discharged')
		FROM office_referral r JOIN office_contact c ON c.record_id = r.provider WHERE referred_on BETWEEN $1::date AND $2::date AND r.removed_at IS NULL AND office_sees(matter_id) AND $3::date IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 2`},
	{Name: "assessments", office: Supervision, roles: caseworkers, Dated: true, Columns: cols("instrument", "level:assessment.level", "count", "overridden"), sql: `
		SELECT i.name, a.level, count(*), count(*) FILTER (WHERE a.approval = 'approved') FROM office_assessment a JOIN office_instrument i ON i.record_id = a.instrument
		WHERE assessed_on BETWEEN $1::date AND $2::date AND a.removed_at IS NULL AND office_sees(matter_id) AND $3::date IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 2`},
	{Name: "equity", office: Supervision, roles: attorneys, Dated: true, Columns: cols("field", "answer", "people", "successful", "revoked", "sanctions", "incentives", "jailDays"), sql: `
		SELECT f.name, s.value, count(DISTINCT m.record_id), count(DISTINCT m.record_id) FILTER (WHERE m.outcome IN ('successful', 'earlyDischarge')), count(DISTINCT m.record_id) FILTER (WHERE m.outcome = 'revoked'),
			count(r.record_id) FILTER (WHERE r.kind = 'sanction'), count(r.record_id) FILTER (WHERE r.kind = 'incentive'), COALESCE(sum(r.jail_days), 0)
		FROM office_statistic s JOIN office_statistic_field f ON f.record_id = s.field JOIN office_matter m ON m.record_id = s.matter_id LEFT JOIN office_response r ON r.matter_id = m.record_id AND r.removed_at IS NULL
		WHERE s.removed_at IS NULL AND office_sees(m.record_id) AND m.opened_on BETWEEN $1::date AND $2::date AND $3::date IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 2`},
	{Name: "phases", office: Supervision, roles: caseworkers, Columns: cols("practice:matter.practice", "phase", "people", "averageDays"), sql: `
		SELECT m.practice, r.name, count(*), round(avg($3::date - p.started_on)) FROM office_phase p JOIN office_phase_rule r ON r.record_id = p.phase JOIN office_matter m ON m.record_id = p.matter_id
		WHERE p.ended_on IS NULL AND p.removed_at IS NULL AND m.status <> 'closed' AND office_sees(m.record_id) AND $1::date <= $2::date GROUP BY 1, r.position, 2 ORDER BY 1, r.position`},
	{Name: "money", office: Supervision, roles: caseworkers, Columns: cols("kind:obligation.kind", "count", "amount:money", "paid:money", "waived:money", "owed:money"), sql: `
		SELECT kind, count(*), sum(amount), sum(paid), sum(waived), sum(amount - paid - waived) FROM office_obligation o WHERE removed_at IS NULL AND office_sees(matter_id) AND $1::date <= $2::date AND $3::date IS NOT NULL GROUP BY 1 ORDER BY 1`},
	{Name: "ending", office: Supervision, roles: caseworkers, Dated: true, Columns: cols("endsOn", "number", "title", "program:term.program", "member"), sql: `
		SELECT t.ends_on::text, m.number, m.title, t.program, COALESCE((SELECT o.display_name FROM office_assignment a JOIN office_member o ON o.user_id = a.member WHERE a.matter_id = m.record_id AND a.role = 'lead' AND a.to_on IS NULL AND a.removed_at IS NULL ORDER BY a.from_on LIMIT 1), '')
		FROM office_term t JOIN office_matter m ON m.record_id = t.matter_id WHERE t.status = 'active' AND t.removed_at IS NULL AND m.status <> 'closed' AND office_sees(m.record_id) AND t.ends_on BETWEEN $1::date AND $2::date AND $3::date IS NOT NULL ORDER BY 1, 2 LIMIT 2000`},
}

func (s *Server) handleReports(q *request) (any, error) {
	out := []report{}
	for _, r := range reports {
		if q.me.may(r.roles) && (r.office == "" || r.office == q.me.Type) {
			out = append(out, r)
		}
	}
	return map[string]any{"reports": out}, nil
}

func (s *Server) handleReport(q *request) (any, error) {
	i := slices.IndexFunc(reports, func(r report) bool { return r.Name == q.r.PathValue("name") })
	if i < 0 {
		return nil, errMissing
	}
	r := reports[i]
	if r.office != "" && r.office != q.me.Type {
		return nil, errMissing
	}
	if !q.me.may(r.roles) {
		return nil, errRole
	}
	// A year back by default.
	to := s.today()
	from := to.AddYears(-1)
	var err error
	for name, d := range map[string]*calendar.Date{"from": &from, "to": &to} {
		if v := q.r.URL.Query().Get(name); v != "" {
			if *d, err = calendar.ParseDate(v); err != nil {
				return nil, bad("invalid", name)
			}
		}
	}
	if to.Before(from) {
		return nil, bad("invalid", "to")
	}
	rows, err := q.tx.Query(q, `SELECT to_jsonb(ARRAY[`+places(len(r.Columns))+`]) FROM (`+r.sql+`) x(`+places(len(r.Columns), "")+`)`, from.String(), to.String(), s.today().String())
	list, err := collect(rows, err, func(row pgx.CollectableRow) ([]string, error) {
		var v []string
		return v, row.Scan(&v)
	})
	if err != nil {
		return nil, err
	}
	if q.r.URL.Query().Get("format") == "csv" {
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		head := make([]string, len(r.Columns))
		for i, c := range r.Columns {
			head[i] = c.Name
		}
		_ = w.Write(head)
		for _, l := range list {
			for i := range l {
				l[i] = cell(l[i])
				if r.Columns[i].Type == "money" {
					l[i] = dollars(l[i])
				}
			}
			_ = w.Write(l)
		}
		w.Flush()
		return file{r.Name + ".csv", "text/csv; charset=utf-8", b.Bytes()}, nil
	}
	return map[string]any{"report": r, "from": from, "to": to, "rows": list}, nil
}

// places names a report's columns c1, c2, … as text, or bare for its alias.
func places(n int, cast ...string) string {
	suffix := "::text"
	if len(cast) > 0 {
		suffix = cast[0]
	}
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("c%d%s", i+1, suffix))
	}
	return strings.Join(out, ", ")
}

// dollars writes minor units as a decimal, without floating point.
func dollars(minor string) string {
	if owed, ok := strings.CutPrefix(minor, "-"); ok {
		return "-" + dollars(owed)
	}
	for len(minor) < 3 {
		minor = "0" + minor
	}
	return minor[:len(minor)-2] + "." + minor[len(minor)-2:]
}
