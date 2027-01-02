// Package office is the office service (cmd/counsel): the working files of
// law firms, prosecutors' and defenders' offices (ADR 0059), and of agencies
// that supervise people (ADR 0060), beside what the court lets their lawyers read.
//
// Offices share a service and a database, or one office has its own; the
// code is the same. Every statement runs in a transaction that names the
// office and the person, and the database's row security shows only that
// office's rows (migrations/annotation/0007 and 0008). An office's files are its own
// work product, never the court record: they live in an annotation
// database (ADR 0018), name a court case only by its ID, and what the court
// says about that case is read afresh, as the person asking, through the
// external reader's functions (ADR 0030).
package office

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/calendar"
	"openxcms/internal/objstore"
	"openxcms/internal/plaintext"
	"openxcms/internal/reader"
	"openxcms/internal/store"
	"openxcms/internal/webclient"
)

//go:embed web
var web embed.FS

// Styles are the page's own styles, which the judges' bench builds on.
func Styles() []byte {
	b, _ := web.ReadFile("web/office.css")
	return b
}

// Config is what the service needs beside the reader's configuration.
type Config struct {
	Reader reader.Config
	// Offices is the annotation database the offices' files are in.
	Offices *store.Annotation
	// Files returns where an office's documents are kept. Offices never
	// share one, so equal files are not joined across offices.
	Files func(office string) objstore.Store
	// Calendar computes deadlines from the court's published calendar.
	Calendar *calendar.Calendar
	// NoUploads refuses files, for a public demonstration. Drafts the
	// service makes from templates are still kept.
	NoUploads bool
	// Styles are the binder's, which the page is drawn on.
	Styles []byte
	// Now is the court's clock.
	Now func() time.Time
	Log *slog.Logger
}

// Server is the service.
type Server struct {
	cfg  Config
	mux  *http.ServeMux
	api  string
	page http.Handler
}

// MaxFile is the largest file an office may keep, held in memory while it
// is stored.
const MaxFile = 50 << 20

// New builds the service: the page at Base, the reader's API, and the
// offices' files under /api/v1/offices.
func New(cfg Config) *Server {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	base := cfg.Reader.Base
	r := reader.New(cfg.Reader)
	s := &Server{cfg: cfg, mux: http.NewServeMux(), api: base + "/api/v1/offices"}
	r.Handle("GET "+s.api, s.handleOffices)
	one := s.api + "/{office}"
	for pattern, h := range map[string]handler{
		"GET ":                          s.handleOffice,
		"GET /day":                      s.handleDay,
		"GET /matters":                  s.handleMatters,
		"GET /matters/{id}":             s.handleMatter,
		"GET /matters/{id}/activity":    s.handleActivity,
		"GET /matters/{id}/export":      s.handleExport,
		"GET /contacts":                 s.handleContacts,
		"GET /contacts/{id}":            s.handleContact,
		"GET /records/{kind}":           s.handleList,
		"POST /records/{kind}":          s.handleCreate,
		"PATCH /records/{kind}/{id}":    s.handleUpdate,
		"DELETE /records/{kind}/{id}":   s.handleRemove,
		"POST /conflicts":               law(s.handleConflicts),
		"POST /notes":                   s.handleNote,
		"DELETE /notes/{id}":            s.handleNoteRemove,
		"POST /notes/{id}/seen":         s.handleNoteSeen,
		"GET /cases/{id}/notes":         s.handleCaseNotes,
		"PUT /documents/{id}/file":      s.handleUpload,
		"GET /documents/{id}/file":      s.handleDownload,
		"POST /evidence/{id}/custody":   law(s.handleCustody),
		"POST /productions/{id}/send":   law(s.handleSend),
		"GET /productions/{id}/package": law(s.handlePackage),
		"POST /generate":                s.handleGenerate,
		"POST /batch":                   s.handleBatch,
		"POST /matters/{id}/assign":     s.handleAssign,
		"POST /draws":                   s.handleDraw,
		"GET /calendar":                 s.handleCalendar,
		"GET /calendar.ics":             s.handleICS,
		"GET /search":                   s.handleSearch,
		"GET /reports":                  s.handleReports,
		"GET /reports/{name}":           s.handleReport,
	} {
		method, path, _ := strings.Cut(pattern, " ")
		r.Handle(method+" "+one+path, s.in(h))
	}
	mine := base + "/api/v1/supervision"
	r.Handle("GET "+mine, s.handleOwnList)
	r.Handle("GET "+mine+"/{office}/{id}", s.own(s.handleOwn))
	r.Handle("POST "+mine+"/{office}/{id}/check-in", s.own(s.handleCheckIn))
	files, _ := fs.Sub(web, "web")
	static := http.StripPrefix(base, http.FileServerFS(files))
	s.mux.Handle(base+"/api/", r)
	s.mux.Handle(base+"/", static)
	s.mux.HandleFunc("GET "+base+"/styles.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(cfg.Styles)
	})
	// The warning before a session ends, shared with the court's own pages.
	s.mux.HandleFunc("GET "+base+"/session.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(webclient.Session)
	})
	s.mux.HandleFunc("GET "+base+"/session.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(webclient.SessionStyles)
	})
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	if !plaintext.Address(r) {
		http.Error(w, "The address holds characters that cannot be read.", http.StatusBadRequest)
		return
	}
	s.mux.ServeHTTP(w, r)
}

// Member is the signed-in person in one office.
type Member struct {
	UserID   string `json:"userId"`
	Name     string `json:"displayName"`
	Role     string `json:"role"`
	OfficeID string `json:"officeId"`
	Office   string `json:"officeName"`
	Type     string `json:"officeType"`
}

func (m Member) may(roles []string) bool { return slices.Contains(roles, m.Role) }

// problem is an answer other than success. Its code names a message in the
// page's catalog.
type problem struct {
	status int
	Code   string `json:"error"`
	Field  string `json:"field,omitempty"`
}

func (p problem) Error() string { return p.Code + " " + p.Field }

func bad(code, field string) error { return problem{http.StatusUnprocessableEntity, code, field} }

var (
	errMissing = problem{http.StatusNotFound, "notFound", ""}
	errRole    = problem{http.StatusForbidden, "notYourRole", ""}
	errStale   = problem{http.StatusConflict, "changedMeanwhile", ""}
)

// request is one request inside its office's transaction.
type request struct {
	context.Context
	tx pgx.Tx
	r  *http.Request
	me Member
}

type handler func(q *request) (any, error)

// law keeps a route for law offices, which alone have what it is about.
func law(h handler) handler {
	return func(q *request) (any, error) {
		if q.me.Type != Law {
			return nil, errMissing
		}
		return h(q)
	}
}

// file is an answer that is bytes to save, not JSON.
type file struct {
	name, mediaType string
	data            []byte
}

// scope names the office and the person for the rest of a transaction. Row
// security shows nothing until it has run.
func scope(ctx context.Context, tx pgx.Tx, office, user string) error {
	_, err := tx.Exec(ctx, `SELECT set_config('office.id', $1, true), set_config('office.user', $2, true)`, office, user)
	return err
}

func (s *Server) begin(ctx context.Context, office, user string, fn func(tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.cfg.Offices.Pool, func(tx pgx.Tx) error {
		if err := scope(ctx, tx, office, user); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('office.zone', $1, true)`, s.zone().String()); err != nil {
			return err
		}
		return fn(tx)
	})
}

// in runs a handler in the named office, if the person belongs to it. An
// office they do not belong to answers as one that does not exist.
func (s *Server) in(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("office"))
		if err != nil {
			s.answer(w, nil, errMissing)
			return
		}
		var out any
		err = s.begin(r.Context(), id.String(), reader.User(r), func(tx pgx.Tx) error {
			if _, err := tx.Exec(r.Context(), shareOffice, id.String()); err != nil {
				return err
			}
			m := Member{UserID: reader.User(r), OfficeID: id.String()}
			err := tx.QueryRow(r.Context(), `SELECT m.display_name, m.role, o.name, o.kind FROM office_member m JOIN office o USING (office_id)
				WHERE m.user_id = $1 AND m.active AND m.removed_at IS NULL AND o.moved_at IS NULL`, m.UserID).Scan(&m.Name, &m.Role, &m.Office, &m.Type)
			if errors.Is(err, pgx.ErrNoRows) {
				return errMissing
			} else if err != nil {
				return err
			}
			out, err = h(&request{r.Context(), tx, r, m})
			return err
		})
		s.answer(w, out, err)
	}
}

func (s *Server) answer(w http.ResponseWriter, out any, err error) {
	var p problem
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &p):
	case errors.As(err, &pg) && pg.Code == "23505":
		p = problem{http.StatusConflict, "alreadyExists", ""}
	case errors.As(err, &pg) && pg.Code == "23514": // a check the table makes, such as an end before its start
		p = problem{http.StatusUnprocessableEntity, "invalid", ""}
	case err != nil:
		s.cfg.Log.Error("office request failed", "error", redact(err))
		p = problem{http.StatusInternalServerError, "failed", ""}
	}
	if p.status != 0 {
		writeJSON(w, p.status, p)
		return
	}
	if f, ok := out.(file); ok {
		send(w, f)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// redact keeps values out of the log: PostgreSQL's detail quotes them.
func redact(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return "database error " + pg.Code + " " + pg.ConstraintName
	}
	return err.Error()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// handleOffices lists the offices the person belongs to. With one, the
// page opens it and never says there are others.
func (s *Server) handleOffices(w http.ResponseWriter, r *http.Request) {
	out := []Member{}
	err := s.begin(r.Context(), "", reader.User(r), func(tx pgx.Tx) error {
		rows, err := tx.Query(r.Context(), `SELECT m.user_id::text, m.display_name, m.role, o.office_id::text, o.name, o.kind
			FROM office_member m JOIN office o USING (office_id) WHERE m.active AND m.removed_at IS NULL AND o.moved_at IS NULL ORDER BY o.name`)
		out, err = collect(rows, err, func(row pgx.CollectableRow) (Member, error) {
			var m Member
			return m, row.Scan(&m.UserID, &m.Name, &m.Role, &m.OfficeID, &m.Office, &m.Type)
		})
		return err
	})
	s.answer(w, map[string]any{"userId": reader.User(r), "offices": out}, err)
}

func collect[T any](rows pgx.Rows, err error, fn pgx.RowToFunc[T]) ([]T, error) {
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, fn)
	if out == nil {
		out = []T{}
	}
	return out, err
}

// record is a row as the page sees it.
type record = map[string]any

func toRecord(raw []byte) (record, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var cols map[string]any
	if err := d.Decode(&cols); err != nil {
		return nil, err
	}
	out := record{}
	for k, v := range cols {
		if v == nil || k == "office_id" || k == "removed_at" || k == "storage_ref" {
			continue
		}
		out[camel(k)] = v
	}
	return out, nil
}

// rows reads records: any SELECT whose one column is a JSON object.
func (q *request) rows(sql string, args ...any) ([]record, error) {
	rows, err := q.tx.Query(q, sql, args...)
	return collect(rows, err, func(row pgx.CollectableRow) (record, error) {
		var raw []byte
		if err := row.Scan(&raw); err != nil {
			return nil, err
		}
		return toRecord(raw)
	})
}

func (q *request) row(sql string, args ...any) (record, error) {
	out, err := q.rows(sql, args...)
	if err == nil && len(out) == 0 {
		err = errMissing
	}
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (q *request) id(name string) (string, error) {
	id, err := uuid.Parse(q.r.PathValue(name))
	if err != nil {
		return "", errMissing
	}
	return id.String(), nil
}

// matter checks that the person may see a matter.
func (q *request) matter(id string) error {
	u, err := uuid.Parse(id)
	if err != nil {
		return errMissing
	}
	var ok bool
	if err := q.tx.QueryRow(q, `SELECT office_sees($1)`, u).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errMissing
	}
	return nil
}

// body reads a request's JSON.
func (q *request) body(v any) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(q.r.Body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		return nil, problem{http.StatusRequestEntityTooLarge, "tooLarge", ""}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || !plaintext.JSON(raw) {
		return nil, problem{http.StatusBadRequest, "badRequest", ""}
	}
	return raw, nil
}

// once claims a request ID. If the same request was already done, it
// returns what that one made, and the caller does nothing. The same ID with
// other content is refused.
func (q *request) once(requestID string, content []byte) (done bool, kind, id string, err error) {
	if requestID == "" || len(requestID) > 100 {
		return false, "", "", problem{http.StatusBadRequest, "badRequest", "requestId"}
	}
	if _, err = q.tx.Exec(q, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, q.me.OfficeID+q.me.UserID+requestID); err != nil {
		return
	}
	var digest string
	var rec *string
	err = q.tx.QueryRow(q, `SELECT digest, kind, record_id::text FROM office_activity WHERE user_id = $1 AND request_id = $2`, q.me.UserID, requestID).Scan(&digest, &kind, &rec)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", "", nil
	} else if err != nil {
		return
	}
	if digest != hash(q, content) {
		return false, "", "", problem{http.StatusConflict, "requestReused", "requestId"}
	}
	if rec != nil {
		id = *rec
	}
	return true, kind, id, nil
}

func hash(q *request, content []byte) string {
	h := sha256.New()
	h.Write([]byte(q.r.Method + " " + q.r.URL.RequestURI() + "\n"))
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}

// act is one line of the activity log.
type act struct {
	action, kind, id, matter string
	before                   record
	requestID                string
	content                  []byte
}

func (q *request) log(a act) error {
	null := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	var before, digest any
	if len(a.before) > 0 {
		before = a.before
	}
	if a.requestID != "" {
		digest = hash(q, a.content)
	}
	_, err := q.tx.Exec(q, `INSERT INTO office_activity (user_id, request_id, digest, action, kind, record_id, matter_id, before) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		q.me.UserID, null(a.requestID), digest, a.action, a.kind, null(a.id), null(a.matter), before)
	return err
}

func (s *Server) today() calendar.Date {
	if d, err := s.cfg.Calendar.Today(s.cfg.Now()); err == nil {
		return d
	}
	return calendar.DateOf(s.cfg.Now())
}

// zone is the court's time zone.
func (s *Server) zone() *time.Location {
	if l, err := s.cfg.Calendar.Location(s.today()); err == nil {
		return l
	}
	return time.UTC
}

func str(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return ""
}
