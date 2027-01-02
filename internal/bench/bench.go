// Package bench is the judges' bench (ADR 0065): a judge's own notes, marks
// on documents, folders, work, matters under advisement, order drafts, and
// calendar marks, served by the court's API beside its other reads.
//
// These are the judge's working papers, not the court record. They live in
// an annotation database of their own (ADR 0018), apart from the court
// staff's. Every statement runs in a transaction that names whose bench it
// is and who is asking, and the database's row security shows the judge
// everything, someone the judge let in only what is not private, and
// anyone else nothing (migrations/annotation/0010_judges.sql).
//
// What the court says about a case is never kept here. A row names a case
// by its ID, and each answer looks the case up as the person asking, so a
// case they may no longer see takes its rows with it.
package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/calendar"
	"openxcms/internal/forms"
	"openxcms/internal/plaintext"
	"openxcms/internal/store"
)

// Role is the workspace role whose holders have a bench.
const Role = "judge"

// Person is one of the court's staff.
type Person struct {
	ID    string `json:"userId"`
	Name  string `json:"displayName"`
	Title string `json:"roleTitle"`
	Judge bool   `json:"judge"`
}

// Case is a case as a list names it. The caption of a sealed case is not given.
type Case struct {
	ID      string `json:"id"`
	Number  string `json:"number"`
	Caption string `json:"caption"`
}

// Hearing is one setting on the court's calendar.
type Hearing struct {
	ID        string    `json:"id"`
	CaseID    string    `json:"caseId"`
	Number    string    `json:"caseNumber"`
	Caption   string    `json:"caseCaption"`
	Type      string    `json:"hearingType"`
	Courtroom string    `json:"courtroom"`
	Officer   string    `json:"officer"`
	Status    string    `json:"status"`
	Label     string    `json:"statusLabel"`
	Start     time.Time `json:"start"`
}

// Court is what the bench asks of the court's API. Every answer is for the
// person who made the request, under the court's own rules.
type Court interface {
	// Me is the signed-in person, with an empty ID if there is none.
	Me(r *http.Request) (Person, error)
	// People are the court's active staff.
	People(ctx context.Context) ([]Person, error)
	// Cases returns those of the cases the person may see now.
	Cases(r *http.Request, ids []string) (map[string]Case, error)
	// Hearings the person may see, from one day up to another.
	Hearings(r *http.Request, from, to calendar.Date) ([]Hearing, error)
	// Docket is the number and day of a case's last docket entry.
	Docket(r *http.Request, caseID string) (last int, entered string, err error)
	// Today is the court's date and time zone now.
	Today(ctx context.Context) (calendar.Date, *time.Location, time.Time, error)
}

// Config is what the bench needs.
type Config struct {
	DB    *store.Annotation // the judges' annotation database
	Court Court
	Forms *forms.Library
	Base  string // the path it is served under, such as /workspace/api/v1/bench
	Log   *slog.Logger
}

// Server answers the bench's requests.
type Server struct {
	cfg Config
	mux *http.ServeMux
}

// Routes are the bench's own, under {judge} unless they begin with a bar.
func (s *Server) routes() map[string]handler {
	return map[string]handler{
		"GET ":                        s.handleBench,
		"GET /day":                    s.handleDay,
		"GET /calendar.ics":           s.handleICS,
		"PUT /marks/{hearing}":        s.handleMark,
		"GET /desk":                   s.handleDesk,
		"GET /cases/{case}":           s.handleCase,
		"GET /search":                 s.handleSearch,
		"GET /advisement":             s.handleAdvisement,
		"GET /records/{kind}":         s.handleList,
		"POST /records/{kind}":        s.handleCreate,
		"PATCH /records/{kind}/{id}":  s.handleChange,
		"DELETE /records/{kind}/{id}": s.handleRemove,
		"GET /drafts/{id}/preview":    s.handlePreview,
		"PUT /preferences":            s.handlePreferences,
		"GET /export":                 s.handleExport,
		"POST /erase":                 s.handleErase,
	}
}

// New builds the bench's handler.
func New(cfg Config) *Server {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET "+cfg.Base, s.handleBenches)
	for pattern, h := range s.routes() {
		method, path, _ := strings.Cut(pattern, " ")
		s.mux.HandleFunc(method+" "+cfg.Base+"/{judge}"+path, s.in(h))
	}
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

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
	errReading = problem{http.StatusForbidden, "readOnly", ""}
	errJudge   = problem{http.StatusForbidden, "judgeOnly", ""}
	errStale   = problem{http.StatusConflict, "changedMeanwhile", ""}
)

// request is one request inside a transaction on one bench.
type request struct {
	context.Context
	tx    pgx.Tx
	r     *http.Request
	me    Person
	judge Person
	own   bool // the judge's own request
	write bool // the person may add and change
	today calendar.Date
	zone  *time.Location
	now   time.Time
}

type handler func(q *request) (any, error)

// file is an answer that is bytes, not JSON.
type file struct {
	name, mediaType string
	data            []byte
}

// begin runs fn in a transaction that names the bench and the person. Row
// security shows nothing until it has.
func (s *Server) begin(ctx context.Context, judge, user string, fn func(tx pgx.Tx, today calendar.Date, zone *time.Location, now time.Time) error) error {
	today, zone, now, err := s.cfg.Court.Today(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.cfg.DB.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('judge.id', $1, true), set_config('judge.user', $2, true), set_config('judge.today', $3, true)`,
			judge, user, today.String()); err != nil {
			return err
		}
		return fn(tx, today, zone, now)
	})
}

// jsonBody refuses a change another site's form could send.
func jsonBody(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	t, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	site := r.Header.Get("Sec-Fetch-Site")
	return t == "application/json" && (site == "" || site == "same-origin")
}

// in runs a handler on the named bench. A bench the person may not open
// answers as one that does not exist.
func (s *Server) in(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := s.open(r, h)
		s.answer(w, out, err)
	}
}

func (s *Server) open(r *http.Request, h handler) (out any, err error) {
	if !jsonBody(r) {
		return nil, problem{http.StatusForbidden, "badRequest", ""}
	}
	me, err := s.cfg.Court.Me(r)
	if err != nil {
		return nil, err
	}
	if me.ID == "" {
		return nil, problem{http.StatusUnauthorized, "signIn", ""}
	}
	id, err := uuid.Parse(r.PathValue("judge"))
	if err != nil {
		return nil, errMissing
	}
	judge := me
	if id.String() != me.ID {
		people, err := s.cfg.Court.People(r.Context())
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(people, func(p Person) bool { return p.ID == id.String() })
		if i < 0 {
			return nil, errMissing
		}
		judge = people[i]
	}
	if !judge.Judge {
		return nil, errMissing
	}
	err = s.begin(r.Context(), judge.ID, me.ID, func(tx pgx.Tx, today calendar.Date, zone *time.Location, now time.Time) error {
		q := &request{Context: r.Context(), tx: tx, r: r, me: me, judge: judge, today: today, zone: zone, now: now, own: judge.ID == me.ID}
		if q.own {
			q.write = true
		} else {
			var reads bool
			if err := tx.QueryRow(q, `SELECT judge_shares(false), judge_shares(true)`).Scan(&reads, &q.write); err != nil {
				return err
			}
			if !reads {
				return errMissing
			}
		}
		out, err = h(q)
		return err
	})
	return out, err
}

func (s *Server) answer(w http.ResponseWriter, out any, err error) {
	var p problem
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &p):
	case errors.As(err, &pg) && pg.Code == "23505":
		p = problem{http.StatusConflict, "alreadyExists", ""}
	case errors.As(err, &pg) && (pg.Code == "23514" || pg.Code == "23503"):
		p = problem{http.StatusUnprocessableEntity, "invalid", ""}
	case errors.As(err, &pg) && pg.Code == "42501": // row security refused the row
		p = errReading
	case err != nil:
		s.cfg.Log.Error("bench request failed", "error", redact(err))
		p = problem{http.StatusInternalServerError, "failed", ""}
	}
	if p.status != 0 {
		writeJSON(w, p.status, p)
		return
	}
	if f, ok := out.(file); ok {
		h := w.Header()
		h.Set("Content-Type", f.mediaType)
		h.Set("X-Content-Type-Options", "nosniff")
		if f.name != "" {
			h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.name}))
		} else {
			h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
		}
		_, _ = w.Write(f.data)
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

// handleBenches lists the benches the person may open: their own, if they
// are a judge, and those whose judge let them in.
func (s *Server) handleBenches(w http.ResponseWriter, r *http.Request) {
	out, err := s.benches(r)
	s.answer(w, out, err)
}

type benchRef struct {
	Person
	Own       bool   `json:"own"`
	MayChange bool   `json:"mayChange"`
	UntilOn   string `json:"untilOn,omitempty"`
}

func (s *Server) benches(r *http.Request) (any, error) {
	me, err := s.cfg.Court.Me(r)
	if err != nil {
		return nil, err
	}
	if me.ID == "" {
		return nil, problem{http.StatusUnauthorized, "signIn", ""}
	}
	list := []benchRef{}
	if me.Judge {
		list = append(list, benchRef{Person: me, Own: true, MayChange: true})
	}
	people, err := s.cfg.Court.People(r.Context())
	if err != nil {
		return nil, err
	}
	err = s.begin(r.Context(), "", me.ID, func(tx pgx.Tx, today calendar.Date, _ *time.Location, _ time.Time) error {
		rows, err := tx.Query(r.Context(), `SELECT judge_id::text, may_change, COALESCE(until_on::text, '') FROM judge_grant
			WHERE user_id = judge_user() AND (until_on IS NULL OR until_on >= judge_today())`)
		if err != nil {
			return err
		}
		var id, until string
		var change bool
		_, err = pgx.ForEachRow(rows, []any{&id, &change, &until}, func() error {
			if i := slices.IndexFunc(people, func(p Person) bool { return p.ID == id && p.Judge }); i >= 0 {
				list = append(list, benchRef{people[i], false, change, until})
			}
			return nil
		})
		return err
	})
	return map[string]any{"me": me, "benches": list}, err
}

// ---------------------------------------------------------------- records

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
		if v == nil || k == "judge_id" || k == "request_id" {
			continue
		}
		if s, ok := v.(string); ok && (k == "start_time" || k == "end_time") {
			v = s[:min(len(s), 5)]
		}
		out[camel(k)] = v
	}
	return out, nil
}

// rows reads records: any SELECT whose one column is a JSON object.
func (q *request) rows(sql string, args ...any) ([]record, error) {
	rows, err := q.tx.Query(q, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (record, error) {
		var raw []byte
		if err := row.Scan(&raw); err != nil {
			return nil, err
		}
		return toRecord(raw)
	})
	if out == nil {
		out = []record{}
	}
	return out, err
}

func (q *request) one(k *Kind, id string) (record, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, errMissing
	}
	out, err := q.rows(`SELECT to_jsonb(t) FROM `+k.Table+` t WHERE judge_id = judge_current() AND record_id = $1`, u)
	if err == nil && len(out) == 0 {
		err = errMissing
	}
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

// onCases adds each record's case, and leaves out records on a case the
// person may not see now. hidden is how many were left out.
func (s *Server) onCases(q *request, lists ...*[]record) (hidden int, err error) {
	var ids []string
	for _, l := range lists {
		for _, rec := range *l {
			if id, _ := rec["caseId"].(string); id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	cases := map[string]Case{}
	if len(ids) > 0 {
		if cases, err = s.cfg.Court.Cases(q.r, ids); err != nil {
			return 0, err
		}
	}
	for _, l := range lists {
		*l = slices.DeleteFunc(*l, func(rec record) bool {
			id, _ := rec["caseId"].(string)
			if id == "" {
				return false
			}
			c, ok := cases[id]
			if !ok {
				hidden++
				return true
			}
			rec["case"] = c
			return false
		})
	}
	return hidden, nil
}

// sees refuses a case the person may not see.
func (s *Server) sees(q *request, id string) error {
	if !reCase.MatchString(id) {
		return errMissing
	}
	got, err := s.cfg.Court.Cases(q.r, []string{id})
	if err == nil && len(got) == 0 {
		err = errMissing
	}
	return err
}

func (q *request) body(v any) error {
	raw, err := io.ReadAll(io.LimitReader(q.r.Body, 512<<10+1))
	if err != nil || len(raw) > 512<<10 {
		return problem{http.StatusRequestEntityTooLarge, "tooLarge", ""}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || !plaintext.JSON(raw) {
		return problem{http.StatusBadRequest, "badRequest", ""}
	}
	return nil
}

func (q *request) kind() (*Kind, error) {
	k := kindOf(q.r.PathValue("kind"))
	if k == nil || (k.Share == never && !q.own) {
		return nil, errMissing
	}
	return k, nil
}

func (s *Server) list(q *request, k *Kind) ([]record, error) {
	return q.rows(`SELECT to_jsonb(t) FROM ` + k.Table + ` t WHERE judge_id = judge_current() ORDER BY ` + k.Sort + ` LIMIT 1000`)
}

func (s *Server) handleList(q *request) (any, error) {
	k, err := q.kind()
	if err != nil {
		return nil, err
	}
	out, err := s.list(q, k)
	if err != nil {
		return nil, err
	}
	hidden, err := s.onCases(q, &out)
	return map[string]any{"records": out, "hidden": hidden}, err
}

// change is what a person sends to add or change a record.
type change struct {
	RequestID string         `json:"requestId"`
	Revision  int            `json:"revision"`
	Private   *bool          `json:"private"`
	Values    map[string]any `json:"values"`
}

// columns checks the values sent against the kind. old is nil for a new record.
func (s *Server) columns(q *request, k *Kind, in change, old record) (map[string]any, error) {
	cols := map[string]any{}
	for name := range in.Values {
		if !k.has(name) {
			return nil, bad("invalid", name)
		}
	}
	for _, f := range k.Fields {
		raw, sent := in.Values[f.Name]
		if !sent {
			if old != nil {
				continue
			}
			if raw = f.Default; raw == nil && !f.Required {
				continue
			}
			if n, ok := raw.(int); ok {
				raw = json.Number(itoa(n))
			}
		} else if old != nil && f.Once {
			return nil, bad("fixed", f.Name)
		} else if f.Judge && !q.own {
			return nil, errJudge
		}
		v, ok := f.value(raw)
		if !ok {
			if raw == nil || raw == "" {
				return nil, bad("required", f.Name)
			}
			return nil, bad("invalid", f.Name)
		}
		cols[column(f.Name)] = v
	}
	if id, ok := cols["case_id"].(string); ok {
		if err := s.sees(q, id); errors.Is(err, errMissing) {
			return nil, bad("noCase", "caseId")
		} else if err != nil {
			return nil, err
		}
	}
	switch {
	case k.Share == open:
		cols["private"] = false
	case k.Share == never:
		cols["private"] = true
	case !q.own:
		if in.Private != nil && *in.Private {
			return nil, errJudge
		}
		cols["private"] = false
	case in.Private != nil:
		cols["private"] = *in.Private
	case old == nil:
		cols["private"] = true
	}
	return cols, s.rules(q, k, cols, old)
}

func (s *Server) handleCreate(q *request) (any, error) {
	k, err := q.kind()
	if err != nil {
		return nil, err
	}
	if !q.write {
		return nil, errReading
	}
	var in change
	if err := q.body(&in); err != nil {
		return nil, err
	}
	if in.RequestID == "" || len(in.RequestID) > 100 {
		return nil, problem{http.StatusBadRequest, "badRequest", "requestId"}
	}
	// The same request again answers with what the first one made.
	done, err := q.rows(`SELECT to_jsonb(t) FROM `+k.Table+` t WHERE judge_id = judge_current() AND created_by = judge_user() AND request_id = $1`, in.RequestID)
	if err != nil || len(done) > 0 {
		if err != nil {
			return nil, err
		}
		return done[0], nil
	}
	cols, err := s.columns(q, k, in, nil)
	if err != nil {
		return nil, err
	}
	id := uuid.New()
	cols["record_id"], cols["request_id"] = id, in.RequestID
	names, marks, args := []string{}, []string{}, []any{}
	for c, v := range cols {
		names, args = append(names, c), append(args, v)
		marks = append(marks, "$"+itoa(len(args)))
	}
	if _, err := q.tx.Exec(q, `INSERT INTO `+k.Table+` (`+strings.Join(names, ", ")+`) VALUES (`+strings.Join(marks, ", ")+`)`, args...); err != nil {
		return nil, err
	}
	return q.one(k, id.String())
}

func (s *Server) handleChange(q *request) (any, error) {
	k, err := q.kind()
	if err != nil {
		return nil, err
	}
	if !q.write {
		return nil, errReading
	}
	old, err := q.one(k, q.r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	var in change
	if err := q.body(&in); err != nil {
		return nil, err
	}
	cols, err := s.columns(q, k, in, old)
	if err != nil {
		return nil, err
	}
	sets, args := []string{}, []any{old["recordId"], in.Revision}
	for c, v := range cols {
		args = append(args, v)
		sets = append(sets, c+" = $"+itoa(len(args)))
	}
	if len(sets) == 0 {
		return old, nil
	}
	tag, err := q.tx.Exec(q, `UPDATE `+k.Table+` SET `+strings.Join(sets, ", ")+`, updated_by = judge_user(), updated_at = now(), revision = revision + 1
		WHERE judge_id = judge_current() AND record_id = $1 AND revision = $2`, args...)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, errStale
	}
	return q.one(k, old["recordId"].(string))
}

// handleRemove deletes a record for good: these are the judge's own papers,
// and nothing of the court's depends on them.
func (s *Server) handleRemove(q *request) (any, error) {
	k, err := q.kind()
	if err != nil {
		return nil, err
	}
	if !q.write {
		return nil, errReading
	}
	old, err := q.one(k, q.r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	tag, err := q.tx.Exec(q, `DELETE FROM `+k.Table+` WHERE judge_id = judge_current() AND record_id = $1`, old["recordId"])
	if err == nil && tag.RowsAffected() == 0 {
		err = errJudge // someone else's record, which only the judge may remove
	}
	return map[string]bool{"removed": err == nil}, err
}
