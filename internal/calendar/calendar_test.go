package calendar

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// example is a fictional court calendar for 2027 and 2028.
func example(t *testing.T, closures ...Closure) *Calendar {
	t.Helper()
	c, err := New(Version{Calendar: "example", Version: 1, TimeZone: "America/Los_Angeles", From: MustDate("2027-01-01"), To: MustDate("2028-01-01"),
		ClosedWeekdays: []string{"Saturday", "Sunday"},
		Holidays: []Holiday{
			{MustDate("2027-01-01"), "New Year's Day", "Fictional Gov. Code § 6700"},
			{MustDate("2027-07-05"), "Independence Day (observed)", "Fictional Gov. Code § 6700"},
			{MustDate("2027-11-25"), "Thanksgiving Day", "Fictional Gov. Code § 6700"},
			{MustDate("2027-11-26"), "Day after Thanksgiving", "Fictional Gov. Code § 6700"},
			{MustDate("2027-12-25"), "Christmas Day", "Fictional Gov. Code § 6700"}, // a Saturday
		},
		Closures: closures},
		Version{Calendar: "example", Version: 2, TimeZone: "America/Los_Angeles", From: MustDate("2028-01-01"),
			ClosedWeekdays: []string{"Saturday", "Sunday"},
			Holidays:       []Holiday{{MustDate("2028-01-17"), "Martin Luther King Jr. Day", "Fictional Gov. Code § 6700"}}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A date nobody could read back is refused, at the last day that has four
// digits for its year and in both directions.
func TestComputeStaysReadable(t *testing.T) {
	from := MustDate("2027-02-01")
	for _, c := range []struct {
		add Offset
		due string // "" is refused
	}{
		{Offset{Years: 7972}, "9999-02-01"},
		{Offset{Years: 7972, Months: 10, Days: 30}, "9999-12-31"},
		{Offset{Years: 7972, Months: 10, Days: 31}, ""},
		{Offset{Years: 7973}, ""},
		{Offset{Years: 7973, Days: -366}, "9999-01-31"}, // 10000 is a leap year, but only its January is crossed
		{Offset{Years: 1<<31 - 1}, ""},
		{Offset{Days: 1<<31 - 1}, ""},
		{Offset{Years: -2026}, "0001-02-01"},
		{Offset{Years: -2027}, ""},
	} {
		r, err := Compute(nil, Request{From: from, Add: c.add, CalendarDays: true})
		if (err != nil) != (c.due == "") || (err == nil && r.Due.String() != c.due) {
			t.Errorf("%+v: %v %v, want %q", c.add, r.Due, err, c.due)
			continue
		}
		if err == nil {
			if back, err := ParseDate(r.Due.String()); err != nil || back != r.Due {
				t.Errorf("%v reads back as %v, %v", r.Due, back, err)
			}
		}
	}
}

func TestCompute(t *testing.T) {
	c := example(t)
	for _, tc := range []struct {
		name, from string
		add        Offset
		roll       Roll
		days       bool
		want       string
	}{
		{"calendar days", "2027-03-01", Offset{Days: 10}, RollNone, false, "2027-03-11"},
		{"calendar days onto a Saturday, no roll", "2027-03-01", Offset{Days: 5}, RollNone, false, "2027-03-06"},
		{"onto a Saturday, rolled forward", "2027-03-01", Offset{Days: 5}, RollNext, false, "2027-03-08"},
		{"onto a Saturday, rolled back", "2027-03-01", Offset{Days: 5}, RollPrevious, false, "2027-03-05"},
		{"court days skip a weekend", "2027-03-05", Offset{CourtDays: 1}, RollNone, false, "2027-03-08"},
		{"court days skip a holiday weekend", "2027-07-02", Offset{CourtDays: 1}, RollNone, false, "2027-07-06"},
		{"court days back", "2027-07-06", Offset{CourtDays: -1}, RollNone, false, "2027-07-02"},
		{"consecutive closed days", "2027-11-24", Offset{CourtDays: 1}, RollNone, false, "2027-11-29"},
		{"rolled over four closed days", "2027-11-24", Offset{Days: 1}, RollNext, false, "2027-11-29"},
		{"month end clamps", "2027-01-31", Offset{Months: 1}, RollNone, false, "2027-02-28"},
		{"leap day clamps", "2028-02-29", Offset{Years: 1}, RollNone, true, "2029-02-28"},
		{"into a leap February", "2028-01-31", Offset{Months: 1}, RollNone, false, "2028-02-29"},
		{"a year, across calendar versions, rolled", "2027-01-15", Offset{Years: 1}, RollNext, false, "2028-01-18"},
		{"the worked example: 12 months, next court day", "2027-03-15", Offset{Months: 12}, RollNext, false, "2028-03-15"},
		{"holiday on a weekend is just closed", "2027-12-24", Offset{Days: 1}, RollNext, false, "2027-12-27"},
		{"calendar days only", "2027-12-24", Offset{Days: 1}, RollNone, true, "2027-12-25"},
		{"years then months then days", "2027-01-31", Offset{Years: 1, Months: 1, Days: 1}, RollNone, false, "2028-03-01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Compute(c, Request{From: MustDate(tc.from), Add: tc.add, Roll: tc.roll, CalendarDays: tc.days, Rule: "test v1"})
			if err != nil {
				t.Fatal(err)
			}
			if res.Due.String() != tc.want || res.Trace.Due != res.Due {
				t.Fatalf("due %s, want %s\ntrace %+v", res.Due, tc.want, res.Trace.Steps)
			}
			if res.Trace.Steps[0].Note != "trigger date" || res.Trace.Steps[len(res.Trace.Steps)-1].Note != "due" || res.Trace.Rule != "test v1" {
				t.Errorf("trace %+v", res.Trace)
			}
			if !tc.days && len(res.Trace.Calendars) == 0 {
				t.Error("trace names no calendar version")
			}
		})
	}
}

// The trace names every day skipped and why.
func TestTraceExplainsSkippedDays(t *testing.T) {
	res, err := Compute(example(t), Request{From: MustDate("2027-11-24"), Add: Offset{CourtDays: 1}})
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, s := range res.Trace.Steps {
		notes = append(notes, s.Date.String()+" "+s.Note)
	}
	got := strings.Join(notes, "\n")
	for _, want := range []string{"2027-11-25 skipped: Thanksgiving Day (Fictional Gov. Code § 6700)", "2027-11-26 skipped: Day after Thanksgiving", "2027-11-27 skipped: Saturday", "2027-11-28 skipped: Sunday", "2027-11-29 due"} {
		if !strings.Contains(got, want) {
			t.Errorf("trace lacks %q:\n%s", want, got)
		}
	}
}

// A closure that starts mid-day closes that day; one after hours does not.
func TestClosures(t *testing.T) {
	la, _ := time.LoadLocation("America/Los_Angeles")
	storm := Closure{From: time.Date(2027, 3, 10, 13, 0, 0, 0, la), To: time.Date(2027, 3, 11, 23, 0, 0, 0, la), Scope: "court", Authority: "Fictional Presiding Judge Order 2027-04"}
	evening := Closure{From: time.Date(2027, 3, 16, 18, 0, 0, 0, la), To: time.Date(2027, 3, 16, 22, 0, 0, 0, la), Scope: "efiling", Authority: "Fictional outage notice 12"}
	c := example(t, storm, evening)
	for d, want := range map[string]bool{"2027-03-09": false, "2027-03-10": true, "2027-03-11": true, "2027-03-12": false, "2027-03-16": false} {
		closed, why, err := c.Closed(MustDate(d))
		if err != nil || closed != want {
			t.Errorf("%s: closed %v (%s) %v", d, closed, why, err)
		}
	}
	res, _ := Compute(c, Request{From: MustDate("2027-03-09"), Add: Offset{Days: 1}, Roll: RollNext})
	if res.Due.String() != "2027-03-12" {
		t.Errorf("due %s", res.Due)
	}
	// The closure moves an existing deadline; the change is listed, not applied.
	req := map[string]Request{"d1": {From: MustDate("2027-03-09"), Add: Offset{Days: 1}, Roll: RollNext}, "d2": {From: MustDate("2027-03-01"), Add: Offset{Days: 2}}}
	before := example(t)
	prev := map[string]Result{}
	for k, r := range req {
		prev[k], _ = Compute(before, r)
	}
	changes, err := Recalculate(c, req, prev)
	if err != nil || len(changes) != 1 || changes[0].Key != "d1" || changes[0].Old.Due.String() != "2027-03-10" || changes[0].New.Due.String() != "2027-03-12" {
		t.Errorf("recalculation %+v %v", changes, err)
	}
}

// Due at a time of day, across daylight-saving changes.
func TestInstantsAcrossDaylightSaving(t *testing.T) {
	c := example(t)
	spring, _ := c.Instant(MustDate("2027-03-14"), 2, 30) // 02:30 does not exist that day
	if spring.Hour() != 3 || spring.Format("-07:00") != "-07:00" {
		t.Errorf("spring forward: %s", spring)
	}
	before, _ := c.Instant(MustDate("2027-03-13"), 17, 0)
	after, _ := c.Instant(MustDate("2027-03-15"), 17, 0)
	if after.Sub(before) != 47*time.Hour {
		t.Errorf("two days across spring forward: %s", after.Sub(before))
	}
	if today, _ := c.Today(time.Date(2027, 3, 15, 6, 30, 0, 0, time.UTC)); today.String() != "2027-03-14" {
		t.Errorf("today in the court's zone: %s", today)
	}
}

func TestCourtDaysBetween(t *testing.T) {
	c := example(t)
	if n, _ := c.CourtDays(MustDate("2027-11-24"), MustDate("2027-12-01")); n != 3 {
		t.Errorf("court days %d, want 3", n)
	}
	if n, _ := c.CourtDays(MustDate("2027-12-01"), MustDate("2027-11-24")); n != -3 {
		t.Errorf("court days back %d", n)
	}
}

func TestBadCalendars(t *testing.T) {
	for name, v := range map[string][]Version{
		"no zone":                   {{Calendar: "x", Version: 1, From: MustDate("2027-01-01")}},
		"bad weekday":               {{Calendar: "x", Version: 1, TimeZone: "UTC", From: MustDate("2027-01-01"), ClosedWeekdays: []string{"Caturday"}}},
		"holiday without authority": {{Calendar: "x", Version: 1, TimeZone: "UTC", From: MustDate("2027-01-01"), Holidays: []Holiday{{MustDate("2027-01-01"), "x", ""}}}},
		"overlap":                   {{Calendar: "x", Version: 1, TimeZone: "UTC", From: MustDate("2027-01-01")}, {Calendar: "x", Version: 2, TimeZone: "UTC", From: MustDate("2027-06-01")}},
		"always closed":             {{Calendar: "x", Version: 1, TimeZone: "UTC", From: MustDate("2027-01-01"), ClosedWeekdays: []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}}},
	} {
		if _, err := New(v...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Compute(example(t), Request{From: MustDate("2026-12-30"), Add: Offset{CourtDays: 1}}); err == nil {
		t.Error("a date before every version was accepted")
	}
}

// Properties: rolling forward never lands on a closed day, and adding more
// court days never gives an earlier date.
func TestProperties(t *testing.T) {
	c := example(t)
	r := rand.New(rand.NewPCG(1, 2))
	start := MustDate("2027-01-01")
	for range 2000 {
		from := start.AddDays(r.IntN(330))
		res, err := Compute(c, Request{From: from, Add: Offset{Days: r.IntN(30)}, Roll: RollNext})
		if err != nil {
			t.Fatal(err)
		}
		if open, _ := c.IsCourtDay(res.Due); !open {
			t.Fatalf("rolled onto a closed day: %s", res.Due)
		}
		n := r.IntN(20)
		a, _ := Compute(c, Request{From: from, Add: Offset{CourtDays: n}})
		b, _ := Compute(c, Request{From: from, Add: Offset{CourtDays: n + 1}})
		if !b.Due.After(a.Due) {
			t.Fatalf("%s + %d court days = %s, + %d = %s", from, n, a.Due, n+1, b.Due)
		}
	}
}

func TestLoadExampleCalendar(t *testing.T) {
	c, err := Load("../../definitions/calendars/example.calendar.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if closed, why, _ := c.Closed(MustDate("2027-11-25")); !closed || !strings.Contains(why, "Thanksgiving") {
		t.Errorf("Thanksgiving: %v %s", closed, why)
	}
	if v, _ := c.At(MustDate("2028-06-01")); v.Version != 2 {
		t.Errorf("version %d", v.Version)
	}
}
