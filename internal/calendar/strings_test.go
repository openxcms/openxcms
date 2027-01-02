package calendar

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDateText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		ok       bool
	}{
		{"a leap day in a century that has one", "2000-02-29", true},
		{"a leap day in a century that has none", "1900-02-29", false},
		{"day zero", "2027-01-00", false},
		{"a year of five digits", "12027-01-01", false},
		{"slashes", "2027/01/01", false},
		{"a space after it", "2027-01-01 ", false},
		{"dashes of another kind", "2027–01–01", false},
		{"digits of another script", "２０２７-01-01", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := ParseDate(tc.in)
			if (err == nil) != tc.ok || (err == nil && d.String() != tc.in) || (err != nil && !strings.Contains(err.Error(), "YYYY-MM-DD")) {
				t.Errorf("%v %v", d, err)
			}
		})
	}
	t.Run("a date in JSON and back", func(t *testing.T) {
		var got map[string]Date
		if err := json.Unmarshal([]byte(`{"on":"0999-12-31"}`), &got); err != nil {
			t.Fatal(err)
		}
		if b, err := json.Marshal(got); err != nil || string(b) != `{"on":"0999-12-31"}` {
			t.Errorf("%s %v", b, err)
		}
		if err := json.Unmarshal([]byte(`{"on":"31-12-1999"}`), &got); err == nil {
			t.Error("a European date was read")
		}
	})
	t.Run("days are counted, not hours", func(t *testing.T) {
		if n := MustDate("2027-03-13").DaysUntil(MustDate("2027-03-15")); n != 2 { // 47 hours in California
			t.Error(n)
		}
		if n := MustDate("2028-03-01").DaysUntil(MustDate("2028-02-28")); n != -2 {
			t.Error(n)
		}
	})
	t.Run("a wrong date in the code stops the program", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("it went on")
			}
		}()
		MustDate("2027-02-30")
	})
}

func TestOpeningHoursText(t *testing.T) {
	for _, tc := range []struct {
		name, opens, closes, want string // empty when refused
	}{
		{"nothing said", "", "", "08:00-17:00"},
		{"a time without its zero is read", "7:30", "16:00", "07:30-16:00"},
		{"closing before opening", "17:00", "08:00", ""},
		{"no time between", "09:00", "09:00", ""},
		{"midnight as 24:00", "08:00", "24:00", ""},
		{"an afternoon in words", "8 am", "17:00", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			open, end, err := (&Version{Opens: tc.opens, Closes: tc.closes}).hours(MustDate("2027-03-01"))
			got := ""
			if err == nil {
				got = open.Format("15:04") + "-" + end.Format("15:04")
				if open.Location() != time.UTC {
					t.Error(open.Location())
				}
			}
			if got != tc.want {
				t.Errorf("%q %v", got, err)
			}
		})
	}
}

func TestCalendarsThatCannotBe(t *testing.T) {
	day := MustDate
	ok := Version{Calendar: "c", Version: 1, TimeZone: "America/Los_Angeles", From: day("2027-01-01")}
	with := func(e func(*Version)) Version { v := ok; e(&v); return v }
	for name, list := range map[string][]Version{
		"no versions":                 nil,
		"a calendar without a name":   {with(func(v *Version) { v.Calendar = "" })},
		"two calendars":               {ok, with(func(v *Version) { v.Calendar = "d" })},
		"a closure of no time":        {with(func(v *Version) { v.Closures = []Closure{{Authority: "x"}} })},
		"hours in words":              {with(func(v *Version) { v.Opens = "morning" })},
		"an end before its start":     {with(func(v *Version) { v.To = v.From })},
		"a zone that is an offset":    {with(func(v *Version) { v.TimeZone = "UTC-8" })},
		"a weekday in another tongue": {with(func(v *Version) { v.ClosedWeekdays = []string{"domingo"} })},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(list...); err == nil {
				t.Error("accepted")
			}
		})
	}
	c, err := New(ok)
	if err != nil {
		t.Fatal(err)
	}
	early := day("2026-12-31")
	for name, req := range map[string]Request{
		"a roll in other words":      {From: ok.From, Roll: "sideways"},
		"calendar days that roll":    {From: ok.From, CalendarDays: true, Roll: RollNext},
		"a roll out of the calendar": {From: early, Roll: RollNext},
	} {
		t.Run(name, func(t *testing.T) {
			if r, err := Compute(c, req); err == nil {
				t.Errorf("%+v", r)
			}
			if _, err := Recalculate(c, map[string]Request{"k": req}, nil); err == nil || !strings.HasPrefix(err.Error(), "k: ") {
				t.Errorf("%v", err)
			}
		})
	}
	t.Run("days before the calendar began", func(t *testing.T) {
		_, a := c.Location(early)
		_, b := c.Instant(early, 9, 0)
		_, d := c.CourtDays(day("2026-12-01"), early)
		_, e := c.Today(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
		if a == nil || b == nil || d == nil || e == nil {
			t.Error(a, b, d, e)
		}
	})
	t.Run("changes come in the order of their names", func(t *testing.T) {
		got, err := Recalculate(c, map[string]Request{"b": {From: ok.From}, "a": {From: ok.From}, "c": {From: ok.From}}, nil)
		if err != nil || len(got) != 3 || got[0].Key+got[1].Key+got[2].Key != "abc" {
			t.Errorf("%v %v", got, err)
		}
	})
}
