package casework

import (
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// Calendar codes name files; nothing outside the directory is reachable.
func TestCalendarDir(t *testing.T) {
	cals := CalendarDir("../../definitions/calendars")
	if c, err := cals("example"); err != nil || c == nil {
		t.Fatalf("example: %v", err)
	}
	a, _ := cals("example")
	b, _ := cals("example")
	if a != b {
		t.Error("loaded twice")
	}
	for _, bad := range []string{"../example", "Example", "", "example.calendar", "missing"} {
		if _, err := cals(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestHandlersRegistered(t *testing.T) {
	hs := Handlers(Config{})
	for _, k := range []string{"caseType.publish", "case.open", "case.event"} {
		if hs[k] == nil {
			t.Errorf("no handler for %s", k)
		}
	}
}
