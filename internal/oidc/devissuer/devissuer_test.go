package devissuer

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"openxcms/internal/oidc"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

const back = "https://court.example.invalid/regreso?idioma=es"

func newIssuer(t *testing.T) (*Issuer, *httptest.Server) {
	now := time.Date(2027, 2, 1, 9, 0, 0, 0, time.UTC)
	i := &Issuer{ClientID: "mesa de entrada", ClientSecret: "á:b", Redirects: []string{back}, Now: func() time.Time { return now }, ACR: "alto",
		Users: []User{{Subject: "zoe", Name: `Zoë <b>"Fictional"</b> & Co.`}}}
	srv := httptest.NewServer(i)
	t.Cleanup(srv.Close)
	i.Issuer = srv.URL
	return i, srv
}

func ask(verifier string) url.Values {
	return url.Values{"client_id": {"mesa de entrada"}, "redirect_uri": {back}, "response_type": {"code"}, "code_challenge_method": {"S256"},
		"code_challenge": {oidc.Challenge(verifier)}, "state": {"ñ&=?"}, "nonce": {"n"}}
}

func get(t *testing.T, u string) (*http.Response, string) {
	t.Helper()
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r, string(b)
}

func TestRequestsThatAreNotSignIns(t *testing.T) {
	_, srv := newIssuer(t)
	for key, v := range map[string]string{"client_id": "mesa", "redirect_uri": back + "&x=1", "response_type": "token", "code_challenge_method": "plain", "code_challenge": ""} {
		q := ask("v")
		q.Set(key, v)
		if r, _ := get(t, srv.URL+"/authorize?"+q.Encode()); r.StatusCode != http.StatusBadRequest || r.Header.Get("Location") != "" {
			t.Errorf("%s=%q: %d to %q", key, v, r.StatusCode, r.Header.Get("Location"))
		}
	}
	if r, _ := get(t, srv.URL+"/authorize/../nada"); r.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown page: %d", r.StatusCode)
	}
	if r, body := get(t, srv.URL+"/signout"); r.StatusCode != http.StatusOK || !strings.Contains(body, "Signed out") {
		t.Errorf("signing out: %d %s", r.StatusCode, body)
	}
}

func TestChoosingAUser(t *testing.T) {
	_, srv := newIssuer(t)
	q := ask("v")
	q.Set("login_hint", "ZOE") // no such user: subjects are matched exactly
	_, body := get(t, srv.URL+"/authorize?"+q.Encode())
	if !strings.Contains(body, "Zoë &lt;b&gt;&#34;Fictional&#34;&lt;/b&gt; &amp; Co.") || strings.Contains(body, "ZOE") || !strings.Contains(body, "login_hint=zoe") {
		t.Errorf("the list of users: %s", body)
	}
}

func TestCodesAreGoodOnce(t *testing.T) {
	i, srv := newIssuer(t)
	start := i.Now()
	code := func(verifier string) string {
		q := ask(verifier)
		q.Set("login_hint", "zoe")
		r, _ := get(t, srv.URL+"/authorize?"+q.Encode())
		u, err := url.Parse(r.Header.Get("Location"))
		if err != nil || u.Query().Get("state") != "ñ&=?" || u.Query().Get("idioma") != "es" {
			t.Fatalf("sent to %q: %v", r.Header.Get("Location"), err)
		}
		return u.Query().Get("code")
	}
	redeem := func(id, secret string, form url.Values) (int, string) {
		req, _ := http.NewRequest("POST", srv.URL+"/token", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetBasicAuth(url.QueryEscape(id), url.QueryEscape(secret))
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	form := func(code, verifier string) url.Values {
		return url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {back}, "code_verifier": {verifier}}
	}
	one := code("uno")
	if s, b := redeem("mesa de entrada", "a:b", form(one, "uno")); s != 400 || !strings.Contains(b, "invalid_client") {
		t.Errorf("an unaccented secret: %d %s", s, b)
	}
	if s, b := redeem("mesa de entrada", "á:b", form(one, "uno")); s != 200 || !strings.Contains(b, "id_token") {
		t.Errorf("the right secret: %d %s", s, b)
	}
	if s, b := redeem("mesa de entrada", "á:b", form(one, "uno")); s != 400 || !strings.Contains(b, "invalid_grant") {
		t.Errorf("the same code again: %d %s", s, b)
	}
	if s, _ := redeem("mesa de entrada", "á:b", form(code("dos"), "tres")); s != 400 {
		t.Errorf("another verifier: %d", s)
	}
	old := code("cuatro")
	i.Now = func() time.Time { return start.Add(time.Minute + time.Nanosecond) }
	if s, _ := redeem("mesa de entrada", "á:b", form(old, "cuatro")); s != 400 {
		t.Errorf("a code past its minute: %d", s)
	}
	if r, b := get(t, srv.URL+"/token"); r.StatusCode != 400 || !strings.Contains(b, "invalid_client") {
		t.Errorf("GET for a token: %d %s", r.StatusCode, b)
	}
}
