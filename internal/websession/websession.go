package websession

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/oidc"
	"openxcms/internal/store"
)

// Package websession is OIDC sign-in and server-side sessions for the
// court's web services (roadmap step 6, ADR 0029, ADR 0030): the staff
// workspace's API and the external reader service, each with its own OIDC
// client and its own kind of account. The service is the OIDC client: it
// sends the browser to the identity provider with the authorization code
// flow and PKCE, checks the ID token and the sign-in's assurance (MFA),
// finds the account by issuer and subject, and keeps a session server-side
// in the queue database. The browser holds only a random session cookie
// (HttpOnly, Secure, SameSite=Lax), whose SHA-256 hash is the session's
// key. A session ends at sign-out, after it has been idle too long, at its
// absolute limit, or when the account is disabled.

// Cookie holds the session's random token.
const Cookie = "natcms_session"

// signinCookie ties a sign-in in progress to the browser that began it, so
// a provider's answer cannot be replayed into another browser.
const signinCookie = "natcms_signin"

// Accounts finds the service's accounts: staff for the workspace, external
// readers for the reader service.
type Accounts interface {
	// Find is the active account linked to a sign-in, or "" if none.
	Find(ctx context.Context, issuer, subject string) (string, error)
	// Active reports whether the account may still use the service, and is
	// still linked to the sign-in the session began with.
	Active(ctx context.Context, userID, issuer, subject string) (bool, error)
}

// Manager authenticates users by their OIDC sessions.
type Manager struct {
	Provider *oidc.Provider
	Queue    *store.Queue
	Accounts Accounts
	// Client names the service's sessions (workspace, reader); a session
	// is good only at the service that began it.
	Client string
	// Origin is the workspace's scheme and host, such as
	// https://court.example.gov; requests that change state must come from it.
	Origin string
	// Base is the workspace's path prefix, such as /workspace: where a user
	// may be returned after signing in.
	Base string
	// Idle ends a session no request has used for this long; Max ends any
	// session this long after sign-in. StepUp is how recent a sign-in must
	// be for break-glass access (authentication.md).
	Idle, Max, StepUp time.Duration
	Log               *slog.Logger

	apiBase string
}

// Session is a signed-in session as the API checks it.
type Session struct {
	UserID   string
	AuthTime time.Time
	hash     []byte
}

func tokenHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func (o *Manager) defaults() {
	if o.Idle <= 0 {
		o.Idle = 30 * time.Minute
	}
	if o.Max <= 0 {
		o.Max = 12 * time.Hour
	}
	if o.StepUp <= 0 {
		o.StepUp = 5 * time.Minute
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Client == "" {
		o.Client = "workspace"
	}
}

// User is the signed-in user, or "".
func (o *Manager) User(r *http.Request) string {
	s, _ := o.Session(r)
	return s.UserID
}

// Who is the signed-in user, or "" if nobody is. An error means that the
// session could not be read, so nobody may be told to sign in again.
func (o *Manager) Who(r *http.Request) (string, error) {
	s, err := o.read(r)
	return s.UserID, err
}

// Session reads the request's session: active, not idle too long, within
// its absolute limit, for an account that is still active. Using it keeps
// it from going idle.
func (o *Manager) Session(r *http.Request) (Session, bool) {
	s, err := o.read(r)
	return s, err == nil && s.UserID != ""
}

func (o *Manager) read(r *http.Request) (Session, error) {
	o.defaults()
	c, err := r.Cookie(Cookie)
	if err != nil || len(c.Value) < 40 || len(c.Value) > 64 {
		return Session{}, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	s := Session{hash: tokenHash(c.Value)}
	var issuer, subject string
	err = o.Queue.Pool.QueryRow(ctx, `WITH s AS (
			SELECT token_hash, user_id, auth_time, last_seen, issuer, subject FROM web_session
			WHERE token_hash = $1 AND client = $3 AND ended_at IS NULL AND now() < expires_at AND last_seen > now() - make_interval(secs => $2)),
		touched AS (UPDATE web_session w SET last_seen = now() FROM s
			WHERE w.token_hash = s.token_hash AND s.last_seen < now() - interval '30 seconds')
		SELECT user_id::text, auth_time, issuer, subject FROM s`, s.hash, o.Idle.Seconds(), o.Client).Scan(&s.UserID, &s.AuthTime, &issuer, &subject)
	active := false
	if err == nil {
		active, err = o.Accounts.Active(ctx, s.UserID, issuer, subject)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, nil
	} else if err != nil {
		o.Log.Error("session read failed", "error", err)
		return Session{}, err
	} else if !active {
		return Session{}, nil
	}
	return s, nil
}

// Fresh reports whether the user proved who they are within StepUp, as
// break-glass access requires.
func (o *Manager) Fresh(r *http.Request) bool {
	s, ok := o.Session(r)
	return ok && time.Since(s.AuthTime) < o.StepUp
}

// SignInURL is where a browser goes to sign in and come back to returnTo.
func (o *Manager) SignInURL(returnTo string, stepUp bool) string {
	u := o.apiBase + "/auth/signin?return=" + url.QueryEscape(returnTo)
	if stepUp {
		u += "&stepUp=1"
	}
	return u
}

// Routes adds the sign-in, callback, and sign-out handlers under apiBase.
func (o *Manager) Routes(mux *http.ServeMux, apiBase string) {
	o.defaults()
	o.apiBase = apiBase
	mux.HandleFunc("GET "+apiBase+"/auth/signin", o.handleSignIn)
	mux.HandleFunc("GET "+apiBase+"/auth/callback", o.handleCallback)
	mux.HandleFunc("POST "+apiBase+"/auth/signout", o.handleSignOut)
	mux.HandleFunc("GET "+apiBase+"/auth/session", o.handleSession)
	mux.HandleFunc("POST "+apiBase+"/auth/session", o.handleExtend)
}

// safeReturn keeps the return address inside the workspace.
func (o *Manager) safeReturn(s string) string {
	home := o.Base + "/"
	u, err := url.Parse(s)
	if err != nil || !strings.HasPrefix(s, home) || strings.Contains(s, "//") || strings.Contains(s, `\`) || strings.ContainsFunc(s, unicode.IsControl) {
		return home // a browser drops a tab, which can leave the "//" of another site
	}
	if !strings.HasPrefix(path.Clean(u.Path)+"/", home) { // "..", plain or as %2e%2e
		return home
	}
	return s
}

func (o *Manager) cookie(w http.ResponseWriter, name, value, path string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: path, MaxAge: maxAge, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func (o *Manager) handleSignIn(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	l := oidc.NewLogin()
	var stepUp *string
	if r.URL.Query().Get("stepUp") == "1" {
		s, err := o.read(r)
		if err != nil {
			authPage(w, r, http.StatusServiceUnavailable, "unavailable")
			return
		} else if s.UserID == "" {
			authPage(w, r, http.StatusUnauthorized, "expired")
			return
		}
		h := hex.EncodeToString(s.hash)
		stepUp = &h
	}
	// Sign-ins never finished and sessions long over are cleared as new ones begin.
	if _, err := o.Queue.Pool.Exec(ctx, `DELETE FROM oidc_signin WHERE expires_at < now()`); err != nil {
		o.Log.Error("sign-in cleanup failed", "error", err)
	}
	if _, err := o.Queue.Pool.Exec(ctx, `DELETE FROM web_session WHERE expires_at < now() - interval '1 day' OR ended_at < now() - interval '1 day'`); err != nil {
		o.Log.Error("session cleanup failed", "error", err)
	}
	if _, err := o.Queue.Pool.Exec(ctx, `INSERT INTO oidc_signin (state_hash, nonce, verifier, return_to, step_up, expires_at)
		VALUES ($1, $2, $3, $4, $5, now() + interval '10 minutes')`, tokenHash(l.State), l.Nonce, l.Verifier, o.safeReturn(r.URL.Query().Get("return")), stepUp); err != nil {
		o.Log.Error("sign-in not started", "error", err)
		authPage(w, r, http.StatusServiceUnavailable, "unavailable")
		return
	}
	o.cookie(w, signinCookie, l.State, o.apiBase+"/auth/", 600)
	prompt, maxAge := "", -1
	if stepUp != nil {
		prompt, maxAge = "login", 0 // prove it again, now
	}
	http.Redirect(w, r, o.Provider.AuthURL(l, prompt, maxAge), http.StatusFound)
}

func (o *Manager) handleCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	state := q.Get("state")
	c, err := r.Cookie(signinCookie)
	if state == "" || err != nil || c.Value != state {
		authPage(w, r, http.StatusBadRequest, "failed")
		return
	}
	o.cookie(w, signinCookie, "", o.apiBase+"/auth/", -1)
	var l oidc.Login
	var returnTo string
	var stepUp *string
	err = o.Queue.Pool.QueryRow(ctx, `DELETE FROM oidc_signin WHERE state_hash = $1 AND expires_at > now() RETURNING nonce, verifier, return_to, step_up`,
		tokenHash(state)).Scan(&l.Nonce, &l.Verifier, &returnTo, &stepUp)
	if errors.Is(err, pgx.ErrNoRows) {
		authPage(w, r, http.StatusBadRequest, "failed")
		return
	} else if err != nil {
		o.Log.Error("sign-in not read", "error", err)
		authPage(w, r, http.StatusServiceUnavailable, "unavailable")
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		authPage(w, r, http.StatusUnauthorized, "failed")
		return
	}
	claims, err := o.Provider.Exchange(ctx, q.Get("code"), l)
	if errors.Is(err, oidc.ErrAssurance) {
		authPage(w, r, http.StatusForbidden, "assurance")
		return
	} else if err != nil {
		o.Log.Warn("sign-in failed", "error", err) // no token or claim values are logged
		authPage(w, r, http.StatusUnauthorized, "failed")
		return
	}
	userID, err := o.Accounts.Find(ctx, claims.Issuer, claims.Subject)
	if err == nil && userID == "" {
		authPage(w, r, http.StatusForbidden, "noAccount")
		return
	} else if err != nil {
		o.Log.Error("account lookup failed", "error", err)
		authPage(w, r, http.StatusServiceUnavailable, "unavailable")
		return
	}
	authTime := claims.AuthTime.Time
	if authTime.IsZero() {
		authTime = claims.IssuedAt.Time
	}
	if stepUp != nil { // the same session, proved again
		h, _ := hex.DecodeString(*stepUp)
		tag, err := o.Queue.Pool.Exec(ctx, `UPDATE web_session SET auth_time = $3, assurance = $4, last_seen = now()
			WHERE token_hash = $1 AND user_id::text = $2 AND ended_at IS NULL AND now() < expires_at`, h, userID, authTime, claims.Assurance())
		if err != nil {
			o.Log.Error("session not proved again", "error", err)
			authPage(w, r, http.StatusServiceUnavailable, "unavailable")
			return
		}
		if tag.RowsAffected() != 1 {
			authPage(w, r, http.StatusForbidden, "failed") // someone else signed in at the provider
			return
		}
		http.Redirect(w, r, returnTo, http.StatusSeeOther)
		return
	}
	token := oidc.Random(32)
	tx, err := o.Queue.Pool.Begin(ctx)
	if err == nil {
		defer tx.Rollback(ctx)
		if old, cerr := r.Cookie(Cookie); cerr == nil {
			_, err = tx.Exec(ctx, `UPDATE web_session SET ended_at = now(), ended_why = 'replaced' WHERE token_hash = $1 AND ended_at IS NULL`, tokenHash(old.Value))
		}
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO web_session (token_hash, user_id, issuer, subject, assurance, auth_time, expires_at, client)
			VALUES ($1, $2::uuid, $3, $4, $5, $6, now() + make_interval(secs => $7), $8)`,
			tokenHash(token), userID, claims.Issuer, claims.Subject, claims.Assurance(), authTime, o.Max.Seconds(), o.Client)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		o.Log.Error("session not started", "error", err)
		authPage(w, r, http.StatusServiceUnavailable, "unavailable")
		return
	}
	o.cookie(w, Cookie, token, o.Base+"/", 0)
	http.Redirect(w, r, returnTo, http.StatusSeeOther)
}

// handleSignOut ends the session, as at the end of a shift or when handing
// a shared workstation to the next clerk. Its answer names the provider's
// sign-out page, if it has one.
func (o *Manager) handleSignOut(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(Cookie); err == nil {
		if _, err := o.Queue.Pool.Exec(r.Context(), `UPDATE web_session SET ended_at = now(), ended_why = 'signout' WHERE token_hash = $1 AND ended_at IS NULL`,
			tokenHash(c.Value)); err != nil {
			o.Log.Error("sign-out failed", "error", err)
			fail(w, http.StatusServiceUnavailable, "You could not be signed out. Try again.")
			return
		}
	}
	o.cookie(w, Cookie, "", o.Base+"/", -1)
	writeJSON(w, http.StatusOK, map[string]string{"signedOut": "true", "endSession": o.Provider.Metadata().EndSession})
}

// remaining is when a session ends if no request uses it, in seconds from
// now, and whether using it would move that: near the absolute limit it
// would not.
type remaining struct {
	EndsIn     int  `json:"endsIn"`
	Extendable bool `json:"extendable"`
}

// handleSession says when the session ends, so that the page can warn the
// user first (WCAG 2.2.1, ADR 0062). Unlike every other request, asking
// does not keep the session from going idle.
func (o *Manager) handleSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var out remaining
	c, err := r.Cookie(Cookie)
	if err == nil {
		err = o.Queue.Pool.QueryRow(r.Context(), `SELECT floor(extract(epoch FROM least(last_seen + make_interval(secs => $2), expires_at) - now()))::int,
				last_seen + make_interval(secs => $2) < expires_at FROM web_session
			WHERE token_hash = $1 AND client = $3 AND ended_at IS NULL AND now() < expires_at AND last_seen > now() - make_interval(secs => $2)`,
			tokenHash(c.Value), o.Idle.Seconds(), o.Client).Scan(&out.EndsIn, &out.Extendable)
	}
	if errors.Is(err, http.ErrNoCookie) || errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "Sign in to continue.", "signIn": o.apiBase + "/auth/signin", "stepUp": false})
		return
	} else if err != nil {
		o.Log.Error("session read failed", "error", err)
		fail(w, http.StatusServiceUnavailable, "The session could not be read. Try again.")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleExtend is the user's answer to that warning: they are still here.
// It moves the idle limit, never the absolute one.
func (o *Manager) handleExtend(w http.ResponseWriter, r *http.Request) {
	s, err := o.read(r)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "The session could not be extended. Try again.")
		return
	}
	if s.UserID != "" {
		if _, err := o.Queue.Pool.Exec(r.Context(), `UPDATE web_session SET last_seen = now() WHERE token_hash = $1 AND ended_at IS NULL`, s.hash); err != nil {
			o.Log.Error("session not extended", "error", err)
			fail(w, http.StatusServiceUnavailable, "The session could not be extended. Try again.")
			return
		}
	}
	o.handleSession(w, r)
}

// authMessages are the sign-in pages' words, in English and Spanish.
var authMessages = map[string][2]string{
	"title":       {"Sign-in", "Inicio de sesión"},
	"failed":      {"Sign-in did not finish. Return to the workspace and try again.", "No se completó el inicio de sesión. Vuelva al espacio de trabajo e inténtelo de nuevo."},
	"expired":     {"Your session has ended. Sign in again.", "Su sesión terminó. Inicie sesión de nuevo."},
	"assurance":   {"This workspace needs your security key. Sign in again with it.", "Este espacio de trabajo requiere su llave de seguridad. Inicie sesión de nuevo con ella."},
	"noAccount":   {"No court account is linked to this sign-in. Ask the court's administrator.", "Ningún usuario del tribunal está vinculado a este inicio de sesión. Consulte al administrador del tribunal."},
	"unavailable": {"Sign-in is not available right now. Try again in a few minutes.", "El inicio de sesión no está disponible en este momento. Inténtelo de nuevo en unos minutos."},
}

// authPage answers a browser that came back from the provider with a short,
// accessible page in the user's language.
func authPage(w http.ResponseWriter, r *http.Request, status int, key string) {
	lang, i := "en", 0
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "es") {
		lang, i = "es", 1
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`<!DOCTYPE html><html lang="` + lang + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">` +
		`<title>` + authMessages["title"][i] + `</title><style>body{font:16px/1.5 system-ui,sans-serif;margin:2rem;color:#111;background:#fff}</style></head>` +
		`<body><main><h1>` + authMessages["title"][i] + `</h1><p role="alert">` + authMessages[key][i] + `</p></main></body></html>`))
}

// SameOrigin trusts the browser's Sec-Fetch-Site when it sends one, and
// otherwise its Origin. A request with neither is refused.
func (o *Manager) SameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin"
	}
	return o.Origin != "" && r.Header.Get("Origin") == o.Origin
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
