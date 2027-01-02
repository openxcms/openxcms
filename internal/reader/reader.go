// Package reader is the external reader service (cmd/reader, roadmap step
// 6, ADR 0030): a read-only API for attorneys and other approved external
// readers. Each reader signs in through the court's OIDC provider with
// this service's own client registration, and sees only the cases they
// have an active appearance in, and only what the court lets counsel see:
// the heading, parties, docket text and its non-confidential documents,
// and hearings. It has no command endpoint. Its one write is the audit of
// a read of restricted material, enqueued before the material is released.
//
// It reads the record only through the primary's external_* functions, as
// a database role that may do nothing else; reader_test checks that this
// package's SQL names no table.
package reader

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/objstore"
	"openxcms/internal/plaintext"
	"openxcms/internal/queue"
	"openxcms/internal/store"
	"openxcms/internal/websession"
)

// Config is what the service needs.
type Config struct {
	// Sessions signs readers in: a *websession.Manager (Client "reader",
	// with Accounts), or a development stand-in.
	Sessions Sessions
	External *store.External
	Queue    *store.Queue
	Objects  objstore.Store
	// Base is the path prefix the service is served under.
	Base string
	Log  *slog.Logger
}

// Sessions finds the signed-in reader and says whether a request that
// changes something came from the service's own page.
type Sessions interface {
	// Who is the reader, or "" if nobody is signed in. An error means that
	// the session could not be read.
	Who(*http.Request) (string, error)
	SameOrigin(*http.Request) bool
	Routes(mux *http.ServeMux, apiBase string)
}

var _ Sessions = (*websession.Manager)(nil)

// Accounts are the reader service's accounts: active external readers.
type Accounts struct{ External *store.External }

func (a Accounts) Find(ctx context.Context, issuer, subject string) (string, error) {
	var id *uuid.UUID
	if err := a.External.Pool.QueryRow(ctx, `SELECT external_account($1, $2)`, issuer, subject).Scan(&id); err != nil || id == nil {
		return "", err
	}
	return id.String(), nil
}

func (a Accounts) Active(ctx context.Context, userID, issuer, subject string) (bool, error) {
	var ok bool
	err := a.External.Pool.QueryRow(ctx, `SELECT external_session_ok($1::uuid, $2, $3)`, userID, issuer, subject).Scan(&ok)
	return ok, err
}

// Server is the service.
type Server struct {
	cfg Config
	mux *http.ServeMux
	api string
}

// New builds the service.
func New(cfg Config) *Server {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux(), api: cfg.Base + "/api/v1"}
	cfg.Sessions.Routes(s.mux, s.api)
	s.mux.HandleFunc("GET "+cfg.Base+"/{$}", s.handleIndex)
	s.mux.HandleFunc("GET "+s.api+"/me", s.handleMe)
	s.mux.HandleFunc("GET "+s.api+"/cases", s.handleCases)
	s.mux.HandleFunc("GET "+s.api+"/cases/{id}", s.handleCase)
	s.mux.HandleFunc("GET "+s.api+"/cases/{id}/documents/{doc}", s.handleDocument)
	return s
}

// Handle adds a route behind the service's sign-in. The attorney office
// service (internal/office) adds the office's own files beside the court's
// cases this way.
func (s *Server) Handle(pattern string, h http.HandlerFunc) { s.mux.HandleFunc(pattern, h) }

// User is the signed-in reader of a request to a route added by Handle.
func User(r *http.Request) string { return me(r) }

type userKey struct{}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if !plaintext.Address(r) {
		fail(w, http.StatusBadRequest, "The address holds characters that cannot be read.")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.cfg.Sessions.SameOrigin(r) {
		fail(w, http.StatusForbidden, "This request did not come from the reader service.")
		return
	}
	if !strings.HasPrefix(r.URL.Path, s.api+"/auth/") {
		me, err := s.cfg.Sessions.Who(r)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "try again"})
			return
		}
		if me == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Sign in to continue.", "signIn": s.api + "/auth/signin"})
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), userKey{}, me))
	}
	s.mux.ServeHTTP(w, r)
}

func me(r *http.Request) string { v, _ := r.Context().Value(userKey{}).(string); return v }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) readFailed(w http.ResponseWriter, err error) {
	s.cfg.Log.Error("read failed", "error", err)
	fail(w, http.StatusInternalServerError, "The record could not be read. Try again.")
}

// handleIndex is where a reader lands after signing in: the service's paths.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"me": s.api + "/me", "cases": s.api + "/cases", "signOut": s.api + "/auth/signout"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	out := map[string]string{"userId": me(r)}
	var name, initials, title string
	if err := s.cfg.External.Pool.QueryRow(r.Context(), `SELECT display_name, initials, role_title FROM external_user($1::uuid)`, me(r)).
		Scan(&name, &initials, &title); err != nil {
		s.readFailed(w, err)
		return
	}
	out["displayName"], out["initials"], out["roleTitle"] = name, initials, title
	writeJSON(w, http.StatusOK, out)
}

type caseHead struct {
	CaseID     string `json:"caseId"`
	Number     string `json:"caseNumber"`
	Caption    string `json:"caption"`
	State      string `json:"state"`
	Opened     string `json:"opened"`
	Sealed     bool   `json:"sealed"`
	Represents string `json:"represents,omitempty"`
}

func (s *Server) handleCases(w http.ResponseWriter, r *http.Request) {
	rows, err := s.cfg.External.Pool.Query(r.Context(), `SELECT case_id::text, case_number, caption, state, opened_at, disclosure, represents FROM external_cases($1::uuid)`, me(r))
	if err != nil {
		s.readFailed(w, err)
		return
	}
	out := []caseHead{}
	for rows.Next() {
		var c caseHead
		var opened time.Time
		var level string
		if err := rows.Scan(&c.CaseID, &c.Number, &c.Caption, &c.State, &opened, &level, &c.Represents); err != nil {
			rows.Close()
			s.readFailed(w, err)
			return
		}
		c.Opened, c.Sealed = opened.Format(time.DateOnly), level == "sealed"
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cases": out})
}

// head reads a case's heading and the reader's level for it; ok is false
// if it has answered (404 for a case the reader may not see, even one that
// exists).
func (s *Server) head(w http.ResponseWriter, r *http.Request) (caseHead, string, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "There is no such case, or you do not appear in it.")
		return caseHead{}, "", false
	}
	var c caseHead
	var opened time.Time
	var level string
	err = s.cfg.External.Pool.QueryRow(r.Context(), `SELECT case_id::text, case_number, caption, state, opened_at, disclosure FROM external_case($1::uuid, $2)`,
		me(r), id).Scan(&c.CaseID, &c.Number, &c.Caption, &c.State, &opened, &level)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "There is no such case, or you do not appear in it.")
		return c, "", false
	} else if err != nil {
		s.readFailed(w, err)
		return c, "", false
	}
	c.Opened, c.Sealed = opened.Format(time.DateOnly), level == "sealed"
	return c, level, true
}

// audit enqueues the audit of a read of restricted material and reports
// whether the material may be released: only once the audit command is in
// the queue database (ADR 0028).
func (s *Server) audit(w http.ResponseWriter, r *http.Request, caseID, read, row, level string) bool {
	if level != "sealed" && level != "confidential" {
		return true
	}
	tb, _ := json.Marshal(map[string]string{"caseId": caseID})
	in, _ := json.Marshal(map[string]string{"read": read, "row": row, "level": level})
	if _, err := queue.Enqueue(r.Context(), s.cfg.Queue, queue.Submission{Authority: me(r), RequestID: "read-" + uuid.NewString(), PartitionKey: caseID,
		CorrelationID: uuid.NewString(), Body: queue.Body{Type: "audit.read", Target: tb, Input: in}}); err != nil {
		s.cfg.Log.Error("audited read not recorded", "error", err)
		fail(w, http.StatusServiceUnavailable, "Your access to this restricted record could not be recorded, so it is not shown. Try again.")
		return false
	}
	return true
}

type party struct {
	Key  string `json:"participantKey"`
	Role string `json:"role"`
	Name string `json:"name"`
}

type entry struct {
	Number    int             `json:"number"`
	Text      string          `json:"text"`
	Entered   time.Time       `json:"entered"`
	FiledOn   *time.Time      `json:"filedOn,omitempty"`
	Documents json.RawMessage `json:"documents"`
}

type hearing struct {
	ID       string    `json:"hearingId"`
	Starts   time.Time `json:"starts"`
	Location string    `json:"location"`
	Purpose  string    `json:"purpose"`
	Outcome  string    `json:"outcome,omitempty"`
}

func (s *Server) handleCase(w http.ResponseWriter, r *http.Request) {
	c, level, ok := s.head(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	prows, err := s.cfg.External.Pool.Query(ctx, `SELECT participant_key, role, name FROM external_parties($1::uuid, $2::uuid)`, me(r), c.CaseID)
	parties, err := collect(prows, err, func(row pgx.CollectableRow) (party, error) {
		var p party
		return p, row.Scan(&p.Key, &p.Role, &p.Name)
	})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	drows, err := s.cfg.External.Pool.Query(ctx, `SELECT entry_number, text, entered_at, filed_on, documents FROM external_docket($1::uuid, $2::uuid)`, me(r), c.CaseID)
	docket, err := collect(drows, err, func(row pgx.CollectableRow) (entry, error) {
		var e entry
		return e, row.Scan(&e.Number, &e.Text, &e.Entered, &e.FiledOn, &e.Documents)
	})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	hrows, err := s.cfg.External.Pool.Query(ctx, `SELECT hearing_id::text, starts_at, location, purpose, outcome FROM external_hearings($1::uuid, $2::uuid)`, me(r), c.CaseID)
	hearings, err := collect(hrows, err, func(row pgx.CollectableRow) (hearing, error) {
		var h hearing
		return h, row.Scan(&h.ID, &h.Starts, &h.Location, &h.Purpose, &h.Outcome)
	})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if !s.audit(w, r, c.CaseID, "case", c.CaseID, level) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"case": c, "confidential": level == "confidential", "parties": parties, "docket": docket, "hearings": hearings})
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

// handleDocument sends a docket document's bytes, as an attachment.
func (s *Server) handleDocument(w http.ResponseWriter, r *http.Request) {
	c, level, ok := s.head(w, r)
	if !ok {
		return
	}
	doc, err := uuid.Parse(r.PathValue("doc"))
	if err != nil {
		fail(w, http.StatusNotFound, "There is no such document in this case, or it is not available to you.")
		return
	}
	var ref, mediaType, name string
	var size int64
	var sum []byte
	err = s.cfg.External.Pool.QueryRow(r.Context(), `SELECT storage_ref, media_type, file_name, byte_size, sha256 FROM external_document($1::uuid, $2::uuid, $3)`,
		me(r), c.CaseID, doc).Scan(&ref, &mediaType, &name, &size, &sum)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "There is no such document in this case, or it is not available to you.")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	if !s.audit(w, r, c.CaseID, "docketDocument", doc.String(), level) {
		return
	}
	data, err := s.cfg.Objects.Get(r.Context(), objstore.Ref(ref))
	if err != nil {
		s.readFailed(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", mediaType)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Digest", "sha-256="+base64.StdEncoding.EncodeToString(sum))
	_, _ = w.Write(data)
}
