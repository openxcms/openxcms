package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/store"
)

// DevSessions authenticates development users by the development server's
// session cookie, checked against active users on the replica. It is for
// OPENXCMS_ENV=DEV only; production uses OIDC (roadmap step 6), and cmd/api
// refuses to start without it outside development.
type DevSessions struct {
	Replica *store.Replica
}

// DevCookie is the development session cookie, shared with cmd/devserver.
const DevCookie = "natcms_dev_user"

func (d DevSessions) User(r *http.Request) string {
	c, err := r.Cookie(DevCookie)
	if err != nil || len(c.Value) > 64 {
		return ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var id string
	if err := d.Replica.Pool.QueryRow(ctx, `SELECT user_id::text FROM app_user WHERE user_id = as_id($1) AND status = 'active'`, c.Value).Scan(&id); err != nil {
		return ""
	}
	return id
}

// The development build switches between the active staff accounts, so an
// account made in User Admin can be tried at once. These routes exist only
// in front of the stand-in server, without real sign-in.

func (s *Server) devUserRoutes(b string) {
	dev := b + "/dev" // no contract: these routes are not part of the API
	s.mux.HandleFunc("GET "+dev+"/users", s.handleDevUsers)
	s.mux.HandleFunc("POST "+dev+"/session", s.handleDevSession)
}

const activeStaff = `u.status = 'active' AND u.kind = 'staff'`

// defaultDevUser is the first clerk, whom the demo signs a new browser in as,
// or the first account left if none is active.
func (s *Server) defaultDevUser(ctx context.Context) (string, error) {
	var id string
	err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT u.user_id::text FROM app_user u LEFT JOIN user_role r USING (user_id) WHERE `+activeStaff+`
		ORDER BY (r.role = 'clerk') IS TRUE DESC, u.created_at, u.display_name LIMIT 1`).Scan(&id)
	return id, err
}

func (s *Server) handleDevUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.cfg.Replica.Pool.Query(r.Context(), `SELECT u.user_id::text, u.display_name, u.initials, u.role_title, COALESCE(u.avatar_url, ''), COALESCE(r.role, '')
		FROM app_user u LEFT JOIN user_role r USING (user_id) WHERE `+activeStaff+` ORDER BY u.created_at, u.display_name LIMIT 100`)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	out := []map[string]string{}
	err = forRows(rows, func(row pgx.Rows) error {
		var id, name, initials, title, avatar, role string
		if err := row.Scan(&id, &name, &initials, &title, &avatar, &role); err != nil {
			return err
		}
		out = append(out, map[string]string{"userId": id, "displayName": name, "initials": initials, "roleTitle": title, "avatarUrl": avatar, "role": role})
		return nil
	})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDevSession(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"userId"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "bad request")
		return
	}
	var ok bool
	if err := s.cfg.Replica.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM app_user u WHERE u.user_id = as_id($1) AND `+activeStaff+`)`, in.UserID).Scan(&ok); err != nil {
		s.readFailed(w, err)
		return
	}
	if !ok {
		fail(w, http.StatusNotFound, "no such user")
		return
	}
	s.setDevSession(w, r, in.UserID)
	writeJSON(w, http.StatusOK, map[string]string{"userId": in.UserID})
}

func (s *Server) setDevSession(w http.ResponseWriter, r *http.Request, id string) {
	http.SetCookie(w, &http.Cookie{Name: DevCookie, Value: id, Path: s.cfg.Base + "/", HttpOnly: true,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
}

// DevUserHeader tells the stand-in server who the user is and what roles
// they hold in the database, as JSON. The API sets it on every request it
// passes on and never passes on a caller's.
const DevUserHeader = "X-Openxcms-Dev-User"

func (s *Server) standInUser(r *http.Request) (string, error) {
	id := s.cfg.Auth.User(r)
	if id == "" {
		return "", nil
	}
	me, err := s.workspaceUser(r.Context(), id)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(me)
	return string(b), err
}
