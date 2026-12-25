package reports

import (
	"slices"
	"time"
)

// Calendar has one cell per practice and court-local window. Cases counts
// distinct cases within that window only, never across several weeks.
type Calendar map[string][]Settings
type Settings struct{ Held, Continued, Vacated, Scheduled, Cases int }

func (s *Settings) add(c Settings) {
	s.Held += c.Held
	s.Continued += c.Continued
	s.Vacated += c.Vacated
	s.Scheduled += c.Scheduled
	s.Cases += c.Cases
}

func (s Settings) outcomes() int { return s.Held + s.Continued + s.Vacated }

func CalendarWindows(id string, now time.Time, zone *time.Location) []Window {
	if id == "hearingOutcomes" {
		months := FlowWindows(now, zone)
		return months[:12]
	}
	local := now.In(zone)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	weeks := make([]Window, 6)
	for i := range weeks {
		weeks[i] = Window{start.AddDate(0, 0, i*7), start.AddDate(0, 0, (i+1)*7)}
	}
	return weeks
}

func hearingTrends(r *run) {
	demand := r.res.ID == "hearingDemand"
	windows := CalendarWindows(r.res.ID, r.o.Now, r.o.Zone)
	groups := Calendar{}
	for p, cells := range r.o.Calendar {
		groups[p] = slices.Clone(cells)
	}
	type caseWeek struct {
		id   string
		week int
	}
	seen := map[caseWeek]bool{}
	for _, h := range r.f.Hearings {
		c, ok := r.cases[h.CaseID]
		if !ok || (h.Status == "scheduled") != demand {
			continue
		}
		for i, w := range windows {
			if !in(h.Start, w.Start, w.End) {
				continue
			}
			if groups[c.Practice] == nil {
				groups[c.Practice] = make([]Settings, len(windows))
			}
			cell := &groups[c.Practice][i]
			switch h.Status {
			case "scheduled":
				cell.Scheduled++
				key := caseWeek{c.ID, i}
				if !seen[key] {
					seen[key] = true
					cell.Cases++
				}
			case "held", "decided":
				cell.Held++
			case "continued":
				cell.Continued++
			case "vacated":
				cell.Vacated++
			}
			break
		}
	}
	practices := orderedPractices(groups)
	totals := make([]Settings, len(windows))
	var all Settings
	for _, p := range practices {
		var sum Settings
		for i, c := range groups[p] {
			totals[i].add(c)
			sum.add(c)
		}
		all.add(sum)
		if demand && sum.Scheduled > 0 {
			r.res.Series["byPractice"] = append(r.res.Series["byPractice"], map[string]any{"label": practiceLabel(p), "value": sum.Scheduled})
		} else if !demand && sum.outcomes() > 0 {
			r.res.Series["byPractice"] = append(r.res.Series["byPractice"], map[string]any{"label": practiceLabel(p), "value": ratio(sum.Held, sum.outcomes())})
		}
	}
	peak := 0
	for i, total := range totals {
		start := windows[i].Start
		if demand {
			peak = max(peak, total.Scheduled)
			r.res.Series["byWeek"] = append(r.res.Series["byWeek"], map[string]any{"label": start.Format(time.DateOnly), "scheduled": total.Scheduled, "cases": total.Cases})
		} else {
			r.res.Series["byMonth"] = append(r.res.Series["byMonth"], map[string]any{"label": start.Format("2006-01"), "held": total.Held, "continued": total.Continued, "vacated": total.Vacated})
		}
	}
	if demand {
		r.res.Stats = map[string]any{"scheduled": all.Scheduled, "firstWeek": totals[0].Scheduled, "peak": peak, "practices": len(r.res.Series["byPractice"])}
	} else {
		r.res.Stats = map[string]any{"hearings": all.outcomes(), "certainty": ratio(all.Held, all.outcomes()), "continued": all.Continued, "vacated": all.Vacated}
	}
	for j := range windows {
		i := j
		if !demand {
			i = len(windows) - 1 - j
		}
		for _, p := range practices {
			if len(groups[p]) == 0 {
				continue
			}
			c := groups[p][i]
			if demand && c.Scheduled > 0 {
				start := windows[i].Start.Format(time.DateOnly)
				r.res.Rows = append(r.res.Rows, map[string]any{"kind": "practiceWeek", "id": start + "/" + p, "startDate": start, "practice": practiceLabel(p), "scheduled": c.Scheduled, "cases": c.Cases})
			} else if !demand && c.outcomes() > 0 {
				month := windows[i].Start.Format("2006-01")
				r.res.Rows = append(r.res.Rows, map[string]any{"kind": "practiceMonth", "id": month + "/" + p, "month": month, "practice": practiceLabel(p), "held": c.Held, "continued": c.Continued, "vacated": c.Vacated, "certainty": ratio(c.Held, c.outcomes())})
			}
		}
	}
}
