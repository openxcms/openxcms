package office

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// courtHead is what the court says about a linked case, to this person,
// now. It is never stored.
type courtHead struct {
	CaseID  string `json:"caseId"`
	Number  string `json:"caseNumber"`
	Caption string `json:"caption"`
	State   string `json:"state"`
	Level   string `json:"disclosure"`
}

// courtCases are the cases the person appears in. A sealed case has no
// caption here; opening it is a read the court audits.
func (s *Server) courtCases(ctx context.Context, user string) (map[string]*courtHead, error) {
	rows, err := s.cfg.Reader.External.Pool.Query(ctx, `SELECT case_id::text, case_number, caption, state, disclosure FROM external_cases($1::uuid)`, user)
	list, err := collect(rows, err, func(row pgx.CollectableRow) (*courtHead, error) {
		c := new(courtHead)
		return c, row.Scan(&c.CaseID, &c.Number, &c.Caption, &c.State, &c.Level)
	})
	out := map[string]*courtHead{}
	for _, c := range list {
		out[c.CaseID] = c
	}
	return out, err
}

func (s *Server) courtCase(q *request, id string) (*courtHead, error) {
	all, err := s.courtCases(q, q.me.UserID)
	return all[id], err
}

// handleOffice is what the page needs to start: who is asking, the
// office's people and setup, and the kinds of record with their fields.
func (s *Server) handleOffice(q *request) (any, error) {
	var kinds []map[string]any
	for _, k := range q.kinds() {
		if q.me.may(k.Read) {
			kinds = append(kinds, map[string]any{"name": k.Name, "matter": k.Matter, "fields": k.Fields, "list": k.List, "write": q.me.may(k.Write)})
		}
	}
	out := map[string]any{"me": q.me, "zone": s.zone().String(), "custody": custody.Fields, "kinds": kinds, "today": s.today().String(), "maxFile": MaxFile, "uploads": !s.cfg.NoUploads, "approves": q.me.may(attorneys)}
	for name, kind := range map[string]string{"members": "member", "templates": "template", "offenses": "offense", "statisticFields": "statisticField", "instruments": "instrument", "phaseRules": "phaseRule"} {
		k := q.kindOf(kind)
		if k == nil { // not a kind of this type of office
			out[name] = []record{}
			continue
		}
		list, err := q.rows(`SELECT to_jsonb(t) FROM ` + k.Table + ` t WHERE removed_at IS NULL ORDER BY ` + k.Sort)
		if err != nil {
			return nil, err
		}
		for _, i := range list {
			if name == "instruments" {
				i["items"], _ = questions(str(i["questions"])) // checked when it was saved
			}
		}
		out[name] = list
	}
	return out, nil
}

// matterSQL lists matters the person may see, each with its lead, its open
// work, and whether they have marked it.
const matterSQL = `SELECT to_jsonb(m) || jsonb_build_object(
		'lead', (SELECT member FROM office_assignment a WHERE a.matter_id = m.record_id AND a.role = 'lead' AND a.to_on IS NULL AND a.removed_at IS NULL ORDER BY from_on LIMIT 1),
		'mine', EXISTS (SELECT 1 FROM office_assignment a WHERE a.matter_id = m.record_id AND a.member = office_user() AND a.to_on IS NULL AND a.removed_at IS NULL),
		'marked', EXISTS (SELECT 1 FROM office_note n WHERE n.about = 'matter' AND n.row_id = m.record_id AND n.kind = 'bookmark' AND n.created_by = office_user()),
		'contact_due', (SELECT min(c.due_on) FROM office_contacts_due() c WHERE c.matter_id = m.record_id),
		'next_due', (SELECT min(due_on) FROM office_deadline d WHERE d.matter_id = m.record_id AND d.status = 'open' AND d.removed_at IS NULL))
	FROM office_matter m WHERE m.removed_at IS NULL AND office_sees(m.record_id)`

func (s *Server) handleMatters(q *request) (any, error) {
	v := q.r.URL.Query()
	args := []any{}
	where := ""
	add := func(cond string, arg any) {
		args = append(args, arg)
		where += " AND " + strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args)))
	}
	for _, name := range []string{"status", "stage", "practice", "side", "priority", "unit", "level"} {
		if x := v.Get(name); x != "" {
			add("m."+name+" = ?", x)
		}
	}
	if x := v.Get("member"); x != "" {
		add("EXISTS (SELECT 1 FROM office_assignment a WHERE a.matter_id = m.record_id AND a.member::text = ? AND a.to_on IS NULL AND a.removed_at IS NULL)", x)
	}
	if v.Get("marked") != "" {
		where += " AND EXISTS (SELECT 1 FROM office_note n WHERE n.about = 'matter' AND n.row_id = m.record_id AND n.kind = 'bookmark' AND n.created_by = office_user())"
	}
	if x := strings.TrimSpace(v.Get("q")); x != "" {
		add("(m.title ILIKE ? OR m.number ILIKE ? OR m.other_numbers ILIKE ?)", like(x))
	}
	// ponytail: 500 at a time with no paging; the filters narrow it. Add
	// keyset paging when an office lists more open matters than that.
	out, err := q.rows(matterSQL+where+` ORDER BY m.`+strings.ReplaceAll(q.kindOf("matter").Sort, ", ", ", m.")+` LIMIT 501`, args...)
	if err != nil {
		return nil, err
	}
	more := len(out) > 500
	if more {
		out = out[:500]
	}
	court, err := s.courtCases(q, q.me.UserID)
	if err != nil {
		return nil, err
	}
	for _, m := range out {
		if c := court[str(m["courtCaseId"])]; c != nil {
			m["courtNumber"] = c.Number
		}
	}
	return map[string]any{"matters": out, "more": more}, nil
}

func like(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
}

// handleMatter is a whole matter: its records by kind, the people in it,
// its notes, and the court case if the person may see it.
func (s *Server) handleMatter(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	out, err := s.matterView(q, id)
	if err != nil {
		return nil, err
	}
	// Someone outside the team who opens a matter is noted, once a day.
	if m := out["matter"].(record); m["mine"] != true {
		if seen, err := q.exists(`SELECT 1 FROM office_activity WHERE matter_id = $1 AND user_id = $2 AND action = 'open' AND at > now() - interval '1 day'`, id, q.me.UserID); err != nil {
			return nil, err
		} else if !seen {
			if err := q.log(act{action: "open", kind: "matter", id: id, matter: id}); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func (s *Server) matterView(q *request, id string) (record, error) {
	m, err := q.row(matterSQL+` AND m.record_id = $1`, id)
	if err != nil {
		return nil, err
	}
	out := record{"matter": m}
	records := map[string][]record{}
	contacts := map[string]bool{}
	for _, k := range q.kinds() {
		if !k.Matter || !q.me.may(k.Read) {
			continue
		}
		list, err := q.rows(`SELECT to_jsonb(t) FROM `+k.Table+` t WHERE matter_id = $1 AND removed_at IS NULL ORDER BY `+k.Sort, id)
		if err != nil {
			return nil, err
		}
		records[k.Name] = list
		for _, r := range list {
			for _, f := range k.Fields {
				if f.Type == "contact" && r[f.Name] != nil {
					contacts[str(r[f.Name])] = true
				}
			}
		}
	}
	out["records"] = records
	ids := make([]string, 0, len(contacts))
	for c := range contacts {
		ids = append(ids, c)
	}
	people, err := q.rows(`SELECT to_jsonb(t) FROM office_contact t WHERE record_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, err
	}
	for i := range people {
		people[i] = q.shown(q.kindOf("contact"), people[i])
	}
	out["contacts"] = people
	if out["files"], err = q.rows(`SELECT to_jsonb(v) - 'storage_ref' FROM office_document_version v JOIN office_document d ON d.record_id = v.document WHERE d.matter_id = $1 AND d.removed_at IS NULL ORDER BY v.document, v.version DESC`, id); err != nil {
		return nil, err
	}
	if out["custody"], err = q.rows(`SELECT to_jsonb(c) FROM office_custody c JOIN office_evidence e ON e.record_id = c.evidence WHERE e.matter_id = $1 AND e.removed_at IS NULL ORDER BY c.happened_at, c.custody_id`, id); err != nil {
		return nil, err
	}
	if out["notes"], err = q.notes("matter", id); err != nil {
		return nil, err
	}
	if q.me.Type == Supervision && q.me.may(caseworkers) {
		if out["standing"], err = s.standing(q, id); err != nil {
			return nil, err
		}
	}
	if out["related"], err = q.rows(`SELECT jsonb_build_object('record_id', m.record_id, 'number', m.number, 'title', m.title) FROM office_matter m
		WHERE office_sees(m.record_id) AND (EXISTS (SELECT 1 FROM office_related r WHERE r.matter_id = $1 AND r.other_matter = m.record_id AND r.removed_at IS NULL)
		OR EXISTS (SELECT 1 FROM office_related r WHERE r.other_matter = $1 AND r.matter_id = m.record_id AND r.removed_at IS NULL)) ORDER BY m.number`, id); err != nil {
		return nil, err
	}
	if c := str(m["courtCaseId"]); c != "" {
		head, err := s.courtCase(q, c)
		if err != nil {
			return nil, err
		}
		if head == nil { // linked, but not a case this person may see now
			out["court"] = map[string]any{"visible": false}
		} else {
			out["court"] = map[string]any{"visible": true, "case": head}
		}
	}
	return out, nil
}

func (s *Server) handleActivity(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	if err := q.matter(id); err != nil {
		return nil, err
	}
	// The log keeps replaced values, so it shows only kinds the person reads.
	var hidden []string
	for _, k := range q.kinds() {
		if !q.me.may(k.Read) {
			hidden = append(hidden, k.Name)
		}
	}
	out, err := q.rows(`SELECT to_jsonb(a) - 'digest' - 'request_id' FROM office_activity a WHERE matter_id = $1 AND NOT kind = ANY($2::text[]) ORDER BY activity_id DESC LIMIT 500`, id, append(hidden, ""))
	for _, a := range out {
		if b, ok := a["before"].(map[string]any); ok && q.kindOf(str(a["kind"])) != nil {
			a["before"] = q.shown(q.kindOf(str(a["kind"])), b)
		}
	}
	return map[string]any{"activity": out}, err
}

// handleExport is everything about a matter in one JSON file.
func (s *Server) handleExport(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	out, err := s.matterView(q, id)
	if err != nil {
		return nil, err
	}
	delete(out, "court") // the court's, not the office's
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return file{"matter-" + str(out["matter"].(record)["number"]) + ".json", "application/json", data}, q.log(act{action: "export", kind: "matter", id: id, matter: id})
}

func (s *Server) handleContacts(q *request) (any, error) {
	x := strings.TrimSpace(q.r.URL.Query().Get("q"))
	hide := ""
	if !q.me.may(victims) {
		hide = " AND NOT protected"
	}
	out, err := q.rows(`SELECT to_jsonb(t) FROM office_contact t WHERE removed_at IS NULL AND ($1 = '%%' OR name ILIKE $1 OR aliases ILIKE $1 OR organization ILIKE $1 OR email ILIKE $1 OR phone ILIKE $1 OR identifier ILIKE $1)`+
		hide+` ORDER BY lower(name) LIMIT 200`, like(x))
	for i := range out {
		out[i] = q.shown(q.kindOf("contact"), out[i])
	}
	return map[string]any{"contacts": out}, err
}

// handleContact is a person with every matter they are in that the
// signed-in person may see.
func (s *Server) handleContact(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	c, err := q.get(q.kindOf("contact"), id)
	if err != nil {
		return nil, err
	}
	matters, err := q.rows(`SELECT jsonb_build_object('record_id', m.record_id, 'number', m.number, 'title', m.title, 'status', m.status, 'role', p.role)
		FROM office_participant p JOIN office_matter m ON m.record_id = p.matter_id
		WHERE p.contact = $1 AND p.removed_at IS NULL AND office_sees(m.record_id) ORDER BY m.number DESC`, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"contact": c, "matters": matters}
	if c["masked"] != true {
		if out["notes"], err = q.notes("contact", id); err != nil {
			return nil, err
		}
		charges, err := q.rows(`SELECT to_jsonb(t) FROM office_charge t WHERE defendant = $1 AND removed_at IS NULL AND office_sees(matter_id) ORDER BY incident_on DESC NULLS LAST`, id)
		if err != nil {
			return nil, err
		}
		out["charges"] = charges
		// How their details read before: who changed them, and when.
		if out["history"], err = q.rows(`SELECT to_jsonb(a) - 'digest' - 'request_id' FROM office_activity a WHERE record_id = $1 AND kind = 'contact' ORDER BY activity_id DESC LIMIT 100`, id); err != nil {
			return nil, err
		}
		for _, h := range out["history"].([]record) {
			if b, ok := h["before"].(map[string]any); ok {
				h["before"] = q.shown(q.kindOf("contact"), b)
			}
		}
	}
	return out, nil
}

// -------------------------------------------------------------- conflicts

// found is a person the office already knows by a searched name.
type found struct {
	Name    string `json:"name"`
	Matched string `json:"matched"`
	// How: same, alias, or close.
	How        string     `json:"how"`
	ContactID  string     `json:"contactId"`
	Barred     bool       `json:"doNotRepresent"`
	Protected  bool       `json:"protected"` // Matched is then their pseudonym
	Matters    []inMatter `json:"matters"`
	Restricted int        `json:"restricted"` // matters the searcher may not see: only how many
}

type inMatter struct {
	ID     string `json:"id"`
	Number string `json:"number"`
	Title  string `json:"title"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// near is whether two words differ by one slip: a letter added, dropped,
// changed, or swapped with its neighbor.
func near(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(y)-len(x) > 1 || len(x) < 4 {
		return string(x) == string(y)
	}
	i := 0
	for i < len(x) && x[i] == y[i] {
		i++
	}
	if len(x) < len(y) {
		return string(x[i:]) == string(y[i+1:])
	}
	return i == len(x) || string(x[i+1:]) == string(y[i+1:]) ||
		(i+1 < len(x) && x[i] == y[i+1] && x[i+1] == y[i] && string(x[i+2:]) == string(y[i+2:]))
}

// matchName compares names whatever their order, punctuation, and case:
// "Okafor, Rosa" is "Rosa Okafor". Every word of the shorter name must be
// in the longer one, so a middle name does not hide a match.
func matchName(searched, known string) string {
	a, b := words(searched), words(known)
	if len(a) == 0 || len(b) == 0 {
		return ""
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) == 1 && len(b) > 1 {
		return "" // one name alone matches half the office
	}
	used := make([]bool, len(b))
	exact := len(a) == len(b)
	for _, w := range a {
		hit := -1
		for i, x := range b {
			if !used[i] && w == x {
				hit = i
				break
			}
		}
		if hit < 0 {
			exact = false
			for i, x := range b {
				if !used[i] && near(w, x) {
					hit = i
					break
				}
			}
		}
		if hit < 0 {
			return ""
		}
		used[hit] = true
	}
	if exact {
		return "same"
	}
	return "close"
}

// conflicts finds everyone the office knows by these names, in matters
// other than the one named.
// ponytail: reads every contact on each search. Fine to tens of thousands;
// past that, keep a table of name words and look only at rows sharing one.
func (q *request) conflicts(names []string, matter string) ([]found, error) {
	rows, err := q.tx.Query(q, `SELECT record_id::text, name, COALESCE(aliases, ''), do_not_represent, protected, COALESCE(pseudonym, '') FROM office_contact WHERE removed_at IS NULL`)
	if err != nil {
		return nil, err
	}
	var out []found
	ids := map[string]int{}
	for rows.Next() {
		var id, name, aliases, pseudonym string
		var barred, protected bool
		if err := rows.Scan(&id, &name, &aliases, &barred, &protected, &pseudonym); err != nil {
			rows.Close()
			return nil, err
		}
		for _, n := range names {
			how := matchName(n, name)
			if how != "same" {
				for _, a := range splitList(aliases) {
					if matchName(n, a) != "" {
						how = "alias"
					}
				}
			}
			if how == "" {
				continue
			}
			if protected {
				if name = pseudonym; name == "" {
					name = "Protected person"
				}
			}
			ids[id] = len(out)
			out = append(out, found{Name: n, Matched: name, How: how, ContactID: id, Barred: barred, Protected: protected, Matters: []inMatter{}})
			break
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	rows, err = q.tx.Query(q, `SELECT p.contact::text, m.record_id::text, m.number, m.title, p.role, m.status, office_sees(m.record_id)
		FROM office_participant p JOIN office_matter m ON m.record_id = p.matter_id
		WHERE p.contact = ANY($1::uuid[]) AND p.removed_at IS NULL AND m.removed_at IS NULL AND m.record_id::text <> $2 ORDER BY m.number`, list, matter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		var m inMatter
		var sees bool
		if err := rows.Scan(&c, &m.ID, &m.Number, &m.Title, &m.Role, &m.Status, &sees); err != nil {
			return nil, err
		}
		f := &out[ids[c]]
		if sees {
			f.Matters = append(f.Matters, m)
		} else {
			f.Restricted++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Someone the office knows but has no other matter for, and may act
	// for, is no conflict.
	kept := []found{}
	for _, f := range out {
		if len(f.Matters) > 0 || f.Restricted > 0 || f.Barred {
			kept = append(kept, f)
		}
	}
	return kept, nil
}

func (q *request) keepConflict(names []string, list []found, matter string, a act) error {
	vals := record{"names": names, "found": list, "decision": "undecided"}
	if matter != "" {
		vals["matter"] = matter
	}
	if len(list) == 0 {
		vals["decision"] = "clear"
	}
	a.matter = matter
	id := uuid.NewString()
	var m any
	if matter != "" {
		m = matter
	}
	if _, err := q.tx.Exec(q, `INSERT INTO office_conflict (record_id, created_by, updated_by, matter, names, found, decision) VALUES ($1, $2, $2, $3, $4, $5, $6)`,
		id, q.me.UserID, m, names, list, vals["decision"]); err != nil {
		return err
	}
	a.action, a.kind, a.id = "search", "conflict", id
	return q.log(a)
}

// handleConflicts searches names before the office takes a matter, and
// keeps the search and what it found.
func (s *Server) handleConflicts(q *request) (any, error) {
	var in struct {
		RequestID string   `json:"requestId"`
		Names     []string `json:"names"`
	}
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, n := range in.Names {
		if n = strings.TrimSpace(n); n == "" {
			continue
		}
		if utf8.RuneCountInString(n) > 500 {
			return nil, bad("tooLong", "names") // never left out of the search unsaid
		}
		names = append(names, n)
	}
	if len(names) == 0 || len(names) > 50 {
		return nil, bad("required", "names")
	}
	done, _, id, err := q.once(in.RequestID, raw)
	if err != nil {
		return nil, err
	}
	if !done {
		list, err := q.conflicts(names, "")
		if err != nil {
			return nil, err
		}
		if err := q.keepConflict(names, list, "", act{requestID: in.RequestID, content: raw}); err != nil {
			return nil, err
		}
		if err := q.tx.QueryRow(q, `SELECT record_id::text FROM office_activity WHERE user_id = $1 AND request_id = $2`, q.me.UserID, in.RequestID).Scan(&id); err != nil {
			return nil, err
		}
	}
	rec, err := q.get(q.kindOf("conflict"), id)
	return map[string]any{"record": rec}, err
}

// ------------------------------------------------------------------ notes

func (q *request) notes(about, id string) ([]record, error) {
	return q.rows(`SELECT to_jsonb(n) || jsonb_build_object('seen', n.created_by = office_user() OR EXISTS (SELECT 1 FROM office_note_seen s WHERE s.note_id = n.note_id AND s.user_id = office_user()))
		FROM office_note n WHERE about = $1 AND row_id = $2 AND kind <> 'bookmark' AND (kind <> 'private' OR created_by = office_user()) ORDER BY created_at DESC`, about, id)
}

// about checks that the person may see what a note is about.
func (s *Server) about(q *request, about, id string) (matter string, err error) {
	switch about {
	case "matter":
		return id, q.matter(id)
	case "contact":
		c, err := q.get(q.kindOf("contact"), id)
		if err == nil && c["masked"] == true {
			err = errRole
		}
		return "", err
	case "courtCase":
		c, err := s.courtCase(q, id)
		if err == nil && c == nil {
			err = errMissing
		}
		return "", err
	}
	return "", bad("invalid", "about")
}

func (s *Server) handleNote(q *request) (any, error) {
	var in struct {
		RequestID string   `json:"requestId"`
		About     string   `json:"about"`
		RowID     string   `json:"rowId"`
		Kind      string   `json:"kind"`
		Body      string   `json:"body"`
		FlaggedTo []string `json:"flaggedTo"`
	}
	raw, err := q.body(&in)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(in.RowID); err != nil {
		return nil, bad("invalid", "rowId")
	}
	matter, err := s.about(q, in.About, in.RowID)
	if err != nil {
		return nil, err
	}
	kindField := pick("kind", "note private flag call bookmark").must()
	if _, err := q.check(&kindField, in.Kind, ""); err != nil {
		return nil, err
	}
	bodyField := text("body")
	bodyField.Required = in.Kind != "bookmark"
	body, err := q.check(&bodyField, in.Body, "")
	if err != nil {
		return nil, err
	}
	if body == nil || in.Kind == "bookmark" {
		body = ""
	}
	member := of("flaggedTo", "member").must()
	if in.Kind != "flag" || in.FlaggedTo == nil {
		in.FlaggedTo = []string{}
	}
	for _, u := range in.FlaggedTo {
		if _, err := q.check(&member, u, ""); err != nil {
			return nil, err
		}
	}
	done, _, id, err := q.once(in.RequestID, raw)
	if err != nil {
		return nil, err
	}
	if !done {
		id = uuid.NewString()
		if _, err := q.tx.Exec(q, `INSERT INTO office_note (note_id, about, row_id, kind, body, flagged_to, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, in.About, in.RowID, in.Kind, body, in.FlaggedTo, q.me.UserID); err != nil {
			return nil, err
		}
		a := act{action: "add", kind: in.Kind, id: id, matter: matter, requestID: in.RequestID, content: raw}
		if in.Kind == "private" || in.Kind == "bookmark" {
			a.matter = "" // the author's alone: not in the matter's activity
		}
		if err := q.log(a); err != nil {
			return nil, err
		}
	}
	return map[string]any{"noteId": id}, nil
}

// handleNoteRemove deletes the person's own note or bookmark.
func (s *Server) handleNoteRemove(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	n, err := q.row(`DELETE FROM office_note n WHERE (note_id = $1 OR (kind = 'bookmark' AND row_id = $1)) AND created_by = office_user() RETURNING to_jsonb(n)`, id)
	if err != nil {
		return nil, err
	}
	matter := ""
	if n["about"] == "matter" && n["kind"] != "private" && n["kind"] != "bookmark" {
		matter = str(n["rowId"])
	}
	return map[string]any{"removed": n["noteId"]}, q.log(act{action: "remove", kind: str(n["kind"]), id: str(n["noteId"]), matter: matter})
}

func (s *Server) handleNoteSeen(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	n, err := q.row(`SELECT to_jsonb(n) FROM office_note n WHERE note_id = $1 AND (kind <> 'private' OR created_by = office_user())`, id)
	if err != nil {
		return nil, err
	}
	if _, err := s.about(q, str(n["about"]), str(n["rowId"])); err != nil {
		return nil, err
	}
	_, err = q.tx.Exec(q, `INSERT INTO office_note_seen (note_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, q.me.UserID)
	return map[string]any{"seen": id}, err
}

// handleCaseNotes are the office's notes on a court case, for a member who
// may see that case now.
func (s *Server) handleCaseNotes(q *request) (any, error) {
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	if _, err := s.about(q, "courtCase", id); err != nil {
		return nil, err
	}
	out, err := q.notes("courtCase", id)
	return map[string]any{"notes": out}, err
}
