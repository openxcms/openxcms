package calendar

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

// Holiday is a day the court is closed, with its authority.
type Holiday struct {
	Date      Date   `yaml:"date" json:"date"`
	Name      string `yaml:"name" json:"name"`
	Authority string `yaml:"authority" json:"authority"`
}

// Closure is an unplanned closure (weather, emergency, outage), recorded by
// an audited event. A day is not a court day if a closure covers any part
// of its business hours.
type Closure struct {
	From      time.Time `yaml:"from" json:"from"`
	To        time.Time `yaml:"to" json:"to"`
	Scope     string    `yaml:"scope" json:"scope"` // court, a location, or a filing channel
	Authority string    `yaml:"authority" json:"authority"`
}

// Version is one version of a court calendar, effective for an interval.
type Version struct {
	Calendar string `yaml:"calendar" json:"calendar"`
	Version  int    `yaml:"version" json:"version"`
	TimeZone string `yaml:"timeZone" json:"timeZone"`
	// Effective from this date, until the day before To (open if zero).
	From Date `yaml:"from" json:"from"`
	To   Date `yaml:"to,omitempty" json:"to,omitempty"`
	// ClosedWeekdays, such as Saturday and Sunday.
	ClosedWeekdays []string  `yaml:"closedWeekdays" json:"closedWeekdays"`
	Holidays       []Holiday `yaml:"holidays" json:"holidays"`
	Closures       []Closure `yaml:"closures,omitempty" json:"closures,omitempty"`
	// Business hours, for closures and for obligations due at a time.
	Opens  string `yaml:"opens,omitempty" json:"opens,omitempty"`   // default 08:00
	Closes string `yaml:"closes,omitempty" json:"closes,omitempty"` // default 17:00

	loc     *time.Location
	closed  map[time.Weekday]bool
	holiday map[Date]Holiday
}

// Calendar is a court calendar: its versions, in effective order.
type Calendar struct {
	versions []*Version
}

var weekdays = map[string]time.Weekday{"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday,
	"wednesday": time.Wednesday, "thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday}

// New checks the versions of one calendar and orders them. Versions must
// not overlap, and each must name a real time zone.
func New(versions ...Version) (*Calendar, error) {
	if len(versions) == 0 {
		return nil, errors.New("calendar: no versions")
	}
	c := &Calendar{}
	for i := range versions {
		v := versions[i]
		if v.Calendar == "" || v.Calendar != versions[0].Calendar {
			return nil, errors.New("calendar: versions of different calendars")
		}
		loc, err := time.LoadLocation(v.TimeZone)
		if err != nil || v.TimeZone == "" || v.TimeZone == "Local" {
			return nil, fmt.Errorf("calendar: %s v%d: time zone %q", v.Calendar, v.Version, v.TimeZone)
		}
		v.loc, v.closed, v.holiday = loc, map[time.Weekday]bool{}, map[Date]Holiday{}
		for _, w := range v.ClosedWeekdays {
			wd, ok := weekdays[strings.ToLower(w)]
			if !ok {
				return nil, fmt.Errorf("calendar: %s v%d: weekday %q", v.Calendar, v.Version, w)
			}
			v.closed[wd] = true
		}
		if len(v.closed) == 7 {
			return nil, fmt.Errorf("calendar: %s v%d: closed every day", v.Calendar, v.Version)
		}
		for _, h := range v.Holidays {
			if h.Name == "" || h.Authority == "" {
				return nil, fmt.Errorf("calendar: %s v%d: holiday %s needs a name and an authority", v.Calendar, v.Version, h.Date)
			}
			v.holiday[h.Date] = h
		}
		for _, cl := range v.Closures {
			if !cl.To.After(cl.From) || cl.Authority == "" {
				return nil, fmt.Errorf("calendar: %s v%d: a closure needs an interval and an authority", v.Calendar, v.Version)
			}
		}
		if _, _, err := v.hours(v.From); err != nil {
			return nil, err
		}
		if !v.To.IsZero() && !v.From.Before(v.To) {
			return nil, fmt.Errorf("calendar: %s v%d: empty interval", v.Calendar, v.Version)
		}
		c.versions = append(c.versions, &v)
	}
	sort.Slice(c.versions, func(i, j int) bool { return c.versions[i].From.Before(c.versions[j].From) })
	for i := 1; i < len(c.versions); i++ {
		prev := c.versions[i-1]
		if prev.To.IsZero() || prev.To.After(c.versions[i].From) {
			return nil, fmt.Errorf("calendar: %s v%d and v%d overlap", prev.Calendar, prev.Version, c.versions[i].Version)
		}
	}
	return c, nil
}

// MustNew is New for tests and examples.
func MustNew(versions ...Version) *Calendar {
	c, err := New(versions...)
	if err != nil {
		panic(err)
	}
	return c
}

// ErrNoVersion: no calendar version covers a date the calculation reached.
var ErrNoVersion = errors.New("calendar: no calendar version covers the date")

// At returns the version effective on d.
func (c *Calendar) At(d Date) (*Version, error) {
	for _, v := range c.versions {
		if !d.Before(v.From) && (v.To.IsZero() || d.Before(v.To)) {
			return v, nil
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrNoVersion, d)
}

// Location is the court's time zone on d.
func (c *Calendar) Location(d Date) (*time.Location, error) {
	v, err := c.At(d)
	if err != nil {
		return nil, err
	}
	return v.loc, nil
}

func clock(s, def string) (int, int, error) {
	if s == "" {
		s = def
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0, fmt.Errorf("calendar: time %q (HH:MM)", s)
	}
	return t.Hour(), t.Minute(), nil
}

// hours are d's business hours as instants in the court's zone.
func (v *Version) hours(d Date) (time.Time, time.Time, error) {
	oh, om, err := clock(v.Opens, "08:00")
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	ch, cm, err := clock(v.Closes, "17:00")
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	loc := v.loc
	if loc == nil {
		loc = time.UTC
	}
	open := time.Date(d.Year, d.Month, d.Day, oh, om, 0, 0, loc)
	close := time.Date(d.Year, d.Month, d.Day, ch, cm, 0, 0, loc)
	if !close.After(open) {
		return time.Time{}, time.Time{}, fmt.Errorf("calendar: %s v%d: closes before it opens", v.Calendar, v.Version)
	}
	return open, close, nil
}

// Closed says whether d is not a court day, and why.
func (c *Calendar) Closed(d Date) (bool, string, error) {
	v, err := c.At(d)
	if err != nil {
		return false, "", err
	}
	if v.closed[d.Weekday()] {
		return true, d.Weekday().String(), nil
	}
	if h, ok := v.holiday[d]; ok {
		return true, h.Name + " (" + h.Authority + ")", nil
	}
	open, close, _ := v.hours(d)
	for _, cl := range v.Closures {
		if cl.From.Before(close) && cl.To.After(open) {
			return true, "closure: " + cl.Authority, nil
		}
	}
	return false, "", nil
}

// IsCourtDay says whether the court is open on d.
func (c *Calendar) IsCourtDay(d Date) (bool, error) {
	closed, _, err := c.Closed(d)
	return !closed, err
}

// CourtDays counts the court days after from, up to and including to; it
// is negative when to is before from.
func (c *Calendar) CourtDays(from, to Date) (int, error) {
	sign, a, b := 1, from, to
	if to.Before(from) {
		sign, a, b = -1, to, from
	}
	n := 0
	for d := a.AddDays(1); !d.After(b); d = d.AddDays(1) {
		open, err := c.IsCourtDay(d)
		if err != nil {
			return 0, err
		}
		if open {
			n++
		}
	}
	return sign * n, nil
}

// Instant is the time of day hh:mm on d in the court's zone, for an
// obligation due at a time, such as an e-filing cutoff. A time that a
// daylight-saving change skips moves forward by the gap (02:30 on a
// spring-forward night is 03:30), so a deadline is never earlier than its
// wall-clock time.
func (c *Calendar) Instant(d Date, hh, mm int) (time.Time, error) {
	v, err := c.At(d)
	if err != nil {
		return time.Time{}, err
	}
	t := time.Date(d.Year, d.Month, d.Day, hh, mm, 0, 0, v.loc)
	if t.Hour() != hh || t.Minute() != mm {
		// In the gap: read the wall-clock time with the offset in force
		// before the change, which lands after it.
		_, before := t.Add(-6 * time.Hour).Zone()
		t = time.Date(d.Year, d.Month, d.Day, hh, mm, 0, 0, time.UTC).Add(-time.Duration(before) * time.Second).In(v.loc)
	}
	return t, nil
}

// versionsUsed names the versions a trace touched, in order.
func versionsUsed(c *Calendar, days ...Date) []string {
	var out []string
	for _, d := range days {
		if v, err := c.At(d); err == nil {
			id := fmt.Sprintf("%s v%d", v.Calendar, v.Version)
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}
