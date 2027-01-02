// Package devissuer is a development OpenID Connect provider, for tests and
// OPENXCMS_ENV=DEV only. It signs in the fictional development users by
// their subject without a password, and claims the sign-in used a
// hardware key with a PIN (amr hwk, pin), so the API's assurance check can
// be exercised. It stands in for a court's workforce identity provider;
// it is never deployed in production.
package devissuer

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"openxcms/internal/oidc"
)

// User is a development user the issuer can sign in.
type User struct {
	Subject string
	Name    string
}

// Issuer is the provider. Its URL is Issuer; mount it so that requests to
// Issuer + "/..." reach ServeHTTP with that path.
type Issuer struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Redirects    []string // registered redirect URIs, matched exactly
	Users        []User
	// AMR and ACR are claimed for every sign-in; nil AMR means hwk and pin.
	AMR []string
	ACR string
	Now func() time.Time

	once  sync.Once
	key   *ecdsa.PrivateKey
	kid   string
	mu    sync.Mutex
	codes map[string]grant
}

type grant struct {
	subject, nonce, challenge, redirect string
	expires                             time.Time
}

func (i *Issuer) init() {
	i.once.Do(func() {
		i.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		i.kid = oidc.Random(8)
		i.codes = map[string]grant{}
		if i.Now == nil {
			i.Now = time.Now
		}
		if i.AMR == nil {
			i.AMR = []string{"hwk", "pin"}
		}
	})
}

func (i *Issuer) path(r *http.Request) string {
	u, _ := url.Parse(i.Issuer)
	return strings.TrimPrefix(r.URL.Path, strings.TrimSuffix(u.Path, "/"))
}

func (i *Issuer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	i.init()
	w.Header().Set("Cache-Control", "no-store")
	switch i.path(r) {
	case "/.well-known/openid-configuration":
		writeJSON(w, map[string]any{"issuer": i.Issuer, "authorization_endpoint": i.Issuer + "/authorize", "token_endpoint": i.Issuer + "/token",
			"jwks_uri": i.Issuer + "/keys", "end_session_endpoint": i.Issuer + "/signout", "response_types_supported": []string{"code"},
			"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"ES256"},
			"code_challenge_methods_supported": []string{"S256"}})
	case "/keys":
		pub := i.key.PublicKey
		b := func(n *big.Int) string { return base64.RawURLEncoding.EncodeToString(n.FillBytes(make([]byte, 32))) }
		writeJSON(w, map[string]any{"keys": []map[string]string{{"kty": "EC", "crv": "P-256", "use": "sig", "alg": "ES256", "kid": i.kid, "x": b(pub.X), "y": b(pub.Y)}}})
	case "/authorize":
		i.authorize(w, r)
	case "/token":
		i.token(w, r)
	case "/signout":
		http.Error(w, "Signed out of the development identity provider.", http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

var page = template.Must(template.New("p").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Development sign-in</title></head>
<body><main><h1>Development sign-in</h1>
<p>Fictional development users only. A court signs in through its own identity provider.</p>
<ul>{{range .Users}}<li><a href="{{$.Base}}&amp;login_hint={{.Subject}}">{{.Name}}</a></li>{{end}}</ul>
</main></body></html>`))

// authorize signs in the user named by login_hint, or lists the users.
func (i *Issuer) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirect := q.Get("redirect_uri")
	ok := false
	for _, u := range i.Redirects {
		ok = ok || u == redirect
	}
	if !ok || q.Get("client_id") != i.ClientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		http.Error(w, "invalid authorization request", http.StatusBadRequest)
		return
	}
	hint := q.Get("login_hint")
	var who *User
	for k := range i.Users {
		if i.Users[k].Subject == hint {
			who = &i.Users[k]
		}
	}
	if who == nil {
		q.Del("login_hint")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, map[string]any{"Users": i.Users, "Base": template.URL(i.Issuer + "/authorize?" + q.Encode())})
		return
	}
	code := oidc.Random(24)
	i.mu.Lock()
	i.codes[code] = grant{subject: who.Subject, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: redirect, expires: i.Now().Add(time.Minute)}
	i.mu.Unlock()
	back, _ := url.Parse(redirect)
	bq := back.Query()
	bq.Set("code", code)
	bq.Set("state", q.Get("state"))
	back.RawQuery = bq.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (i *Issuer) token(w http.ResponseWriter, r *http.Request) {
	id, secret, _ := r.BasicAuth()
	id, _ = url.QueryUnescape(id)
	secret, _ = url.QueryUnescape(secret)
	if r.Method != http.MethodPost || id != i.ClientID || secret != i.ClientSecret || r.ParseForm() != nil {
		tokenError(w, "invalid_client")
		return
	}
	code := r.PostForm.Get("code")
	i.mu.Lock()
	g, ok := i.codes[code]
	delete(i.codes, code) // a code is used once
	i.mu.Unlock()
	if !ok || r.PostForm.Get("grant_type") != "authorization_code" || i.Now().After(g.expires) || r.PostForm.Get("redirect_uri") != g.redirect ||
		oidc.Challenge(r.PostForm.Get("code_verifier")) != g.challenge {
		tokenError(w, "invalid_grant")
		return
	}
	now := i.Now()
	claims := map[string]any{"iss": i.Issuer, "sub": g.subject, "aud": i.ClientID, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"auth_time": now.Unix(), "nonce": g.nonce, "amr": i.AMR}
	if i.ACR != "" {
		claims["acr"] = i.ACR
	}
	writeJSON(w, map[string]any{"access_token": oidc.Random(24), "token_type": "Bearer", "expires_in": 300, "id_token": i.Sign(claims)})
}

// Sign makes an ES256 ID token from claims with the issuer's key, so tests
// can also make tokens the flow would not.
func (i *Issuer) Sign(claims map[string]any) string { return i.SignJSON(claims) }

// SignJSON signs any JSON value, for tests of claims that are not an object.
func (i *Issuer) SignJSON(claims any) string {
	i.init()
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	signed := enc(map[string]string{"alg": "ES256", "typ": "JWT", "kid": i.kid}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(signed))
	rr, ss, _ := ecdsa.Sign(rand.Reader, i.key, sum[:])
	sig := append(rr.FillBytes(make([]byte, 32)), ss.FillBytes(make([]byte, 32))...)
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func tokenError(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
