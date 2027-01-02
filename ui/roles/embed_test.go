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

func TestAllowsField(t *testing.T) {
	for _, c := range []struct {
		role, object, field string
		want                bool
	}{
		{"clerk", "payment", "", true}, {"examiner", "payment", "", false},
		{"clerk", "party", "address", true}, {"judge", "party", "address", false}, {"judge", "party", "name", true},
		{"observer", "court_case", "", false}, {"unknown", "court_case", "", false}, {"clerk", "unknown", "", false},
	} {
		if got := AllowsField([]string{c.role}, c.object, c.field); got != c.want {
			t.Errorf("%v: %v", c, got)
		}
	}
}

func TestLabelsForView(t *testing.T) {
	got := LabelsForView("users")
	if len(got) != 1 || got[SystemAdmin] != "System Admin" {
		t.Errorf("%v", got)
	}
	if got := LabelsForView("attic"); got == nil || len(got) != 0 {
		t.Errorf("%v", got)
	}
}
