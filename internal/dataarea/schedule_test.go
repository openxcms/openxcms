package dataarea

import (
	"testing"
	"time"
)

func TestSchedule(t *testing.T) {
	zone, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		freq, at         string
		weekday, ordinal int
		after, want      string
	}{
		{"monthly", "09:00", 1, 2, "2026-12-23T00:00:00Z", "2027-01-11T17:00:00Z"},
		{"monthly", "09:00", 1, 2, "2027-03-08T17:00:00Z", "2027-04-12T16:00:00Z"},
		{"monthly", "09:00", 1, -1, "2027-03-01T00:00:00Z", "2027-03-29T16:00:00Z"},
		{"monthly", "09:00", 1, 5, "2027-02-01T00:00:00Z", "2027-03-29T16:00:00Z"},
		{"weekly", "02:30", 0, 0, "2027-03-13T00:00:00Z", "2027-03-21T09:30:00Z"},
		{"daily", "01:30", 0, 0, "2027-11-07T08:30:00Z", "2027-11-08T09:30:00Z"},
	} {
		s := Schedule{Frequency: tc.freq, At: tc.at, Weekday: tc.weekday, Ordinal: tc.ordinal}
		after, _ := time.Parse(time.RFC3339, tc.after)
		if !s.valid() || s.next(after, zone).UTC().Format(time.RFC3339) != tc.want {
			t.Errorf("%+v", tc)
		}
	}
	for _, s := range []Schedule{{Frequency: "daily", At: "25:00"}, {Frequency: "weekly", At: "12:00", Weekday: 7}, {Frequency: "monthly", At: "09:00", Ordinal: 6}} {
		if s.valid() {
			t.Errorf("accepted %+v", s)
		}
	}
}
