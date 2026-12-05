package devserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"

	"openxcms/internal/uigen"
)

// access is what a user's roles allow, combined (Config.Roles): the roles
// they hold directly and through their groups. The UI hides the same things;
// this is the API's own check, so hiding is never the only control.
type access struct {
	role   uigen.Role
	held   []string
	denied map[string]bool // command types the roles do not send
	reads  []*regexp.Regexp
}

// accessCache memoizes combined roles by the role names held.
type accessCache struct {
	mu sync.Mutex
	m  map[string]*access
}

// setupRoles resolves each development user's roles, from their own role and
// their groups', and grants the roles' permissions. Without a role
// configuration every user may do everything.
func (s *Server) setupRoles() error {
	r := s.cfg.Roles
	if r == nil {
		return nil
	}
	if s.cfg.Spec == nil {
		return fmt.Errorf("devserver: roles need the UI spec")
	}
	if err := uigen.ValidateRoles(s.cfg.Spec, r); err != nil {
		return fmt.Errorf("devserver: roles: %w", err)
	}
	s.access = &accessCache{m: map[string]*access{}}
	for i := range s.users {
		a := s.accessOf(s.users[i])
		u := &s.users[i]
		u.Roles, u.RoleLabel = a.held, a.role.Label
		if !slices.Contains(a.held, u.Role) {
			u.Role = a.held[0] // the user's own role is unknown: the default
		}
		for _, p := range a.role.Permissions {
			if !slices.Contains(u.Permissions, p) {
				u.Permissions = append(u.Permissions, p)
			}
		}
	}
	return nil
}

// roleNames are the roles a user holds: their own, then their groups'.
func (s *Server) roleNames(u user) []string {
	names := []string{u.Role}
	for _, g := range s.groups {
		if slices.Contains(g.Members, u.UserID) {
			names = append(names, g.Roles...)
		}
	}
	return names
}

// accessOf returns what a user's roles allow; a request without a known user
// has the default role. It returns nil without a role configuration.
func (s *Server) accessOf(u user) *access {
	if s.access == nil {
		return nil
	}
	var names []string
	if u.UserID != "" {
		names = s.roleNames(u)
	}
	key := strings.Join(names, ",")
	s.access.mu.Lock()
	defer s.access.mu.Unlock()
	if a, ok := s.access.m[key]; ok {
		return a
	}
	role, held := s.cfg.Roles.Effective(s.cfg.Spec, names)
	_, denied := role.CommandTypes(s.cfg.Spec, s.cfg.Roles)
	a := &access{role: role, held: held, denied: denied, reads: role.ForbiddenReads(s.cfg.Spec)}
	s.access.m[key] = a
	return a
}

// roleDenies returns a rejection reason when the user's roles may not send a
// command type, or "". Types the UI spec does not send (such as filing.submit
// from the public forms page) are governed by their own checks.
func (s *Server) roleDenies(u user, typ string) string {
	if a := s.accessOf(u); a != nil && a.denied[typ] {
		return fmt.Sprintf("The %s role cannot do this (%s).", a.role.Label, typ)
	}
	return ""
}

// canEdit reports whether the user's roles may change a field of a record type.
func (s *Server) canEdit(u user, object, field string) bool {
	a := s.accessOf(u)
	return a == nil || a.role.CanEditField(s.cfg.Roles, object, field)
}

// canViewField reports whether the user's roles show a field of a record type.
func (s *Server) canViewField(u user, object, field string) bool {
	a := s.accessOf(u)
	return a == nil || a.role.CanViewField(s.cfg.Roles, object, field)
}

// redact leaves out of a record the fields the user's roles cannot view.
func (s *Server) redact(u user, object string, record map[string]any) map[string]any {
	if a := s.accessOf(u); a != nil {
		return a.role.Redact(s.cfg.Roles, object, record)
	}
	return record
}

// enforceReads refuses API reads that only the caller's hidden views use.
func (s *Server) enforceReads(next http.Handler) http.Handler {
	api := s.cfg.Base + "/api"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, api+"/") {
			if a := s.accessOf(s.current(r)); a != nil {
				path := strings.TrimPrefix(r.URL.Path, s.cfg.Base)
				for _, re := range a.reads {
					if re.MatchString(path) {
						fail(w, http.StatusForbidden, "your role cannot read this")
						return
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// redacted wraps a read of one record type, or a list of them, so that the
// fields the caller's roles cannot view are left out of the response.
func (s *Server) redacted(object string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a := s.accessOf(s.current(r))
		if a == nil {
			next(w, r)
			return
		}
		rec := httptest.NewRecorder()
		next(rec, r)
		body := rec.Body.Bytes()
		var v any
		if rec.Code == http.StatusOK && json.Unmarshal(body, &v) == nil {
			switch t := v.(type) {
			case map[string]any:
				v = a.role.Redact(s.cfg.Roles, object, t)
			case []any:
				for i, item := range t {
					if m, ok := item.(map[string]any); ok {
						t[i] = a.role.Redact(s.cfg.Roles, object, m)
					}
				}
			}
			body, _ = json.Marshal(v)
		}
		for k, vals := range rec.Header() {
			w.Header()[k] = vals
		}
		w.Header().Del("Content-Length")
		w.WriteHeader(rec.Code)
		w.Write(body)
	}
}
