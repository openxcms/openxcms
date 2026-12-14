package oidc_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"openxcms/internal/oidc"
	"openxcms/internal/oidc/devissuer"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func setup(t testing.TB, amr []string, require []string) (*devissuer.Issuer, *oidc.Provider) {
	t.Helper()
	iss := &devissuer.Issuer{ClientID: "workspace", ClientSecret: "fictional-secret", Users: []devissuer.User{{Subject: "rosa.okafor", Name: "Rosa Okafor"}}, AMR: amr}
	srv := httptest.NewServer(iss)
	t.Cleanup(srv.Close)
	iss.Issuer = srv.URL
	iss.Redirects = []string{"https://court.example.invalid/api/v1/auth/callback"}
	p, err := oidc.Discover(context.Background(), oidc.Config{Issuer: srv.URL, ClientID: "workspace", ClientSecret: "fictional-secret",
		RedirectURL: iss.Redirects[0], AMR: require})
	if err != nil {
		t.Fatal(err)
	}
	return iss, p
}

// signIn follows the authorization URL to the redirect and returns its query.
func signIn(t *testing.T, p *oidc.Provider, l oidc.Login, hint string) url.Values {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Get(p.AuthURL(l, "", -1) + "&login_hint=" + hint)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize answered %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	return loc.Query()
}

func TestCodeFlowWithPKCE(t *testing.T) {
	_, p := setup(t, nil, []string{"hwk"})
	l := oidc.NewLogin()
	q := signIn(t, p, l, "rosa.okafor")
	if q.Get("state") != l.State {
		t.Fatal("state not returned")
	}
	c, err := p.Exchange(context.Background(), q.Get("code"), l)
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "rosa.okafor" || c.Assurance() != "amr=hwk,pin" {
		t.Fatalf("claims %+v", c)
	}
	// A code is good once.
	if _, err := p.Exchange(context.Background(), q.Get("code"), l); err == nil {
		t.Fatal("a code was used twice")
	}
	// The wrong verifier fails (PKCE).
	l2 := oidc.NewLogin()
	q2 := signIn(t, p, l2, "rosa.okafor")
	l2.Verifier = oidc.NewLogin().Verifier
	if _, err := p.Exchange(context.Background(), q2.Get("code"), l2); err == nil {
		t.Fatal("a wrong code verifier was accepted")
	}
}

func TestAssuranceIsRequired(t *testing.T) {
	_, p := setup(t, []string{"pwd"}, []string{"hwk"})
	l := oidc.NewLogin()
	q := signIn(t, p, l, "rosa.okafor")
	if _, err := p.Exchange(context.Background(), q.Get("code"), l); !errors.Is(err, oidc.ErrAssurance) {
		t.Fatalf("a password-only sign-in was accepted: %v", err)
	}
}

func TestTokenChecks(t *testing.T) {
	iss, p := setup(t, nil, nil)
	now := time.Now()
	good := func() map[string]any {
		return map[string]any{"iss": iss.Issuer, "sub": "rosa.okafor", "aud": "workspace", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "nonce": "n1"}
	}
	if _, err := p.Verify(context.Background(), iss.Sign(good()), "n1"); err != nil {
		t.Fatalf("a good token failed: %v", err)
	}
	cases := map[string]func(map[string]any){
		"issuer":   func(c map[string]any) { c["iss"] = "https://elsewhere.invalid" },
		"audience": func(c map[string]any) { c["aud"] = "reader" },
		"azp":      func(c map[string]any) { c["aud"] = []string{"workspace", "reader"} },
		"expired":  func(c map[string]any) { c["exp"] = now.Add(-time.Hour).Unix() },
		"future":   func(c map[string]any) { c["iat"] = now.Add(time.Hour).Unix() },
		"nbf":      func(c map[string]any) { c["nbf"] = now.Add(time.Hour).Unix() },
		"nonce":    func(c map[string]any) { c["nonce"] = "n2" },
		"subject":  func(c map[string]any) { delete(c, "sub") },
	}
	for name, change := range cases {
		c := good()
		change(c)
		if _, err := p.Verify(context.Background(), iss.Sign(c), "n1"); !errors.Is(err, oidc.ErrToken) {
			t.Errorf("%s: accepted (%v)", name, err)
		}
	}
	// A changed payload breaks the signature, and unsigned tokens are refused.
	tok := strings.Split(iss.Sign(good()), ".")
	other := strings.Split(iss.Sign(map[string]any{"iss": iss.Issuer, "sub": "celia.moreno", "aud": "workspace", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "nonce": "n1"}), ".")
	if _, err := p.Verify(context.Background(), tok[0]+"."+other[1]+"."+tok[2], "n1"); !errors.Is(err, oidc.ErrToken) {
		t.Error("a token with a swapped payload was accepted")
	}
	none := "eyJhbGciOiJub25lIn0." + tok[1] + "."
	if _, err := p.Verify(context.Background(), none, "n1"); !errors.Is(err, oidc.ErrToken) {
		t.Error("an unsigned token was accepted")
	}
}

func TestDiscoveryNamesTheIssuer(t *testing.T) {
	iss := &devissuer.Issuer{ClientID: "workspace"}
	srv := httptest.NewServer(iss)
	defer srv.Close()
	iss.Issuer = srv.URL + "/other"
	if _, err := oidc.Discover(context.Background(), oidc.Config{Issuer: srv.URL, ClientID: "workspace", RedirectURL: "https://x.invalid/cb"}); err == nil {
		t.Fatal("a provider naming another issuer was accepted")
	}
	if _, err := oidc.Discover(context.Background(), oidc.Config{Issuer: "http://login.example.invalid", ClientID: "w", RedirectURL: "https://x.invalid/cb"}); err == nil {
		t.Fatal("a plain-http issuer was accepted")
	}
}

// Verify checks signatures by hand, so no token the fuzzer derives from a
// good one may pass unless it carries that token's own signed claims: any
// change to the signed header or payload must fail, and so must every
// malformed token, without a panic.
func FuzzVerify(f *testing.F) {
	iss, p := setup(f, nil, nil)
	now := time.Now()
	good := iss.Sign(map[string]any{"iss": iss.Issuer, "sub": "rosa.okafor", "aud": "workspace", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "nonce": "n1"})
	parts := strings.Split(good, ".")
	f.Add(good)
	f.Add(parts[0] + "." + parts[1] + ".")
	f.Add("eyJhbGciOiJub25lIn0." + parts[1] + ".")
	f.Add("eyJhbGciOiJIUzI1NiIsImtpZCI6IngifQ." + parts[1] + "." + parts[2])
	f.Add("..")
	f.Fuzz(func(t *testing.T, raw string) {
		c, err := p.Verify(context.Background(), raw, "n1")
		if err != nil {
			return
		}
		got := strings.SplitN(raw, ".", 3)
		if len(got) != 3 || got[0] != parts[0] || got[1] != parts[1] {
			t.Fatalf("a token whose signed part differs from the issued one was accepted: %q", raw)
		}
		if c.Subject != "rosa.okafor" || c.Nonce != "n1" {
			t.Fatalf("accepted with claims %+v", c)
		}
	})
}
