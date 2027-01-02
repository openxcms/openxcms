package bench

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"openxcms/internal/calendar"
	"openxcms/internal/forms"
	"openxcms/internal/ical"
)

func itoa(n int) string { return strconv.Itoa(n) }

func text(rec record, name string) string { s, _ := rec[name].(string); return s }

func number(rec record, name string) int {
	n, _ := rec[name].(json.Number)
	i, _ := n.Int64()
	return int(i)
}

func day(rec record, name string) *calendar.Date {
	d, err := calendar.ParseDate(text(rec, name))
	if err != nil {
		return nil
	}
	return &d
}

// rules are what a kind asks beyond its fields. cols holds what will be
// written, and old the record before, if there was one.
func (s *Server) rules(q *request, k *Kind, cols map[string]any, old record) error {
	now := func(col string) string { // the value after the change
		if v, ok := cols[col]; ok {
			t, _ := v.(string)
			return t
		}
		return text(old, camel(col))
	}
	switch k.Name {
	case "note":
		switch kind := now("kind"); {
		case kind == "note" && now("body") == "":
			return bad("required", "body")
		case kind != "note" && now("document") == "":
			return bad("required", "document")
		}
	case "work":
		if now("status") == "done" {
			if text(old, "status") != "done" {
				cols["done_on"] = q.today.String()
			}
		} else {
			cols["done_on"] = nil
		}
		if to := now("assigned_to"); to != "" && to != q.judge.ID {
			var ok bool
			err := q.tx.QueryRow(q, `SELECT EXISTS (SELECT 1 FROM judge_grant WHERE judge_id = judge_current() AND user_id = $1 AND (until_on IS NULL OR until_on >= judge_today()))`, to).Scan(&ok)
			if err != nil {
				return err
			}
			if !ok {
				return bad("notShared", "assignedTo")
			}
			// Work given to someone is work they can see.
			if private, _ := cols["private"].(bool); private || (cols["private"] == nil && old["private"] == true) {
				cols["private"] = false
			}
		}
	case "advisement":
		if t, d := now("taken_on"), now("decided_on"); d != "" && d < t {
			return bad("beforeStart", "decidedOn")
		} else if t > q.today.String() {
			return bad("notYet", "takenOn")
		}
	case "watch":
		if old == nil {
			last, _, err := s.cfg.Court.Docket(q.r, now("case_id"))
			if err != nil {
				return err
			}
			cols["seen_entry"] = last
		}
	case "block":
		if now("end_time") <= now("start_time") {
			return bad("beforeStart", "endTime")
		} else if u := now("until_on"); u != "" && u < now("starts_on") {
			return bad("beforeStart", "untilOn")
		}
	case "grant":
		if old == nil {
			people, err := s.cfg.Court.People(q)
			if err != nil {
				return err
			}
			if now("user_id") == q.judge.ID || !slices.ContainsFunc(people, func(p Person) bool { return p.ID == now("user_id") }) {
				return bad("invalid", "userId")
			}
		}
	case "draft":
		return s.draftRules(q, cols, old, now)
	}
	return nil
}

// draftRules: anyone the judge lets change things may prepare an order.
// Only the judge signs it or sends it back, and what was signed stays.
func (s *Server) draftRules(q *request, cols map[string]any, old record, now func(string) string) error {
	status := now("status")
	if text(old, "status") == "signed" {
		return bad("signed", "")
	}
	if !q.own && (status == "returned" && text(old, "status") != "returned" || status == "signed") {
		return errJudge
	}
	if status == "returned" && now("reason") == "" {
		return bad("required", "reason")
	}
	if status == "signed" && now("command_id") == "" {
		return bad("required", "commandId")
	}
	sub, p, err := s.order(now("packet"), answersOf(cols, old))
	if err != nil {
		return err
	}
	if stamp := now("stamp"); stamp != "" && !slices.Contains(p.Order.Stamps, stamp) {
		return bad("invalid", "stamp")
	}
	if status == "ready" {
		if len(p.Order.Stamps) > 0 && now("stamp") == "" {
			return bad("incomplete", "stamp")
		}
		if _, errs := s.cfg.Forms.Check(sub); len(errs) > 0 {
			return bad("incomplete", "forms")
		}
	}
	return nil
}

// answersOf is a draft's answers after a change, as JSON.
func answersOf(cols map[string]any, old record) []byte {
	if v, ok := cols["forms"].(string); ok {
		return []byte(v)
	}
	b, _ := json.Marshal(old["forms"])
	return b
}

// order reads a draft's answers as a submission of its order packet.
func (s *Server) order(packet string, answers []byte) (forms.Submission, *forms.Packet, error) {
	sub := forms.Submission{Packet: packet}
	if s.cfg.Forms == nil {
		return sub, nil, errMissing
	}
	p, ok := s.cfg.Forms.Packet(packet)
	if !ok || p.Order == nil {
		return sub, nil, bad("invalid", "packet")
	}
	if json.Unmarshal(answers, &sub.Forms) != nil || len(sub.Forms) == 0 || sub.Forms[0].Code != p.Forms[0].Form || s.cfg.Forms.Forms[sub.Forms[0].Code] == nil {
		return sub, nil, bad("invalid", "forms")
	}
	return sub, p, nil
}

// handlePreview draws a prepared order as it would read, unsigned.
func (s *Server) handlePreview(q *request) (any, error) {
	rec, err := q.one(kindOf("draft"), q.r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if err := s.sees(q, text(rec, "caseId")); err != nil {
		return nil, err
	}
	sub, _, err := s.order(text(rec, "packet"), answersOf(nil, rec))
	if err != nil {
		return nil, err
	}
	svg, _, err := forms.NewCompleted(s.cfg.Forms.Forms[sub.Forms[0].Code], sub.Forms[0].Values, "Not signed").Render(s.cfg.Forms, nil)
	if err != nil {
		return nil, bad("invalid", "forms")
	}
	return file{"", "image/svg+xml; charset=utf-8", []byte(svg)}, nil
}

// handleBench is what the page needs to open a bench.
func (s *Server) handleBench(q *request) (any, error) {
	out := map[string]any{"me": q.me, "judge": q.judge, "own": q.own, "mayChange": q.write, "today": q.today, "zone": q.zone.String()}
	kinds := []*Kind{}
	for _, k := range Kinds {
		if k.Share != never || q.own {
			kinds = append(kinds, k)
		}
	}
	out["kinds"] = kinds
	for name, key := range map[string]string{"folder": "folders", "phrase": "phrases", "link": "links", "recusal": "recusals", "block": "blocks"} {
		if kindOf(name).Share == never && !q.own {
			continue
		}
		list, err := s.list(q, kindOf(name))
		if err != nil {
			return nil, err
		}
		out[key] = list
	}
	people, err := s.cfg.Court.People(q)
	if err != nil {
		return nil, err
	}
	out["people"] = people
	if q.own {
		if out["grants"], err = s.list(q, kindOf("grant")); err != nil {
			return nil, err
		}
	}
	prefs, err := q.rows(`SELECT body FROM judge_pref WHERE judge_id = judge_current() AND user_id = judge_user()`)
	if err != nil {
		return nil, err
	}
	out["preferences"] = record{}
	if len(prefs) > 0 {
		out["preferences"] = prefs[0]
	}
	type packet struct {
		Code   string   `json:"code"`
		Title  string   `json:"title"`
		Stamps []string `json:"stamps,omitempty"`
	}
	orders := []packet{}
	if s.cfg.Forms != nil {
		for _, p := range s.cfg.Forms.Packets {
			if p.Order != nil {
				orders = append(orders, packet{p.Code, p.Title, p.Order.Stamps})
			}
		}
	}
	out["orders"] = orders
	return out, nil
}

// preference keeps the display settings to known ones.
var preferences = map[string][]string{
	"density": {"comfortable", "compact"}, "text": {"normal", "large", "larger"}, "order": {"newest", "oldest", "title"},
	"count": {"10", "25", "50", "all"}, "panes": {"1", "2", "3"}, "preload": {"none", "newest", "orders"}, "hearings": {"mine", "all"}, "show": {"all", "here", "unheard"},
}

func (s *Server) handlePreferences(q *request) (any, error) {
	var in map[string]string
	if err := q.body(&in); err != nil {
		return nil, err
	}
	for k, v := range in {
		if !slices.Contains(preferences[k], v) {
			return nil, bad("invalid", k)
		}
	}
	_, err := q.tx.Exec(q, `INSERT INTO judge_pref (body) VALUES ($1) ON CONFLICT (judge_id, user_id) DO UPDATE SET body = EXCLUDED.body, updated_at = now()`, in)
	return in, err
}

// ---------------------------------------------------------------- the day

func (q *request) date(name string, otherwise calendar.Date) (calendar.Date, error) {
	v := q.r.URL.Query().Get(name)
	if v == "" {
		return otherwise, nil
	}
	d, err := calendar.ParseDate(v)
	if err != nil {
		return d, bad("invalid", name)
	}
	return d, nil
}

// handleDay is a day's calendar in order, with line numbers that do not
// change when the page hides a line, the marks on each line, and the
// judge's own blocks of time with the hearings that fall in each.
func (s *Server) handleDay(q *request) (any, error) {
	on, err := q.date("date", q.today)
	if err != nil {
		return nil, err
	}
	all, err := s.cfg.Court.Hearings(q.r, on, on.AddDays(1))
	if err != nil {
		return nil, err
	}
	marks, err := q.rows(`SELECT to_jsonb(t) FROM judge_mark t WHERE judge_id = judge_current() AND hearing_id = ANY($1)`, hearingIDs(all))
	if err != nil {
		return nil, err
	}
	by := map[string]record{}
	for _, m := range marks {
		by[text(m, "hearingId")] = m
	}
	type lineOf struct {
		Line int `json:"line"`
		Hearing
		Mine      bool   `json:"mine"`
		CheckedIn bool   `json:"checkedIn"`
		Heard     bool   `json:"heard"`
		ShortNote string `json:"shortNote"`
	}
	lines := []lineOf{}
	mine := 0
	for _, h := range all {
		l := lineOf{Hearing: h, Mine: h.Officer == q.judge.Name}
		if l.Mine {
			mine++
		}
		if m := by[h.ID]; m != nil {
			l.CheckedIn, _ = m["checkedIn"].(bool)
			l.Heard, _ = m["heard"].(bool)
			l.ShortNote = text(m, "shortNote")
		}
		lines = append(lines, l)
	}
	// The judge's own hearings are numbered first, so their numbers are the
	// same whether or not the page shows everyone's.
	slices.SortStableFunc(lines, func(a, b lineOf) int {
		if a.Mine != b.Mine {
			if a.Mine {
				return -1
			}
			return 1
		}
		return a.Start.Compare(b.Start)
	})
	for i := range lines {
		lines[i].Line = i + 1
	}
	blocks, err := s.list(q, kindOf("block"))
	if err != nil {
		return nil, err
	}
	today := []record{}
	for _, b := range blocks {
		if !Occurs(*day(b, "startsOn"), on, text(b, "repeats"), day(b, "untilOn")) {
			continue
		}
		n := 0
		for _, l := range lines {
			if at := clock(l.Start.In(q.zone)); l.Mine && at >= text(b, "startTime") && at < text(b, "endTime") {
				n++
			}
		}
		b["booked"] = n
		_, limited := b["capacity"]
		b["over"] = limited && n > number(b, "capacity")
		today = append(today, b)
	}
	return map[string]any{"date": on, "today": q.today, "lines": lines, "mine": mine, "blocks": today}, nil
}

func hearingIDs(list []Hearing) []string {
	out := make([]string, len(list))
	for i, h := range list {
		out[i] = h.ID
	}
	return out
}

// handleMark sets one line's marks. They are the bench's working notes for
// the day; what happened at the hearing is recorded in the court record.
func (s *Server) handleMark(q *request) (any, error) {
	if !q.write {
		return nil, errReading
	}
	var in struct {
		CaseID    string `json:"caseId"`
		CheckedIn bool   `json:"checkedIn"`
		Heard     bool   `json:"heard"`
		ShortNote string `json:"shortNote"`
	}
	if err := q.body(&in); err != nil {
		return nil, err
	}
	hearing := q.r.PathValue("hearing")
	in.ShortNote = strings.TrimSpace(in.ShortNote)
	if !reCase.MatchString(hearing) {
		return nil, errMissing
	}
	if utf8.RuneCountInString(in.ShortNote) > 200 {
		return nil, bad("invalid", "shortNote")
	}
	if err := s.sees(q, in.CaseID); err != nil {
		return nil, err
	}
	_, err := q.tx.Exec(q, `INSERT INTO judge_mark (record_id, private, request_id, case_id, hearing_id, checked_in, heard, short_note)
		VALUES (gen_random_uuid(), false, gen_random_uuid()::text, $1, $2, $3, $4, $5)
		ON CONFLICT (judge_id, hearing_id) DO UPDATE SET checked_in = EXCLUDED.checked_in, heard = EXCLUDED.heard, short_note = EXCLUDED.short_note,
			updated_by = judge_user(), updated_at = now(), revision = judge_mark.revision + 1`, in.CaseID, hearing, in.CheckedIn, in.Heard, in.ShortNote)
	return in, err
}

// handleICS is the judge's hearings and blocks for the next 60 days. It
// names cases by number only: the file leaves the court's system.
func (s *Server) handleICS(q *request) (any, error) {
	to := q.today.AddDays(60)
	all, err := s.cfg.Court.Hearings(q.r, q.today, to)
	if err != nil {
		return nil, err
	}
	out := []ical.Event{}
	for _, h := range all {
		if h.Officer == q.judge.Name && h.Status != "vacated" && h.Status != "continued" {
			out = append(out, ical.Event{ID: h.ID, Title: h.Number + " " + h.Type, Location: h.Courtroom, Starts: &h.Start})
		}
	}
	blocks, err := s.list(q, kindOf("block"))
	if err != nil {
		return nil, err
	}
	for _, b := range blocks {
		for d := q.today; d.Before(to); d = d.AddDays(1) {
			if !Occurs(*day(b, "startsOn"), d, text(b, "repeats"), day(b, "untilOn")) {
				continue
			}
			from, err1 := time.ParseInLocation("2006-01-02 15:04", d.String()+" "+text(b, "startTime"), q.zone)
			end, err2 := time.ParseInLocation("2006-01-02 15:04", d.String()+" "+text(b, "endTime"), q.zone)
			if errors.Join(err1, err2) == nil {
				out = append(out, ical.Event{ID: text(b, "recordId") + "-" + d.String(), Title: text(b, "title"), Starts: &from, Ends: &end})
			}
		}
	}
	return file{"bench.ics", "text/calendar; charset=utf-8", ical.File("Judges' bench", out, q.now)}, nil
}

// ---------------------------------------------------------------- the desk

// handleDesk is what waits for the judge: work, orders to sign, matters
// under advisement, and what is new in the cases they watch.
func (s *Server) handleDesk(q *request) (any, error) {
	work, err := q.rows(`SELECT to_jsonb(t) FROM judge_work t WHERE judge_id = judge_current() AND (status = 'open' OR done_on > judge_today() - 7)
		ORDER BY status DESC, COALESCE(paused_until > judge_today(), false), due_on NULLS LAST, array_position(ARRAY['urgent','high','normal','low'], priority), created_at LIMIT 500`)
	if err != nil {
		return nil, err
	}
	for _, w := range work {
		d := day(w, "dueOn")
		w["overdue"] = d != nil && d.Before(q.today) && w["status"] == "open"
		p := day(w, "pausedUntil")
		w["paused"] = p != nil && p.After(q.today)
	}
	drafts, err := q.rows(`SELECT to_jsonb(t) FROM judge_draft t WHERE judge_id = judge_current() AND (status <> 'signed' OR updated_at > now() - interval '7 days') ORDER BY created_at LIMIT 500`)
	if err != nil {
		return nil, err
	}
	matters, err := q.rows(`SELECT to_jsonb(t) FROM judge_advisement t WHERE judge_id = judge_current() AND decided_on IS NULL ORDER BY taken_on + days LIMIT 500`)
	if err != nil {
		return nil, err
	}
	q.age(matters)
	watched, err := s.list(q, kindOf("watch"))
	if err != nil {
		return nil, err
	}
	hidden, err := s.onCases(q, &work, &drafts, &matters, &watched)
	if err != nil {
		return nil, err
	}
	for _, w := range watched {
		last, entered, err := s.cfg.Court.Docket(q.r, text(w, "caseId"))
		if err != nil {
			return nil, err
		}
		w["lastEntry"], w["lastEntered"], w["new"] = last, entered, max(0, last-number(w, "seenEntry"))
	}
	return map[string]any{"work": work, "drafts": drafts, "advisement": matters, "watch": watched, "hidden": hidden}, nil
}

// age adds how long each matter has waited, and when its time is up. The
// days run from submission, whether or not briefs are still due.
func (q *request) age(list []record) {
	for _, m := range list {
		taken := *day(m, "takenOn")
		until := q.today
		if d := day(m, "decidedOn"); d != nil {
			until = *d
		}
		due := taken.AddDays(number(m, "days"))
		m["waited"], m["dueOn"], m["overdue"] = taken.DaysUntil(until), due, until.After(due)
	}
}

// handleAdvisement is the log of matters under advisement, with the monthly
// report some courts require: what had waited past its time when the month
// ended, or today for this month. With nothing to report, the report says so.
func (s *Server) handleAdvisement(q *request) (any, error) {
	all, err := s.list(q, kindOf("advisement"))
	if err != nil {
		return nil, err
	}
	hidden, err := s.onCases(q, &all)
	if err != nil {
		return nil, err
	}
	q.age(all)
	month := q.r.URL.Query().Get("month")
	if month == "" {
		month = q.today.String()[:7]
	}
	first, err := calendar.ParseDate(month + "-01")
	if err != nil {
		return nil, bad("invalid", "month")
	}
	end := first.AddMonths(1).AddDays(-1)
	if end.After(q.today) {
		end = q.today
	}
	report, sum, decided, oldest := []record{}, 0, 0, 0
	for _, m := range all {
		taken, d := *day(m, "takenOn"), day(m, "decidedOn")
		if d != nil {
			decided++
			sum += whole(m["waited"])
		} else {
			oldest = max(oldest, whole(m["waited"]))
		}
		if waited := taken.DaysUntil(end); waited > number(m, "days") && (d == nil || d.After(end)) {
			r := record{"waitedThen": waited}
			for k, v := range m {
				r[k] = v
			}
			report = append(report, r)
		}
	}
	stats := map[string]any{"open": len(all) - decided, "decided": decided, "oldest": oldest}
	if decided > 0 {
		stats["averageDays"] = (sum + decided/2) / decided
	}
	return map[string]any{"matters": all, "hidden": hidden, "month": month, "asOf": end, "report": report, "stats": stats}, nil
}

func whole(v any) int { n, _ := v.(int); return n }

// handleCase is everything on the bench about one case. The page reads the
// case itself from the court's API.
func (s *Server) handleCase(q *request) (any, error) {
	id := q.r.PathValue("case")
	if err := s.sees(q, id); err != nil {
		return nil, err
	}
	out := map[string]any{}
	for name, key := range map[string]string{"note": "notes", "work": "work", "advisement": "advisement", "folderItem": "folderItems", "draft": "drafts", "watch": "watch"} {
		k := kindOf(name)
		if k.Share == never && !q.own {
			continue
		}
		list, err := q.rows(`SELECT to_jsonb(t) FROM `+k.Table+` t WHERE judge_id = judge_current() AND case_id = $1 ORDER BY `+k.Sort+` LIMIT 1000`, id)
		if err != nil {
			return nil, err
		}
		if name == "advisement" {
			q.age(list)
		}
		out[key] = list
	}
	return out, nil
}

// handleSearch finds words in the bench's own notes, work, and matters.
func (s *Server) handleSearch(q *request) (any, error) {
	words := strings.TrimSpace(q.r.URL.Query().Get("q"))
	if words == "" || utf8.RuneCountInString(words) > 200 {
		return nil, bad("required", "q")
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(words) + "%"
	out := []record{}
	for _, x := range [][2]string{{"note", "concat_ws(' ', body, document_title)"}, {"work", "concat_ws(' ', title, detail)"}, {"advisement", "concat_ws(' ', matter, waiting_for, reason, decision)"}, {"draft", "title"}} {
		k := kindOf(x[0])
		list, err := q.rows(`SELECT to_jsonb(t) || jsonb_build_object('record_kind', '`+k.Name+`') FROM `+k.Table+` t WHERE judge_id = judge_current() AND `+x[1]+` ILIKE $1 ORDER BY created_at DESC LIMIT 100`, like)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	hidden, err := s.onCases(q, &out)
	return map[string]any{"records": out, "hidden": hidden}, err
}

// ---------------------------------------------------------------- the judge's papers

// handleExport gives the judge a copy of everything on the bench.
func (s *Server) handleExport(q *request) (any, error) {
	if !q.own {
		return nil, errJudge
	}
	out := map[string]any{"judge": q.judge.Name, "exportedAt": q.now.UTC().Format(time.RFC3339)}
	hidden := 0
	for _, k := range Kinds {
		list, err := s.everything(q, k)
		if err != nil {
			return nil, err
		}
		n, err := s.onCases(q, &list)
		if err != nil {
			return nil, err
		}
		hidden += n
		out[k.Name] = list
	}
	out["notShown"] = hidden // on cases the judge may no longer see
	b, err := json.MarshalIndent(out, "", "  ")
	return file{"bench.json", "application/json", b}, err
}

// everything is every record of a kind, however many.
func (s *Server) everything(q *request, k *Kind) ([]record, error) {
	return q.rows(`SELECT to_jsonb(t) FROM ` + k.Table + ` t WHERE judge_id = judge_current() ORDER BY ` + k.Sort)
}

// handleErase deletes the whole bench, for the judge alone.
func (s *Server) handleErase(q *request) (any, error) {
	if !q.own {
		return nil, errJudge
	}
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := q.body(&in); err != nil {
		return nil, err
	}
	if in.Confirm != "ERASE" {
		return nil, problem{http.StatusUnprocessableEntity, "required", "confirm"}
	}
	var n int64
	err := q.tx.QueryRow(q, `SELECT judge_erase()`).Scan(&n)
	return map[string]int64{"erased": n}, err
}
