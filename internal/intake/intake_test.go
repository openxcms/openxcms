package intake

import (
	"testing"

	"github.com/google/uuid"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// Work on a filing waits in its own line until it belongs to a case that is
// open already.
func TestFilingLines(t *testing.T) {
	filing := uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")
	mine, other := CaseIDFor(filing), uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8")
	if mine != CaseIDFor(filing) || mine == CaseIDFor(other) || mine.Version() != 5 {
		t.Error(mine)
	}
	for name, tc := range map[string]struct {
		c    *uuid.UUID
		want string
	}{"no case yet": {nil, filing.String()}, "the case it opens": {&mine, filing.String()}, "a case already open": {&other, other.String()}} {
		t.Run(name, func(t *testing.T) {
			if got := TaskPartition(filing, tc.c); got != tc.want {
				t.Errorf("%s", got)
			}
		})
	}
	if _, why, err := reject("%q is 100%% wrong", "ñ"); why != `"ñ" is 100% wrong` || err != nil {
		t.Errorf("%q %v", why, err)
	}
}
