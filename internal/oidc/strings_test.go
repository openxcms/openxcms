package oidc

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSignInText(t *testing.T) {
	t.Run("the example in RFC 7636", func(t *testing.T) {
		if got := Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
			t.Errorf("%s", got)
		}
	})
	for _, tc := range []struct{ name, in, want string }{
		{"one audience", `"court"`, "court"},
		{"several", `["a","b"]`, "a|b"},
		{"none", `[]`, ""},
		{"a number", `5`, "!"},
		{"a number among them", `["a",5]`, "!"},
	} {
		t.Run("audience: "+tc.name, func(t *testing.T) {
			var a audience
			err := json.Unmarshal([]byte(tc.in), &a)
			if (err != nil) != (tc.want == "!") || (err == nil && strings.Join(a, "|") != tc.want) {
				t.Errorf("%q %v", a, err)
			}
		})
	}
	for _, tc := range []struct {
		name, in string
		want     int64
		ok       bool
	}{
		{"with a fraction", "1800000000.9", 1800000000, true},
		{"with an exponent", "1.8e9", 1800000000, true},
		{"as text", `"1800000000"`, 1800000000, true},
		{"as a date", `"2027-01-15"`, 0, false},
		{"beyond any number", "1e999", 0, false},
	} {
		t.Run("time: "+tc.name, func(t *testing.T) {
			var u unixTime
			if err := json.Unmarshal([]byte(tc.in), &u); (err == nil) != tc.ok || (tc.ok && !u.Equal(time.Unix(tc.want, 0))) {
				t.Errorf("%v %v", u, err)
			}
		})
	}
	for _, tc := range []struct {
		name, in string
		ok       bool
	}{
		{"a part with letters for a URL", "eyJhIjoiw7_DvyJ9", true}, // {"a":"ÿÿ"}
		{"a part with padding", "eyJhIjoxfQ==", false},
		{"a part with a plus sign", "eyJh+joxfQ", false},
		{"a part that is not JSON", "aGVsbG8", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var v map[string]any
			if err := decodePart(tc.in, &v); (err == nil) != tc.ok {
				t.Errorf("%v %v", v, err)
			}
		})
	}
	for alg, want := range map[string]string{
		"RS256": "ba7816bf", "RS384": "cb00753f", "ES384": "cb00753f", "RS512": "ddaf35a1", "PS256": "ba7816bf",
	} {
		t.Run("the digest of abc for "+alg, func(t *testing.T) {
			if got := hex.EncodeToString(digest(alg, []byte("abc"))); !strings.HasPrefix(got, want) {
				t.Errorf("%s", got)
			}
		})
	}
}

func TestAddressToSignIn(t *testing.T) {
	p := &Provider{cfg: Config{ClientID: "court & co", RedirectURL: "https://court.example.test/cb?x=1", Scopes: []string{"openid", "email"}, ACR: []string{"a", "b"}}, meta: Metadata{Authorization: "https://id.example.test/auth?tenant=7"}}
	l := Login{State: "s+/=", Nonce: "n", Verifier: "v"}
	for _, tc := range []struct {
		name, prompt string
		maxAge       int
		age          string
	}{
		{"an ordinary sign-in names no age", "", 0, ""},
		{"a fresh sign-in", "login", 0, "0"},
		{"a fresh sign-in without a limit", "login", -1, ""},
		{"another prompt ignores the age", "consent", 60, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(p.AuthURL(l, tc.prompt, tc.maxAge))
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			for k, want := range map[string]string{"tenant": "7", "state": "s+/=", "client_id": "court & co", "redirect_uri": "https://court.example.test/cb?x=1", "scope": "openid email", "acr_values": "a b", "prompt": tc.prompt, "max_age": tc.age, "code_challenge": Challenge("v")} {
				if q.Get(k) != want {
					t.Errorf("%s = %q, want %q", k, q.Get(k), want)
				}
			}
			if strings.Contains(u.RawQuery, "code_verifier") {
				t.Error("the verifier left the court")
			}
		})
	}
}

// The name of the algorithm comes from the token, so from anyone.
func TestSignatureAlgorithmNames(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r, s, err := ecdsa.Sign(rand.Reader, key, digest("ES256", []byte("token")))
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	for _, tc := range []struct {
		name, alg, signed string
		sig               []byte
		ok                bool
	}{
		{"the right one", "ES256", "token", sig, true},
		{"one letter changed in the token", "ES256", "tokem", sig, false},
		{"a longer curve's name", "ES384", "token", sig, false},
		{"another family with this key", "RS256", "token", sig, false},
		{"a signature cut short", "ES256", "token", sig[:63], false},
		{"none", "none", "token", nil, false},
		{"a shared secret", "HS256", "token", sig, false},
		{"small letters", "es256", "token", sig, false},
		{"no name", "", "token", sig, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := verifySig(tc.alg, &key.PublicKey, []byte(tc.signed), tc.sig); (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrToken)) {
				t.Error(err)
			}
		})
	}
}

func TestRSASignatures(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sum := digest("RS256", []byte("token"))
	plain, err1 := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum)
	pss, err2 := rsa.SignPSS(rand.Reader, key, crypto.SHA256, sum, nil)
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, alg, signed string
		sig               []byte
		ok                bool
	}{
		{"the old padding", "RS256", "token", plain, true},
		{"the new padding", "PS256", "token", pss, true},
		{"one named as the other", "PS256", "token", plain, false},
		{"and the other way", "RS256", "token", pss, false},
		{"a longer digest's name", "RS512", "token", plain, false},
		{"another token", "RS256", "tokens", plain, false},
		{"a curve's name with this key", "ES256", "token", plain, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := verifySig(tc.alg, &key.PublicKey, []byte(tc.signed), tc.sig); (err == nil) != tc.ok {
				t.Error(err)
			}
		})
	}
	if got := (Claims{ACR: "urn:mfa", AMR: []string{"pwd", "hwk"}}).Assurance(); got != "acr=urn:mfa;amr=pwd,hwk" {
		t.Error(got)
	}
}

// Keys as a provider publishes them.
func TestPublishedKeys(t *testing.T) {
	r, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	e, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	enc := func(n *big.Int) string { return base64.RawURLEncoding.EncodeToString(n.Bytes()) }
	n, x, y := enc(r.N), enc(e.X), enc(e.Y)
	for _, tc := range []struct {
		name string
		k    jwk
		ok   bool
	}{
		{"an RSA key", jwk{Kty: "RSA", N: n, E: "AQAB"}, true},
		{"a key on a curve", jwk{Kty: "EC", Crv: "P-384", X: x, Y: y}, true},
		{"its numbers with padding", jwk{Kty: "RSA", N: n + "==", E: "AQAB"}, false},
		{"a key of 1024 bits", jwk{Kty: "RSA", N: enc(new(big.Int).Rsh(r.N, 1024)), E: "AQAB"}, false},
		{"an exponent as long as the key", jwk{Kty: "RSA", N: n, E: n}, false},
		{"another curve's name", jwk{Kty: "EC", Crv: "P-256", X: x, Y: y}, false},
		{"a curve nobody uses here", jwk{Kty: "EC", Crv: "secp256k1", X: x, Y: y}, false},
		{"a point off the curve", jwk{Kty: "EC", Crv: "P-384", X: y, Y: x}, false},
		{"a shared secret", jwk{Kty: "oct"}, false},
		{"a type in small letters", jwk{Kty: "rsa", N: n, E: "AQAB"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.k.public(); (err == nil) != tc.ok {
				t.Error(err)
			}
		})
	}
}

// How strong a sign-in was.
func TestStrongSignIns(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  Config
		c    Claims
		want bool
	}{
		{"nothing asked", Config{}, Claims{}, true},
		{"the level asked for", Config{ACR: []string{"a", "b"}}, Claims{ACR: "b"}, true},
		{"another level", Config{ACR: []string{"a"}}, Claims{ACR: "A"}, false},
		{"no level, though a blank is listed", Config{ACR: []string{""}}, Claims{}, false},
		{"every method", Config{AMR: []string{"pin", "hwk"}}, Claims{AMR: []string{"hwk", "user", "pin"}}, true},
		{"one of two methods", Config{AMR: []string{"pin", "hwk"}}, Claims{AMR: []string{"hwk"}}, false},
		{"the level, without the methods", Config{ACR: []string{"a"}, AMR: []string{"hwk"}}, Claims{ACR: "a"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (&Provider{cfg: tc.cfg}).assured(tc.c); got != tc.want {
				t.Errorf("%v", got)
			}
		})
	}
}
