package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/store"
	"openxcms/internal/uigen"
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
	err := a.Replica.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user WHERE user_id = as_id($1) AND status = 'active' AND kind = 'staff'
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
	// Who is User, with an error when the session could not be read.
	Who(r *http.Request) (string, error)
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
	me := "" // the public pages are the same for everyone
	if !strings.HasPrefix(rest, "public/") {
		var err error
		if me, err = s.signIn.Who(r); err != nil {
			fail(w, http.StatusServiceUnavailable, "try again") // still signed in, for all anyone knows
			return r, false
		}
		if me == "" {
			s.needSignIn(w, false)
			return r, false
		}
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

// mayRead refuses a GET that only views hidden from the user's roles make;
// ok is false if it has answered.
func (s *Server) mayRead(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	path := strings.TrimPrefix(r.URL.Path, s.cfg.Base)
	if !s.cfg.EnforceRoles || r.Method != http.MethodGet || strings.HasPrefix(path, "/api/v1/public/") || strings.HasPrefix(path, "/api/v1/auth/") {
		return r, true
	}
	me := s.cfg.Auth.User(r)
	if me == "" {
		return r, true // each read answers that itself
	}
	held, err := access.Of(r.Context(), s.cfg.Replica.Pool, me)
	if err != nil {
		s.readFailed(w, err)
		return r, false
	}
	if !held.Reads(path) {
		fail(w, http.StatusForbidden, "your role cannot read this")
		return r, false
	}
	// A read that waits for a write must see the roles after it, which may be
	// what changed. An open socket outlives any role, so it never keeps them.
	if path != "/api/v1/events" && r.Header.Get("X-Consistency-Token") == "" && r.URL.Query().Get("lsn") == "" {
		r = r.WithContext(context.WithValue(r.Context(), requestRoles{}, gateRoles{me, held}))
	}
	return r, true
}

// workspaceUser is a user as the workspace's shell reads them.
type workspaceUser struct {
	UserID      string   `json:"userId"`
	DisplayName string   `json:"displayName"`
	Initials    string   `json:"initials"`
	RoleTitle   string   `json:"roleTitle"`
	AvatarURL   string   `json:"avatarUrl,omitempty"`
	Role        string   `json:"role,omitempty"`
	Roles       []string `json:"roles"`
	RoleLabel   string   `json:"roleLabel"`
	Permissions []string `json:"permissions"`
	// RoleDefinitions are the roles held that the court made itself, which
	// the generated page does not know (ADR 0057).
	RoleDefinitions map[string]uigen.Role `json:"roleDefinitions,omitempty"`
}

func (s *Server) workspaceUser(ctx context.Context, id string) (workspaceUser, error) {
	db := s.cfg.Replica.Pool
	me := workspaceUser{UserID: id}
	held, err := s.held(ctx, id)
	if err != nil {
		return me, err
	}
	err = db.QueryRow(ctx, `SELECT u.display_name, u.initials, u.role_title, COALESCE(u.avatar_url, ''), COALESCE(ur.role, ''),
			COALESCE((SELECT array_agg(permission ORDER BY permission) FROM user_permission p WHERE p.user_id = u.user_id), '{}')
		FROM app_user u LEFT JOIN user_role ur USING (user_id) WHERE u.user_id = as_id($1)`, id).
		Scan(&me.DisplayName, &me.Initials, &me.RoleTitle, &me.AvatarURL, &me.Role, &me.Permissions)
	me.Roles, me.RoleLabel, me.RoleDefinitions = held.Names, held.Role.Label, held.Custom
	for _, p := range held.Role.Permissions {
		if !slices.Contains(me.Permissions, p) {
			me.Permissions = append(me.Permissions, p)
		}
	}
	return me, err
}

// handleMe is the signed-in user, for the workspace's menu bar and role. The
// demo signs a new browser into its default user.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if !s.consistent(w, r) {
		return
	}
	id := s.cfg.Auth.User(r)
	if id == "" && s.signIn != nil {
		s.needSignIn(w, false)
		return
	}
	if id == "" && s.cfg.Fallback != nil {
		var err error
		if id, err = s.defaultDevUser(r.Context()); err != nil {
			s.readFailed(w, err)
			return
		}
		s.setDevSession(w, r, id)
	}
	if id == "" {
		fail(w, http.StatusUnauthorized, "sign in")
		return
	}
	me, err := s.workspaceUser(r.Context(), id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, me)
}
