package dataarea

import "time"

// Schedule uses the court's civil clock. Ordinals are one-based, with -1
// meaning the last matching weekday, even in a five-Monday month.
type Schedule struct {
	Method    string `json:"method"`
	Frequency string `json:"frequency"`
	At        string `json:"at"`
	Weekday   int    `json:"weekday"`
	Ordinal   int    `json:"ordinal"`
}

func (s Schedule) valid() bool {
	clock, err := time.Parse("15:04", s.At)
	if err != nil || clock.Format("15:04") != s.At || s.Weekday < 0 || s.Weekday > 6 {
		return false
	}
	switch s.Frequency {
	case "now", "daily", "weekly":
		return s.Ordinal == 0
	case "monthly":
		return s.Ordinal == -1 || (s.Ordinal >= 1 && s.Ordinal <= 5)
	}
	return false
}

// next returns one occurrence per matching date. A missing local time
// during a spring clock change is skipped. A repeated hour runs once.
func (s Schedule) next(after time.Time, zone *time.Location) time.Time {
	if s.Frequency == "now" {
		return after
	}
	clock, _ := time.Parse("15:04", s.At)
	y, m, d := after.In(zone).Date()
	day := time.Date(y, m, d, 12, 0, 0, 0, zone)
	for ; ; day = day.AddDate(0, 0, 1) {
		if s.Frequency != "daily" && int(day.Weekday()) != s.Weekday {
			continue
		}
		if s.Frequency == "monthly" {
			if s.Ordinal == -1 {
				if day.AddDate(0, 0, 7).Month() == day.Month() {
					continue
				}
			} else if (day.Day()-1)/7+1 != s.Ordinal {
				continue
			}
		}
		candidate := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, zone)
		if candidate.After(after) && candidate.Format("15:04") == s.At {
			return candidate
		}
	}
}
