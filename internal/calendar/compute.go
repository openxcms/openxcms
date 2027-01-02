package calendar

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// Offset is what a rule adds to its trigger date. Years, then months, then
// calendar days, then court days are applied, in that order.
type Offset struct {
	Years     int `yaml:"years,omitempty" json:"years,omitempty"`
	Months    int `yaml:"months,omitempty" json:"months,omitempty"`
	Days      int `yaml:"days,omitempty" json:"days,omitempty"`
	CourtDays int `yaml:"courtDays,omitempty" json:"courtDays,omitempty"`
}

func (o Offset) IsZero() bool { return o == Offset{} }

// Roll says what happens when the date lands on a day the court is closed.
type Roll string

const (
	RollNone     Roll = "none"
	RollNext     Roll = "next_court_day"
	RollPrevious Roll = "previous_court_day"
)

// Request is one calculation.
type Request struct {
	From Date
	Add  Offset
	Roll Roll
	// CalendarDays ignores the court calendar entirely: no court days, no
	// rolling ("calendar: calendar_days" in a rule).
	CalendarDays bool
	// Rule names the rule and its version, for the trace.
	Rule string
}

// Step is one line of a trace.
type Step struct {
	Date Date   `json:"date"`
	Note string `json:"note"`
}

// Trace explains a result: its inputs, the calendar versions used, and
// every step and skipped day. It is stored with the deadline.
type Trace struct {
	Rule      string   `json:"rule,omitempty"`
	From      Date     `json:"from"`
	Add       Offset   `json:"add"`
	Roll      Roll     `json:"roll"`
	Calendars []string `json:"calendars"`
	Steps     []Step   `json:"steps"`
	Due       Date     `json:"due"`
}

// Result is a due date and its trace.
type Result struct {
	Due   Date
	Trace Trace
}

// maxScan bounds a search for a court day, so a misconfigured calendar
// fails instead of looping.
const maxScan = 370

// Compute calculates a due date.
func Compute(c *Calendar, r Request) (Result, error) {
	if r.Roll == "" {
		r.Roll = RollNone
	}
	if r.Roll != RollNone && r.Roll != RollNext && r.Roll != RollPrevious {
		return Result{}, fmt.Errorf("calendar: roll %q", r.Roll)
	}
	if r.CalendarDays && (r.Add.CourtDays != 0 || r.Roll != RollNone) {
		return Result{}, errors.New("calendar: court days and rolling need the court calendar")
	}
	tr := Trace{Rule: r.Rule, From: r.From, Add: r.Add, Roll: r.Roll}
	step := func(d Date, format string, args ...any) {
		tr.Steps = append(tr.Steps, Step{d, fmt.Sprintf(format, args...)})
	}
	d := r.From
	step(d, "trigger date")
	if r.Add.Years != 0 {
		d = d.AddYears(r.Add.Years)
		step(d, "%+d years", r.Add.Years)
	}
	if r.Add.Months != 0 {
		d = d.AddMonths(r.Add.Months)
		step(d, "%+d months", r.Add.Months)
	}
	if r.Add.Days != 0 {
		d = d.AddDays(r.Add.Days)
		step(d, "%+d calendar days", r.Add.Days)
	}
	if !d.Writable() {
		return Result{}, errors.New("calendar: the due date is beyond the year 9999")
	}
	touched := []Date{r.From, d}
	if n := r.Add.CourtDays; n != 0 {
		dir := 1
		if n < 0 {
			dir, n = -1, -n
		}
		for counted, scanned := 0, 0; counted < n; scanned++ {
			if scanned > maxScan*max(1, n) {
				return Result{}, errors.New("calendar: no court days found")
			}
			d = d.AddDays(dir)
			closed, why, err := c.Closed(d)
			if err != nil {
				return Result{}, err
			}
			if closed {
				step(d, "skipped: %s", why)
				continue
			}
			counted++
		}
		step(d, "%+d court days", r.Add.CourtDays)
		touched = append(touched, d)
	}
	if r.Roll != RollNone {
		dir := 1
		if r.Roll == RollPrevious {
			dir = -1
		}
		for i := 0; ; i++ {
			if i > maxScan {
				return Result{}, errors.New("calendar: no court day to roll to")
			}
			closed, why, err := c.Closed(d)
			if err != nil {
				return Result{}, err
			}
			if !closed {
				break
			}
			step(d, "closed: %s; rolled %s", why, map[int]string{1: "forward", -1: "back"}[dir])
			d = d.AddDays(dir)
		}
		touched = append(touched, d)
	}
	step(d, "due")
	tr.Due = d
	if !r.CalendarDays {
		tr.Calendars = versionsUsed(c, touched...)
	}
	return Result{Due: d, Trace: tr}, nil
}

// Recalculation is one deadline whose due date a calendar change moves.
type Recalculation struct {
	Key      string // the caller's ID for the deadline
	Old, New Result
}

// Recalculate recomputes deadlines against a changed calendar, such as one
// with a new closure, and lists those whose due date changes. It never
// rewrites anything: the caller records each change with its cause.
func Recalculate(c *Calendar, deadlines map[string]Request, previous map[string]Result) ([]Recalculation, error) {
	var out []Recalculation
	for key, req := range deadlines {
		res, err := Compute(c, req)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		if old, ok := previous[key]; !ok || old.Due != res.Due {
			out = append(out, Recalculation{Key: key, Old: previous[key], New: res})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// Today is today's date in the court's zone at instant now.
func (c *Calendar) Today(now time.Time) (Date, error) {
	// The zone is the one effective on the UTC date; versions change zone
	// only at midnight boundaries in practice.
	loc, err := c.Location(DateOf(now.UTC()))
	if err != nil {
		return Date{}, err
	}
	return In(now, loc), nil
}
