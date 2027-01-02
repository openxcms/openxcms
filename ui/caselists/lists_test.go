package caselists

import (
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestWhichListACaseIsIn(t *testing.T) {
	for _, tc := range []struct {
		name, practice string
		l              List
		secret, want   bool
	}{
		{"all cases", "civil", List{}, false, true},
		{"its own practice", "civil", List{Practice: "civil"}, true, true},
		{"another practice", "family", List{Practice: "civil"}, false, false},
		{"a practice in capitals", "Civil", List{Practice: "civil"}, false, false},
		{"confidential cases only", "civil", List{Restricted: true}, false, false},
		{"a confidential case of another practice", "family", List{Restricted: true, Practice: "civil"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.l.Includes(tc.practice, tc.secret); got != tc.want {
				t.Errorf("%v", got)
			}
		})
	}
	seen := map[string]bool{}
	for _, l := range Lists {
		if l.ID == "" || l.Label == "" || seen[l.ID] || strings.ContainsAny(l.ID, " /?#") {
			t.Errorf("%+v", l) // the ID is part of an address
		}
		seen[l.ID] = true
	}
}
