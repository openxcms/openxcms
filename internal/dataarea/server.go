package dataarea

import (
	"context"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openxcms/internal/binder"
	"openxcms/internal/configarea"
	"openxcms/internal/testenv"
	"openxcms/ui/roles"
)

//go:embed web
var web embed.FS

const path = "/data/api/v1/data/"

type Server struct {
	email   bool
	zone    *time.Location
	auth    configarea.Auth
	pool    *pgxpool.Pool
	catalog map[string]*Catalog
}

// MountPage serves the data area's page and its files.
func MountPage(mux *http.ServeMux) {
	files, _ := fs.Sub(web, "web")
	mux.Handle("GET /data/", http.StripPrefix("/data", http.FileServerFS(files)))
	// SQLite is WebAssembly, which only its own worker may compile. (As
	// asm.js it overflowed the stack Firefox gives a worker.)
	mux.HandleFunc("GET /data/query-worker.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; connect-src 'self'")
		http.ServeFileFS(w, r, files, "query-worker.js")
	})
	mux.HandleFunc("GET /data/layout.js", binder.ServeLayout)
	mux.HandleFunc("GET /data/styles.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(binder.Styles())
	})
}

// Mount serves the binder and its presentation metadata. MountResults adds
// the results, which the workspace API computes for the same viewer.
func Mount(root *http.ServeMux, pool *pgxpool.Pool, auth configarea.Auth, ui string) error {
	return mount(root, pool, auth, ui, nil, nil)
}

func MountScheduled(ctx context.Context, root *http.ServeMux, pool *pgxpool.Pool, auth configarea.DevAdmin, ui string, email *Email) error {
	worker := &Scheduler{Pool: pool, Staff: auth}
	if email != nil {
		if err := email.Validate(); err != nil {
			return err
		}
		worker.Send = email.Send
	}
	return mount(root, pool, auth, ui, ctx, worker)
}

func (s *Server) enabled(method string) bool {
	return method == "binder" || (method == "email" && s.email)
}

func mount(root *http.ServeMux, pool *pgxpool.Pool, auth configarea.Auth, ui string, ctx context.Context, worker *Scheduler) error {
	cats, err := catalogs(filepath.Join(ui, "specs/clerk.ui.yaml"), filepath.Join(ui, "i18n/es.json"))
	if err != nil {
		return err
	}
	s := &Server{auth: auth, pool: pool, catalog: cats}
	s.zone, err = time.LoadLocation(cats["en"].Zone)
	if err != nil {
		return err
	}
	if worker != nil {
		worker.Zone = s.zone
		// Nothing exchanges data with a partner yet: development simulates.
		if testenv.Enabled() {
			worker.Runs = &Runs{Pool: pool, Zone: s.zone, Run: Simulate, Simulated: true}
			if err := Demo(ctx, pool, s.zone, time.Now()); err != nil {
				return err
			}
		}
		s.email = worker.Send != nil
		go worker.Run(ctx)
	}
	mux := http.NewServeMux()
	MountPage(mux)
	mux.HandleFunc("GET "+path+"schema", s.admin(s.schema))
	mux.HandleFunc("POST "+path+"designs", s.admin(s.saveDesign))
	mux.HandleFunc("POST "+path+"attributes", s.admin(s.attribute))
	mux.HandleFunc("GET "+path+"drafts", s.admin(s.draft))
	mux.HandleFunc("POST "+path+"drafts", s.admin(s.saveDraft))
	mux.HandleFunc("GET "+path+"catalog", s.admin(s.getCatalog))
	mux.HandleFunc("GET "+path+"integrations/{id}/{direction}", s.admin(s.getIntegration))
	mux.HandleFunc("POST "+path+"integrations/{id}/{direction}/{part}", s.admin(s.publish))
	mux.HandleFunc("POST "+path+"{id}/clone", s.admin(s.write(true)))
	mux.HandleFunc("POST "+path+"{id}", s.admin(s.write(false)))
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { configarea.ServeProtected(w, r, mux) })
	root.Handle("/data/", protected)
	return nil
}

// admitted answers 401 or 403 unless the viewer is a System Admin whose
// role opens Reports.
func admitted(w http.ResponseWriter, r *http.Request, auth configarea.Auth) (configarea.Viewer, bool) {
	v, ok := auth.Viewer(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return v, false
	}
	if !v.Admin() || !roles.AllowsView(v.Roles, "reports") {
		w.WriteHeader(http.StatusForbidden)
		return v, false
	}
	return v, true
}

type handler func(http.ResponseWriter, *http.Request, configarea.Viewer)

func (s *Server) admin(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := admitted(w, r, s.auth)
		if !ok {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		h(w, r, v)
	}
}

type integration struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	Directions []string `json:"directions"`
	Source     string   `json:"source,omitempty"` // of the published outgoing query
	SQL        string   `json:"sql,omitempty"`
}

func (s *Server) getCatalog(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	copies, err := s.list(r.Context(), v)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	originals, err := s.originals(r.Context())
	if err != nil {
		w.WriteHeader(503)
		return
	}
	// Expose the service's identity and published query, never its
	// connection settings.
	rows, err := s.pool.Query(r.Context(), `SELECT item_id,title,summary,directions,coalesce(d.body->>'source',''),coalesce(d.body->>'sql','')
 FROM config_item LEFT JOIN LATERAL (SELECT body FROM integration_revision WHERE integration_id=item_id AND direction='outgoing' AND part='definition'
  ORDER BY revision DESC LIMIT 1) d ON true
 WHERE kind='integration' AND retired_at IS NULL ORDER BY title,item_id`)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	services, err := pgx.CollectRows(rows, pgx.RowToStructByPos[integration])
	if err != nil {
		w.WriteHeader(503)
		return
	}
	cat := s.catalog["en"]
	if r.URL.Query().Get("lang") == "es" {
		cat = s.catalog["es"]
	}
	methods := []string{"binder"}
	if s.email {
		methods = append(methods, "email")
	}
	json.NewEncoder(w).Encode(struct {
		Methods []string `json:"methods"`
		*Catalog
		UserID       string        `json:"userId"`
		UserName     string        `json:"userName"`
		UserTitle    string        `json:"userTitle"`
		Copies       []Copy        `json:"copies"`
		Originals    []Copy        `json:"originals"`
		Integrations []integration `json:"integrations"`
	}{methods, cat, v.UserID, v.Name, v.Title, copies, originals, services})
}

func (s *Server) write(clone bool) handler {
	return func(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
		dec.DisallowUnknownFields()
		var in save
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			w.WriteHeader(400)
			return
		}
		id, status := s.save(r.Context(), v, r.PathValue("id"), clone, in)
		w.WriteHeader(status)
		if status == 200 {
			json.NewEncoder(w).Encode(map[string]string{"id": id})
		}
	}
}
