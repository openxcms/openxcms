package integration

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"openxcms/internal/api"
	"openxcms/internal/oidc"
	"openxcms/internal/oidc/devissuer"
	"openxcms/internal/websession"
)

// signInEnv is the API with OIDC sign-in, in front of a development
// identity provider, over TLS (the session cookie is Secure).
type signInEnv struct {
	t   *testing.T
	wp  *writePath
	iss *devissuer.Issuer
	hs  *httptest.Server
}

func newSignInEnv(t *testing.T) *signInEnv {
	wp := newWritePath(t)
	iss := &devissuer.Issuer{ClientID: "workspace", ClientSecret: "fictional-secret",
		Users: []devissuer.User{{Subject: "rosa.okafor", Name: "Rosa Okafor"}, {Subject: "nobody.here", Name: "No Account"}}}
	is := httptest.NewServer(iss)
	t.Cleanup(is.Close)
	iss.Issuer = is.URL
	// The development users are linked to this provider by issuer and subject.
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE app_user SET oidc_issuer = $1`, is.URL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return wp.count(t, wp.replica.Pool, `SELECT count(*) FROM app_user WHERE oidc_issuer = $1`, is.URL) > 0
	})
	hs := httptest.NewUnstartedServer(nil)
	hs.StartTLS()
	t.Cleanup(hs.Close)
	redirect := hs.URL + "/api/v1/auth/callback"
	iss.Redirects = []string{redirect}
	p, err := oidc.Discover(wp.ctx, oidc.Config{Issuer: is.URL, ClientID: "workspace", ClientSecret: "fictional-secret", RedirectURL: redirect, AMR: []string{"hwk"}})
	if err != nil {
		t.Fatal(err)
	}
	sessions := &websession.Manager{Provider: p, Queue: wp.queue, Accounts: api.StaffAccounts{Replica: wp.replica}, Client: "workspace", Origin: hs.URL, StepUp: 5 * time.Minute}
	srv := api.New(api.Config{Queue: wp.queue, Replica: wp.replica, Staging: shaky{wp.objects}, Objects: shaky{wp.objects}, Forms: wp.lib,
		Auth: sessions, ReadWait: 300 * time.Millisecond, SessionRecheck: 100 * time.Millisecond})
	ctx, cancel := context.WithCancel(wp.ctx)
	t.Cleanup(cancel)
	go func() { _ = srv.Run(ctx) }()
	go func() { _ = wp.proc.Run(ctx) }()
	hs.Config.Handler = sweepReads(t, srv)
	return &signInEnv{t: t, wp: wp, iss: iss, hs: hs}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// browser is a client with its own cookies that does not follow redirects.
func (e *signInEnv) browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	c := *e.hs.Client() // each browser its own cookies
	c.Jar = jar
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

func (e *signInEnv) get(c *http.Client, u string, out any) (int, http.Header) {
	e.t.Helper()
	if strings.HasPrefix(u, "/") {
		u = e.hs.URL + u
	}
	res, err := c.Get(u)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil {
		_ = json.Unmarshal(b, out)
	}
	return res.StatusCode, res.Header
}

func (e *signInEnv) post(c *http.Client, path, origin, body string) int {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, e.hs.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	res, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// signIn goes through the provider as subject and returns the callback's
// status and where it sends the browser.
func (e *signInEnv) signIn(c *http.Client, subject, query string) (int, string) {
	e.t.Helper()
	status, h := e.get(c, "/api/v1/auth/signin?return=/workspace/%23view%3Dcases"+query, nil)
	if status != http.StatusFound {
		e.t.Fatalf("sign-in answered %d", status)
	}
	status, h = e.get(c, h.Get("Location")+"&login_hint="+subject, nil)
	if status != http.StatusFound {
		e.t.Fatalf("the provider answered %d", status)
	}
	status, h = e.get(c, h.Get("Location"), nil)
	return status, h.Get("Location")
}

func (e *signInEnv) sessionToken(c *http.Client) string {
	u, _ := url.Parse(e.hs.URL + "/")
	for _, k := range c.Jar.Cookies(u) {
		if k.Name == websession.Cookie {
			return k.Value
		}
	}
	return ""
}

func TestOIDCSignIn(t *testing.T) {
	e := newSignInEnv(t)
	wp := e.wp
	anon := e.browser()

	// Without a session the API asks the workspace to sign in, except for
	// the public API.
	var need map[string]any
	if s, _ := e.get(anon, "/api/v1/me", &need); s != http.StatusUnauthorized || need["signIn"] != "/api/v1/auth/signin" {
		t.Fatalf("anonymous /me: %d %v", s, need)
	}
	if s, _ := e.get(anon, "/api/v1/cases", nil); s != http.StatusUnauthorized {
		t.Fatalf("anonymous case list: %d", s)
	}
	if s, _ := e.get(anon, "/api/v1/public/search?q=a", nil); s == http.StatusUnauthorized {
		t.Fatal("the public API asked for sign-in")
	}
	// A development session cookie is not a sign-in here.
	if s, _ := e.get(anon, "/api/v1/dev/users", nil); s != http.StatusNotFound {
		t.Fatalf("development user list: %d", s)
	}

	// Rosa signs in with her security key.
	rosa := e.browser()
	status, back := e.signIn(rosa, "rosa.okafor", "")
	if status != http.StatusSeeOther || back != "/workspace/#view=cases" {
		t.Fatalf("callback: %d %q", status, back)
	}
	var me map[string]any
	if s, _ := e.get(rosa, "/api/v1/me", &me); s != http.StatusOK || me["userId"] != rosaU || me["role"] != "clerk" {
		t.Fatalf("/me: %d %v", s, me)
	}
	token := e.sessionToken(rosa)
	h := sha256.Sum256([]byte(token))
	if wp.count(t, wp.queue.Pool, `SELECT count(*) FROM web_session WHERE token_hash = $1 AND assurance = 'amr=hwk,pin'`, h[:]) != 1 ||
		wp.count(t, wp.queue.Pool, `SELECT count(*) FROM web_session WHERE convert_to(token_hash::text, 'UTF8') = convert_to($1, 'UTF8')`, token) != 0 {
		t.Fatal("the session is not kept by its hash alone")
	}
	if wp.count(t, wp.queue.Pool, `SELECT count(*) FROM oidc_signin`) != 0 {
		t.Fatal("a finished sign-in was kept")
	}

	// State-changing requests must come from the workspace (CSRF).
	cmd := `{"type":"note.add","requestId":"r1"}`
	if s := e.post(rosa, "/api/v1/commands", "", cmd); s != http.StatusForbidden {
		t.Fatalf("a command with no origin: %d", s)
	}
	if s := e.post(rosa, "/api/v1/commands", "https://elsewhere.example.invalid", cmd); s != http.StatusForbidden {
		t.Fatalf("a command from another site: %d", s)
	}
	if s := e.post(rosa, "/api/v1/commands", e.hs.URL, cmd); s == http.StatusForbidden || s == http.StatusUnauthorized {
		t.Fatalf("a command from the workspace: %d", s)
	}

	// A sign-in's answer cannot be used in another browser, or twice.
	other := e.browser()
	_, h1 := e.get(other, "/api/v1/auth/signin?return=/", nil)
	_, h2 := e.get(other, h1.Get("Location")+"&login_hint=rosa.okafor", nil)
	if s, _ := e.get(e.browser(), h2.Get("Location"), nil); s != http.StatusBadRequest {
		t.Fatalf("a callback in another browser: %d", s)
	}
	if s, _ := e.get(other, h2.Get("Location"), nil); s != http.StatusSeeOther {
		t.Fatalf("the callback in its own browser: %d", s)
	}
	if s, _ := e.get(other, h2.Get("Location"), nil); s != http.StatusBadRequest {
		t.Fatalf("a replayed callback: %d", s)
	}
	// A return address outside the workspace is ignored.
	_, h3 := e.get(e.browser(), "/api/v1/auth/signin?return=//evil.example.invalid/", nil)
	if strings.Contains(h3.Get("Location"), "evil") {
		t.Fatal("the return address left the workspace")
	}

	// No account is linked to the subject: no session.
	nobody := e.browser()
	if s, _ := e.signIn(nobody, "nobody.here", ""); s != http.StatusForbidden || e.sessionToken(nobody) != "" {
		t.Fatalf("an unknown subject: %d", s)
	}
	// A sign-in without the security key does not meet the court's MFA rule.
	e.iss.AMR = []string{"pwd"}
	weak := e.browser()
	if s, _ := e.signIn(weak, "rosa.okafor", ""); s != http.StatusForbidden || e.sessionToken(weak) != "" {
		t.Fatalf("a password-only sign-in: %d", s)
	}
	e.iss.AMR = []string{"hwk", "pin"}

	// Break-glass access needs a fresh proof of who is asking.
	breakGlass := `{"type":"access.breakGlass","requestId":"bg1","input":{"caseNumber":"GC-NONE","reason":"Checking a fictional case."}}`
	if _, err := wp.queue.Pool.Exec(wp.ctx, `UPDATE web_session SET auth_time = now() - interval '1 hour' WHERE token_hash = $1`, h[:]); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodPost, e.hs.URL+"/api/v1/commands", strings.NewReader(breakGlass))
	req.Header.Set("Origin", e.hs.URL)
	res, err := rosa.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var step map[string]any
	_ = json.NewDecoder(res.Body).Decode(&step)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized || step["stepUp"] != true {
		t.Fatalf("break-glass on an old sign-in: %d %v", res.StatusCode, step)
	}
	_, hs := e.get(rosa, "/api/v1/auth/signin?return=/&stepUp=1", nil)
	if loc := hs.Get("Location"); !strings.Contains(loc, "prompt=login") || !strings.Contains(loc, "max_age=0") {
		t.Fatalf("step-up does not ask for a new sign-in: %s", loc)
	}
	_, hs = e.get(rosa, hs.Get("Location")+"&login_hint=rosa.okafor", nil)
	if s, _ := e.get(rosa, hs.Get("Location"), nil); s != http.StatusSeeOther || e.sessionToken(rosa) != token {
		t.Fatalf("step-up: %d", s)
	}
	if s := e.post(rosa, "/api/v1/commands", e.hs.URL, breakGlass); s == http.StatusUnauthorized {
		t.Fatal("break-glass still asks for step-up")
	}

	// A socket closes when its session ends.
	u, _ := url.Parse(e.hs.URL)
	conn, _, err := websocket.Dial(wp.ctx, "wss://"+u.Host+"/api/v1/events", &websocket.DialOptions{HTTPClient: rosa})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if s := e.post(rosa, "/api/v1/auth/signout", "", ""); s != http.StatusForbidden {
		t.Fatalf("sign-out from another site: %d", s)
	}
	if s := e.post(rosa, "/api/v1/auth/signout", e.hs.URL, ""); s != http.StatusOK {
		t.Fatalf("sign-out: %d", s)
	}
	rctx, cancel := context.WithTimeout(wp.ctx, 3*time.Second)
	defer cancel()
	for {
		if _, _, err := conn.Read(rctx); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
				t.Fatalf("socket after sign-out: %v", err)
			}
			break
		}
	}
	if wp.count(t, wp.queue.Pool, `SELECT count(*) FROM web_session WHERE token_hash = $1 AND ended_why = 'signout'`, h[:]) != 1 {
		t.Fatal("the session was not ended")
	}
	// The old cookie no longer works, even if a browser kept it.
	keeper := e.browser()
	keeper.Jar.SetCookies(u, []*http.Cookie{{Name: websession.Cookie, Value: token, Path: "/"}})
	if s, _ := e.get(keeper, "/api/v1/me", nil); s != http.StatusUnauthorized {
		t.Fatalf("an ended session: %d", s)
	}

	// An idle session ends, and so does one whose account is disabled.
	idle := e.browser()
	e.signIn(idle, "rosa.okafor", "")
	ih := sha256.Sum256([]byte(e.sessionToken(idle)))

	// Asking when it ends does not keep it alive; saying so does, up to the
	// absolute limit (ADR 0062).
	left := func(method, origin string) (status, endsIn int, extendable bool) {
		req, _ := http.NewRequest(method, e.hs.URL+"/api/v1/auth/session", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := idle.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body struct {
			EndsIn     int
			Extendable bool
		}
		_ = json.NewDecoder(res.Body).Decode(&body)
		return res.StatusCode, body.EndsIn, body.Extendable
	}
	set := func(sql string) {
		t.Helper()
		if _, err := wp.queue.Pool.Exec(wp.ctx, `UPDATE web_session SET `+sql+` WHERE token_hash = $1`, ih[:]); err != nil {
			t.Fatal(err)
		}
	}
	set(`last_seen = now() - interval '29 minutes'`)
	for range 2 {
		if s, n, ok := left(http.MethodGet, ""); s != http.StatusOK || n < 50 || n > 60 || !ok {
			t.Fatalf("a minute before the idle limit: %d, %d s, %v", s, n, ok)
		}
	}
	if s, _, _ := left(http.MethodPost, "https://elsewhere.example.invalid"); s != http.StatusForbidden {
		t.Fatalf("extended from another site: %d", s)
	}
	if s, n, ok := left(http.MethodPost, e.hs.URL); s != http.StatusOK || n < 1790 || !ok {
		t.Fatalf("extended: %d, %d s, %v", s, n, ok)
	}
	set(`expires_at = now() + interval '1 minute'`)
	if s, n, ok := left(http.MethodPost, e.hs.URL); s != http.StatusOK || n > 60 || ok {
		t.Fatalf("near the absolute limit: %d, %d s, %v", s, n, ok)
	}
	set(`expires_at = now() + interval '1 hour', last_seen = now() - interval '31 minutes'`)
	for _, m := range []string{http.MethodGet, http.MethodPost} {
		if s, _, _ := left(m, e.hs.URL); s != http.StatusUnauthorized {
			t.Fatalf("%s on an ended session: %d", m, s)
		}
	}
	set(`last_seen = now()`)
	if s, _ := e.get(idle, "/api/v1/me", nil); s != http.StatusOK {
		t.Fatalf("a new session: %d", s)
	}
	if _, err := wp.queue.Pool.Exec(wp.ctx, `UPDATE web_session SET last_seen = now() - interval '1 hour' WHERE token_hash = $1`, ih[:]); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.get(idle, "/api/v1/me", nil); s != http.StatusUnauthorized {
		t.Fatalf("an idle session: %d", s)
	}
	active := e.browser()
	e.signIn(active, "rosa.okafor", "")
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE app_user SET status = 'disabled' WHERE user_id = $1`, rosaU); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		s, _ := e.get(active, "/api/v1/me", nil)
		return s == http.StatusUnauthorized
	})
}
