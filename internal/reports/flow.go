package reports

import (
	"slices"
	"time"
)

// Flow has one row per practice. The first twelve cells are calendar
// months oldest first. The last cell is the rolling clearance window.
type Flow map[string][13]Counts

type Counts struct{ Filed, Disposed int }

type Window struct{ Start, End time.Time }

// FlowWindows gives both engines the same inclusive start and exclusive end,
// including the current instant. Month boundaries use the court calendar.
func FlowWindows(now time.Time, zone *time.Location) [13]Window {
	local := now.In(zone)
	end := now.Add(time.Nanosecond)
	first := time.Date(local.Year(), local.Month()-11, 1, 0, 0, 0, 0, zone)
	var windows [13]Window
	for i := range 12 {
		windows[i] = Window{first.AddDate(0, i, 0), first.AddDate(0, i+1, 0)}
	}
	windows[11].End = end
	windows[12] = Window{local.AddDate(-1, 0, 0), end}
	return windows
}

// caseFlow combines the replica or ClickHouse counts with any additional
// cases supplied by the development server. Never average percentages.
func caseFlow(r *run) {
	windows := FlowWindows(r.o.Now, r.o.Zone)
	flow := Flow{}
	for p, cells := range r.o.Flow {
		flow[p] = cells
	}
	for _, c := range r.f.Cases {
		cells := flow[c.Practice]
		for i, w := range windows {
			if in(c.Filed, w.Start, w.End) {
				cells[i].Filed++
			}
			if disposedIn(c, w.Start, w.End) {
				cells[i].Disposed++
			}
		}
		flow[c.Practice] = cells
	}
	practices := slices.Clone(practiceOrder)
	for p := range flow {
		if !slices.Contains(practices, p) {
			practices = append(practices, p)
		}
	}
	slices.Sort(practices[len(practiceOrder):])
	var totals [13]Counts
	rates := []map[string]any{}
	volumes := []map[string]any{}
	for _, p := range practices {
		for i, cell := range flow[p] {
			totals[i].Filed += cell.Filed
			totals[i].Disposed += cell.Disposed
		}
		if c := flow[p][12]; c.Filed > 0 {
			rates = append(rates, map[string]any{"label": practiceLabel(p), "value": ratio(c.Disposed, c.Filed)})
		}
		if c := flow[p][12]; c.Filed+c.Disposed > 0 {
			volumes = append(volumes, map[string]any{"label": practiceLabel(p), "filed": c.Filed, "disposed": c.Disposed})
		}
	}
	year := totals[12]
	r.res.Stats = map[string]any{"rate": ratio(year.Disposed, year.Filed), "filed": year.Filed, "disposed": year.Disposed, "net": year.Filed - year.Disposed}
	if r.res.ID == "caseFlow" {
		r.res.Series["byPractice"] = volumes
	} else {
		r.res.Series["rateByPractice"] = rates
	}
	for i := range 12 {
		c := totals[i]
		month := windows[i].Start.Format("2006-01")
		r.res.Series["byMonth"] = append(r.res.Series["byMonth"], map[string]any{"label": month, "filed": c.Filed, "disposed": c.Disposed})
	}
	for i := 11; i >= 0; i-- {
		month := windows[i].Start.Format("2006-01")
		if r.res.ID == "clearance" {
			c := totals[i]
			r.res.Rows = append(r.res.Rows, map[string]any{"kind": "month", "id": month, "month": month, "filed": c.Filed, "disposed": c.Disposed, "rate": ratio(c.Disposed, c.Filed)})
			continue
		}
		for _, p := range practices {
			c := flow[p][i]
			if c.Filed+c.Disposed == 0 {
				continue
			}
			r.res.Rows = append(r.res.Rows, map[string]any{"kind": "practiceMonth", "id": month + "/" + p, "month": month, "practice": practiceLabel(p),
				"filed": c.Filed, "disposed": c.Disposed, "net": c.Filed - c.Disposed, "rate": ratio(c.Disposed, c.Filed)})
		}
	}
}
