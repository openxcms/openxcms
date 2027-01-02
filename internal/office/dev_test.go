package office

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The development sign-in knows only the sample people: a name that merely
// looks like one is nobody, and is never put in a cookie.
func TestDevSessions(t *testing.T) {
	d := DevSessions{Base: "/counsel"}
	mux := http.NewServeMux()
	d.Routes(mux, "/counsel/api/v1")
	get := func(path string, h ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/counsel/api/v1"+path, nil)
		for i := 0; i < len(h); i += 2 {
			r.Header.Set(h[i], h[i+1])
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	var people struct{ People []DevPerson }
	if err := json.Unmarshal(get("/auth/people").Body.Bytes(), &people); err != nil || len(people.People) != len(DevPeople) {
		t.Errorf("%d people, %v", len(people.People), err)
	}
	for _, as := range []string{"", "ñ", DevPeople[1].ID + " ", strings.ToUpper(DevPeople[1].ID), DevPeople[1].ID + "\x00", "x; Domain=example.org", "x\r\nSet-Cookie: a=b"} {
		w := get("/auth/signin?as=" + url.QueryEscape(as))
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/counsel/" || len(w.Header().Values("Set-Cookie")) != 0 {
			t.Errorf("signing in as %q: %d %v", as, w.Code, w.Header())
		}
		if strings.TrimSpace(as) == DevPeople[1].ID {
			continue // a cookie's outer spaces are not part of it
		}
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Cookie", devCookie+"="+as)
		if got := d.User(r); got != DevPeople[0].ID {
			t.Errorf("the cookie %q is %s", as, got)
		}
	}
	for proto, secure := range map[string]bool{"https": true, "http": false, "": false, "HTTPS ": false} {
		c := get("/auth/signin?as="+DevPeople[1].ID, "X-Forwarded-Proto", proto).Result().Cookies()
		if len(c) != 1 || c[0].Value != DevPeople[1].ID || c[0].Secure != secure || !c[0].HttpOnly || c[0].Path != "/counsel/" {
			t.Errorf("over %q: %+v", proto, c)
			continue
		}
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(c[0])
		if got := d.User(r); got != DevPeople[1].ID {
			t.Errorf("signed in as %s", got)
		}
	}
	// Outside development there is nobody, whatever the cookie says, and no
	// sample office.
	t.Setenv("OPENXCMS_ENV", "PROD")
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: devCookie, Value: DevPeople[1].ID})
	if got := d.User(r); got != "" {
		t.Errorf("signed in as %q outside development", got)
	}
	if err := (&Server{}).SeedDev(t.Context()); err == nil {
		t.Error("sample offices outside development")
	}
}

// Only two kinds of office exist, however the word is written.
func TestCreateRefusesAnotherKind(t *testing.T) {
	for _, kind := range []string{"", "Law", "law ", "lаw", "supervisión"} { // the fourth has a Cyrillic а
		if _, err := Create(t.Context(), nil, "Ñ", kind, [16]byte{}, "x"); err == nil {
			t.Errorf("made an office of kind %q", kind)
		}
	}
}
