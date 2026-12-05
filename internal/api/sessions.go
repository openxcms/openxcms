package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/store"
)

// Sign-in for the workspace's API (ADR 0029): websession.Manager with
// StaffAccounts. This file holds what the API adds around it.

// StaffAccounts are the workspace's accounts: active staff, found by the
// sign-in they are linked to. External readers sign in elsewhere (ADR 0030).
type StaffAccounts struct{ Replica *store.Replica }

func (a StaffAccounts) Find(ctx context.Context, issuer, subject string) (string, error) {
	var id string
	err := a.Replica.Pool.QueryRow(ctx, `SELECT user_id::text FROM app_user WHERE oidc_issuer = $1 AND oidc_subject = $2 AND status = 'active' AND kind = 'staff'`,
		issuer, subject).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (a StaffAccounts) Active(ctx context.Context, userID, issuer, subject string) (bool, error) {
	var ok bool
	err := a.Replica.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user WHERE user_id::text = $1 AND status = 'active' AND kind = 'staff'
		AND oidc_issuer = $2 AND oidc_subject = $3)`, userID, issuer, subject).Scan(&ok)
	return ok, err
}

// SignIn is an Authenticator with its own sign-in, such as websession.Manager.
// With one, the API requires a session for everything but the public API
// and sign-in itself, and accepts state-changing requests only from the
// workspace's own origin.
type SignIn interface {
	Authenticator
	Routes(mux *http.ServeMux, apiBase string)
	// Fresh reports whether the user proved who they are recently enough
	// for break-glass access.
	Fresh(r *http.Request) bool
	// SameOrigin reports whether a request that changes state comes from
	// the workspace itself, not from another site (CSRF).
	SameOrigin(r *http.Request) bool
}

// userKey carries the request's user, read once per request.
type userKey struct{}

// onceAuth answers from the user read at the start of the request.
type onceAuth struct{ inner Authenticator }

func (a onceAuth) User(r *http.Request) string {
	if v, ok := r.Context().Value(userKey{}).(string); ok {
		return v
	}
	return a.inner.User(r)
}

func unsafeMethod(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// gate applies the session rules to a request under the API; ok is false
// if it has answered.
func (s *Server) gate(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	b := s.cfg.Base + "/api/v1/"
	if s.signIn == nil || !strings.HasPrefix(r.URL.Path, b) {
		return r, true
	}
	if unsafeMethod(r.Method) && !s.signIn.SameOrigin(r) {
		fail(w, http.StatusForbidden, "This request did not come from the workspace.")
		return r, false
	}
	rest := strings.TrimPrefix(r.URL.Path, b)
	if strings.HasPrefix(rest, "auth/") {
		return r, true
	}
	if strings.HasPrefix(rest, "dev/") { // no development user switching beside real sign-in
		fail(w, http.StatusNotFound, "not found")
		return r, false
	}
	me := s.signIn.User(r)
	if me == "" && !strings.HasPrefix(rest, "public/") {
		s.needSignIn(w, false)
		return r, false
	}
	return r.WithContext(context.WithValue(r.Context(), userKey{}, me)), true
}

// needSignIn tells the workspace to send the user to sign in, or with
// stepUp to prove who they are again; it adds where to come back to.
func (s *Server) needSignIn(w http.ResponseWriter, stepUp bool) {
	msg := "Sign in to continue."
	if stepUp {
		msg = "Confirm who you are with your security key, then ask for access again."
	}
	writeJSON(w, http.StatusUnauthorized, map[string]any{"error": msg, "signIn": s.cfg.Base + "/api/v1/auth/signin", "stepUp": stepUp})
}

// standInCookie is the identity passed to the development stand-in: with
// sign-in, the signed-in user as a development session, and nothing else
// of the browser's cookies; without, the browser's own cookies.
func (s *Server) standInCookie(r *http.Request) string {
	if s.signIn == nil {
		return r.Header.Get("Cookie")
	}
	if me := s.cfg.Auth.User(r); me != "" {
		return DevCookie + "=" + me
	}
	return ""
}

// handleMe is the signed-in user, for the workspace's menu bar and role
// (development reads it from the stand-in instead).
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	v, err := s.viewer(r.Context(), r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if v.ID == "" {
		if s.signIn != nil {
			s.needSignIn(w, false)
			return
		}
		fail(w, http.StatusUnauthorized, "sign in")
		return
	}
	me := struct {
		UserID      string   `json:"userId"`
		DisplayName string   `json:"displayName"`
		Initials    string   `json:"initials"`
		RoleTitle   string   `json:"roleTitle"`
		AvatarURL   string   `json:"avatarUrl,omitempty"`
		Role        string   `json:"role,omitempty"`
		Roles       []string `json:"roles"`
		Permissions []string `json:"permissions"`
	}{UserID: v.ID, Roles: v.Roles}
	err = s.cfg.Replica.Pool.QueryRow(r.Context(), `SELECT u.display_name, u.initials, u.role_title, COALESCE(u.avatar_url, ''), COALESCE(ur.role, ''),
			COALESCE((SELECT array_agg(permission ORDER BY permission) FROM user_permission p WHERE p.user_id = u.user_id), '{}')
		FROM app_user u LEFT JOIN user_role ur USING (user_id) WHERE u.user_id::text = $1`, v.ID).
		Scan(&me.DisplayName, &me.Initials, &me.RoleTitle, &me.AvatarURL, &me.Role, &me.Permissions)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if me.Roles == nil {
		me.Roles = []string{}
	}
	writeJSON(w, http.StatusOK, me)
}
