// Package oidc is a provider-neutral OpenID Connect relying party: the
// authorization code flow with PKCE (S256), discovery, ID token checks
// (issuer, audience, expiry, nonce, signature by the provider's published
// keys), and the provider's assurance claims (acr, amr), so that a court
// can require MFA. It knows no particular provider (ADR 0029).
package oidc

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// Config is one client registration with one provider.
type Config struct {
	Issuer       string // exactly as the provider names itself
	ClientID     string
	ClientSecret string // sent with HTTP basic authentication; empty for a public client
	RedirectURL  string // exact, registered with the provider
	Scopes       []string
	// The sign-in must meet one of these: an acr value in ACR, or every
	// method in AMR among the token's amr (for example hwk, or pin and hwk).
	// Both empty accepts any sign-in the provider completes.
	ACR []string
	AMR []string
	// HTTP is the client for discovery, keys, and the token endpoint.
	HTTP *http.Client
	// Now is the clock for expiry checks; nil means time.Now.
	Now func() time.Time
}

// Claims are what the API keeps of a verified ID token.
type Claims struct {
	Issuer    string   `json:"iss"`
	Subject   string   `json:"sub"`
	Audience  audience `json:"aud"`
	Expiry    unixTime `json:"exp"`
	IssuedAt  unixTime `json:"iat"`
	NotBefore unixTime `json:"nbf"`
	AuthTime  unixTime `json:"auth_time"`
	Nonce     string   `json:"nonce"`
	AZP       string   `json:"azp"`
	ACR       string   `json:"acr"`
	AMR       []string `json:"amr"`
}

// Assurance summarizes how the user signed in, for the session record.
func (c Claims) Assurance() string {
	if c.ACR != "" {
		return "acr=" + c.ACR + ";amr=" + strings.Join(c.AMR, ",")
	}
	return "amr=" + strings.Join(c.AMR, ",")
}

type audience []string

func (a *audience) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*a = audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

type unixTime struct{ time.Time }

func (t *unixTime) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	f, err := n.Float64()
	if err != nil {
		return err
	}
	t.Time = time.Unix(int64(f), 0)
	return nil
}

// Errors a caller may tell apart.
var (
	ErrAssurance = errors.New("oidc: the sign-in does not meet the required assurance")
	ErrToken     = errors.New("oidc: the ID token is not valid")
)

// Metadata is the part of the provider's discovery document used here.
type Metadata struct {
	Issuer        string   `json:"issuer"`
	Authorization string   `json:"authorization_endpoint"`
	Token         string   `json:"token_endpoint"`
	JWKS          string   `json:"jwks_uri"`
	EndSession    string   `json:"end_session_endpoint"`
	Algs          []string `json:"id_token_signing_alg_values_supported"`
}

// Provider is a discovered provider and its signing keys.
type Provider struct {
	cfg  Config
	meta Metadata

	mu      sync.Mutex
	keys    map[string]crypto.PublicKey
	fetched time.Time
}

// Discover reads the provider's metadata and keys.
func Discover(ctx context.Context, cfg Config) (*Provider, error) {
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if len(cfg.Scopes) == 0 {
		cfg.Scopes = []string{"openid"}
	}
	if !slices.Contains(cfg.Scopes, "openid") {
		cfg.Scopes = append([]string{"openid"}, cfg.Scopes...)
	}
	if cfg.Issuer == "" || cfg.ClientID == "" || cfg.RedirectURL == "" {
		return nil, errors.New("oidc: issuer, client ID, and redirect URL are required")
	}
	if u, err := url.Parse(cfg.Issuer); err != nil || (u.Scheme != "https" && !local(u)) {
		return nil, errors.New("oidc: the issuer must be an https URL")
	}
	p := &Provider{cfg: cfg}
	if err := p.getJSON(ctx, strings.TrimSuffix(cfg.Issuer, "/")+"/.well-known/openid-configuration", &p.meta); err != nil {
		return nil, fmt.Errorf("oidc: discovery: %w", err)
	}
	if p.meta.Issuer != cfg.Issuer {
		return nil, fmt.Errorf("oidc: the provider names itself %q, not %q", p.meta.Issuer, cfg.Issuer)
	}
	if p.meta.Authorization == "" || p.meta.Token == "" || p.meta.JWKS == "" {
		return nil, errors.New("oidc: the discovery document lacks an endpoint")
	}
	if err := p.refresh(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

// local allows plain http only to the loopback address, for tests.
func local(u *url.URL) bool {
	h := u.Hostname()
	return u.Scheme == "http" && (h == "127.0.0.1" || h == "localhost" || h == "::1")
}

// Metadata is the provider's discovery document.
func (p *Provider) Metadata() Metadata { return p.meta }

// Login is one sign-in in progress: the values the callback must match.
type Login struct {
	State, Nonce, Verifier string
}

// NewLogin makes fresh random state, nonce, and PKCE verifier.
func NewLogin() Login {
	return Login{State: Random(32), Nonce: Random(32), Verifier: Random(32)}
}

// Random is n random bytes, base64url without padding.
func Random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Challenge is the PKCE S256 challenge for a verifier.
func Challenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// AuthURL is where to send the browser to sign in. prompt and maxAge ask
// the provider for a fresh sign-in when set ("login", 0).
func (p *Provider) AuthURL(l Login, prompt string, maxAge int) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {p.cfg.ClientID},
		"redirect_uri":          {p.cfg.RedirectURL},
		"scope":                 {strings.Join(p.cfg.Scopes, " ")},
		"state":                 {l.State},
		"nonce":                 {l.Nonce},
		"code_challenge":        {Challenge(l.Verifier)},
		"code_challenge_method": {"S256"},
	}
	if len(p.cfg.ACR) > 0 {
		q.Set("acr_values", strings.Join(p.cfg.ACR, " "))
	}
	if prompt != "" {
		q.Set("prompt", prompt)
	}
	if maxAge >= 0 && prompt == "login" {
		q.Set("max_age", fmt.Sprint(maxAge))
	}
	sep := "?"
	if strings.Contains(p.meta.Authorization, "?") {
		sep = "&"
	}
	return p.meta.Authorization + sep + q.Encode()
}

// Exchange trades an authorization code for a verified ID token.
func (p *Provider) Exchange(ctx context.Context, code string, l Login) (Claims, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {p.cfg.RedirectURL},
		"code_verifier": {l.Verifier},
	}
	if p.cfg.ClientSecret == "" {
		form.Set("client_id", p.cfg.ClientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.meta.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return Claims{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if p.cfg.ClientSecret != "" {
		req.SetBasicAuth(url.QueryEscape(p.cfg.ClientID), url.QueryEscape(p.cfg.ClientSecret))
	}
	resp, err := p.cfg.HTTP.Do(req)
	if err != nil {
		return Claims{}, fmt.Errorf("oidc: token endpoint: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Claims{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Claims{}, fmt.Errorf("oidc: the token endpoint answered %d", resp.StatusCode)
	}
	var tok struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil || tok.IDToken == "" {
		return Claims{}, fmt.Errorf("%w: no id_token", ErrToken)
	}
	return p.Verify(ctx, tok.IDToken, l.Nonce)
}

// Verify checks an ID token's signature and claims, and the assurance the
// client requires.
func (p *Provider) Verify(ctx context.Context, raw, nonce string) (Claims, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return Claims{}, fmt.Errorf("%w: not a JWS", ErrToken)
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := decodePart(parts[0], &hdr); err != nil {
		return Claims{}, fmt.Errorf("%w: header", ErrToken)
	}
	key, err := p.key(ctx, hdr.Kid)
	if err != nil {
		return Claims{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, fmt.Errorf("%w: signature", ErrToken)
	}
	if err := verifySig(hdr.Alg, key, []byte(parts[0]+"."+parts[1]), sig); err != nil {
		return Claims{}, err
	}
	var c Claims
	if err := decodePart(parts[1], &c); err != nil {
		return Claims{}, fmt.Errorf("%w: claims", ErrToken)
	}
	now, skew := p.cfg.Now(), 2*time.Minute
	switch {
	case c.Issuer != p.cfg.Issuer:
		return c, fmt.Errorf("%w: issuer", ErrToken)
	case !slices.Contains(c.Audience, p.cfg.ClientID):
		return c, fmt.Errorf("%w: audience", ErrToken)
	case len(c.Audience) > 1 && c.AZP != p.cfg.ClientID:
		return c, fmt.Errorf("%w: authorized party", ErrToken)
	case c.Expiry.IsZero() || !now.Before(c.Expiry.Add(skew)):
		return c, fmt.Errorf("%w: expired", ErrToken)
	case !c.NotBefore.IsZero() && now.Add(skew).Before(c.NotBefore.Time):
		return c, fmt.Errorf("%w: not yet valid", ErrToken)
	case c.IssuedAt.IsZero() || now.Add(skew).Before(c.IssuedAt.Time):
		return c, fmt.Errorf("%w: issued in the future", ErrToken)
	case nonce == "" || c.Nonce != nonce:
		return c, fmt.Errorf("%w: nonce", ErrToken)
	case c.Subject == "":
		return c, fmt.Errorf("%w: subject", ErrToken)
	}
	if !p.assured(c) {
		return c, ErrAssurance
	}
	return c, nil
}

func (p *Provider) assured(c Claims) bool {
	if len(p.cfg.ACR) == 0 && len(p.cfg.AMR) == 0 {
		return true
	}
	if c.ACR != "" && slices.Contains(p.cfg.ACR, c.ACR) {
		return true
	}
	if len(p.cfg.AMR) == 0 {
		return false
	}
	for _, m := range p.cfg.AMR {
		if !slices.Contains(c.AMR, m) {
			return false
		}
	}
	return true
}

func decodePart(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func verifySig(alg string, key crypto.PublicKey, signed, sig []byte) error {
	bad := fmt.Errorf("%w: signature", ErrToken)
	switch alg {
	case "RS256", "RS384", "RS512", "PS256":
		k, ok := key.(*rsa.PublicKey)
		if !ok {
			return bad
		}
		h, sum := hashFor(alg), digest(alg, signed)
		if alg == "PS256" {
			if rsa.VerifyPSS(k, h, sum, sig, nil) != nil {
				return bad
			}
			return nil
		}
		if rsa.VerifyPKCS1v15(k, h, sum, sig) != nil {
			return bad
		}
		return nil
	case "ES256", "ES384":
		k, ok := key.(*ecdsa.PublicKey)
		size := map[string]int{"ES256": 32, "ES384": 48}[alg]
		if !ok || len(sig) != 2*size || k.Curve.Params().BitSize/8 != size {
			return bad
		}
		r, s := new(big.Int).SetBytes(sig[:size]), new(big.Int).SetBytes(sig[size:])
		if !ecdsa.Verify(k, digest(alg, signed), r, s) {
			return bad
		}
		return nil
	}
	return fmt.Errorf("%w: algorithm %q is not accepted", ErrToken, alg) // never "none" or HMAC
}

func hashFor(alg string) crypto.Hash {
	switch alg[2:] {
	case "384":
		return crypto.SHA384
	case "512":
		return crypto.SHA512
	}
	return crypto.SHA256
}

func digest(alg string, b []byte) []byte {
	switch hashFor(alg) {
	case crypto.SHA384:
		h := sha512.Sum384(b)
		return h[:]
	case crypto.SHA512:
		h := sha512.Sum512(b)
		return h[:]
	}
	h := sha256.Sum256(b)
	return h[:]
}

// key finds a signing key by ID, fetching the provider's keys again (at
// most once a minute) when it does not know the ID, as after a rotation.
func (p *Provider) key(ctx context.Context, kid string) (crypto.PublicKey, error) {
	p.mu.Lock()
	k, ok := p.keys[kid]
	stale := p.cfg.Now().Sub(p.fetched) > time.Minute
	p.mu.Unlock()
	if ok {
		return k, nil
	}
	if stale {
		if err := p.refresh(ctx); err != nil {
			return nil, err
		}
		p.mu.Lock()
		k, ok = p.keys[kid]
		p.mu.Unlock()
		if ok {
			return k, nil
		}
	}
	return nil, fmt.Errorf("%w: unknown signing key", ErrToken)
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (p *Provider) refresh(ctx context.Context) error {
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := p.getJSON(ctx, p.meta.JWKS, &set); err != nil {
		return fmt.Errorf("oidc: keys: %w", err)
	}
	keys := map[string]crypto.PublicKey{}
	for _, k := range set.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if pk, err := k.public(); err == nil {
			keys[k.Kid] = pk
		}
	}
	p.mu.Lock()
	p.keys, p.fetched = keys, p.cfg.Now()
	p.mu.Unlock()
	return nil
}

func (k jwk) public() (crypto.PublicKey, error) {
	b := func(s string) (*big.Int, error) {
		v, err := base64.RawURLEncoding.DecodeString(s)
		return new(big.Int).SetBytes(v), err
	}
	switch k.Kty {
	case "RSA":
		n, err1 := b(k.N)
		e, err2 := b(k.E)
		if err1 != nil || err2 != nil || n.BitLen() < 2048 || !e.IsInt64() {
			return nil, errors.New("bad RSA key")
		}
		return &rsa.PublicKey{N: n, E: int(e.Int64())}, nil
	case "EC":
		curve := map[string]elliptic.Curve{"P-256": elliptic.P256(), "P-384": elliptic.P384()}[k.Crv]
		x, err1 := b(k.X)
		y, err2 := b(k.Y)
		if curve == nil || err1 != nil || err2 != nil || !curve.IsOnCurve(x, y) {
			return nil, errors.New("bad EC key")
		}
		return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, nil
	}
	return nil, errors.New("unsupported key type")
}

func (p *Provider) getJSON(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := p.cfg.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", u, resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(v)
}
