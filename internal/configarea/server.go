package configarea

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"openxcms/internal/binder"
)

//go:embed web
var web embed.FS

// ChangeRole is the workspace role that may change settings. Every other
// active staff member may view them.
const ChangeRole = "deployment_manager"

// Viewer is the signed-in person.
type Viewer struct {
	UserID string   `json:"userId"`
	Name   string   `json:"name"`
	Title  string   `json:"title"`
	Roles  []string `json:"roles"`
}

// CanChange says whether the viewer may change settings.
func (v Viewer) CanChange() bool { return slices.Contains(v.Roles, ChangeRole) }

// Auth finds the signed-in staff member, if any.
type Auth interface {
	Viewer(r *http.Request) (Viewer, bool)
}

// DevUsers lists and signs in development users (OPENXCMS_ENV=DEV only).
type DevUsers interface {
	Auth
	Users(ctx context.Context) ([]Viewer, error)
	SignIn(w http.ResponseWriter, r *http.Request, userID string) bool
	SignOut(w http.ResponseWriter, r *http.Request)
}

// Server serves the configuration area under Base (such as "/config").
type Server struct {
	Base  string
	Store *Store
	Auth  Auth
	Dev   DevUsers // nil outside development
	// Binder styles shared with the documentation binder, so both look alike.
	BinderStyles []byte
	Log          *slog.Logger

	mux *http.ServeMux
}

// Handler builds the routes.
func (s *Server) Handler() http.Handler {
	s.mux = http.NewServeMux()
	b := strings.TrimSuffix(s.Base, "/")
	page, _ := fs.Sub(web, "web")
	static := http.FileServerFS(page)
	s.mux.Handle("GET "+b+"/", http.StripPrefix(b, static))
	s.mux.HandleFunc("GET "+b+"/layout.js", binder.ServeLayout)
	s.mux.HandleFunc("GET "+b+"/styles.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write(s.BinderStyles)
	})
	s.mux.HandleFunc("GET "+b+"/api/me", s.handleMe)
	s.mux.HandleFunc("GET "+b+"/api/catalog", s.viewer(s.handleCatalog))
	s.mux.HandleFunc("GET "+b+"/api/items/{id}", s.viewer(s.handleItem))
	s.mux.HandleFunc("POST "+b+"/api/items/{id}", s.viewer(s.handleSave))
	if s.Dev != nil {
		s.mux.HandleFunc("GET "+b+"/api/dev/users", s.handleDevUsers)
		s.mux.HandleFunc("POST "+b+"/api/dev/session", s.handleDevSignIn)
		s.mux.HandleFunc("POST "+b+"/api/dev/sign-out", s.handleDevSignOut)
	}
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ServeProtected(w, r, s.mux)
}

// ServeProtected applies the configuration service's browser protections
// to both the configuration area and the data binder.
func ServeProtected(w http.ResponseWriter, r *http.Request, next http.Handler) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	if strings.Contains(r.URL.Path, "/api/") {
		h.Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost && !sameOrigin(r) {
			fail(w, http.StatusForbidden, "", "a change must come from this page")
			return
		}
	}
	next.ServeHTTP(w, r)
}

// sameOrigin refuses a cross-site POST: it must be JSON, and an Origin, if
// sent, must be this host.
func sameOrigin(r *http.Request) bool {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return false
	}
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return o == scheme+"://"+r.Host
}

type viewerHandler func(w http.ResponseWriter, r *http.Request, v Viewer)

func (s *Server) viewer(h viewerHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := s.Auth.Viewer(r)
		if !ok {
			fail(w, http.StatusUnauthorized, "", "sign in as court staff to see the configuration")
			return
		}
		h(w, r, v)
	}
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	v, ok := s.Auth.Viewer(r)
	out := map[string]any{"signedIn": ok, "dev": s.Dev != nil}
	if ok {
		out["user"] = v
		out["canChange"] = v.CanChange()
	}
	writeJSON(w, http.StatusOK, out)
}

type tile struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Icon    string   `json:"icon"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags"`
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request, _ Viewer) {
	c := s.Store.Catalog
	type area struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Footer string `json:"footer"`
		Items  []tile `json:"items"`
	}
	out := struct {
		Brand  Brand  `json:"brand"`
		Notice string `json:"notice"`
		Areas  []area `json:"areas"`
	}{Brand: c.Brand, Notice: c.Notice}
	for _, a := range c.Areas {
		x := area{ID: a.ID, Label: a.Label, Footer: a.Footer}
		for _, it := range a.Items {
			x.Items = append(x.Items, tile{it.ID, it.Title, it.Icon, it.Summary, it.Tags})
		}
		out.Areas = append(out.Areas, x)
	}
	writeJSON(w, http.StatusOK, out)
}

type settingView struct {
	Setting
	Value
}

type sectionView struct {
	Label    string        `json:"label"`
	Settings []settingView `json:"settings"`
}

type itemView struct {
	tile
	Area      string         `json:"area"`
	Kind      string         `json:"kind"`
	File      *fileView      `json:"file,omitempty"`
	Facts     [][]string     `json:"facts"`
	Derived   [][]string     `json:"derived,omitempty"`
	Sections  []sectionView  `json:"sections"`
	History   []HistoryEntry `json:"history"`
	CanChange bool           `json:"canChange"`
}

// fileView is a file item's file, shown read-only.
type fileView struct {
	Path   string `json:"path"`
	Format string `json:"format"`
	Text   string `json:"text"`
}

func (s *Server) itemView(ctx context.Context, it *Item, v Viewer) (itemView, error) {
	if it.IsFile() {
		// A file has no settings and no history here: it is changed by
		// review where it is kept, never on the page.
		facts := append([][]string{{"File", it.File}, {"Format", it.Format()}}, it.Facts...)
		return itemView{tile: tile{it.ID, it.Title, it.Icon, it.Summary, it.Tags}, Area: it.Area(), Kind: it.Kind,
			File: &fileView{Path: it.File, Format: it.Format(), Text: it.Text()}, Facts: facts,
			Sections: []sectionView{}, History: []HistoryEntry{}}, nil
	}
	vals, err := s.Store.Values(ctx, it)
	if err != nil {
		return itemView{}, err
	}
	hist, err := s.Store.History(ctx, it, 50)
	if err != nil {
		return itemView{}, err
	}
	out := itemView{tile: tile{it.ID, it.Title, it.Icon, it.Summary, it.Tags}, Area: it.Area(), Kind: it.Kind,
		Facts: it.Facts, History: hist, CanChange: v.CanChange()}
	if out.Facts == nil {
		out.Facts = [][]string{}
	}
	for _, sec := range it.Sections() {
		sv := sectionView{Label: sec.Label}
		for _, st := range sec.Settings {
			sv.Settings = append(sv.Settings, settingView{Setting: st, Value: vals[st.Key]})
		}
		out.Sections = append(out.Sections, sv)
	}
	out.Derived = derived(it, vals)
	return out, nil
}

// derived are values worked out from the settings, shown with them: for the
// primary, the one slot limit PostgreSQL applies, which is the largest of
// the replicas' WAL limits.
func derived(it *Item, vals map[string]Value) [][]string {
	if it.Kind != "primary" {
		return nil
	}
	largest, from := 0.0, ""
	for _, sec := range it.Sections() { // in catalog order, so a tie names the first replica
		for _, st := range sec.Settings {
			f, ok := vals[st.Key].Value.(float64)
			if ok && strings.HasPrefix(st.Key, "wal_limit.") && f > largest {
				largest, from = f, strings.TrimPrefix(st.Key, "wal_limit.")
			}
		}
	}
	if from == "" {
		return nil
	}
	return [][]string{{"max_slot_wal_keep_size to apply", strconv.FormatFloat(largest, 'f', -1, 64) + " MB (the largest replica limit, " + from + ")"}}
}

func (s *Server) handleItem(w http.ResponseWriter, r *http.Request, v Viewer) {
	it := s.Store.Catalog.Item(r.PathValue("id"))
	if it == nil {
		fail(w, http.StatusNotFound, "", "no such item")
		return
	}
	view, err := s.itemView(r.Context(), it, v)
	if err != nil {
		s.failed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSave(w http.ResponseWriter, r *http.Request, v Viewer) {
	if !v.CanChange() {
		fail(w, http.StatusForbidden, "", "only a deployment manager may change the configuration")
		return
	}
	it := s.Store.Catalog.Item(r.PathValue("id"))
	if it == nil {
		fail(w, http.StatusNotFound, "", "no such item")
		return
	}
	if it.IsFile() {
		fail(w, http.StatusBadRequest, "", "a configuration file is changed by review where it is kept, not here")
		return
	}
	var save Save
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&save); err != nil {
		fail(w, http.StatusBadRequest, "", "the request is not a save")
		return
	}
	save.Reason = strings.TrimSpace(save.Reason)
	set, err := s.Store.Apply(r.Context(), it, Who{UserID: v.UserID, Name: v.Name}, save)
	var fe *FieldError
	switch {
	case errors.As(err, &fe):
		fail(w, http.StatusBadRequest, fe.Key, fe.Err.Error())
		return
	case errors.Is(err, ErrConflict):
		fail(w, http.StatusConflict, "", err.Error())
		return
	case errors.Is(err, ErrNoChange):
		fail(w, http.StatusBadRequest, "", err.Error())
		return
	case err != nil:
		s.failed(w, err)
		return
	}
	view, err := s.itemView(r.Context(), it, v)
	if err != nil {
		s.failed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changeSet": set, "item": view})
}

func (s *Server) handleDevUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Dev.Users(r.Context())
	if err != nil {
		s.failed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleDevSignIn(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"userId"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in) != nil || !s.Dev.SignIn(w, r, in.UserID) {
		fail(w, http.StatusBadRequest, "", "no such development user")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDevSignOut(w http.ResponseWriter, r *http.Request) {
	s.Dev.SignOut(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) failed(w http.ResponseWriter, err error) {
	if s.Log != nil {
		s.Log.Error("config request failed", "error", err)
	}
	fail(w, http.StatusServiceUnavailable, "", "the configuration database could not be reached")
}

func fail(w http.ResponseWriter, status int, key, msg string) {
	out := map[string]string{"error": msg}
	if key != "" {
		out["key"] = key
	}
	writeJSON(w, status, out)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// SessionTTL is how long a development sign-in lasts.
const SessionTTL = 8 * time.Hour
