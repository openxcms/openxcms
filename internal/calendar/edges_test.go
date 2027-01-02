package calendar

import (
	"strings"
	"testing"
	"time"
)

// A calendar with no court days at all is reported, never searched forever.
func TestNoCourtDays(t *testing.T) {
	from, err := ParseDate("2026-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(Version{Calendar: "never", Version: 1, TimeZone: "UTC", From: from,
		ClosedWeekdays: strings.Fields("sunday monday tuesday wednesday thursday friday saturday")}); err == nil {
		t.Error("a calendar closed all week was accepted")
	}
	c, err := New(Version{Calendar: "never", Version: 1, TimeZone: "UTC", From: from,
		Closures: []Closure{{From: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2090, 1, 1, 0, 0, 0, 0, time.UTC), Scope: "court", Authority: "Fictional order"}}})
	if err != nil {
		t.Fatal(err)
	}
	start, _ := ParseDate("2028-06-15")
	for want, r := range map[string]Request{
		"no court days found":     {From: start, Add: Offset{CourtDays: 3}},
		"no court day to roll to": {From: start, Add: Offset{Days: 1}, Roll: RollNext},
	} {
		if _, err := Compute(c, r); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

func TestOffsetIsZero(t *testing.T) {
	if !(Offset{}).IsZero() || (Offset{CourtDays: -1}).IsZero() || (Offset{Years: 1, Months: -12}).IsZero() {
		t.Error("only an offset with no parts is zero")
	}
}
