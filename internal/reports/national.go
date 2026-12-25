package reports

import (
	"cmp"
	"slices"

	"openxcms/internal/calendar"
)

// Transition contains only classification evidence, never the event payload.
type Transition struct {
	Event string `json:"event"`
	State string `json:"state"`
	Date  string `json:"date"`
}

type Deadline struct {
	ID   string `json:"id"`
	Rule string `json:"rule"`
	Due  string `json:"due"`
	Met  bool   `json:"met,omitempty"`
}

type Review struct {
	ID       string `json:"id"`
	Packet   string `json:"packet"`
	Stage    string `json:"stage"`
	Received string `json:"received"`
	Owner    string `json:"owner,omitempty"`
	Filed    string `json:"filed,omitempty"` // accepted only, under the court's date rule
}

func (r *run) today(c Case) string {
	if c.Today != "" {
		return c.Today
	}
	return r.localDate(r.o.Now)
}

// Keep the first petition decision even if a later order replaces the
// fiduciary. Only transitions into a new statistical status change its date.
func (m *Mapping) dates(c Case, t classification, status string) (changed, decision, closed string, history []map[string]string) {
	var last string
	for _, e := range c.Transitions {
		if t.Decision != "" && e.Event == t.Decision && decision == "" {
			decision = e.Date
		}
		s := m.states[t.States][e.State]
		if s != last {
			changed = e.Date
			last = s
			if s != "" {
				history = append(history, map[string]string{"4.1": e.Date, "4.2": statuses[s]})
			}
		}
	}
	if last != status || status == "" {
		changed = ""
	}
	if status == "closed" {
		closed = changed
	}
	return
}

// NODS item numbers are stable through translation. Omit unsupported items.
// A deadline and an accepted filing are separate observations: matching
// them by case alone would claim compliance for the wrong period.
func (m *Mapping) observations(c Case) []map[string]string {
	var facts []map[string]string
	for _, d := range c.Duties {
		if v, ok := m.duties[d.Rule]; ok && c.Practice == v.Practice {
			facts = append(facts, map[string]string{v.Due: d.Due})
		}
	}
	for _, f := range c.Reviews {
		if v, ok := m.packets[f.Packet]; ok && c.Practice == v.Practice && f.Filed != "" {
			facts = append(facts, map[string]string{v.Filed: f.Filed})
		}
	}
	return facts
}

func (r *run) orderedCases() []Case {
	out := make([]Case, 0, len(r.cases))
	for _, c := range r.cases {
		if r.filed(c) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Case) int {
		return cmp.Or(a.Filed.Compare(b.Filed), cmp.Compare(a.ID, b.ID))
	})
	r.res.MappingVersion = r.o.Mapping.version
	return out
}

// nationalCases gives each local case a single classification in each
// standard. These are point-in-time counts, not period flow statistics.
func nationalCases(r *run) {
	m := r.o.Mapping
	hearings := map[string][]map[string]string{}
	if r.res.ID == "nodsCases" {
		for _, h := range r.f.Hearings {
			day := h.LocalDate
			if day == "" {
				day = r.localDate(h.Start)
			}
			item := map[string]string{"7.1": day}
			switch h.Status {
			case "held", "decided":
				item["7.5"] = "Held"
			case "continued":
				item["7.5"] = "Continued"
			case "vacated":
				item["7.5"] = "Cancelled"
			}
			hearings[h.CaseID] = append(hearings[h.CaseID], item)
		}
	}
	types, states := newCounter(), newCounter()
	pending, review, closed, unmapped := 0, 0, 0, 0
	cases := r.orderedCases()
	r.res.Total = len(cases)
	for i, c := range cases {
		t, status := m.classify(c)
		switch status {
		case "pending":
			pending++
		case "review":
			review++
		case "closed":
			closed++
		case "":
			unmapped++
		}
		label := statuses[status]
		if status != "" {
			states.add(label)
		}
		group := t.CSP
		if r.res.ID == "nodsCases" {
			group = t.Category
		}
		if group != "" {
			types.add(group)
		}
		if i >= r.o.Limit {
			continue
		}
		changed, decided, ended, history := m.dates(c, t, status)
		filed := c.FiledOn
		if filed == "" {
			filed = r.localDate(c.Filed)
		}
		row := map[string]any{"kind": "case", "id": c.ID, "caseId": c.ID, "caseNumber": c.Number, "court": c.Court,
			"localType": c.Type, "localStatus": c.Status, "filed": filed, "status": label, "statusDate": changed,
			"decisionDate": decided, "closedDate": ended}
		if r.res.ID == "nodsCases" {
			row["category"], row["element"], row["caseType"] = t.Category, t.Element, t.Type
			row["confidential"] = c.Confidential
			items := map[string]string{"1.1": c.Number, "1.3": c.Court, "1.4": t.Category, "1.13": label, "1.17": filed, "1.21": decided, "1.22": ended, "1.24": "No"}
			if c.Confidential {
				items["1.24"] = "Yes"
			}
			if t.Element != "" {
				items[t.Element] = t.Type
			}
			for k, v := range items {
				if v == "" {
					delete(items, k)
				}
			}
			row["elements"] = items
			if len(hearings[c.ID]) > 0 {
				row["hearings"] = hearings[c.ID]
			}
			if len(history) > 0 {
				row["statusHistory"] = history
			}
			if t.Code != "" {
				if observations := m.observations(c); len(observations) > 0 {
					row["monitoring"] = observations
				}
			}
		} else {
			row["caseType"] = t.CSP
		}
		r.res.Rows = append(r.res.Rows, row)
	}
	r.res.Stats = map[string]any{"pending": pending, "review": review, "closed": closed, "unmapped": unmapped, "cases": r.res.Total}
	r.res.Series["byType"] = types.top(12)
	r.res.Series["byStatus"] = states.points(false)
}

// oversight lists recorded open duties. An examiner recommendation, task,
// or receipt alone cannot close an obligation. Extensions replace the old
// date in the source data. Compare civil dates, including on DST boundaries.
func oversight(r *run) {
	counts := newCounter()
	late, today := 0, 0
	for _, c := range r.orderedCases() {
		if t, _ := r.o.Mapping.classify(c); t.Code == "" {
			continue
		}
		for _, d := range c.Duties {
			v, ok := r.o.Mapping.duties[d.Rule]
			if !ok || c.Practice != v.Practice || d.Met {
				continue
			}
			n, ok := civilDays(d.Due, r.today(c))
			if !ok {
				continue
			}
			if n > 0 {
				late++
			} else if n == 0 {
				today++
			}
			counts.add(v.Type)
			r.res.Rows = append(r.res.Rows, map[string]any{"kind": "deadline", "id": d.ID, "caseId": c.ID, "caseNumber": c.Number, "reportType": v.Type,
				"element": v.Due, "due": d.Due, "daysLate": max(0, n)})
		}
	}
	sortByDay(r.res.Rows, "due")
	r.res.Stats = map[string]any{"open": len(r.res.Rows), "overdue": late, "today": today, "upcoming": len(r.res.Rows) - late - today}
	r.res.Series["byType"] = counts.points(false)
}

// filingReviews shows the age of an unresolved submission even if it was
// reassigned. No notes, examiner findings or financial values are included.
func filingReviews(r *run) {
	counts := newCounter()
	stages := map[string]int{"pending": 0, "questioned": 0, "recommended": 0}
	oldest := 0
	for _, c := range r.orderedCases() {
		if t, _ := r.o.Mapping.classify(c); t.Code == "" {
			continue
		}
		for _, f := range c.Reviews {
			v, ok := r.o.Mapping.packets[f.Packet]
			_, waiting := stages[f.Stage]
			if !ok || v.Practice != c.Practice || f.Filed != "" || !waiting {
				continue
			}
			n, ok := civilDays(f.Received, r.today(c))
			if !ok || n < 0 {
				continue
			}
			stages[f.Stage]++
			oldest = max(oldest, n)
			counts.add(v.Type)
			r.res.Rows = append(r.res.Rows, map[string]any{"kind": "filing", "id": f.ID, "caseId": c.ID, "caseNumber": c.Number,
				"reportType": v.Type, "stage": f.Stage, "received": f.Received, "owner": f.Owner, "ageDays": n})
		}
	}
	sortByDay(r.res.Rows, "received")
	for stage, n := range stages {
		r.res.Stats[stage] = n
	}
	if len(r.res.Rows) == 0 {
		r.res.Stats["oldest"] = nil
	} else {
		r.res.Stats["oldest"] = oldest
	}
	r.res.Series["byType"] = counts.points(false)
}

func civilDays(a, b string) (int, bool) {
	start, err := calendar.ParseDate(a)
	if err != nil {
		return 0, false
	}
	end, err := calendar.ParseDate(b)
	if err != nil {
		return 0, false
	}
	return start.DaysUntil(end), true
}

func sortByDay(rows []map[string]any, field string) {
	slices.SortFunc(rows, func(a, b map[string]any) int {
		return cmp.Or(cmp.Compare(a[field].(string), b[field].(string)), cmp.Compare(a["id"].(string), b["id"].(string)))
	})
}
