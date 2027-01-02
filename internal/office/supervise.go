package office

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
)

// ----------------------------------------------------------- instruments

// question is one item of an agency's own assessment instrument.
type question struct {
	Text    string   `json:"text"`
	Need    string   `json:"need,omitempty"`
	Answers []answer `json:"answers"`
}

type answer struct {
	Text   string `json:"text"`
	Points int    `json:"points"`
}

type band struct {
	level     string
	low, high int
}

// questions reads an instrument's questions, one on each line:
//
//	Age at first arrest [attitudes]: under 18=2, 18 to 25=1, over 25=0
//
// The need in brackets, if any, is the one the item measures.
func questions(s string) ([]question, error) {
	var out []question
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		wrong := bad("badQuestion", "questions")
		i := strings.LastIndex(l, ":")
		if i < 1 {
			return nil, wrong
		}
		q := question{Text: strings.TrimSpace(l[:i])}
		if j := strings.LastIndex(q.Text, "["); j > 0 && strings.HasSuffix(q.Text, "]") {
			q.Need = q.Text[j+1 : len(q.Text)-1]
			q.Text = strings.TrimSpace(q.Text[:j])
			if !slices.Contains(strings.Fields(needs), q.Need) {
				return nil, wrong
			}
		}
		for _, a := range strings.Split(l[i+1:], ",") {
			j := strings.LastIndex(a, "=")
			if j < 1 {
				return nil, wrong
			}
			n, err := strconv.Atoi(strings.TrimSpace(a[j+1:]))
			if err != nil || n < 0 || n > 1000 || strings.TrimSpace(a[:j]) == "" {
				return nil, wrong
			}
			q.Answers = append(q.Answers, answer{strings.TrimSpace(a[:j]), n})
		}
		if len(q.Answers) < 2 {
			return nil, wrong
		}
		out = append(out, q)
	}
	if len(out) == 0 || len(out) > 200 {
		return nil, bad("badQuestion", "questions")
	}
	return out, nil
}

// bands reads which scores mean which level, one on each line: "low: 0-9".
// Every score the questions can give must have exactly one level.
func bands(s string, qs []question) ([]band, error) {
	low, high := 0, 0
	for _, q := range qs {
		points := func(a, b answer) int { return a.Points - b.Points }
		low += slices.MinFunc(q.Answers, points).Points
		high += slices.MaxFunc(q.Answers, points).Points
	}
	var out []band
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		name, scores, _ := strings.Cut(l, ":")
		a, b, _ := strings.Cut(scores, "-")
		from, err := strconv.Atoi(strings.TrimSpace(a))
		to, err2 := strconv.Atoi(strings.TrimSpace(b))
		if name = strings.TrimSpace(name); err != nil || err2 != nil || to < from || !slices.Contains(strings.Fields(supLevels), name) {
			return nil, bad("badLevels", "levels")
		}
		out = append(out, band{name, from, to})
	}
	slices.SortFunc(out, func(a, b band) int { return a.low - b.low })
	for i := range out {
		if i > 0 && out[i].low != out[i-1].high+1 {
			return nil, bad("badLevels", "levels")
		}
	}
	if len(out) == 0 || out[0].low > low || out[len(out)-1].high < high {
		return nil, bad("badLevels", "levels")
	}
	return out, nil
}

// score reads the answers given, by each question's position, and says what
// they add up to. The answers are stored in words, so a later change to the
// instrument does not change what was asked.
func score(instrument record, given any) (total int, level, high string, kept []map[string]any, err error) {
	qs, err := questions(str(instrument["questions"]))
	if err != nil {
		return
	}
	bs, err := bands(str(instrument["levels"]), qs)
	if err != nil {
		return
	}
	picked, ok := given.([]any)
	if !ok || len(picked) != len(qs) {
		return 0, "", "", nil, bad("answerAll", "answers")
	}
	got, most := map[string]int{}, map[string]int{}
	for i, q := range qs {
		n, err := strconv.Atoi(str(picked[i]))
		if err != nil || n < 0 || n >= len(q.Answers) {
			return 0, "", "", nil, bad("answerAll", "answers")
		}
		a := q.Answers[n]
		total += a.Points
		got[q.Need] += a.Points
		top := 0
		for _, x := range q.Answers {
			top = max(top, x.Points)
		}
		most[q.Need] += top
		kept = append(kept, map[string]any{"question": q.Text, "answer": a.Text, "points": a.Points})
	}
	for _, b := range bs {
		if total >= b.low && total <= b.high {
			level = b.level
		}
	}
	// A need stands out when it has at least half of the points it could.
	var out []string
	for _, n := range strings.Fields(needs) {
		if got[n] > 0 && got[n]*2 >= most[n] {
			out = append(out, n)
		}
	}
	return total, level, strings.Join(out, " "), kept, nil
}

// ----------------------------------------------------------------- rules

func num(v any) int64 {
	n, _ := strconv.ParseInt(toText(v), 10, 64)
	return n
}

func (q *request) scan(sql string, into any, args ...any) error {
	return q.tx.QueryRow(q, sql, args...).Scan(into)
}

// superviseBefore are the rules of a supervision office's own records.
func (s *Server) superviseBefore(q *request, k *Kind, matter string, old, vals record) error {
	today := s.today().String()
	is := func(name string, options ...string) bool {
		v, _ := merged(old, vals, name).(string)
		return slices.Contains(options, v)
	}
	missing := func(name string) bool { return merged(old, vals, name) == nil }
	// turned is whether this change gives the field one of these values.
	turned := func(name string, options ...string) bool {
		v, ok := vals[name].(string)
		return ok && slices.Contains(options, v) && old[name] != v
	}
	dated := func(name string) { // a date that is today unless said
		if missing(name) {
			vals[name] = today
		}
	}
	past := func(name string) error {
		if v, _ := vals[name].(string); v > today {
			return bad("future", name)
		}
		return nil
	}
	need := func(names ...string) error {
		for _, n := range names {
			if missing(n) {
				return bad("required", n)
			}
		}
		return nil
	}
	switch k.Name {
	case "matter":
		if old != nil && vals["level"] != nil && vals["level"] != old["level"] && !q.me.may(attorneys) {
			return bad("levelByAssessment", "level")
		}
		if turned("status", "closed") {
			return q.closable(str(old["recordId"]), merged(old, vals, "outcome"))
		}
	case "term":
		if (missing("period")) != (missing("periodUnit")) {
			return bad("required", map[bool]string{true: "period", false: "periodUnit"}[missing("period")])
		}
		if merged(old, vals, "governing") == true {
			_, err := q.tx.Exec(q, `UPDATE office_term SET governing = false, revision = revision + 1, updated_by = $3, updated_at = now() WHERE matter_id = $1 AND governing AND record_id::text <> $2`, matter, str(old["recordId"]), q.me.UserID)
			if err != nil {
				return err
			}
		}
		if is("status", "completed", "revoked", "terminated", "transferred") {
			dated("endedOn")
		} else {
			vals["endedOn"] = nil
		}
	case "adjustment":
		if !missing("toOn") {
			a, _ := calendar.ParseDate(str(merged(old, vals, "fromOn")))
			b, _ := calendar.ParseDate(str(merged(old, vals, "toOn")))
			if b.Before(a) {
				return bad("invalid", "toOn")
			}
			vals["days"] = int64(a.DaysUntil(b))
			if vals["days"] == int64(0) {
				return bad("invalid", "toOn")
			}
		} else if !is("kind", "tolled") {
			return need("days")
		}
	case "assessment":
		if err := past("assessedOn"); err != nil {
			return err
		}
		if old == nil {
			i, err := q.get(q.kindOf("instrument"), str(vals["instrument"]))
			if err != nil {
				return err
			}
			if i["active"] != true {
				return bad("invalid", "instrument")
			}
			total, level, high, kept, err := score(i, vals["answers"])
			if err != nil {
				return err
			}
			vals["score"], vals["level"], vals["answers"] = int64(total), level, kept
			if high != "" {
				vals["needs"] = high
			}
			if n := num(i["reassessAfter"]); n > 0 && vals["nextOn"] == nil && !is("purpose", "exit") {
				d, _ := calendar.ParseDate(str(vals["assessedOn"]))
				if next := d.AddDays(int(n)); next.Writable() {
					vals["nextOn"] = next.String()
				}
			}
		}
		if _, ok := vals["overrideLevel"]; ok && merged(old, vals, "overrideLevel") != old["overrideLevel"] {
			if old["approval"] == "approved" {
				return bad("alreadyApproved", "overrideLevel")
			}
			if vals["approval"] == nil || vals["approval"] == "none" {
				vals["approval"] = "requested"
			}
			if vals["overrideLevel"] == nil {
				vals["approval"] = "none"
			}
		}
		if !missing("overrideLevel") {
			if err := need("overrideReason"); err != nil {
				return err
			}
		} else if is("approval", "requested", "approved") {
			return bad("required", "overrideLevel")
		}
		return q.approve(s, old, vals)
	case "visit":
		if at, ok := vals["happenedAt"].(interface{ Unix() int64 }); ok && at.Unix() > s.cfg.Now().Unix() {
			return bad("future", "happenedAt")
		}
		if old == nil && vals["member"] == nil && vals["checkIn"] == nil {
			vals["member"] = q.me.UserID
		}
	case "drugTest":
		if !is("result", "scheduled") {
			if d := str(merged(old, vals, "collectedOn")); d > today {
				return bad("future", "collectedOn")
			}
		}
		if is("result", "positive") {
			return need("substances")
		}
	case "referral":
		return q.treatment(matter, old, vals, today)
	case "consent":
		if d := str(merged(old, vals, "revokedOn")); d != "" && d < str(merged(old, vals, "signedOn")) {
			return bad("invalid", "revokedOn")
		}
	case "requirement":
		if merged(old, vals, "kind") == "communityService" {
			return need("hours")
		}
	case "serviceHours":
		if err := past("workedOn"); err != nil {
			return err
		}
		if n, err := strconv.ParseFloat(toText(merged(old, vals, "hours")), 64); err != nil || n > 24 {
			return bad("invalid", "hours")
		}
	case "violation":
		if err := past("occurredOn"); err != nil {
			return err
		}
		if is("disposition", "revoked") && !is("status", "admitted", "substantiated") {
			return bad("notProven", "disposition")
		}
		if is("disposition", "reported", "revoked") {
			dated("reportedOn")
		}
	case "response":
		if err := past("givenOn"); err != nil {
			return err
		}
		if num(merged(old, vals, "jailDays")) > 0 && !is("givenBy", "court", "board") {
			return bad("jailNeedsCourt", "jailDays") // only a judge or a board takes liberty
		}
		if is("kind", "incentive") && !missing("violation") {
			return bad("invalid", "violation")
		}
	case "phase":
		if old != nil {
			return nil
		}
		return q.nextPhase(s, matter, vals)
	case "monitor":
		if is("status", "active") {
			dated("installedOn")
		}
		if is("status", "removed") {
			dated("removedOn")
		}
	case "obligation":
		if merged(old, vals, "waived") != nil && num(merged(old, vals, "waived")) != num(old["waived"]) {
			if !q.me.may(attorneys) {
				return errRole
			}
			if err := need("waivedReason"); err != nil {
				return err
			}
		}
		if num(merged(old, vals, "waived"))+num(old["paid"]) > num(merged(old, vals, "amount")) {
			return bad("tooMuch", "waived")
		}
	case "payment":
		if old != nil {
			if old["voidedOn"] != nil {
				return bad("alreadyVoid", "")
			}
			if !q.me.may(attorneys) {
				return errRole
			}
			vals["voidedOn"] = today
			return need("voidReason")
		}
		if vals["voidReason"] != nil {
			return bad("invalid", "voidReason")
		}
		if err := past("paidOn"); err != nil {
			return err
		}
		var left int64
		if err := q.scan(`SELECT amount - waived - paid FROM office_obligation WHERE record_id = $1 FOR UPDATE`, &left, vals["obligation"]); err != nil {
			return err
		}
		if n := num(vals["amount"]); n < 1 || n > left {
			return bad("tooMuch", "amount")
		}
		var receipt int64
		if err := q.scan(`UPDATE office SET next_receipt = next_receipt + 1 RETURNING next_receipt - 1`, &receipt); err != nil {
			return err
		}
		vals["receipt"] = receipt
	case "investigation":
		if is("status", "submitted", "decided") {
			if err := need("recommendation"); err != nil {
				return err
			}
			dated("submittedOn")
		}
		if is("status", "decided") {
			dated("decidedOn")
			return need("decision")
		}
	case "transfer":
		if turned("status", "accepted", "rejected") {
			dated("repliedOn")
		}
		if is("status", "rejected") {
			return need("reason")
		}
	case "warrant":
		if is("status", "active") {
			dated("issuedOn")
		}
		if is("status", "served", "recalled") {
			dated("clearedOn")
		}
	case "place":
		if merged(old, vals, "verifiedBy") != nil {
			dated("verifiedOn")
		}
		if missing("name") && missing("address") {
			return bad("required", "address")
		}
	case "instrument":
		qs, err := questions(str(merged(old, vals, "questions")))
		if err != nil {
			return err
		}
		_, err = bands(str(merged(old, vals, "levels")), qs)
		return err
	case "clientAccess":
		if old == nil {
			return s.account(q, vals)
		}
	}
	return nil
}

// account checks that the court knows an account a person is named by.
func (s *Server) account(q *request, vals record) error {
	var name string
	err := s.cfg.Reader.External.Pool.QueryRow(q, `SELECT display_name FROM external_user($1::uuid)`, vals["userId"]).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return bad("noAccount", "userId")
	}
	return err
}

// closable says what must be settled before a case closes. A warrant always
// stops it; a successful end also needs every condition, debt, and alleged
// violation settled.
func (q *request) closable(matter string, outcome any) error {
	if outcome == nil {
		return bad("required", "outcome")
	}
	checks := [][2]string{{"activeWarrant", `SELECT 1 FROM office_warrant WHERE matter_id = $1 AND status = 'active' AND removed_at IS NULL`}}
	if outcome == "deceased" {
		checks = nil
	}
	if outcome == "successful" || outcome == "earlyDischarge" {
		checks = append(checks, [2]string{"openRequirement", `SELECT 1 FROM office_requirement WHERE matter_id = $1 AND status IN ('open', 'violated') AND removed_at IS NULL`},
			[2]string{"stillOwed", `SELECT 1 FROM office_obligation WHERE matter_id = $1 AND paid + waived < amount AND removed_at IS NULL`},
			[2]string{"openViolation", `SELECT 1 FROM office_violation WHERE matter_id = $1 AND disposition = 'pending' AND removed_at IS NULL`})
	}
	for _, c := range checks {
		if open, err := q.exists(c[1], matter); err != nil {
			return err
		} else if open {
			return problem{http.StatusUnprocessableEntity, c[0], "outcome"}
		}
	}
	return nil
}

const liveConsent = `SELECT 1 FROM office_consent WHERE matter_id = $1 AND provider = $2 AND recipient = $3 AND removed_at IS NULL AND signed_on <= $4::date AND expires_on >= $4::date AND (revoked_on IS NULL OR revoked_on > $4::date)`

// treatment refuses what a substance use program tells the agency unless the
// person's written consent is in force (42 CFR 2.35).
func (q *request) treatment(matter string, old, vals record, today string) error {
	if merged(old, vals, "service") != "substanceUse" {
		return nil
	}
	field := ""
	for _, n := range []string{"note", "missed", "attended", "status"} {
		if v, ok := vals[n]; ok && toText(v) != toText(old[n]) && toText(v) != "0" && toText(v) != "" && v != "referred" && v != "refused" {
			field = n
		}
	}
	if field == "" {
		return nil
	}
	ok, err := q.exists(liveConsent, matter, merged(old, vals, "provider"), "agency", today)
	if err == nil && !ok {
		return bad("noConsent", field)
	}
	return err
}

// phaseNow is where a person stands in a specialty court's phases.
type phaseNow struct {
	Phase     string `json:"phase,omitempty"` // the phase they are in
	Position  int    `json:"-"`
	Started   string `json:"startedOn,omitempty"`
	Days      int    `json:"days"`
	SoberDays int    `json:"soberDays"`
	Next      string `json:"next,omitempty"` // the one after it
	nextID    string
	// NeedDays and NeedSober are what is still missing for the next one.
	NeedDays  int    `json:"needDays"`
	NeedSober int    `json:"needSoberDays"`
	Criteria  string `json:"criteria,omitempty"`
}

func (q *request) phase(matter, today string) (p phaseNow, err error) {
	if err = q.scan(`SELECT $2::date - office_sober_since($1)`, &p.SoberDays, matter, today); err != nil {
		return
	}
	var least, sober int
	err = q.tx.QueryRow(q, `SELECT r.name, r.position, p.started_on::text, $2::date - p.started_on, r.minimum_days, r.sober_days, COALESCE(r.criteria, '') FROM office_phase p JOIN office_phase_rule r ON r.record_id = p.phase
		WHERE p.matter_id = $1 AND p.ended_on IS NULL AND p.removed_at IS NULL`, matter, today).Scan(&p.Phase, &p.Position, &p.Started, &p.Days, &least, &sober, &p.Criteria)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return
	}
	p.NeedDays, p.NeedSober = max(0, least-p.Days), max(0, sober-p.SoberDays)
	err = q.tx.QueryRow(q, `SELECT r.record_id::text, r.name FROM office_phase_rule r JOIN office_matter m ON m.record_id = $1
		WHERE r.removed_at IS NULL AND r.position > $2 AND (r.practice IS NULL OR r.practice = m.practice) ORDER BY r.position LIMIT 1`, matter, p.Position).Scan(&p.nextID, &p.Next)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return
}

// nextPhase lets a person move up when they have done what their phase
// asks. Any other move needs a reason, and someone who approves.
func (q *request) nextPhase(s *Server, matter string, vals record) error {
	if v, _ := vals["startedOn"].(string); v > s.today().String() {
		return bad("future", "startedOn")
	}
	p, err := q.phase(matter, str(vals["startedOn"]))
	if err != nil {
		return err
	}
	if p.Started != "" && str(vals["startedOn"]) < p.Started {
		return bad("invalid", "startedOn")
	}
	if vals["phase"] != p.nextID || p.NeedDays > 0 || p.NeedSober > 0 {
		if vals["overrideReason"] == nil {
			return bad("phaseNotReady", "overrideReason")
		}
		if !q.me.may(attorneys) {
			return errRole
		}
	}
	_, err = q.tx.Exec(q, `UPDATE office_phase SET ended_on = $2, revision = revision + 1, updated_by = $3, updated_at = now() WHERE matter_id = $1 AND ended_on IS NULL AND removed_at IS NULL`, matter, vals["startedOn"], q.me.UserID)
	return err
}

// superviseAfter does what follows from a supervision office's record.
func (s *Server) superviseAfter(q *request, k *Kind, matter, id string, old, vals record) ([]string, error) {
	var notes []string
	setLevel := func(level any) error {
		m, err := q.get(q.kindOf("matter"), matter)
		if err != nil || m["level"] == level {
			return err
		}
		notes = append(notes, "levelSet")
		return q.update(q.kindOf("matter"), m, record{"level": level}, act{})
	}
	switch k.Name {
	case "matter":
		if old == nil {
			if _, err := q.insert(q.kindOf("participant"), id, record{"contact": vals["client"], "role": "client"}, act{}); err != nil {
				return nil, err
			}
			if again, err := q.exists(`SELECT 1 FROM office_matter WHERE client = $1 AND record_id <> $2 AND status <> 'closed' AND removed_at IS NULL`, vals["client"], id); err != nil {
				return nil, err
			} else if again {
				notes = append(notes, "alsoSupervised")
			}
			return notes, nil
		}
		custody := vals["inCustody"] != nil && vals["inCustody"] != old["inCustody"]
		ended := vals["status"] != nil && vals["status"] != old["status"] && (vals["status"] == "closed" || vals["status"] == "absconded")
		if !custody && !ended {
			return nil, nil
		}
		people, err := q.rows(`SELECT jsonb_build_object('contact', contact) FROM office_participant WHERE matter_id = $1 AND notify AND role IN ('victim', 'family', 'parent', 'guardian') AND removed_at IS NULL`, id)
		if err != nil {
			return nil, err
		}
		for _, p := range people {
			name := ""
			if err := q.scan(`SELECT CASE WHEN protected THEN COALESCE(NULLIF(pseudonym, ''), 'Protected person') ELSE name END FROM office_contact WHERE record_id = $1`, &name, p["contact"]); err != nil {
				return nil, err
			}
			if _, _, err := s.create(q, q.kindOf("task"), id, map[string]any{"title": "Tell them of the change in status: " + name, "priority": "high", "dueOn": s.today().String()}, act{}); err != nil {
				return nil, err
			}
			notes = append(notes, "tellPeople")
		}
	case "term", "adjustment":
		term := id
		if k.Name == "adjustment" {
			term = str(merged(old, vals, "term"))
		}
		return nil, s.retime(q, matter, term)
	case "assessment":
		if vals["approval"] == "approved" {
			return notes, setLevel(merged(old, vals, "overrideLevel"))
		}
		if old == nil && vals["purpose"] != "exit" {
			err := setLevel(vals["level"])
			return notes, err
		}
	case "response":
		if v := vals["violation"]; v != nil {
			_, err := q.tx.Exec(q, `UPDATE office_violation SET disposition = 'handled', revision = revision + 1, updated_by = $2, updated_at = now() WHERE record_id = $1 AND disposition = 'pending'`, v, q.me.UserID)
			return nil, err
		}
	case "alert":
		if vals["resolution"] == "violation" && old["resolution"] != "violation" {
			day := s.today().String()
			if _, _, err := s.create(q, q.kindOf("violation"), matter, map[string]any{"kind": "technical", "occurredOn": day, "description": "Monitoring alert: " + str(merged(old, vals, "kind"))}, act{}); err != nil {
				return nil, err
			}
			notes = append(notes, "violationMade")
		}
	case "payment":
		n := num(merged(old, vals, "amount"))
		if old != nil {
			n = -n
		}
		_, err := q.tx.Exec(q, `UPDATE office_obligation SET paid = paid + $2, revision = revision + 1, updated_by = $3, updated_at = now() WHERE record_id = $1`, merged(old, vals, "obligation"), n, q.me.UserID)
		return nil, err
	case "place":
		if old == nil && vals["toOn"] == nil {
			_, err := q.tx.Exec(q, `UPDATE office_place SET to_on = GREATEST(from_on, $3::date), revision = revision + 1, updated_by = $5, updated_at = now() WHERE matter_id = $1 AND kind = $2 AND to_on IS NULL AND record_id <> $4 AND removed_at IS NULL`,
				matter, vals["kind"], vals["fromOn"], id, q.me.UserID)
			return nil, err
		}
	}
	slices.Sort(notes)
	return slices.Compact(notes), nil
}

// retime computes when a term ends: its period from its start, later by the
// days it was tolled or extended, earlier by its credits. While tolling has
// no end, neither does the term.
func (s *Server) retime(q *request, matter, term string) error {
	t, err := q.get(q.kindOf("term"), term)
	if err != nil {
		return err
	}
	list, err := q.rows(`SELECT to_jsonb(a) FROM office_adjustment a WHERE term = $1 AND removed_at IS NULL`, term)
	if err != nil {
		return err
	}
	tolled, credit, moved, stopped := 0, 0, 0, false
	for _, a := range list {
		n := int(num(a["days"]))
		switch a["kind"] {
		case "tolled":
			tolled += n
			stopped = stopped || n == 0
		case "extended":
			moved += n
		case "credit":
			credit += n
		case "reduced":
			moved -= n
		}
	}
	var ends any
	if n := int(num(t["period"])); n > 0 && !stopped {
		// A term is counted in calendar days and never rolls.
		r, err := s.due(str(t["startsOn"]), n, str(t["periodUnit"]), "limitation", "")
		if err != nil {
			return bad("dateNotComputed", "startsOn")
		}
		end := r.Due.AddDays(tolled + moved - credit)
		if !end.Writable() {
			return bad("dateNotComputed", "startsOn")
		}
		ends = end.String()
	}
	status := t["status"]
	if stopped && status == "active" {
		status = "tolled"
	} else if !stopped && status == "tolled" {
		status = "active"
	}
	_, err = q.tx.Exec(q, `UPDATE office_term SET tolled_days = $2, credit_days = $3, ends_on = $4, status = $5, revision = revision + 1 WHERE record_id = $1`, term, tolled, credit, ends, status)
	return err
}

// superviseRemovable refuses to hide what other records rest on.
func (q *request) superviseRemovable(k *Kind, old record) error {
	uses := map[string]string{
		"term":        `SELECT 1 FROM office_adjustment WHERE term = $1 AND removed_at IS NULL UNION ALL SELECT 1 FROM office_requirement WHERE term = $1 AND removed_at IS NULL`,
		"requirement": `SELECT 1 FROM office_service_hours WHERE requirement = $1 AND removed_at IS NULL UNION ALL SELECT 1 FROM office_violation WHERE requirement = $1 AND removed_at IS NULL`,
		"violation":   `SELECT 1 FROM office_response WHERE violation = $1 AND removed_at IS NULL`,
		"obligation":  `SELECT 1 FROM office_payment WHERE obligation = $1`,
		"monitor":     `SELECT 1 FROM office_alert WHERE monitor = $1 AND removed_at IS NULL`,
		"instrument":  `SELECT 1 FROM office_assessment WHERE instrument = $1 AND removed_at IS NULL`,
		"phaseRule":   `SELECT 1 FROM office_phase WHERE phase = $1 AND removed_at IS NULL`,
	}
	if k.Name == "payment" || (k.Name == "participant" && old["role"] == "client") {
		return bad("cannotRemove", "")
	}
	if (k.Name == "phase" || k.Name == "assessment" || k.Name == "violation") && !q.me.may(attorneys) {
		return errRole
	}
	if sql := uses[k.Name]; sql != "" {
		if used, err := q.exists(sql, old["recordId"]); err != nil {
			return err
		} else if used {
			return bad("inUse", "")
		}
	}
	return nil
}

// superviseRemoved puts right what a removed record had changed.
func (s *Server) superviseRemoved(q *request, k *Kind, old record) error {
	matter := str(old["matterId"])
	switch k.Name {
	case "adjustment":
		return s.retime(q, matter, str(old["term"]))
	case "phase":
		if old["endedOn"] == nil { // the one before it goes on
			_, err := q.tx.Exec(q, `UPDATE office_phase SET ended_on = NULL, revision = revision + 1 WHERE record_id = (SELECT record_id FROM office_phase WHERE matter_id = $1 AND removed_at IS NULL ORDER BY started_on DESC, created_at DESC LIMIT 1)`, matter)
			return err
		}
	}
	return nil
}

// -------------------------------------------------------------- standing

// standing is how a supervised person is doing, worked out from the records.
func (s *Server) standing(q *request, matter string) (record, error) {
	today := s.today().String()
	p, err := q.phase(matter, today)
	if err != nil {
		return nil, err
	}
	out := record{"phase": p}
	if out["due"], err = q.rows(`SELECT to_jsonb(d) FROM office_contacts_due() d WHERE matter_id = $1 ORDER BY due_on, kind`, matter); err != nil {
		return nil, err
	}
	sums, err := q.row(`SELECT jsonb_build_object(
		'incentives', (SELECT count(*) FROM office_response WHERE matter_id = $1 AND kind = 'incentive' AND removed_at IS NULL),
		'sanctions', (SELECT count(*) FROM office_response WHERE matter_id = $1 AND kind = 'sanction' AND removed_at IS NULL),
		'owed', (SELECT COALESCE(sum(amount - waived - paid), 0) FROM office_obligation WHERE matter_id = $1 AND removed_at IS NULL),
		'ends_on', (SELECT ends_on FROM office_term WHERE matter_id = $1 AND removed_at IS NULL AND status IN ('active', 'tolled') ORDER BY governing DESC, ends_on DESC NULLS LAST LIMIT 1))`, matter)
	if err != nil {
		return nil, err
	}
	for n, v := range sums {
		out[n] = v
	}
	if out["hours"], err = q.rows(`SELECT jsonb_build_object('requirement', r.record_id, 'ordered', r.hours, 'done', COALESCE((SELECT sum(hours) FROM office_service_hours h WHERE h.requirement = r.record_id AND h.removed_at IS NULL), 0))
		FROM office_requirement r WHERE matter_id = $1 AND hours IS NOT NULL AND removed_at IS NULL ORDER BY r.created_at`, matter); err != nil {
		return nil, err
	}
	// What the agency's own guide suggests for each open violation. A person
	// decides.
	out["suggestions"], err = q.rows(`SELECT jsonb_build_object('violation', v.record_id, 'description', v.description, 'actions', array_agg(DISTINCT g.action))
		FROM office_violation v JOIN office_matter m ON m.record_id = v.matter_id JOIN office_guide g ON g.kind <> 'incentive' AND g.removed_at IS NULL AND (g.severity IS NULL OR g.severity = v.severity) AND (g.level IS NULL OR g.level = m.level)
		WHERE v.matter_id = $1 AND v.disposition = 'pending' AND v.status <> 'unfounded' AND v.removed_at IS NULL GROUP BY v.record_id, v.description`, matter)
	return out, err
}

// attention is what the signed-in person's cases need soon.
func (s *Server) attention(q *request) ([]record, error) {
	return q.rows(`SELECT jsonb_build_object('what', x.what, 'on', x.due, 'choice', x.choice, 'title', x.title, 'matter_id', m.record_id, 'matter_number', m.number, 'matter_title', m.title) FROM (
			SELECT 'contactDue' AS what, matter_id, due_on AS due, kind AS choice, NULL AS title FROM office_contacts_due() WHERE due_on <= $1::date + 7
			UNION ALL SELECT 'testPending', matter_id, collected_on, NULL, NULL FROM office_drug_test WHERE result = 'scheduled' AND collected_on <= $1::date AND removed_at IS NULL
			UNION ALL SELECT 'missedContact', matter_id, (happened_at AT TIME ZONE current_setting('office.zone'))::date, kind, NULL FROM office_visit WHERE result = 'missed' AND happened_at > $1::date - 7 AND removed_at IS NULL
			UNION ALL SELECT 'termEnds', matter_id, ends_on, program, NULL FROM office_term WHERE status = 'active' AND ends_on <= $1::date + 30 AND removed_at IS NULL
			UNION ALL SELECT 'reassess', matter_id, next_on, NULL, NULL FROM office_assessment a WHERE next_on <= $1::date + 14 AND removed_at IS NULL
				AND NOT EXISTS (SELECT 1 FROM office_assessment b WHERE b.matter_id = a.matter_id AND b.instrument = a.instrument AND b.assessed_on > a.assessed_on AND b.removed_at IS NULL)
			UNION ALL SELECT 'requirementDue', matter_id, due_on, NULL, requirement FROM office_requirement WHERE status = 'open' AND due_on <= $1::date + 7 AND removed_at IS NULL
			UNION ALL SELECT 'alertOpen', matter_id, (happened_at AT TIME ZONE current_setting('office.zone'))::date, kind, NULL FROM office_alert WHERE resolution = 'open' AND removed_at IS NULL
			UNION ALL SELECT 'violationOpen', matter_id, occurred_on, NULL, description FROM office_violation WHERE disposition = 'pending' AND removed_at IS NULL
			UNION ALL SELECT 'replyDue', matter_id, reply_due, NULL, jurisdiction FROM office_transfer WHERE status = 'requested' AND reply_due <= $1::date + 7 AND removed_at IS NULL
			UNION ALL SELECT 'reportDue', matter_id, due_on, kind, NULL FROM office_investigation WHERE status IN ('requested', 'working') AND due_on <= $1::date + 7 AND removed_at IS NULL
			UNION ALL SELECT 'consentEnds', matter_id, expires_on, NULL, NULL FROM office_consent WHERE revoked_on IS NULL AND expires_on BETWEEN $1::date AND $1::date + 14 AND removed_at IS NULL
			UNION ALL SELECT 'paymentDue', matter_id, due_on, NULL, description FROM office_obligation WHERE paid + waived < amount AND due_on < $1::date AND removed_at IS NULL
		) x JOIN office_matter m ON m.record_id = x.matter_id
		WHERE m.status <> 'closed' AND office_sees(m.record_id) AND EXISTS (SELECT 1 FROM office_assignment a WHERE a.matter_id = m.record_id AND a.member = office_user() AND a.to_on IS NULL AND a.removed_at IS NULL)
		ORDER BY x.due LIMIT 300`, s.today().String())
}

// ----------------------------------------------------- draws and rotation

// handleDraw picks people of a test group by chance, for a test today. The
// log keeps how many were in the group, so the draw can be shown to be fair.
func (s *Server) handleDraw(q *request) (any, error) {
	k := q.kindOf("drugTest")
	if k == nil {
		return nil, errMissing
	}
	if !q.me.may(k.Write) {
		return nil, errRole
	}
	var in struct {
		RequestID string `json:"requestId"`
		Group     string `json:"group"`
		Count     int    `json:"count"`
	}
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	if in.Group = strings.TrimSpace(in.Group); in.Group == "" {
		return nil, bad("required", "group")
	}
	if in.Count < 1 || in.Count > 500 {
		return nil, bad("invalid", "count")
	}
	done, _, _, err := q.once(in.RequestID, raw)
	if err != nil || done {
		return map[string]any{"drawn": []record{}}, err
	}
	pool, err := q.rows(`SELECT jsonb_build_object('record_id', record_id, 'number', number, 'title', title) FROM office_matter m
		WHERE lower(test_group) = lower($1) AND status = 'open' AND NOT in_custody AND removed_at IS NULL AND office_sees(record_id)
		AND NOT EXISTS (SELECT 1 FROM office_drug_test t WHERE t.matter_id = m.record_id AND t.collected_on = $2::date AND t.removed_at IS NULL) ORDER BY number`, in.Group, s.today().String())
	if err != nil {
		return nil, err
	}
	if len(pool) == 0 {
		return nil, bad("nobody", "group")
	}
	size := len(pool)
	for i := size - 1; i > 0; i-- { // a fair shuffle nobody can foresee
		n, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return nil, err
		}
		pool[i], pool[n.Int64()] = pool[n.Int64()], pool[i]
	}
	drawn := pool[:min(in.Count, size)]
	if err := q.log(act{action: "draw", kind: k.Name, requestID: in.RequestID, content: raw, before: record{"group": in.Group, "inGroup": size, "drawn": len(drawn)}}); err != nil {
		return nil, err
	}
	for _, m := range drawn {
		if _, _, err := s.create(q, k, str(m["recordId"]), map[string]any{"collectedOn": s.today().String(), "reason": "random"}, act{}); err != nil {
			return nil, err
		}
	}
	return map[string]any{"drawn": drawn, "inGroup": size}, nil
}

// handleAssign gives a case to the officer with the lightest caseload.
func (s *Server) handleAssign(q *request) (any, error) {
	if q.kindOf("term") == nil {
		return nil, errMissing
	}
	if !q.me.may(legal) {
		return nil, errRole
	}
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	var in struct {
		RequestID string `json:"requestId"`
		Role      string `json:"role"` // the member's role
	}
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	if in.Role != "officer" && in.Role != "caseManager" {
		return nil, bad("invalid", "role")
	}
	if err := q.matter(id); err != nil {
		return nil, err
	}
	done, _, _, err := q.once(in.RequestID, raw)
	if err != nil || done {
		return map[string]any{}, err
	}
	// Two at once would both see the same lightest caseload.
	if _, err := q.tx.Exec(q, `SELECT pg_advisory_xact_lock(hashtextextended('assign ' || $1, 0))`, q.me.OfficeID); err != nil {
		return nil, err
	}
	var member string
	err = q.scan(`SELECT o.user_id::text FROM office_member o LEFT JOIN office_assignment a ON a.member = o.user_id AND a.to_on IS NULL AND a.removed_at IS NULL
		LEFT JOIN office_matter m ON m.record_id = a.matter_id AND m.status IN ('intake', 'open', 'absconded')
		WHERE o.role = $2 AND o.active AND o.removed_at IS NULL AND NOT EXISTS (SELECT 1 FROM office_screen s WHERE s.matter_id = $1 AND s.member = o.user_id AND s.removed_at IS NULL)
			AND NOT EXISTS (SELECT 1 FROM office_assignment x WHERE x.matter_id = $1 AND x.member = o.user_id AND x.to_on IS NULL AND x.removed_at IS NULL)
		GROUP BY o.user_id ORDER BY COALESCE(sum(m.weight), 0), max(a.created_at) NULLS FIRST, o.user_id LIMIT 1`, &member, id, in.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, bad("nobody", "role")
	} else if err != nil {
		return nil, err
	}
	role := "lead"
	if has, err := q.exists(`SELECT 1 FROM office_assignment WHERE matter_id = $1 AND role = 'lead' AND to_on IS NULL AND removed_at IS NULL AND member <> $2`, id, member); err != nil {
		return nil, err
	} else if has {
		role = "second"
	}
	if _, _, err := s.create(q, q.kindOf("assignment"), id, map[string]any{"member": member, "role": role}, act{requestID: in.RequestID, content: raw}); err != nil {
		return nil, err
	}
	return map[string]any{"member": member, "role": role}, nil
}

// -------------------------------------------------------------- drafting

// reportFields are what a supervision office's template can use beside the
// matter and its people. What a treatment program said is left out unless
// the person consented to the court having it.
func (s *Server) reportFields(q *request, matter string, vals map[string]string) error {
	today := s.today().String()
	st, err := s.standing(q, matter)
	if err != nil {
		return err
	}
	p := st["phase"].(phaseNow)
	vals["phase"], vals["soberDays"], vals["owed"], vals["endsOn"] = p.Phase, strconv.Itoa(p.SoberDays), dollars(toText(st["owed"])), str(st["endsOn"])
	for name, sql := range map[string]string{
		"requirements": `SELECT requirement || ' (' || status || ')' FROM office_requirement WHERE matter_id = $1 AND removed_at IS NULL AND $2::date IS NOT NULL ORDER BY created_at`,
		"violations":   `SELECT occurred_on || ': ' || description || ' (' || status || ')' FROM office_violation WHERE matter_id = $1 AND removed_at IS NULL AND status <> 'unfounded' AND $2::date IS NOT NULL ORDER BY occurred_on`,
		"responses":    `SELECT given_on || ': ' || action || ' for ' || behavior FROM office_response WHERE matter_id = $1 AND removed_at IS NULL AND $2::date IS NOT NULL ORDER BY given_on`,
		"tests":        `SELECT result || ': ' || count(*) FROM office_drug_test WHERE matter_id = $1 AND removed_at IS NULL AND result <> 'scheduled' AND $2::date IS NOT NULL GROUP BY result ORDER BY result`,
		"contactsMade": `SELECT kind || ', ' || result || ': ' || count(*) FROM office_visit WHERE matter_id = $1 AND removed_at IS NULL AND $2::date IS NOT NULL GROUP BY kind, result ORDER BY kind, result`,
		"terms":        `SELECT program || ' from ' || starts_on || COALESCE(' to ' || ends_on, '') || ' (' || status || ')' FROM office_term WHERE matter_id = $1 AND removed_at IS NULL AND $2::date IS NOT NULL ORDER BY starts_on`,
		"programs": `SELECT service || ', ' || c.name || ': ' || r.status || ', attended ' || attended || ', missed ' || missed FROM office_referral r JOIN office_contact c ON c.record_id = r.provider
			WHERE r.matter_id = $1 AND r.removed_at IS NULL AND (r.service <> 'substanceUse' OR EXISTS (SELECT 1 FROM office_consent k WHERE k.matter_id = r.matter_id AND k.provider = r.provider AND k.recipient = 'court' AND k.removed_at IS NULL
				AND k.signed_on <= $2::date AND k.expires_on >= $2::date AND (k.revoked_on IS NULL OR k.revoked_on > $2::date))) ORDER BY r.referred_on`,
	} {
		rows, err := q.tx.Query(q, sql, matter, today)
		list, err := collect(rows, err, pgx.RowTo[string])
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		vals[name] = strings.Join(list, "\n")
	}
	return nil
}
