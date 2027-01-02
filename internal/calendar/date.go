// Package calendar computes court deadlines (docs/calendars-and-deadlines.md).
// It has no database access: a calculation takes its trigger date, offset,
// roll rule, and calendar versions, and returns the due date with a trace
// of every step and every day skipped, so any result can be explained and
// recomputed.
package calendar

import (
	"fmt"
	"time"
)

// Date is a civil date with no time zone: a date-only legal obligation.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// ParseDate reads YYYY-MM-DD.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, fmt.Errorf("calendar: %q is not a date (YYYY-MM-DD)", s)
	}
	return DateOf(t), nil
}

// MustDate is ParseDate for constants in tests and examples.
func MustDate(s string) Date {
	d, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

// DateOf is the date of t in t's own location.
func DateOf(t time.Time) Date { return Date{t.Year(), t.Month(), t.Day()} }

// In is the date of instant t in loc, such as today in the court's zone.
func In(t time.Time, loc *time.Location) Date { return DateOf(t.In(loc)) }

func (d Date) t() time.Time { return time.Date(d.Year, d.Month, d.Day, 12, 0, 0, 0, time.UTC) }

func (d Date) String() string { return d.t().Format(time.DateOnly) }

// Writable reports whether the date has a four-digit year. A later one could
// be written but never read back.
func (d Date) Writable() bool { return d.Year >= 1 && d.Year <= 9999 }

func (d Date) IsZero() bool { return d == Date{} }

// MarshalText and UnmarshalText let a Date be a JSON or YAML string.
func (d Date) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Date) UnmarshalText(b []byte) error {
	v, err := ParseDate(string(b))
	if err == nil {
		*d = v
	}
	return err
}

func (d Date) Weekday() time.Weekday { return d.t().Weekday() }

// AddDays moves by calendar days.
func (d Date) AddDays(n int) Date { return DateOf(d.t().AddDate(0, 0, n)) }

// AddMonths moves by months, clamping to the last day of a shorter month:
// January 31 plus one month is February 28, or 29 in a leap year.
func (d Date) AddMonths(n int) Date {
	first := time.Date(d.Year, d.Month, 1, 12, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	last := daysIn(first.Year(), first.Month())
	return Date{first.Year(), first.Month(), min(d.Day, last)}
}

// AddYears moves by years, clamping February 29 to February 28.
func (d Date) AddYears(n int) Date { return d.AddMonths(12 * n) }

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 12, 0, 0, 0, time.UTC).Day() }

// Compare is -1, 0, or +1 as d is before, equal to, or after e.
func (d Date) Compare(e Date) int { return d.t().Compare(e.t()) }

func (d Date) Before(e Date) bool { return d.Compare(e) < 0 }
func (d Date) After(e Date) bool  { return d.Compare(e) > 0 }

// DaysUntil is the number of calendar days from d to e.
func (d Date) DaysUntil(e Date) int { return int(e.t().Sub(d.t()).Hours() / 24) }
