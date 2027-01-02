package office

import (
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"openxcms/internal/calendar"
)

// change is the body of a create or an update.
type change struct {
	RequestID string         `json:"requestId"`
	MatterID  string         `json:"matterId,omitempty"`
	Revision  int            `json:"revision,omitempty"`
	Values    map[string]any `json:"values"`
}

// check turns one value of a request into the value stored. A nil result
// clears the field.
func (q *request) check(f *Field, v any, matter string) (any, error) {
	if s, ok := v.(string); ok {
		v = strings.TrimSpace(s)
	}
	if v == nil || v == "" {
		if f.Required {
			return nil, bad("required", f.Name)
		}
		return nil, nil
	}
	wrong := bad("invalid", f.Name)
	s, isText := v.(string)
	switch f.Type {
	case "line", "text":
		limit := 500
		if f.Type == "text" {
			limit = 20000
		}
		if !isText || strings.ContainsRune(s, 0) || (f.Type == "line" && strings.ContainsAny(s, "\r\n")) {
			return nil, wrong
		}
		if utf8.RuneCountInString(s) > limit {
			return nil, bad("tooLong", f.Name)
		}
		return s, nil
	case "choice":
		if !slices.Contains(f.Options, s) {
			return nil, wrong
		}
		return s, nil
	case "boolean":
		b, ok := v.(bool)
		if !ok {
			return nil, wrong
		}
		return b, nil
	case "date":
		d, err := calendar.ParseDate(s)
		if err != nil || d.Year < 1850 || d.Year > 2200 {
			return nil, wrong
		}
		return d.String(), nil
	case "instant":
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return nil, wrong
		}
		return t, nil
	case "integer", "money":
		n, err := strconv.ParseInt(str(v), 10, 64)
		if err != nil || n < 0 || (f.Type == "integer" && n > math.MaxInt32) || n > 1e13 {
			return nil, wrong
		}
		return n, nil
	case "number":
		n, err := strconv.ParseFloat(str(v), 64)
		if err != nil || !(n > 0 && n < 1000) {
			return nil, wrong
		}
		return str(v), nil
	case "answers":
		if _, ok := v.([]any); !ok {
			return nil, wrong
		}
		return v, nil // before scores them against their instrument
	}
	// The rest name another record, which must be there for this person.
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, wrong
	}
	var ok bool
	switch f.Type {
	case "account":
		return id.String(), nil // handleCreate asks the court about it
	case "courtCase":
		return id.String(), nil // and about this
	case "member":
		err = q.tx.QueryRow(q, `SELECT EXISTS (SELECT 1 FROM office_member WHERE user_id = $1 AND removed_at IS NULL)`, id).Scan(&ok)
	case "matter":
		err = q.tx.QueryRow(q, `SELECT office_sees($1)`, id).Scan(&ok)
	default:
		k := q.kindOf(f.Type)
		sql, args := `SELECT EXISTS (SELECT 1 FROM `+k.Table+` WHERE record_id = $1 AND removed_at IS NULL`, []any{id}
		if k.Matter { // a record of the same matter
			sql, args = sql+` AND matter_id = $2`, append(args, matter)
		}
		err = q.tx.QueryRow(q, sql+`)`, args...).Scan(&ok)
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, wrong
	}
	return id.String(), nil
}

// values checks a request's values. For a new record, missing ones take
// their defaults.
func (q *request) values(k *Kind, in map[string]any, matter string, isNew bool) (record, error) {
	out := record{}
	for name, v := range in {
		f := k.field(name)
		if f == nil || f.Fixed || (f.Once && !isNew) {
			return nil, bad("invalid", name)
		}
		c, err := q.check(f, v, matter)
		if err != nil {
			return nil, err
		}
		out[name] = c
	}
	if isNew {
		for i := range k.Fields {
			f := &k.Fields[i]
			if out[f.Name] == nil && f.Default != nil {
				out[f.Name] = f.Default
			}
			if f.Required && out[f.Name] == nil && !f.Fixed {
				return nil, bad("required", f.Name)
			}
		}
	} else {
		for name, v := range out { // a cleared field with a default goes back to it
			if f := k.field(name); v == nil && f.Default != nil {
				out[name] = f.Default
			}
		}
	}
	return out, nil
}

// get reads one record the person may see.
func (q *request) get(k *Kind, id string) (record, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, errMissing
	}
	where := ""
	if k.Matter {
		where = " AND office_sees(matter_id)"
	} else if k.Name == "matter" {
		where = " AND office_sees(record_id)"
	}
	rec, err := q.row(`SELECT to_jsonb(t) FROM `+k.Table+` t WHERE record_id = $1 AND removed_at IS NULL`+where, u)
	if err != nil {
		return nil, err
	}
	return q.shown(k, rec), nil
}

// shown leaves out what the person's role does not see.
func (q *request) shown(k *Kind, rec record) record {
	switch k.Name {
	case "contact":
		if rec["protected"] == true && !q.me.may(victims) {
			name, _ := rec["pseudonym"].(string)
			return record{"recordId": rec["recordId"], "revision": rec["revision"], "kind": rec["kind"], "protected": true, "masked": true, "name": name}
		}
		if !q.me.may(legal) {
			delete(rec, "credibility")
		}
		if !q.me.may(attorneys) {
			delete(rec, "doNotRepresentReason")
		}
	case "conflict":
		if !q.me.may(attorneys) {
			delete(rec, "decisionReason")
		}
		if !q.me.may(victims) { // a protected person's searched name too
			names, _ := rec["names"].([]any)
			list, _ := rec["found"].([]any)
			for _, x := range list {
				if f, ok := x.(map[string]any); ok && f["protected"] == true {
					for i := range names {
						if names[i] == f["name"] {
							names[i] = f["matched"]
						}
					}
					f["name"] = f["matched"]
				}
			}
		}
	}
	return rec
}

// insert stores checked values as a new record and logs it.
func (q *request) insert(k *Kind, matter string, vals record, a act) (string, error) {
	id := uuid.NewString()
	cols, marks, args := []string{"record_id", "created_by", "updated_by"}, []string{"$1", "$2", "$2"}, []any{id, q.me.UserID}
	if k.Matter {
		args = append(args, matter)
		cols, marks = append(cols, "matter_id"), append(marks, "$3")
	}
	for _, f := range k.Fields {
		if v, ok := vals[f.Name]; ok && v != nil {
			args = append(args, v)
			cols, marks = append(cols, column(f.Name)), append(marks, "$"+strconv.Itoa(len(args)))
		}
	}
	if _, err := q.tx.Exec(q, `INSERT INTO `+k.Table+` (`+strings.Join(cols, ", ")+`) VALUES (`+strings.Join(marks, ", ")+`)`, args...); err != nil {
		return "", err
	}
	a.action, a.kind, a.id, a.matter = "add", k.Name, id, matter
	if k.Name == "matter" {
		a.matter = id
	}
	return id, q.log(a)
}

// update stores changed values over a record at a known revision, and logs
// what they replaced.
func (q *request) update(k *Kind, old record, vals record, a act) error {
	sets, args := []string{"revision = revision + 1", "updated_at = now()", "updated_by = $2"}, []any{old["recordId"], q.me.UserID}
	a.before = record{}
	for name, v := range vals {
		args = append(args, v)
		sets = append(sets, column(name)+" = $"+strconv.Itoa(len(args)))
		if old[name] != nil {
			a.before[name] = old[name]
		} else {
			a.before[name] = nil
		}
	}
	args = append(args, str(old["revision"]))
	tag, err := q.tx.Exec(q, `UPDATE `+k.Table+` SET `+strings.Join(sets, ", ")+` WHERE record_id = $1 AND removed_at IS NULL AND revision = $`+strconv.Itoa(len(args))+`::text::integer`, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errStale
	}
	a.action, a.kind, a.id, a.matter = "change", k.Name, str(old["recordId"]), str(old["matterId"])
	if k.Name == "matter" {
		a.matter = a.id
	}
	return q.log(a)
}

func (q *request) kind(roles func(*Kind) []string) (*Kind, error) {
	k := q.kindOf(q.r.PathValue("kind"))
	if k == nil {
		return nil, errMissing
	}
	if !q.me.may(roles(k)) {
		return nil, errRole
	}
	return k, nil
}

func reads(k *Kind) []string  { return k.Read }
func writes(k *Kind) []string { return k.Write }

// handleList lists an office-wide kind.
func (s *Server) handleList(q *request) (any, error) {
	k, err := q.kind(reads)
	if err != nil {
		return nil, err
	}
	if k.Matter || k.Name == "matter" || k.Name == "contact" {
		return nil, errMissing // these have lists of their own
	}
	where := ""
	if k.Name == "conflict" {
		where = " AND (matter IS NULL OR office_sees(matter))"
	}
	out, err := q.rows(`SELECT to_jsonb(t) FROM ` + k.Table + ` t WHERE removed_at IS NULL` + where + ` ORDER BY ` + k.Sort + ` LIMIT 500`)
	for i := range out {
		out[i] = q.shown(k, out[i])
	}
	return map[string]any{"records": out}, err
}

func (s *Server) handleCreate(q *request) (any, error) {
	k, err := q.kind(writes)
	if err != nil {
		return nil, err
	}
	var c change
	raw, err := q.body(&c)
	if err != nil {
		return nil, err
	}
	if k.Name == "conflict" {
		return nil, errMissing // made by a search
	}
	if k.Matter {
		if err := q.matter(c.MatterID); err != nil {
			return nil, err
		}
	} else if c.MatterID != "" {
		return nil, problem{http.StatusBadRequest, "badRequest", "matterId"}
	}
	done, _, id, err := q.once(c.RequestID, raw)
	if err != nil {
		return nil, err
	}
	if done {
		rec, err := q.get(k, id)
		return map[string]any{"record": rec}, err
	}
	id, notes, err := s.create(q, k, c.MatterID, c.Values, act{requestID: c.RequestID, content: raw})
	if err != nil {
		return nil, err
	}
	rec, err := q.get(k, id)
	return map[string]any{"record": rec, "notices": notes}, err
}

// create checks and stores a record, with whatever its kind calls for.
func (s *Server) create(q *request, k *Kind, matter string, in map[string]any, a act) (string, []string, error) {
	if in == nil {
		in = map[string]any{}
	}
	if k.Name == "matter" && in["openedOn"] == nil {
		in["openedOn"] = s.today().String()
	}
	if k.Name == "assignment" && in["fromOn"] == nil {
		in["fromOn"] = s.today().String()
	}
	vals, err := q.values(k, in, matter, true)
	if err != nil {
		return "", nil, err
	}
	if err := s.before(q, k, matter, nil, vals); err != nil {
		return "", nil, err
	}
	id, err := q.insert(k, matter, vals, a)
	if err != nil {
		return "", nil, err
	}
	notes, err := s.after(q, k, matter, id, nil, vals)
	return id, notes, err
}

func (s *Server) handleUpdate(q *request) (any, error) {
	k, err := q.kind(writes)
	if err != nil {
		return nil, err
	}
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	var c change
	raw, err := q.body(&c)
	if err != nil {
		return nil, err
	}
	old, err := q.get(k, id)
	if err != nil {
		return nil, err
	}
	if old["masked"] == true {
		return nil, errRole
	}
	done, _, _, err := q.once(c.RequestID, raw)
	if err != nil {
		return nil, err
	}
	var notes []string
	if !done {
		if notes, err = s.change(q, k, old, c.Revision, c.Values, act{requestID: c.RequestID, content: raw}); err != nil {
			return nil, err
		}
	}
	rec, err := q.get(k, id)
	return map[string]any{"record": rec, "notices": notes}, err
}

func (s *Server) change(q *request, k *Kind, old record, revision int, in map[string]any, a act) ([]string, error) {
	if str(old["revision"]) != strconv.Itoa(revision) {
		return nil, errStale
	}
	matter := str(old["matterId"])
	vals, err := q.values(k, in, matter, false)
	if err != nil {
		return nil, err
	}
	if len(vals) == 0 {
		return nil, bad("nothingToChange", "")
	}
	for name := range vals {
		if (name == "credibility" && !q.me.may(legal)) || (name == "doNotRepresentReason" && !q.me.may(attorneys)) {
			return nil, errRole
		}
	}
	if err := s.before(q, k, matter, old, vals); err != nil {
		return nil, err
	}
	if err := q.update(k, old, vals, a); err != nil {
		return nil, err
	}
	return s.after(q, k, matter, str(old["recordId"]), old, vals)
}

// handleRemove hides a record. It stays in the database, and the activity
// log says who removed it.
func (s *Server) handleRemove(q *request) (any, error) {
	k, err := q.kind(writes)
	if err != nil {
		return nil, err
	}
	id, err := q.id("id")
	if err != nil {
		return nil, err
	}
	old, err := q.get(k, id)
	if err != nil {
		return nil, err
	}
	if k.Name == "matter" || k.Name == "member" || k.Name == "conflict" || old["masked"] == true {
		return nil, bad("cannotRemove", "")
	}
	if err := s.removable(q, k, old); err != nil {
		return nil, err
	}
	if _, err := q.tx.Exec(q, `UPDATE `+k.Table+` SET removed_at = now(), updated_at = now(), updated_by = $2, revision = revision + 1 WHERE record_id = $1`, id, q.me.UserID); err != nil {
		return nil, err
	}
	if err := q.log(act{action: "remove", kind: k.Name, id: id, matter: str(old["matterId"]), before: old}); err != nil {
		return nil, err
	}
	if q.me.Type == Supervision {
		return map[string]any{"removed": id}, s.superviseRemoved(q, k, old)
	}
	return map[string]any{"removed": id}, nil
}
