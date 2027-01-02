package office

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
)

// merged is a field's value once a change is stored.
func merged(old, vals record, name string) any {
	if v, ok := vals[name]; ok {
		return v
	}
	return old[name]
}

// due computes a date from the court's calendar. A limitation or a speedy
// trial period never rolls to a later day: the earlier date is the safe one.
func (s *Server) due(from string, period int, unit, kind, basis string) (calendar.Result, error) {
	d, err := calendar.ParseDate(from)
	if err != nil {
		return calendar.Result{}, err
	}
	r := calendar.Request{From: d, Roll: calendar.RollNext, Rule: basis}
	switch unit {
	case "days":
		r.Add.Days = period
	case "courtDays":
		r.Add.CourtDays = period
	case "months":
		r.Add.Months = period
	case "years":
		r.Add.Years = period
	}
	if kind == "limitation" || kind == "speedyTrial" {
		r.Roll, r.CalendarDays = calendar.RollNone, unit != "courtDays"
	}
	return calendar.Compute(s.cfg.Calendar, r)
}

// approve applies the rule of every approval: an attorney decides, and not
// on their own request while the office has another who could.
func (q *request) approve(s *Server, old, vals record) error {
	v, ok := vals["approval"]
	if !ok || (old != nil && old["approval"] == v) {
		return nil
	}
	if v == "requested" || v == "none" {
		vals["approvedBy"], vals["approvedAt"] = nil, nil
		return nil
	}
	if old == nil {
		return bad("askFirst", "approval")
	}
	if !q.me.may(attorneys) {
		return errRole
	}
	if old["createdBy"] == q.me.UserID {
		var others bool
		if err := q.tx.QueryRow(q, `SELECT EXISTS (SELECT 1 FROM office_member WHERE user_id <> $1 AND active AND removed_at IS NULL AND role IN ('admin', 'attorney'))`, q.me.UserID).Scan(&others); err != nil {
			return err
		}
		if others {
			return bad("ownRequest", "approval")
		}
	}
	vals["approvedBy"], vals["approvedAt"] = q.me.UserID, s.cfg.Now()
	return nil
}

func (q *request) exists(sql string, args ...any) (bool, error) {
	var ok bool
	err := q.tx.QueryRow(q, `SELECT EXISTS (`+sql+`)`, args...).Scan(&ok)
	return ok, err
}

// before applies a kind's own rules to checked values, and sets what the
// service decides. old is nil for a new record.
func (s *Server) before(q *request, k *Kind, matter string, old, vals record) error {
	today := s.today().String()
	is := func(name string, options ...string) bool {
		v, _ := merged(old, vals, name).(string)
		return slices.Contains(options, v)
	}
	missing := func(name string) bool { return merged(old, vals, name) == nil }
	if q.me.Type == Supervision {
		if err := s.superviseBefore(q, k, matter, old, vals); err != nil {
			return err
		}
	}
	switch k.Name {
	case "matter":
		if id, ok := vals["courtCaseId"].(string); ok {
			if c, err := s.courtCase(q, id); err != nil {
				return err
			} else if c == nil {
				return bad("notYourCase", "courtCaseId")
			}
		}
		if is("status", "closed", "declined") {
			if missing("outcome") {
				if !is("status", "declined") {
					return bad("required", "outcome")
				}
				vals["outcome"] = "declined"
			}
			if missing("closedOn") {
				vals["closedOn"] = today
			}
			vals["stage"] = "closed"
		} else if old["closedOn"] != nil {
			vals["closedOn"], vals["outcome"] = nil, nil
		}
		if old == nil {
			var n int
			if err := q.tx.QueryRow(q, `UPDATE office SET next_matter = next_matter + 1 RETURNING next_matter - 1`).Scan(&n); err != nil {
				return err
			}
			seq := strconv.Itoa(n)
			vals["number"] = today[:4] + "-" + strings.Repeat("0", max(0, 5-len(seq))) + seq
		}
	case "assignment":
		if old == nil {
			if screened, err := q.exists(`SELECT 1 FROM office_screen WHERE matter_id = $1 AND member = $2 AND removed_at IS NULL`, matter, vals["member"]); err != nil {
				return err
			} else if screened {
				return bad("screened", "member")
			}
			if on, err := q.exists(`SELECT 1 FROM office_assignment WHERE matter_id = $1 AND member = $2 AND removed_at IS NULL AND to_on IS NULL`, matter, vals["member"]); err != nil {
				return err
			} else if on {
				return bad("alreadyOnTeam", "member")
			}
		}
	case "related":
		if vals["otherMatter"] == matter {
			return bad("invalid", "otherMatter")
		}
	case "charge":
		if old == nil {
			var desc string
			var lang *string
			err := q.tx.QueryRow(q, `SELECT description, language FROM office_offense WHERE statute = $1 AND removed_at IS NULL`, vals["statute"]).Scan(&desc, &lang)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if vals["language"] == nil && lang != nil {
				vals["language"] = *lang
			}
		}
		if is("decision", "declined", "diverted") && missing("decisionReason") {
			return bad("required", "decisionReason")
		}
		if v, ok := vals["decision"]; ok && v != "pending" && v != old["decision"] && vals["decidedOn"] == nil {
			vals["decidedOn"] = today
		}
	case "event":
		return nil // the table checks that it ends after it starts
	case "deadline":
		_, given := vals["dueOn"]
		from, _ := merged(old, vals, "triggerOn").(string)
		unit, _ := merged(old, vals, "periodUnit").(string)
		n, err := strconv.Atoi(toText(merged(old, vals, "period")))
		inputs := vals["triggerOn"] != nil || vals["period"] != nil || vals["periodUnit"] != nil || vals["kind"] != nil && old != nil && old["trace"] != nil
		if from != "" && unit != "" && err == nil && inputs && (!given || vals["dueOn"] == nil) {
			kind, _ := merged(old, vals, "kind").(string)
			basis, _ := merged(old, vals, "basis").(string)
			res, err := s.due(from, n, unit, kind, basis)
			if err != nil {
				return bad("dateNotComputed", "dueOn")
			}
			vals["dueOn"], vals["trace"] = res.Due.String(), res.Trace
		} else if given {
			vals["trace"] = nil
		}
		if missing("dueOn") {
			return bad("required", "dueOn")
		}
	case "task":
		if v, ok := vals["status"]; ok && v != old["status"] {
			vals["doneAt"] = nil
			if v == "done" {
				vals["doneAt"] = s.cfg.Now()
			}
		}
		return q.approve(s, old, vals)
	case "expense":
		if err := q.approve(s, old, vals); err != nil {
			return err
		}
		if vals["amount"] != nil && old != nil && old["approval"] == "approved" {
			return bad("alreadyApproved", "amount")
		}
		if !missing("paidOn") && !is("approval", "approved") {
			return bad("notApproved", "paidOn")
		}
	case "evidence":
		if err := q.approve(s, old, vals); err != nil {
			return err
		}
		if is("status", "destroyed") && !is("approval", "approved") {
			return bad("notApproved", "status")
		}
		if vals["discoverable"] == "no" && old != nil {
			if in, err := q.exists(`SELECT 1 FROM office_production_item WHERE evidence = $1 AND removed_at IS NULL`, old["recordId"]); err != nil {
				return err
			} else if in {
				return bad("inProduction", "discoverable")
			}
		}
	case "document":
		if old["status"] == "final" {
			if !(len(vals) == 1 && vals["status"] == "draft") {
				return bad("finalLocked", "")
			}
			if !q.me.may(attorneys) {
				return errRole
			}
		}
		if is("discoverable", "no") && missing("withheldReason") {
			return bad("required", "withheldReason")
		}
		if old != nil && (vals["workProduct"] == true || vals["discoverable"] == "no") {
			if in, err := q.exists(`SELECT 1 FROM office_production_item WHERE document = $1 AND removed_at IS NULL`, old["recordId"]); err != nil {
				return err
			} else if in {
				return bad("inProduction", "discoverable")
			}
		}
	case "production":
		if old == nil {
			if vals["direction"] == "received" {
				vals["status"] = "received"
			}
			return nil
		}
		if old["status"] != "preparing" && old["status"] != "received" {
			for name := range vals {
				if name != "acknowledgedOn" && name != "note" {
					return bad("alreadySent", name)
				}
			}
		}
		if vals["acknowledgedOn"] != nil {
			if old["status"] != "sent" {
				return bad("notSent", "acknowledgedOn")
			}
			vals["status"] = "acknowledged"
		}
	case "productionItem":
		return q.producible(vals)
	case "paper":
		if is("status", "served") && missing("servedOn") {
			return bad("required", "servedOn")
		}
	case "time":
		for _, who := range []any{old["member"], vals["member"]} {
			if who != nil && who != q.me.UserID && !q.me.may(attorneys) {
				return bad("notYourTime", "member")
			}
		}
		if d, _ := vals["workedOn"].(string); d > today {
			return bad("future", "workedOn")
		}
		if m, ok := vals["minutes"]; ok && (m == nil || m.(int64) < 1 || m.(int64) > 1440) {
			return bad("invalid", "minutes")
		}
	case "statistic":
		var answers string
		if err := q.tx.QueryRow(q, `SELECT answers FROM office_statistic_field WHERE record_id = $1`, merged(old, vals, "field")).Scan(&answers); err != nil {
			return err
		}
		if !slices.Contains(splitList(answers), toText(merged(old, vals, "value"))) {
			return bad("invalid", "value")
		}
	case "contact":
		if _, ok := vals["doNotRepresent"]; ok && !q.me.may(attorneys) && merged(old, vals, "doNotRepresent") != orFalse(old["doNotRepresent"]) {
			return errRole
		}
		if vals["credibility"] != nil && !q.me.may(legal) {
			return errRole
		}
	case "conflict":
		if is("decision", "waived", "screened", "declined") && missing("decisionReason") {
			return bad("required", "decisionReason")
		}
		if _, ok := vals["decision"]; ok {
			vals["decidedBy"], vals["decidedAt"] = q.me.UserID, s.cfg.Now()
		}
	case "step":
		if made := q.kindOf(str(merged(old, vals, "makes"))); !is("kind", made.field("kind").Options...) {
			return bad("invalid", "kind")
		}
	case "member":
		if old == nil {
			return s.account(q, vals)
		}
	}
	return nil
}

func orFalse(v any) any {
	if v == nil {
		return false
	}
	return v
}

func toText(v any) string {
	if n, ok := v.(int64); ok {
		return strconv.FormatInt(n, 10)
	}
	return str(v)
}

// splitList reads a list a person typed: commas or new lines.
func splitList(s string) []string {
	var out []string
	for _, v := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// after does what follows from a stored record. It returns notices for the
// person: codes in the page's catalog.
func (s *Server) after(q *request, k *Kind, matter, id string, old, vals record) ([]string, error) {
	notes, err := s.officeAfter(q, k, matter, id, old, vals)
	if err == nil && q.me.Type == Supervision {
		var more []string
		more, err = s.superviseAfter(q, k, matter, id, old, vals)
		notes = append(notes, more...)
	}
	return notes, err
}

func (s *Server) officeAfter(q *request, k *Kind, matter, id string, old, vals record) ([]string, error) {
	switch k.Name {
	case "matter":
		if old == nil {
			role := "support"
			switch {
			case q.me.Type == Supervision && q.me.may(attorneys):
				role = "supervisor" // the officer it is given to leads it
			case q.me.may(attorneys) || q.me.may(caseworkers):
				role = "lead"
			}
			if _, err := q.insert(q.kindOf("assignment"), id, record{"member": q.me.UserID, "role": role, "fromOn": s.today().String()}, act{}); err != nil {
				return nil, err
			}
		}
		if v := vals["stage"]; v != nil && v != old["stage"] {
			return s.steps(q, id, v.(string))
		}
	case "screen":
		// A screened member leaves the team that day.
		_, err := q.tx.Exec(q, `UPDATE office_assignment SET to_on = $3, revision = revision + 1, updated_by = $4, updated_at = now()
			WHERE matter_id = $1 AND member = $2 AND to_on IS NULL AND removed_at IS NULL`, matter, vals["member"], s.today().String(), q.me.UserID)
		return nil, err
	case "participant":
		if old == nil && q.me.Type == Law {
			return s.joined(q, matter, vals)
		}
	case "member":
		if ok, err := q.exists(`SELECT 1 FROM office_member WHERE role = 'admin' AND active AND removed_at IS NULL`); err != nil {
			return nil, err
		} else if !ok {
			return nil, bad("lastAdmin", "role")
		}
	}
	return nil, nil
}

// joined looks at a person added to a matter: whom else the office knows
// by that name, and what the court or the other side must be told.
func (s *Server) joined(q *request, matter string, vals record) ([]string, error) {
	var name string
	var barred, protected bool
	var credibility *string
	if err := q.tx.QueryRow(q, `SELECT name, do_not_represent, credibility, protected FROM office_contact WHERE record_id = $1`, vals["contact"]).Scan(&name, &barred, &credibility, &protected); err != nil {
		return nil, err
	}
	// What everyone reads names a protected person by pseudonym.
	open := name
	if protected {
		var err error
		if open, err = q.pseudonym(str(vals["contact"])); err != nil {
			return nil, err
		}
	}
	var notes []string
	if barred && vals["role"] == "client" {
		if !q.me.may(attorneys) {
			return nil, bad("doNotRepresent", "contact")
		}
		notes = append(notes, "doNotRepresent")
	}
	found, err := q.conflicts([]string{name}, matter)
	if err != nil {
		return nil, err
	}
	if len(found) > 0 {
		if err := q.keepConflict([]string{open}, found, matter, act{}); err != nil {
			return nil, err
		}
		notes = append(notes, "conflictFound")
	}
	if credibility != nil && slices.Contains([]string{"witness", "officer", "expert", "victim"}, vals["role"].(string)) {
		if _, _, err := s.create(q, q.kindOf("task"), matter, map[string]any{"title": "Credibility information to disclose: " + open, "kind": "disclosure", "priority": "high"}, act{}); err != nil {
			return nil, err
		}
		notes = append(notes, "credibility")
	}
	return notes, nil
}

func (q *request) pseudonym(contact string) (string, error) {
	name := "Protected person"
	err := q.tx.QueryRow(q, `SELECT COALESCE(NULLIF(pseudonym, ''), $2) FROM office_contact WHERE record_id = $1`, contact, name).Scan(&name)
	return name, err
}

// steps makes the tasks and deadlines the office set up for a stage.
func (s *Server) steps(q *request, matter, stage string) ([]string, error) {
	todo, err := q.rows(`SELECT to_jsonb(t) FROM office_step t JOIN office_matter m ON m.record_id = $1
		WHERE t.stage = $2 AND t.removed_at IS NULL AND (t.practice IS NULL OR t.practice = m.practice) AND (t.side IS NULL OR t.side = m.side)
		ORDER BY t.period, t.title`, matter, stage)
	if err != nil {
		return nil, err
	}
	var notes []string
	for _, st := range todo {
		period, _ := strconv.Atoi(str(st["period"]))
		in := map[string]any{"title": st["title"], "kind": st["kind"]}
		if to, ok := st["assignTo"]; ok {
			var member string
			err := q.tx.QueryRow(q, `SELECT member::text FROM office_assignment WHERE matter_id = $1 AND role = $2 AND to_on IS NULL AND removed_at IS NULL ORDER BY from_on LIMIT 1`, matter, to).Scan(&member)
			if err == nil {
				in["assignee"] = member
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
		kind := str(st["makes"])
		res, err := s.due(s.today().String(), period, str(st["periodUnit"]), str(st["kind"]), str(st["basis"]))
		switch {
		case err != nil: // the court's calendar does not reach that day
			notes = append(notes, "dateNotComputed")
			kind, in["kind"], in["priority"] = "task", "general", "high"
			in["details"] = "The due date could not be computed from the court's calendar. Set it by hand."
		case kind == "deadline":
			in["triggerOn"], in["period"], in["periodUnit"], in["basis"] = s.today().String(), str(st["period"]), st["periodUnit"], st["basis"]
		default:
			in["dueOn"] = res.Due.String()
		}
		if _, _, err := s.create(q, q.kindOf(kind), matter, in, act{}); err != nil {
			return nil, err
		}
		notes = append(notes, "stepMade")
	}
	slices.Sort(notes)
	return slices.Compact(notes), nil
}

// removable refuses to hide what must stay.
func (s *Server) removable(q *request, k *Kind, old record) error {
	var sql string
	if q.me.Type == Supervision {
		if err := q.superviseRemovable(k, old); err != nil {
			return err
		}
	}
	switch k.Name {
	case "production":
		if old["status"] != "preparing" {
			return bad("alreadySent", "")
		}
	case "productionItem":
		if old["controlNumber"] != nil {
			return bad("alreadySent", "")
		}
	case "document":
		if old["status"] == "final" {
			return bad("finalLocked", "")
		}
		sql = `SELECT 1 FROM office_production_item WHERE document = $1 AND removed_at IS NULL`
	case "evidence":
		sql = `SELECT 1 FROM office_production_item WHERE evidence = $1 AND removed_at IS NULL UNION ALL SELECT 1 FROM office_custody WHERE evidence = $1`
	case "contact":
		sql = `SELECT 1 FROM office_participant WHERE contact = $1 AND removed_at IS NULL`
	case "statisticField":
		sql = `SELECT 1 FROM office_statistic WHERE field = $1 AND removed_at IS NULL`
	case "expense":
		if old["approval"] == "approved" {
			return bad("alreadyApproved", "")
		}
	case "time":
		if old["member"] != q.me.UserID && !q.me.may(attorneys) {
			return bad("notYourTime", "")
		}
	}
	if sql == "" {
		return nil
	}
	used, err := q.exists(sql, old["recordId"])
	if err == nil && used {
		return bad("inUse", "")
	}
	return err
}
