package oidc_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"openxcms/internal/oidc"
	"openxcms/internal/oidc/devissuer"
)

const callback = "https://court.example.invalid/api/v1/auth/callback"

// provider is an identity provider that answers each path with fixed text.
func provider(t *testing.T, pages map[string]string) string {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, strings.ReplaceAll(body, "$", srv.URL))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestProvidersThatCannotBeUsed(t *testing.T) {
	const at = "/.well-known/openid-configuration"
	const whole = `{"issuer":"$","authorization_endpoint":"$/a","token_endpoint":"$/t","jwks_uri":"$/k"}`
	for name, c := range map[string]struct {
		pages map[string]string
		want  string
	}{
		"no document":        {nil, "answered 404"},
		"a sign-in page":     {map[string]string{at: "<!DOCTYPE html><title>Iniciar sesión</title>"}, "discovery: "},
		"half a document":    {map[string]string{at: `{"issuer":"$"`}, "discovery: "},
		"a trailing slash":   {map[string]string{at: strings.Replace(whole, `"$"`, `"$/"`, 1)}, "names itself"},
		"no key address":     {map[string]string{at: strings.Replace(whole, "$/k", "", 1)}, "lacks an endpoint"},
		"no token address":   {map[string]string{at: strings.Replace(whole, "$/t", "", 1)}, "lacks an endpoint"},
		"keys not published": {map[string]string{at: whole}, "oidc: keys: "},
		"keys not JSON":      {map[string]string{at: whole, "/k": "claves"}, "oidc: keys: "},
		"a broken address":   {map[string]string{at: strings.Replace(whole, "$/k", "$/%zz", 1)}, "oidc: keys: "},
	} {
		_, err := oidc.Discover(context.Background(), oidc.Config{Issuer: provider(t, c.pages), ClientID: "ñ", RedirectURL: callback})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	for name, cfg := range map[string]oidc.Config{"nothing": {}, "no client": {Issuer: "https://id.example.invalid", RedirectURL: callback}, "no return address": {Issuer: "https://id.example.invalid", ClientID: "x"},
		"plain http": {Issuer: "http://id.example.invalid", ClientID: "x", RedirectURL: callback}, "looks local": {Issuer: "http://localhost.example.invalid", ClientID: "x", RedirectURL: callback}} {
		if _, err := oidc.Discover(context.Background(), cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A provider that no longer answers.
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if _, err := oidc.Discover(context.Background(), oidc.Config{Issuer: srv.URL, ClientID: "x", RedirectURL: callback}); err == nil || !strings.Contains(err.Error(), "discovery") {
		t.Errorf("a provider that is down: %v", err)
	}
}

// openid is always asked for, whatever scopes the court configures.
func TestScopesAlwaysIncludeOpenID(t *testing.T) {
	iss, _ := setup(t, nil, nil)
	for want, scopes := range map[string][]string{"openid": nil, "openid correo": {"correo"}, "perfil openid": {"perfil", "openid"}} {
		p, err := oidc.Discover(context.Background(), oidc.Config{Issuer: iss.Issuer, ClientID: "workspace", RedirectURL: callback, Scopes: scopes})
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(p.AuthURL(oidc.NewLogin(), "", -1))
		if err != nil || u.Query().Get("scope") != want {
			t.Errorf("%v: %q", scopes, u.Query().Get("scope"))
		}
	}
}

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (brokenBody) Close() error             { return nil }

func TestTokenEndpointFailures(t *testing.T) {
	iss, _ := setup(t, nil, nil)
	var answer trip
	discover := func(secret string) *oidc.Provider {
		p, err := oidc.Discover(context.Background(), oidc.Config{Issuer: iss.Issuer, ClientID: "workspace", ClientSecret: secret, RedirectURL: callback,
			HTTP: &http.Client{Transport: trip(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPost {
					return answer(r)
				}
				return http.DefaultTransport.RoundTrip(r)
			})}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	reply := func(code int, body io.ReadCloser) trip {
		return func(*http.Request) (*http.Response, error) { return &http.Response{StatusCode: code, Body: body}, nil }
	}
	text := func(s string) io.ReadCloser { return io.NopCloser(strings.NewReader(s)) }
	secret := "contraseña-ficticia"
	p := discover(secret)
	for name, c := range map[string]struct {
		answer trip
		token  bool // the answer was read and is not a good token
	}{
		"no connection":     {func(*http.Request) (*http.Response, error) { return nil, errors.New("connection refused") }, false},
		"cut off":           {reply(200, brokenBody{}), false},
		"refused":           {reply(400, text(`{"error":"invalid_grant"}`)), false},
		"a web page":        {reply(200, text("<html>")), true},
		"no ID token":       {reply(200, text(`{"access_token":"x"}`)), true},
		"two parts":         {reply(200, text(`{"id_token":"a.b"}`)), true},
		"header not base64": {reply(200, text(`{"id_token":"ñ.b.c"}`)), true},
	} {
		answer = c.answer
		_, err := p.Exchange(context.Background(), "código", oidc.NewLogin())
		if err == nil || errors.Is(err, oidc.ErrToken) != c.token {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && (strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "código")) {
			t.Errorf("%s: the error repeats a secret: %v", name, err)
		}
	}
	// A public client names itself in the form; one with a secret never does.
	for _, secret := range []string{"", "a:b ñ"} {
		answer = func(r *http.Request) (*http.Response, error) {
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			id, pass, basic := r.BasicAuth()
			pass, _ = url.QueryUnescape(pass)
			if basic != (secret != "") || pass != secret || (r.PostForm.Get("client_id") == "") != (secret != "") || (secret != "" && id != "workspace") {
				t.Errorf("secret %q: basic %v %q, form %v", secret, basic, pass, r.PostForm)
			}
			return nil, io.EOF
		}
		_, _ = discover(secret).Exchange(context.Background(), "x", oidc.NewLogin())
	}
}

func TestTokensThatAreCutOrChanged(t *testing.T) {
	iss, p := setup(t, nil, nil)
	good := iss.Sign(map[string]any{"iss": iss.Issuer, "sub": "rosa.okafor", "aud": "workspace", "nonce": "n", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()})
	if _, err := p.Verify(context.Background(), good, "n"); err != nil {
		t.Fatal(err)
	}
	part := strings.Split(good, ".")
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for name, raw := range map[string]string{
		"empty": "", "four parts": good + ".x", "padded signature": good + "==", "signature with a space": part[0] + "." + part[1] + ". " + part[2],
		"header is a list":     enc("[]") + "." + part[1] + "." + part[2],
		"unknown key":          enc(`{"alg":"ES256","kid":"otra-llave"}`) + "." + part[1] + "." + part[2],
		"no signature":         part[0] + "." + part[1] + ".",
		"claims of another":    part[0] + "." + enc(`{"sub":"daniel.whitfield"}`) + "." + part[2],
		"unsigned by its name": enc(`{"alg":"none"}`) + "." + part[1] + ".",
	} {
		if c, err := p.Verify(context.Background(), raw, "n"); !errors.Is(err, oidc.ErrToken) || c.Subject != "" {
			t.Errorf("%s: %+v %v", name, c, err)
		}
	}
	// Signed, but its claims are a list.
	if _, err := p.Verify(context.Background(), iss.SignJSON([]string{"rosa.okafor"}), "n"); !errors.Is(err, oidc.ErrToken) {
		t.Errorf("claims that are a list: %v", err)
	}
}

// After the provider changes its key, sign-ins go on: the new key is fetched
// once a minute at most, and a provider that is down is an error, not a
// refusal of the token.
func TestKeyRotation(t *testing.T) {
	now := time.Date(2027, 2, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	var current *devissuer.Issuer
	fetched := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if current == nil {
			http.Error(w, "mantenimiento", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/keys" {
			fetched++
		}
		current.ServeHTTP(w, r)
	}))
	defer srv.Close()
	issuer := func() *devissuer.Issuer {
		return &devissuer.Issuer{Issuer: srv.URL, ClientID: "workspace", Now: clock}
	}
	current = issuer()
	p, err := oidc.Discover(context.Background(), oidc.Config{Issuer: srv.URL, ClientID: "workspace", RedirectURL: callback, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	token := func(i *devissuer.Issuer) string {
		return i.Sign(map[string]any{"iss": srv.URL, "sub": "josé", "aud": "workspace", "nonce": "n", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()})
	}
	next := issuer()
	current = next
	if _, err := p.Verify(context.Background(), token(next), "n"); !errors.Is(err, oidc.ErrToken) || fetched != 1 {
		t.Errorf("within a minute: %v after %d fetches", err, fetched)
	}
	now = now.Add(61 * time.Second)
	if c, err := p.Verify(context.Background(), token(next), "n"); err != nil || c.Subject != "josé" || fetched != 2 {
		t.Errorf("after the change: %+v %v after %d fetches", c, err, fetched)
	}
	now = now.Add(61 * time.Second)
	last := issuer()
	raw := token(last)
	current = nil
	if _, err := p.Verify(context.Background(), raw, "n"); err == nil || errors.Is(err, oidc.ErrToken) {
		t.Errorf("a provider that is down: %v", err)
	}
}

// Keys for encryption, and keys the client cannot use, are passed over.
func TestKeysForOtherUses(t *testing.T) {
	url := provider(t, map[string]string{
		"/.well-known/openid-configuration": `{"issuer":"$","authorization_endpoint":"$/a","token_endpoint":"$/t","jwks_uri":"$/k"}`,
		"/k":                                `{"keys":[{"kty":"EC","use":"enc","kid":"cifrado"},{"kty":"OKP","kid":"otro"},{"kty":"RSA","kid":"corto","n":"AQAB","e":"AQAB"}]}`,
	})
	p, err := oidc.Discover(context.Background(), oidc.Config{Issuer: url, ClientID: "x", RedirectURL: callback})
	if err != nil {
		t.Fatal(err)
	}
	for _, kid := range []string{"cifrado", "otro", "corto"} {
		raw := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"ES256","kid":"`+kid+`"}`)) + ".e30.AA"
		if _, err := p.Verify(context.Background(), raw, ""); !errors.Is(err, oidc.ErrToken) || !strings.Contains(err.Error(), "unknown signing key") {
			t.Errorf("%s: %v", kid, err)
		}
	}
}

func TestTokenAddressThatIsNotOne(t *testing.T) {
	u := provider(t, map[string]string{
		"/.well-known/openid-configuration": `{"issuer":"$","authorization_endpoint":"$/a?idioma=es","token_endpoint":"$/%zz","jwks_uri":"$/k"}`, "/k": `{"keys":[]}`})
	p, err := oidc.Discover(context.Background(), oidc.Config{Issuer: u, ClientID: "x", RedirectURL: callback})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exchange(context.Background(), "c", oidc.NewLogin()); err == nil || errors.Is(err, oidc.ErrToken) {
		t.Errorf("%v", err)
	}
	if a := p.AuthURL(oidc.NewLogin(), "", -1); strings.Count(a, "?") != 1 || !strings.Contains(a, "idioma=es&") {
		t.Errorf("the provider's own query was lost: %s", a)
	}
}
