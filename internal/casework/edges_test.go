package casework

import (
	"testing"

	"github.com/google/uuid"

	"openxcms/internal/intake"
)

func TestRejectFillsItsMessage(t *testing.T) {
	v, msg, err := reject("Case %s has %d open %q items (100%%).", "GC-2026-Ñ", 2, "a%sb")
	if v != nil || err != nil || msg != `Case GC-2026-Ñ has 2 open "a%sb" items (100%).` {
		t.Errorf("%v, %q, %v", v, msg, err)
	}
}

// The case a filing opens has the same ID however often it is worked out.
func TestCaseIDForAFiling(t *testing.T) {
	a, b := uuid.MustParse("00000000-0000-4000-8000-000000000001"), uuid.MustParse("00000000-0000-4000-8000-000000000002")
	if CaseIDFor(a) != CaseIDFor(a) || CaseIDFor(a) == CaseIDFor(b) || CaseIDFor(a) == a || CaseIDFor(a) != intake.CaseIDFor(a) {
		t.Error("the case ID does not follow the filing's")
	}
}
