package publicreplica

import (
	"strings"
	"testing"
)

func TestPublicationNames(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		ok       bool
	}{
		{"63 letters", strings.Repeat("a", 63), true},
		{"an underscore first", "_p", true},
		{"a line break after it", "p\n", false},
		{"a quoted name", `"p"`, false},
		{"a dollar sign", "p$1", false},
		{"a letter that only looks plain", "р", false}, // Cyrillic
		{"a comment", "p--", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := Validate(tc.in); (err == nil) != tc.ok {
				t.Errorf("%q: %v", tc.in, err)
			}
		})
	}
	for _, tc := range []struct{ name, in, want string }{
		{"nothing", "", "''"},
		{"only a quote", "'", "''''"},
		{"a quote and a comment", "x'; DROP--", "'x''; DROP--'"},
		{"a backslash is only itself", `a\'`, `'a\'''`},
	} {
		t.Run("quoted: "+tc.name, func(t *testing.T) {
			if got := quote(tc.in); got != tc.want {
				t.Errorf("%s", got)
			}
		})
	}
	t.Run("every table names its schema and columns", func(t *testing.T) {
		got := tableList("s")
		if strings.Count(got, "s.public_") != len(Tables) || strings.Count(got, "(") != len(Tables) || strings.Contains(got, "()") {
			t.Errorf("%s", got)
		}
	})
}
