package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"openxcms/internal/access"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Notes, flags, annotations, and bookmarks on records of the write path
// (ADR 0018, ADR 0027). They are the court's own material about its
// records, not court transactions: the API writes them to the court's
// annotation database in one transaction, with no queue, after checking on
// the replica that the user may see the record. The answer is the outcome;
// a repeat of the same request changes nothing. A NOTIFY on the annotation
// database tells every API instance, which pushes the change to the users
// who may see the record. Records the stand-in holds keep their notes there.

// annotationCommands are written to the annotation database, not queued.
var annotationCommands = map[string]bool{"note.add": true, "note.flag": true, "annotation.set": true, "bookmark.set": true, "task.pause": true, "task.resume": true, "concern.clear": true}

// annotationNamespace derives a note's ID from its author and request ID.
var annotationNamespace = uuid.MustParse("5d0e8f3a-7c21-4b96-a4e8-2f6c9d1b3e57")

// Limits, as on the development server.
const (
	MaxNoteRunes       = 4000
	MaxAnnotationRunes = 500
	MaxRecipients      = 20
	MaxBookmarks       = 200
)

// annotatable lists the fields that may be annotated, by table.
var annotatable = map[string][]string{
	"court_case": {"opened", "judge", "caseType", "stateLabel"},
	"party":      {"name", "birthYear", "address", "phone"},
}

// recordRef is a record on the write path as a reference shows it.
type recordRef struct {
	Kind      string `json:"kind"`
	KindLabel string `json:"kindLabel"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	CaseID    string `json:"caseId,omitempty"`
	Icon      string `json:"icon"`
	table     string
	row       uuid.UUID // the row in the annotation database
}

// recordOf finds a record on the write path the viewer may see. The
// workspace names a filing's task filing-<id>, kept as the filing's ID.
// found is false when the record is not on the write path.
func (s *Server) recordOf(ctx context.Context, v viewer, table, id string) (ref recordRef, found bool, err error) {
	raw := id
	if table == "task" {
		raw = strings.TrimPrefix(id, FilingTaskPrefix)
		if raw == id {
			return ref, false, nil
		}
	}
	row, perr := uuid.Parse(raw)
	if perr != nil {
		return ref, false, nil
	}
	ref = recordRef{ID: id, table: table, row: row}
	db := s.cfg.Replica.Pool
	switch table {
	case "court_case":
		c, err := pgx.CollectExactlyOneRow(mustQuery(db.Query(ctx, `SELECT `+caseColumns+` `+caseFrom+` WHERE c.case_id = $4 AND `+visibleCases, append(v.args(), row)...)), scanCase)
		if errors.Is(err, pgx.ErrNoRows) {
			found, err := s.exists(ctx, `SELECT EXISTS (SELECT 1 FROM court_case WHERE case_id = $1)`, row)
			return ref, found, err
		} else if err != nil {
			return ref, false, err
		}
		ref.Kind, ref.KindLabel, ref.Title, ref.CaseID, ref.Icon = "case", "Case", c.Number+" · "+c.Caption, c.ID, "folder"
	case "party":
		var name, caseID string
		err := db.QueryRow(ctx, `SELECT COALESCE(pn.full_name, ''), c.case_id::text FROM case_participation p
			JOIN court_case c ON c.case_id = p.case_id LEFT JOIN filing f ON f.filing_id = c.filing_id
			LEFT JOIN party_name_current pn ON pn.party_id = p.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
			WHERE p.party_id = $4 AND `+visibleCases+` ORDER BY c.opened_at DESC LIMIT 1`, append(v.args(), row)...).Scan(&name, &caseID)
		if errors.Is(err, pgx.ErrNoRows) {
			found, err := s.exists(ctx, `SELECT EXISTS (SELECT 1 FROM case_participation WHERE party_id = $1)`, row)
			return ref, found, err
		} else if err != nil {
			return ref, false, err
		}
		ref.Kind, ref.KindLabel, ref.Title, ref.CaseID, ref.Icon = "party", "Party", name, caseID, "person"
	case "task":
		var caption string
		err := db.QueryRow(ctx, `SELECT f.caption FROM filing f WHERE f.filing_id = $4 AND `+visibleFilings, append(v.args(), row)...).Scan(&caption)
		if errors.Is(err, pgx.ErrNoRows) {
			found, err := s.exists(ctx, `SELECT EXISTS (SELECT 1 FROM filing WHERE filing_id = $1)`, row)
			return ref, found, err
		} else if err != nil {
			return ref, false, err
		}
		ref.Kind, ref.KindLabel, ref.Title, ref.Icon = "task", "Task", caption, "inbox"
	case "hearing":
		var purpose, caseID string
		err := db.QueryRow(ctx, `SELECT purpose, case_id::text FROM hearing WHERE hearing_id = $1`, row).Scan(&purpose, &caseID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ref, false, nil
		} else if err != nil {
			return ref, false, err
		}
		c, err := pgx.CollectExactlyOneRow(mustQuery(db.Query(ctx, `SELECT `+caseColumns+` `+caseFrom+` WHERE c.case_id::text = $4 AND `+visibleCases, append(v.args(), caseID)...)), scanCase)
		if errors.Is(err, pgx.ErrNoRows) {
			return ref, true, nil
		} else if err != nil {
			return ref, false, err
		}
		ref.Kind, ref.KindLabel, ref.Title, ref.CaseID, ref.Icon = "hearing", "Hearing", purpose+" · "+c.Caption, c.ID, "calendar"
	default:
		return ref, false, nil
	}
	return ref, true, nil
}

func (s *Server) exists(ctx context.Context, q string, arg any) (ok bool, err error) {
	return ok, s.cfg.Replica.Pool.QueryRow(ctx, q, arg).Scan(&ok)
}

// visible: the viewer may see the record found.
func (r recordRef) visible() bool { return r.Kind != "" }

// rowPath is the API path whose data shows a record's notes.
func rowPath(table, id string) string {
	switch table {
	case "party":
		return "/api/v1/parties/" + id
	case "task":
		return "/api/v1/tasks/" + id
	case "hearing":
		return "/api/v1/hearings/" + id
	}
	return "/api/v1/cases/" + id
}

// annotationTarget says which record an annotation command is about.
func annotationTarget(c wireCommand) (table, id string, in map[string]any) {
	_ = json.Unmarshal(c.Input, &in)
	table, _ = in["table"].(string)
	id = c.Target["list"]
	if c.Type == "bookmark.set" {
		id, _ = in["row"].(string)
	}
	if c.Type == "task.pause" || c.Type == "task.resume" || c.Type == "concern.clear" {
		table = "task"
	}
	return table, id, in
}

// annotationCommand applies a note, flag, annotation, or bookmark to a
// record on the write path. It reports false when the record is not on
// the write path, so the command goes on to the stand-in.
func (s *Server) annotationCommand(w http.ResponseWriter, r *http.Request, me string, c wireCommand) bool {
	ctx := r.Context()
	if lsn := r.Header.Get("X-Consistency-Token"); reLSN.MatchString(lsn) {
		_ = s.cfg.Replica.WaitFor(ctx, lsn, s.cfg.ReadWait)
	}
	table, id, in := annotationTarget(c)
	v, err := s.viewerByID(ctx, me)
	if err != nil {
		s.readFailed(w, err)
		return true
	}
	ref, found, err := s.recordOf(ctx, v, table, id)
	if err != nil {
		s.readFailed(w, err)
		return true
	}
	if !found {
		return false
	}
	commandID := uuid.NewSHA1(annotationNamespace, []byte(me+"\x00"+c.Type+"\x00"+c.RequestID))
	reason, err := s.writeAnnotation(ctx, v, c, ref, in, commandID)
	if err != nil {
		s.cfg.Log.Error("annotation write failed", "type", c.Type, "error", err)
		fail(w, http.StatusServiceUnavailable, "the change was not saved; try again")
		return true
	}
	out := Outcome{Type: "commandOutcome", CommandID: commandID.String(), Outcome: "committed"}
	if reason != "" {
		out.Outcome, out.Reason = "rejected", reason
	}
	s.mu.Lock()
	s.pruneConflictsLocked()
	s.conflicts[out.CommandID] = conflict{owner: me, at: time.Now(), out: out}
	s.mu.Unlock()
	writeJSON(w, http.StatusAccepted, map[string]string{"commandId": out.CommandID})
	s.hub.push(me, out)
	return true
}

// writeAnnotation checks and writes one command in one transaction, and
// returns a rejection reason, or "".
func (s *Server) writeAnnotation(ctx context.Context, v viewer, c wireCommand, ref recordRef, in map[string]any, id uuid.UUID) (string, error) {
	if !v.staff() {
		return "Your organization keeps no notes in the court's annotation database.", nil
	}
	db := s.cfg.Annotation
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var done bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_note WHERE user_id::text = $1 AND request_id = $2)`, v.ID, id).Scan(&done); err != nil {
		return "", err
	}
	if done {
		return "", nil // a repeat of a request already applied
	}
	notify := map[string]any{"table": ref.table, "id": ref.ID, "user": v.ID, "kind": c.Type, "note": id}
	switch c.Type {
	case "task.pause", "task.resume":
		if ref.table != "task" || !ref.visible() {
			return "Only a task you can see can be set aside.", nil
		}
		if why, err := s.pauseTask(ctx, tx, v, c.Type == "task.pause", ref.row, in, id); why != "" || err != nil {
			return why, err
		}
	case "concern.clear":
		if ref.table != "task" || !ref.visible() {
			return "Only a filing you can see can be reviewed.", nil
		}
		if why, err := s.clearConcern(ctx, tx, v, ref.row, in, id); why != "" || err != nil {
			return why, err
		}
	case "note.add", "note.flag":
		text, _ := in["text"].(string)
		text = strings.TrimSpace(text)
		kind := map[string]string{"note.add": "Notes", "note.flag": "Flags"}[c.Type]
		switch {
		case !ref.visible() || ref.table != "court_case" && ref.table != "party" && ref.table != "task":
			return kind + " can be added to a known case, party, or task.", nil
		case text == "":
			return "The message is empty.", nil
		case utf8.RuneCountInString(text) > MaxNoteRunes:
			return fmt.Sprintf("%s are limited to %d characters.", kind, MaxNoteRunes), nil
		}
		to, why, err := s.recipients(ctx, in["recipients"])
		if why != "" || err != nil {
			return why, err
		}
		if c.Type == "note.add" && in["recipients"] != nil {
			return "Only flags have recipients.", nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_flag) VALUES ($1, $2, $3, $4, $5, $1, $6)`,
			id, ref.table, ref.row, text, v.ID, c.Type == "note.flag"); err != nil {
			return "", err
		}
		for _, r := range to {
			col := map[string]string{"user": "user_id", "group": "group_id"}[r.Kind]
			if _, err := tx.Exec(ctx, `INSERT INTO user_note_recipient (note_id, `+col+`) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, r.ID); err != nil {
				return "", err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_note_seen (note_id, user_id) VALUES ($1, $2)`, id, v.ID); err != nil {
			return "", err
		}
	case "annotation.set":
		if annotatable[ref.table] == nil {
			return "Only cases and parties can be annotated.", nil
		}
		if !ref.visible() {
			return "Annotations can be added to a known case or party.", nil
		}
		if ok, err := s.permitted(ctx, v.ID, "annotate"); err != nil {
			return "", err
		} else if !ok {
			return "You do not have the right to annotate.", nil
		}
		list, _ := in["changes"].([]any)
		fields := annotatable[ref.table]
		if len(list) == 0 || len(list) > len(fields) {
			return fmt.Sprintf("Send between one and %d changes.", len(fields)), nil
		}
		seen := map[string]bool{}
		for i, item := range list {
			m, _ := item.(map[string]any)
			col, _ := m["column"].(string)
			val, _ := m["value"].(string)
			val = strings.TrimSpace(val)
			switch {
			case !slices.Contains(fields, col) || seen[col]:
				return fmt.Sprintf("%q cannot be annotated.", col), nil
			case utf8.RuneCountInString(val) > MaxAnnotationRunes:
				return fmt.Sprintf("Annotations are limited to %d characters.", MaxAnnotationRunes), nil
			}
			seen[col] = true
			noteID, requestID := id, id
			if i > 0 {
				noteID = uuid.NewSHA1(id, []byte(col))
				requestID = noteID
			}
			if _, err := tx.Exec(ctx, `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, column_name) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
				noteID, ref.table, ref.row, val, v.ID, requestID, col); err != nil {
				return "", err
			}
		}
	case "bookmark.set":
		on, isBool := in["on"].(bool)
		for k := range in {
			if k != "table" && k != "row" && k != "on" {
				return "A bookmark has only a table, a row, and whether it is on.", nil
			}
		}
		if !isBool {
			return "A bookmark names a case, party, hearing, task, or account, and whether it is on.", nil
		}
		if !on { // removing needs no access: it deletes only the user's own bookmark
			if _, err := tx.Exec(ctx, `DELETE FROM user_note WHERE is_bookmark AND user_id::text = $1 AND table_name = $2 AND row_id = $3`, v.ID, ref.table, ref.row); err != nil {
				return "", err
			}
			break
		}
		if !ref.visible() {
			return "You can bookmark only a record you can see.", nil
		}
		var mine int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM user_note WHERE is_bookmark AND user_id::text = $1`, v.ID).Scan(&mine); err != nil {
			return "", err
		}
		if mine >= MaxBookmarks {
			return fmt.Sprintf("You can keep at most %d bookmarks. Remove one first.", MaxBookmarks), nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_bookmark) VALUES ($1, $2, $3, '', $4, $1, true)
			ON CONFLICT (user_id, table_name, row_id) WHERE is_bookmark DO NOTHING`, id, ref.table, ref.row, v.ID); err != nil {
			return "", err
		}
	}
	b, _ := json.Marshal(notify)
	if _, err := tx.Exec(ctx, `SELECT pg_notify('openxcms_annotation', $1)`, string(b)); err != nil {
		return "", err
	}
	return "", tx.Commit(ctx)
}

type recipient struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// recipients checks a flag's recipients: known users and groups.
func (s *Server) recipients(ctx context.Context, raw any) ([]recipient, string, error) {
	if raw == nil {
		return nil, "", nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, "Recipients must be a list.", nil
	}
	if len(list) > MaxRecipients {
		return nil, fmt.Sprintf("A flag can name at most %d users and groups.", MaxRecipients), nil
	}
	var out []recipient
	for _, item := range list {
		m, _ := item.(map[string]any)
		r := recipient{}
		r.Kind, _ = m["kind"].(string)
		r.ID, _ = m["id"].(string)
		q := map[string]string{"user": `SELECT EXISTS (SELECT 1 FROM app_user WHERE user_id::text = $1)`, "group": `SELECT EXISTS (SELECT 1 FROM app_group WHERE group_id::text = $1)`}[r.Kind]
		known := false
		if q != "" {
			var err error
			if known, err = s.exists(ctx, q, r.ID); err != nil {
				return nil, "", err
			}
		}
		if !known {
			return nil, "A recipient is not a known user or group.", nil
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out, "", nil
}

func (s *Server) permitted(ctx context.Context, user, permission string) (ok bool, err error) {
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_permission WHERE user_id::text = $1 AND permission = $2)`, user, permission).Scan(&ok)
	if err != nil || ok {
		return ok, err
	}
	held, err := access.Of(ctx, s.cfg.Replica.Pool, user) // a role may grant it too
	return err == nil && held.Role.HasPermission(permission), err
}

// userNames maps user IDs to display names, and group IDs to group names.
func (s *Server) userNames(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT user_id::text, display_name FROM app_user UNION ALL SELECT group_id::text, name FROM app_group`)
	if err != nil {
		return nil, err
	}
	err = forRows(rows, func(r pgx.Rows) error {
		var id, name string
		if err := r.Scan(&id, &name); err != nil {
			return err
		}
		out[id] = name
		return nil
	})
	return out, err
}

// groupsOf lists the groups a user belongs to.
func (s *Server) groupsOf(ctx context.Context, user string) ([]string, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT group_id::text FROM user_group WHERE user_id::text = $1`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// storedNote is a note or flag as the annotation database keeps it.
type storedNote struct {
	ID, Table, Row, Body, User string
	At                         time.Time
	Flag                       bool
	Users, Groups              []string
}

const noteColumns = `n.note_id::text, n.table_name, n.row_id::text, n.body, n.user_id::text, n.created_at, n.is_flag,
	COALESCE(array_agg(r.user_id::text) FILTER (WHERE r.user_id IS NOT NULL), '{}'), COALESCE(array_agg(r.group_id::text) FILTER (WHERE r.group_id IS NOT NULL), '{}')`

func scanNote(r pgx.CollectableRow) (storedNote, error) {
	var n storedNote
	err := r.Scan(&n.ID, &n.Table, &n.Row, &n.Body, &n.User, &n.At, &n.Flag, &n.Users, &n.Groups)
	return n, err
}

// notifies: a note tells everyone who may see its record; a flag with
// recipients tells only them.
func (n storedNote) notifies(user string, groups []string) bool {
	if !n.Flag || len(n.Users)+len(n.Groups) == 0 {
		return true
	}
	return slices.Contains(n.Users, user) || slices.ContainsFunc(n.Groups, func(g string) bool { return slices.Contains(groups, g) })
}

func (n storedNote) tag(names map[string]string) string {
	if !n.Flag {
		return ""
	}
	if len(n.Users)+len(n.Groups) == 0 {
		return "Flagged to everyone"
	}
	var to []string
	for _, id := range append(append([]string{}, n.Users...), n.Groups...) {
		to = append(to, names[id])
	}
	return "Flagged to " + strings.Join(to, ", ")
}

// workspaceID is the ID the workspace uses for a stored row.
func workspaceID(table, row string) string {
	if table == "task" {
		return FilingTaskPrefix + row
	}
	return row
}

// threadNote is a note in a record's Notes thread.
type threadNote struct {
	Author string    `json:"author"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	Mine   bool      `json:"mine"`
	Tag    string    `json:"tag,omitempty"`
}

// recordNotes lists a record's notes and flags, oldest first, and marks
// them seen by the viewer. The caller has checked that the viewer may see
// the record.
func (s *Server) recordNotes(ctx context.Context, v viewer, table string, row uuid.UUID) ([]threadNote, error) {
	out := []threadNote{}
	if s.cfg.Annotation == nil || !v.staff() {
		return out, nil
	}
	db := s.cfg.Annotation.Pool
	ns, err := pgx.CollectRows(mustQuery(db.Query(ctx, `SELECT `+noteColumns+` FROM user_note n LEFT JOIN user_note_recipient r USING (note_id)
		WHERE n.table_name = $1 AND n.row_id = $2 AND NOT n.is_bookmark AND n.column_name IS NULL GROUP BY n.note_id ORDER BY n.created_at, n.note_id`, table, row)), scanNote)
	if err != nil || len(ns) == 0 {
		return out, err
	}
	names, err := s.userNames(ctx)
	if err != nil {
		return nil, err
	}
	var unseen []string
	for _, n := range ns {
		out = append(out, threadNote{Author: names[n.User], Text: n.Body, At: n.At, Mine: n.User == v.ID, Tag: n.tag(names)})
		unseen = append(unseen, n.ID)
	}
	tag, err := db.Exec(ctx, `INSERT INTO user_note_seen (note_id, user_id) SELECT unnest($1::uuid[]), $2 ON CONFLICT DO NOTHING`, unseen, v.ID)
	if err == nil && tag.RowsAffected() > 0 {
		s.hub.pushChange(v.ID, "", "", seenPaths)
	}
	return out, err
}

// seenPaths are the reads that count what a user has not seen.
var seenPaths = []string{"/api/v1/notices", "/api/v1/dashboard/flags", "/api/v1/conversations"}

// recordAnnotations returns the annotations in effect on a record, by field.
func (s *Server) recordAnnotations(ctx context.Context, table string, row uuid.UUID) (map[string]any, error) {
	out := map[string]any{}
	if s.cfg.Annotation == nil {
		return out, nil
	}
	names, err := s.userNames(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.cfg.Annotation.Pool.Query(ctx, `SELECT DISTINCT ON (column_name) column_name, body, user_id::text, created_at FROM user_note
		WHERE table_name = $1 AND row_id = $2 AND column_name IS NOT NULL ORDER BY column_name, created_at DESC, note_id`, table, row)
	if err != nil {
		return nil, err
	}
	err = forRows(rows, func(r pgx.Rows) error {
		var col, value, user string
		var at time.Time
		if err := r.Scan(&col, &value, &user, &at); err != nil {
			return err
		}
		if value != "" { // an empty value withdraws the annotation
			out[col] = map[string]any{"value": value, "by": names[user], "at": at}
		}
		return nil
	})
	return out, err
}

// ------------------------------------------------------------ dashboard

// tileItem is one line of a dashboard tile.
type tileItem struct {
	Kind   string    `json:"kind,omitempty"`
	ID     string    `json:"id,omitempty"`
	CaseID string    `json:"caseId,omitempty"`
	Title  string    `json:"title"`
	Text   string    `json:"text,omitempty"`
	What   string    `json:"what,omitempty"`
	By     string    `json:"by,omitempty"`
	User   string    `json:"user,omitempty"`
	At     time.Time `json:"at"`
	Icon   string    `json:"icon"`
	Unseen bool      `json:"unseen,omitempty"`
	Table  string    `json:"table,omitempty"`
	Row    string    `json:"row,omitempty"`
	Group  string    `json:"group,omitempty"`
}

// dashboardLimit is how many lines a tile shows.
const dashboardLimit = 6

func preview(text string) string {
	if utf8.RuneCountInString(text) > 80 {
		return string([]rune(text)[:80]) + "…"
	}
	return text
}

func (s *Server) annotationRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/dashboard/flags", s.handleDashboardFlags)
	s.mux.HandleFunc("GET "+b+"/dashboard/annotations", s.handleDashboardAnnotations)
	s.mux.HandleFunc("GET "+b+"/dashboard/changes", s.handleDashboardAnnotations)
	s.mux.HandleFunc("GET "+b+"/bookmarks", s.handleBookmarks)
	s.mux.HandleFunc("GET "+b+"/notices", s.handleNotices)
}

// mergeTiles puts the write path's lines and the stand-in's together,
// newest first, up to the tile's limit.
func (s *Server) mergeTiles(w http.ResponseWriter, r *http.Request, mine []tileItem, limit int) {
	var more []tileItem
	if !s.fallbackJSON(w, r, &more) {
		return
	}
	all := append(mine, more...)
	slices.SortStableFunc(all, func(a, b tileItem) int { return b.At.Compare(a.At) })
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	writeJSON(w, http.StatusOK, all)
}

func (s *Server) handleDashboardFlags(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	mine := []tileItem{}
	if s.cfg.Annotation != nil && v.staff() {
		ns, err := pgx.CollectRows(mustQuery(s.cfg.Annotation.Pool.Query(ctx, `SELECT `+noteColumns+` FROM user_note n LEFT JOIN user_note_recipient r USING (note_id)
			WHERE n.is_flag GROUP BY n.note_id ORDER BY n.created_at DESC LIMIT 200`)), scanNote)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		groups, err := s.groupsOf(ctx, v.ID)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		names, err := s.userNames(ctx)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		for _, n := range ns {
			if len(mine) == dashboardLimit || !n.notifies(v.ID, groups) {
				continue
			}
			ref, _, err := s.recordOf(ctx, v, n.Table, workspaceID(n.Table, n.Row))
			if err != nil {
				s.readFailed(w, err)
				return
			}
			if !ref.visible() {
				continue
			}
			seen, err := s.annotationExists(ctx, `SELECT EXISTS (SELECT 1 FROM user_note_seen WHERE note_id::text = $1 AND user_id::text = $2)`, n.ID, v.ID)
			if err != nil {
				s.readFailed(w, err)
				return
			}
			seen = seen || n.User == v.ID
			mine = append(mine, tileItem{Kind: ref.Kind, ID: ref.ID, CaseID: ref.CaseID, Title: ref.Title, Text: preview(n.Body), By: names[n.User], At: n.At, Icon: "flag", Unseen: !seen})
		}
	}
	s.mergeTiles(w, r, mine, dashboardLimit)
}

func (s *Server) annotationExists(ctx context.Context, q string, args ...any) (ok bool, err error) {
	return ok, s.cfg.Annotation.Pool.QueryRow(ctx, q, args...).Scan(&ok)
}

// fieldLabels name the annotatable fields in the dashboard's words.
var fieldLabels = map[string]string{"opened": "Opened", "judge": "Judge", "caseType": "Case type", "stateLabel": "State",
	"name": "Name", "birthYear": "Born", "address": "Address", "phone": "Phone"}

// handleDashboardAnnotations lists recent annotations on records the
// viewer may see (the Recent changes and Annotations tiles).
func (s *Server) handleDashboardAnnotations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	mine := []tileItem{}
	if s.cfg.Annotation != nil && v.staff() {
		names, err := s.userNames(ctx)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		rows, err := s.cfg.Annotation.Pool.Query(ctx, `SELECT table_name, row_id::text, column_name, body, user_id::text, created_at FROM user_note
			WHERE column_name IS NOT NULL ORDER BY created_at DESC LIMIT 200`)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		type ann struct {
			table, row, col, value, user string
			at                           time.Time
		}
		var all []ann
		err = forRows(rows, func(r pgx.Rows) error {
			var a ann
			if err := r.Scan(&a.table, &a.row, &a.col, &a.value, &a.user, &a.at); err != nil {
				return err
			}
			all = append(all, a)
			return nil
		})
		if err != nil {
			s.readFailed(w, err)
			return
		}
		for _, a := range all {
			if len(mine) == dashboardLimit {
				break
			}
			ref, _, err := s.recordOf(ctx, v, a.table, a.row)
			if err != nil {
				s.readFailed(w, err)
				return
			}
			if !ref.visible() {
				continue
			}
			what := "Annotated " + fieldLabels[a.col] + ": " + preview(a.value)
			if a.value == "" {
				what = "Withdrew the annotation of " + fieldLabels[a.col]
			}
			mine = append(mine, tileItem{Kind: ref.Kind, ID: ref.ID, CaseID: ref.CaseID, Title: ref.Title, What: what, User: names[a.user], At: a.at, Icon: ref.Icon})
		}
	}
	s.mergeTiles(w, r, mine, dashboardLimit)
}

// bookmarkGroups orders and names the bookmark tile's groups, by table.
var bookmarkGroups = []struct{ table, label string }{{"court_case", "Cases"}, {"party", "Parties"}, {"hearing", "Hearings"}, {"task", "Tasks"}, {"account", "Accounts"}}

func bookmarkGroup(table string) int {
	return slices.IndexFunc(bookmarkGroups, func(g struct{ table, label string }) bool { return g.table == table })
}

// handleBookmarks lists the viewer's bookmarks of records they may still
// see, by kind and title, with the stand-in's.
func (s *Server) handleBookmarks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	all := []tileItem{}
	if s.cfg.Annotation != nil && v.ID != "" {
		rows, err := s.cfg.Annotation.Pool.Query(ctx, `SELECT table_name, row_id::text, created_at FROM user_note WHERE is_bookmark AND user_id::text = $1`, v.ID)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		type bm struct {
			table, row string
			at         time.Time
		}
		var bms []bm
		err = forRows(rows, func(r pgx.Rows) error {
			var b bm
			if err := r.Scan(&b.table, &b.row, &b.at); err != nil {
				return err
			}
			bms = append(bms, b)
			return nil
		})
		if err != nil {
			s.readFailed(w, err)
			return
		}
		for _, b := range bms {
			id := workspaceID(b.table, b.row)
			ref, _, err := s.recordOf(ctx, v, b.table, id)
			if err != nil {
				s.readFailed(w, err)
				return
			}
			if !ref.visible() {
				continue
			}
			all = append(all, tileItem{Kind: ref.Kind, ID: ref.ID, CaseID: ref.CaseID, Title: ref.Title, At: b.at, Icon: ref.Icon,
				Table: b.table, Row: id, Group: bookmarkGroups[bookmarkGroup(b.table)].label})
		}
	}
	var more []tileItem
	if !s.fallbackJSON(w, r, &more) {
		return
	}
	all = append(all, more...)
	slices.SortStableFunc(all, func(a, b tileItem) int {
		if ga, gb := bookmarkGroup(a.Table), bookmarkGroup(b.Table); ga != gb {
			return ga - gb
		}
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	})
	writeJSON(w, http.StatusOK, all)
}

// handleNotices adds the viewer's unseen notes and flags on the write
// path's records, and unseen court notices (ADR 0027), to the stand-in's count.
func (s *Server) handleNotices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var out struct {
		Count int `json:"count"`
	}
	if !s.fallbackJSON(w, r, &out) {
		return
	}
	if s.cfg.Annotation != nil && v.staff() {
		ns, err := pgx.CollectRows(mustQuery(s.cfg.Annotation.Pool.Query(ctx, `SELECT `+noteColumns+` FROM user_note n LEFT JOIN user_note_recipient r USING (note_id)
			WHERE NOT n.is_bookmark AND n.column_name IS NULL AND n.user_id::text <> $1
			AND NOT EXISTS (SELECT 1 FROM user_note_seen s WHERE s.note_id = n.note_id AND s.user_id::text = $1)
			GROUP BY n.note_id ORDER BY n.created_at DESC LIMIT 500`, v.ID)), scanNote)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		groups, err := s.groupsOf(ctx, v.ID)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		for _, n := range ns {
			if !n.notifies(v.ID, groups) {
				continue
			}
			ref, _, err := s.recordOf(ctx, v, n.Table, workspaceID(n.Table, n.Row))
			if err != nil {
				s.readFailed(w, err)
				return
			}
			if ref.visible() {
				out.Count++
			}
		}
	}
	n, err := s.unseenCourtNotices(ctx, v)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	out.Count += n
	writeJSON(w, http.StatusOK, out)
}

// ------------------------------------------------------------ live

// listenAnnotations hears the annotation writes of every API instance and
// pushes them, as live record changes, to the users who may see the
// record; a note or flag also becomes a notice to the users it notifies.
func (s *Server) listenAnnotations(ctx context.Context) {
	for ctx.Err() == nil {
		if err := s.listenAnnotationsOnce(ctx); err != nil && ctx.Err() == nil {
			s.cfg.Log.Warn("annotation listener stopped; reconnecting", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
		}
	}
}

func (s *Server) listenAnnotationsOnce(ctx context.Context) error {
	conn, err := s.cfg.Annotation.Listen(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "LISTEN openxcms_annotation"); err != nil {
		return err
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		var ev struct {
			Table, ID, User, Kind, Note string
		}
		if json.Unmarshal([]byte(n.Payload), &ev) == nil {
			s.publishAnnotation(ctx, ev.Table, ev.ID, ev.User, ev.Kind, ev.Note)
		}
	}
}

func (s *Server) publishAnnotation(ctx context.Context, table, id, author, kind, noteID string) {
	if kind == "task.pause" || kind == "task.resume" { // so is what they set aside
		s.hub.pushChange(author, "", "", []string{"/api/v1/queues", rowPath(table, id)})
		return
	}
	if kind == "bookmark.set" { // a bookmark is its author's alone
		s.hub.pushChange(author, "", "", []string{"/api/v1/bookmarks"})
		return
	}
	var note *storedNote
	if kind == "note.add" || kind == "note.flag" {
		if ns, err := pgx.CollectRows(mustQuery(s.cfg.Annotation.Pool.Query(ctx, `SELECT `+noteColumns+` FROM user_note n LEFT JOIN user_note_recipient r USING (note_id)
			WHERE n.note_id::text = $1 GROUP BY n.note_id`, noteID)), scanNote); err == nil && len(ns) == 1 {
			note = &ns[0]
		}
	}
	names, err := s.userNames(ctx)
	if err != nil {
		s.cfg.Log.Warn("live updates: names not read", "error", err)
		note = nil // the change is still pushed, without a notice from nobody
	}
	paths := []string{rowPath(table, id), "/api/v1/notices", "/api/v1/dashboard/flags", "/api/v1/dashboard/annotations", "/api/v1/dashboard/changes",
		"/api/v1/conversations", "/api/v1/conversations/notes"}
	if table == "court_case" || table == "party" {
		paths = append(paths, rowPath(table, id)+"/history")
	}
	for _, user := range s.hub.users() {
		v, err := s.viewerByID(ctx, user)
		if err != nil {
			return
		}
		ref, _, err := s.recordOf(ctx, v, table, id)
		if err != nil || !ref.visible() || !v.staff() {
			continue
		}
		s.hub.pushChange(user, table+"/"+id, "", paths)
		if note == nil || user == author {
			continue
		}
		if groups, err := s.groupsOf(ctx, user); err == nil && note.notifies(user, groups) {
			what := names[author] + " added a note to " + ref.Title
			if note.Flag {
				what = names[author] + " flagged " + ref.Title + ": " + preview(note.Body)
			}
			s.hub.push(user, map[string]any{"type": "notice", "text": what})
		}
	}
}

// seenRows reports which of the rows the viewer has opened (the annotation
// database's user_record_seen), by id.
func (s *Server) seenRows(ctx context.Context, v viewer, table string, rows []uuid.UUID) (map[string]bool, error) {
	out := map[string]bool{}
	if s.cfg.Annotation == nil || !v.staff() || len(rows) == 0 {
		return out, nil
	}
	ids, err := pgx.CollectRows(mustQuery(s.cfg.Annotation.Pool.Query(ctx, `SELECT row_id::text FROM user_record_seen
		WHERE user_id = $1 AND table_name = $2 AND row_id = ANY($3)`, v.ID, table, rows)), pgx.RowTo[string])
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// markSeen records that the viewer opened a record, and the first time
// refreshes the viewer's lists that show it as new. The caller has checked
// that the viewer may see the record.
func (s *Server) markSeen(ctx context.Context, v viewer, table string, row uuid.UUID, lists ...string) error {
	if s.cfg.Annotation == nil || !v.staff() {
		return nil
	}
	tag, err := s.cfg.Annotation.Pool.Exec(ctx, `INSERT INTO user_record_seen (user_id, table_name, row_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, v.ID, table, row)
	if err == nil && tag.RowsAffected() > 0 {
		s.hub.pushChange(v.ID, "", "", lists)
	}
	return err
}
