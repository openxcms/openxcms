package websession

import (
	"net/http/httptest"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestSameOrigin(t *testing.T) {
	o := &Manager{Origin: "https://court.example.invalid"}
	cases := []struct {
		site, origin string
		want         bool
	}{
		{"same-origin", "", true},
		{"same-site", "https://court.example.invalid", false}, // Sec-Fetch-Site wins
		{"cross-site", "", false},
		{"none", "", false},
		{"", "https://court.example.invalid", true},
		{"", "https://court.example.invalid.elsewhere.invalid", false},
		{"", "null", false},
		{"", "", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/api/v1/commands", nil)
		if c.site != "" {
			r.Header.Set("Sec-Fetch-Site", c.site)
		}
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := o.SameOrigin(r); got != c.want {
			t.Errorf("Sec-Fetch-Site %q, Origin %q: %v", c.site, c.origin, got)
		}
	}
}

func TestSafeReturn(t *testing.T) {
	o := &Manager{Base: "/workspace"}
	for in, want := range map[string]string{
		"":                                  "/workspace/",
		"/workspace/#view=cases":            "/workspace/#view=cases",
		"/workspace/?q=1":                   "/workspace/?q=1",
		"/other/":                           "/workspace/",
		"https://evil.example.invalid/":     "/workspace/",
		"//evil.example.invalid/workspace/": "/workspace/",
		"/workspace//evil.example.invalid":  "/workspace/",
		"/workspace/\\evil":                 "/workspace/",
		"/workspace/\r\nSet-Cookie: x=1":    "/workspace/",
	} {
		if got := o.safeReturn(in); got != want {
			t.Errorf("safeReturn(%q) = %q, want %q", in, got, want)
		}
	}
}
