package reader

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"openxcms/internal/testenv"
	"openxcms/internal/websession"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// Without a session every path but sign-in asks for one, and anything but
// GET from another origin is refused before it is read.
func TestGate(t *testing.T) {
	s := New(Config{Sessions: &websession.Manager{Client: "reader", Origin: "https://reader.example.invalid"}, Base: "/reader"})
	for _, path := range []string{"/reader/", "/reader/api/v1/me", "/reader/api/v1/cases", "/reader/api/v1/cases/x/documents/y"} {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if rec.Code != http.StatusUnauthorized || body["signIn"] != "/reader/api/v1/auth/signin" {
			t.Errorf("%s: %d %v", path, rec.Code, body)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s may be cached", path)
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/reader/api/v1/auth/signout", nil)
	req.Header.Set("Origin", "https://elsewhere.example.invalid")
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("sign-out from another origin: %d", rec.Code)
	}
}
