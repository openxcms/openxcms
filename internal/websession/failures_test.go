package websession

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openxcms/internal/oidc"
	"openxcms/internal/oidc/devissuer"
	"openxcms/internal/store"
)

// noQueue is a manager whose queue database does not answer: nothing
// listens on port 1.
func noQueue(t *testing.T) (*http.ServeMux, *Manager, *bytes.Buffer) {
	t.Helper()
	iss := &devissuer.Issuer{ClientID: "workspace"}
	srv := httptest.NewServer(iss)
	t.Cleanup(srv.Close)
	iss.Issuer = srv.URL
	p, err := oidc.Discover(context.Background(), oidc.Config{Issuer: srv.URL, ClientID: "workspace", RedirectURL: "https://court.example.invalid/api/v1/auth/callback"})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(context.Background(), "postgres://nadie@127.0.0.1:1/nada?connect_timeout=1&sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	log := &bytes.Buffer{}
	o := &Manager{Provider: p, Queue: &store.Queue{Pool: pool}, Origin: "https://court.example.invalid", Base: "/workspace", Log: slog.New(slog.NewTextHandler(log, nil))}
	mux := http.NewServeMux()
	o.Routes(mux, "/workspace/api/v1")
	return mux, o, log
}

// With the queue database down, nobody is signed in, nobody is told that
// they signed out or that their session ended, and no page or log shows the session's token.
func TestSignInWithoutTheQueueDatabase(t *testing.T) {
	mux, o, log := noQueue(t)
	token := strings.Repeat("ficha", 10)
	for _, c := range []struct {
		method, path, lang, session, state string
		status                             int
		want                               string
	}{
		{"GET", "/auth/signin", "", "", "", 503, `<html lang="en">`},
		{"GET", "/auth/signin?return=/workspace/%C3%B1", "ES-mx,en;q=0.5", "", "", 503, "El inicio de sesión no está disponible"},
		{"GET", "/auth/signin?stepUp=1", "", "", "", 401, "Your session has ended"},
		{"GET", "/auth/signin?stepUp=1", "es", token, "", 503, "no está disponible"},
		{"GET", "/auth/callback", "", "", "", 400, "did not finish"},
		{"GET", "/auth/callback?state=abc", "", "", "", 400, "did not finish"},
		{"GET", "/auth/callback?state=abc&code=x", "", "", "abd", 400, "did not finish"},
		{"GET", "/auth/callback?state=&code=x", "", "", "", 400, "did not finish"},
		{"GET", "/auth/callback?state=abc&code=x", "est", "", "abc", 503, `role="alert"`},
		{"POST", "/auth/signout", "", token, "", 503, "could not be signed out"},
		{"POST", "/auth/signout", "", "", "", 200, `"signedOut":"true"`},
		{"GET", "/auth/session", "", "", "", 401, "/workspace/api/v1/auth/signin"},
		{"GET", "/auth/session", "", token, "", 503, "could not be read"},
		{"POST", "/auth/session", "", token, "", 503, "could not be extended"},
	} {
		r := httptest.NewRequest(c.method, "/workspace/api/v1"+c.path, nil)
		r.Header.Set("Accept-Language", c.lang)
		if c.session != "" {
			r.AddCookie(&http.Cookie{Name: Cookie, Value: c.session})
		}
		if c.state != "" {
			r.AddCookie(&http.Cookie{Name: signinCookie, Value: c.state})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), token) {
			t.Errorf("%s %s: the page repeats the session's token", c.method, c.path)
		}
		for _, ck := range w.Result().Cookies() {
			if ck.Value != "" || ck.MaxAge >= 0 {
				t.Errorf("%s %s: sets %s", c.method, c.path, ck.Name)
			}
		}
	}
	if s := log.String(); strings.Contains(s, token) || !strings.Contains(s, "session read failed") {
		t.Errorf("the log: %s", s)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: Cookie, Value: token})
	if o.User(r) != "" || o.Fresh(r) {
		t.Error("signed in without a database")
	}
	if who, err := o.Who(r); who != "" || err == nil {
		t.Errorf("a session that cannot be read is not one that ended: %q %v", who, err)
	}
	if who, err := o.Who(httptest.NewRequest("GET", "/", nil)); who != "" || err != nil {
		t.Errorf("nobody signed in: %q %v", who, err)
	}
}

func TestCookiesOutOfReachOfScripts(t *testing.T) {
	w := httptest.NewRecorder()
	(&Manager{}).cookie(w, Cookie, "valor", "/workspace/", 60)
	ck := w.Result().Cookies()[0]
	if !ck.HttpOnly || !ck.Secure || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/workspace/" || ck.MaxAge != 60 || ck.Value != "valor" {
		t.Errorf("%+v", ck)
	}
}

// Every sign-in message has both languages, and none is markup.
func TestSignInPagesInBothLanguages(t *testing.T) {
	for key, m := range authMessages {
		for i, lang := range []string{"en-US", "es"} {
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Accept-Language", lang)
			w := httptest.NewRecorder()
			authPage(w, r, http.StatusForbidden, key)
			body, _ := io.ReadAll(w.Result().Body)
			if m[i] == "" || strings.ContainsAny(m[i], "<>&") || !strings.Contains(string(body), m[i]) || !strings.Contains(string(body), `lang="`+lang[:2]+`"`) {
				t.Errorf("%s in %s: %s", key, lang, body)
			}
			if w.Header().Get("Content-Security-Policy") == "" {
				t.Errorf("%s: no content policy", key)
			}
		}
	}
	if u, err := url.Parse((&Manager{apiBase: "/a"}).SignInURL("/workspace/?q=ñ&stepUp=1#x", true)); err != nil || u.Query().Get("return") != "/workspace/?q=ñ&stepUp=1#x" || u.Fragment != "" {
		t.Errorf("%v %v", u, err)
	}
}
