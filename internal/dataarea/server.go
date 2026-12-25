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
	"openxcms/ui/roles"
)

//go:embed web
var web embed.FS

const path = "/workspace/api/v1/data/"

type Server struct {
	email   bool
	auth    configarea.Auth
	pool    *pgxpool.Pool
	catalog map[string]*Catalog
}

// Mount uses the workspace session for definitions and results alike.
// The configuration service handles only the presentation metadata.
func Mount(root *http.ServeMux, pool *pgxpool.Pool, auth configarea.Auth, ui string) error {
	return mount(root, pool, auth, ui, nil, nil)
}

func MountScheduled(ctx context.Context, root *http.ServeMux, pool *pgxpool.Pool, auth configarea.DevAuth, ui string, email *Email) error {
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
	if worker != nil {
		worker.Zone, err = time.LoadLocation(cats["en"].Zone)
		if err != nil {
			return err
		}
		s.email = worker.Send != nil
		go worker.Run(ctx)
	}
	mux := http.NewServeMux()
	files, _ := fs.Sub(web, "web")
	mux.Handle("GET /data/", http.StripPrefix("/data", http.FileServerFS(files)))
	mux.HandleFunc("GET /data/layout.js", binder.ServeLayout)
	mux.HandleFunc("GET /data/styles.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Write(binder.Styles())
	})
	mux.HandleFunc("GET "+path+"catalog", s.staff(s.getCatalog))
	mux.HandleFunc("POST "+path+"{id}/clone", s.staff(s.write(true)))
	mux.HandleFunc("POST "+path+"{id}", s.staff(s.write(false)))
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { configarea.ServeProtected(w, r, mux) })
	root.Handle("/data/", protected)
	root.Handle(path, protected)
	return nil
}

type handler func(http.ResponseWriter, *http.Request, configarea.Viewer)

func (s *Server) staff(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := s.auth.Viewer(r)
		if !ok {
			w.WriteHeader(401)
			return
		}
		if !roles.AllowsView(v.Roles, "reports") {
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		h(w, r, v)
	}
}

type integration struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (s *Server) getCatalog(w http.ResponseWriter, r *http.Request, v configarea.Viewer) {
	copies, err := s.list(r.Context(), v)
	if err != nil {
		w.WriteHeader(503)
		return
	}
	// Expose only the service identity, never its connection settings.
	rows, err := s.pool.Query(r.Context(), `SELECT item_id,title FROM config_item WHERE kind='integration' AND retired_at IS NULL ORDER BY title,item_id`)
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
		Admin        bool          `json:"admin"`
		UserID       string        `json:"userId"`
		Copies       []Copy        `json:"copies"`
		Integrations []integration `json:"integrations"`
	}{methods, cat, v.CanChange(), v.UserID, copies, services})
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
