package accounts

import (
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestCheckLink(t *testing.T) {
	for _, c := range []struct {
		issuer, subject string
		ok              bool
	}{
		{"https://login.example.invalid", "a1b2c3", true},
		{"http://login.example.invalid", "a1b2c3", false},
		{"https://", "a1b2c3", false},
		{"login.example.invalid", "a1b2c3", false},
		{"https://login.example.invalid", "", false},
		{"https://login.example.invalid", strings.Repeat("x", 256), false},
		{"https://login.example.invalid", "a\nb", false},
	} {
		if got := checkLink(c.issuer, c.subject) == ""; got != c.ok {
			t.Errorf("checkLink(%q, %q) ok = %v", c.issuer, c.subject, got)
		}
	}
	if len(Handlers()) != 13 {
		t.Error("account commands")
	}
}
