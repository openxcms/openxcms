package configarea

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"openxcms/internal/binder"
	"openxcms/internal/plaintext"
	"openxcms/ui/roles"
)

//go:embed web
var web embed.FS

// Viewer is the signed-in person.
type Viewer struct {
	UserID string   `json:"userId"`
	Name   string   `json:"name"`
	Title  string   `json:"title"`
	Roles  []string `json:"roles"`
}

// Admin says whether the viewer is a System Admin, the only role that opens
// the configuration area and the data binder.
func (v Viewer) Admin() bool { return slices.Contains(v.Roles, roles.SystemAdmin) }

// Auth finds the signed-in staff member, if any.
type Auth interface {
	Viewer(r *http.Request) (Viewer, bool)
}

// Server serves the configuration area under Base (such as "/config").
type Server struct {
	Base  string
	Store *Store
	Auth  Auth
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
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ServeProtected(w, r, s.mux)
}

// maxChange is above every handler's own limit in both areas.
const maxChange = 1 << 20

// ServeProtected applies the configuration service's browser protections
// to both the configuration area and the data binder.
func ServeProtected(w http.ResponseWriter, r *http.Request, next http.Handler) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	if !plaintext.Address(r) {
		fail(w, http.StatusBadRequest, "", "the address holds characters that cannot be read")
		return
	}
	if strings.Contains(r.URL.Path, "/api/") {
		h.Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost && !sameOrigin(r) {
			fail(w, http.StatusForbidden, "", "a change must come from this page")
			return
		}
		if r.Method != http.MethodGet && r.Body != nil {
			// Each handler sets its own, smaller limit and reads this copy.
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxChange))
			if err != nil {
				fail(w, http.StatusRequestEntityTooLarge, "", "the change is too large")
				return
			}
			var v any
			if json.Unmarshal(raw, &v) == nil && !plaintext.Value(v) {
				fail(w, http.StatusBadRequest, "", "the text holds characters that cannot be saved")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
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
			fail(w, http.StatusUnauthorized, "", "sign in as the System Admin to see the configuration")
			return
		}
		if !v.Admin() {
			fail(w, http.StatusForbidden, "", "only the System Admin may open the configuration")
			return
		}
		h(w, r, v)
	}
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	v, ok := s.Auth.Viewer(r)
	ok = ok && v.Admin()
	out := map[string]any{"signedIn": ok}
	if ok {
		out["user"] = v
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
	Area     string         `json:"area"`
	Kind     string         `json:"kind"`
	File     *fileView      `json:"file,omitempty"`
	Facts    [][]string     `json:"facts"`
	Derived  [][]string     `json:"derived,omitempty"`
	Sections []sectionView  `json:"sections"`
	History  []HistoryEntry `json:"history"`
}

// fileView is a file item's file, shown read-only.
type fileView struct {
	Path   string `json:"path"`
	Format string `json:"format"`
	Text   string `json:"text"`
}

func (s *Server) itemView(ctx context.Context, it *Item) (itemView, error) {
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
		Facts: it.Facts, History: hist}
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

func (s *Server) handleItem(w http.ResponseWriter, r *http.Request, _ Viewer) {
	it := s.Store.Catalog.Item(r.PathValue("id"))
	if it == nil {
		fail(w, http.StatusNotFound, "", "no such item")
		return
	}
	view, err := s.itemView(r.Context(), it)
	if err != nil {
		s.failed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSave(w http.ResponseWriter, r *http.Request, v Viewer) {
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
	view, err := s.itemView(r.Context(), it)
	if err != nil {
		s.failed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changeSet": set, "item": view})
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
