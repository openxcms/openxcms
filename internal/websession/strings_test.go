package websession

import (
	"encoding/hex"
	"testing"
)

// Where a person goes after signing in never leaves the workspace.
func TestReturnAddressText(t *testing.T) {
	for _, tc := range []struct{ name, base, in, want string }{
		{"a tab a browser would drop", "", "/\t/evil.example", "/"},
		{"a line feed in the middle", "", "/a\n/b", "/"},
		{"up and out", "/workspace", "/workspace/../admin/", "/workspace/"},
		{"up and out, hidden", "/workspace", "/workspace/%2e%2e/admin/", "/workspace/"},
		{"up and out, half hidden", "/workspace", "/workspace/.%2E/admin/", "/workspace/"},
		{"up and back in", "/workspace", "/workspace/x/../forms/", "/workspace/x/../forms/"},
		{"a name that starts the same", "/workspace", "/workspaces/", "/workspace/"},
		{"the workspace without its slash", "/workspace", "/workspace", "/workspace/"},
		{"points in a search stay", "/workspace", "/workspace/?q=../a", "/workspace/?q=../a"},
		{"another script in a search", "/workspace", "/workspace/?q=José", "/workspace/?q=José"},
		{"a broken escape", "/workspace", "/workspace/%zz", "/workspace/"},
		{"a site at the root", "", "/forms/#packet=GC-1", "/forms/#packet=GC-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (&Manager{Base: tc.base}).safeReturn(tc.in); got != tc.want {
				t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
			}
		})
	}
	t.Run("an address inside an address", func(t *testing.T) {
		m := &Manager{apiBase: "/workspace/api/v1"}
		if got := m.SignInURL("/workspace/?a=1&b=ñ#x", true); got != "/workspace/api/v1/auth/signin?return=%2Fworkspace%2F%3Fa%3D1%26b%3D%C3%B1%23x&stepUp=1" {
			t.Errorf("%s", got)
		}
		if got := m.SignInURL("/", false); got != "/workspace/api/v1/auth/signin?return=%2F" {
			t.Errorf("%s", got)
		}
	})
	t.Run("a session's token is kept only as its hash", func(t *testing.T) {
		if got := hex.EncodeToString(tokenHash("abc")); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
			t.Errorf("%s", got)
		}
	})
}
