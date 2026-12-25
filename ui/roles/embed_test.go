package roles

import (
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestReportsView(t *testing.T) {
	for _, role := range []string{"clerk", "examiner", "judge", "court_investigator", "courtroom_clerk"} {
		if !AllowsView([]string{"observer", role}, "reports") {
			t.Errorf("missing reports grant for %s", role)
		}
	}
	for _, names := range [][]string{nil, {"unknown"}, {"observer", "fiscal_clerk", "hearing_coordinator"}} {
		if AllowsView(names, "reports") {
			t.Errorf("unexpected reports grant for %v", names)
		}
	}
}
