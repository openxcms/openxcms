// Package reports computes the workspace's reports (ADR 0042) from the
// cases, hearings, and protective orders a viewer may see. Every report
// answers with the same shape, which the workspace shows either as a
// dashboard (Stats and Series) or as a listing (Rows): the numbers and the
// records behind them come from one computation, so the two never disagree.
//
// The package does no database access and no access checks: the caller
// passes only what the viewer may see, read from the reporting replica
// (ADR 0037), never the primary. Labels of the reports, their figures,
// charts, and columns are in the UI spec, so they are translated with the
// rest of the workspace; the data carries only values and the record
// labels the court record holds (a status, a judge's name).
package reports

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"time"
)

// Case is a case as the reports see it.
type Case struct {
	Court     string `json:"court,omitempty"`
	TypeCode  string `json:"typeCode,omitempty"`
	Version   int    `json:"version,omitempty"`
	StateCode string `json:"stateCode,omitempty"`
	Demo      bool   `json:"demo,omitempty"`
	// Calendar dates are local to the case's court, even on a multicourt replica.
	Today       string       `json:"today,omitempty"`
	FiledOn     string       `json:"filedOn,omitempty"`
	Transitions []Transition `json:"transitions,omitempty"`
	Duties      []Deadline   `json:"duties,omitempty"`
	Reviews     []Review     `json:"reviews,omitempty"`
	ID          string       `json:"id"`
	Number      string       `json:"number"`
	Caption     string       `json:"caption"`
	Practice    string       `json:"practice"` // criminal, civil, family, probate, guardianship_conservatorship
	Type        string       `json:"type"`     // the case type's title
	Status      string       `json:"status"`   // the current state's name
	Judge       string       `json:"judge,omitempty"`
	County      string       `json:"county,omitempty"`
	Filed       time.Time    `json:"filed"`
	// Disposed is when the case reached a terminal state, if it has.
	Disposed     *time.Time `json:"disposed,omitempty"`
	Confidential bool       `json:"confidential,omitempty"`
}

// Hearing is a hearing on one of the cases.
type Hearing struct {
	ID        string    `json:"id"`
	CaseID    string    `json:"caseId"`
	Type      string    `json:"type"`
	Start     time.Time `json:"start"`
	LocalDate string    `json:"localDate,omitempty"`
	Courtroom string    `json:"courtroom,omitempty"`
	Judge     string    `json:"judge,omitempty"`
	Status    string    `json:"status"` // scheduled, held, decided, continued, or vacated
}

// Order is a protective order issued in one of the cases.
type Order struct {
	Number  string    `json:"number"`
	CaseID  string    `json:"caseId"`
	Type    string    `json:"type"`
	Status  string    `json:"status"` // Temporary, Active, Expired, or Dismissed
	Issued  time.Time `json:"issued"`
	Expires time.Time `json:"expires"`
}

// Facts are what a viewer's reports are computed from.
type Facts struct {
	Cases    []Case    `json:"cases"`
	Hearings []Hearing `json:"hearings"`
	Orders   []Order   `json:"orders"`
}

// Merge adds other's facts, skipping records already present by ID.
func (f *Facts) Merge(other Facts) {
	seen := map[string]bool{}
	for _, c := range f.Cases {
		seen[c.ID] = true
	}
	for _, c := range other.Cases {
		if !seen[c.ID] {
			f.Cases = append(f.Cases, c)
			seen[c.ID] = true
		}
	}
	seenH := map[string]bool{}
	for _, h := range f.Hearings {
		seenH[h.ID] = true
	}
	for _, h := range other.Hearings {
		if !seenH[h.ID] {
			f.Hearings = append(f.Hearings, h)
			seenH[h.ID] = true
		}
	}
	f.Orders = append(f.Orders, other.Orders...)
}

// Result is one report: its figures, the series its charts draw, and its
// rows. Total is how many rows there are; Rows holds at most the limit
// asked for.
type Result struct {
	MappingVersion string                      `json:"mappingVersion,omitempty"`
	ReplayLSN      string                      `json:"replayLSN,omitempty"`
	ID             string                      `json:"id"`
	AsOf           time.Time                   `json:"asOf"`
	Stats          map[string]any              `json:"stats"`
	Series         map[string][]map[string]any `json:"series"`
	Rows           []map[string]any            `json:"rows"`
	Total          int                         `json:"total"`
	Shown          int                         `json:"shown"`
}

// Options say when and where a report is run.
type Options struct {
	Mapping *Mapping
	Now     time.Time
	Zone    *time.Location // the court's time zone, for days and months
	// Limit is the most rows returned; zero means DefaultLimit.
	Limit int
}

// DefaultLimit is how many rows a listing shows; MaxLimit is the most a
// download may ask for.
const (
	DefaultLimit = 100
	MaxLimit     = 10000
)

// ParseLimit reads a report request's rows parameter: a number from 1 to
// MaxLimit, or "all" for a download; empty is the listing's DefaultLimit.
func ParseLimit(v string) (int, bool) {
	switch v {
	case "":
		return DefaultLimit, true
	case "all":
		return MaxLimit, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 1 && n <= MaxLimit
}

// IDs are the reports, in the order the workspace lists them.
var IDs = []string{
	"caseload", "filings", "pendingAge",
	"clearance", "timeToDisposition", "hearingCertainty",
	"upcomingHearings", "judgeWorkload",
	"guardianship", "protectiveOrders",
	"nodsCases", "cspCaseload", "oversight", "filingReviews",
}

var runners = map[string]func(*run){
	"caseload":          caseload,
	"filings":           filings,
	"pendingAge":        pendingAge,
	"clearance":         clearance,
	"timeToDisposition": timeToDisposition,
	"hearingCertainty":  hearingCertainty,
	"upcomingHearings":  upcomingHearings,
	"judgeWorkload":     judgeWorkload,
	"guardianship":      guardianship,
	"protectiveOrders":  protectiveOrders,
	"nodsCases":         nationalCases,
	"cspCaseload":       nationalCases,
	"oversight":         oversight,
	"filingReviews":     filingReviews,
}

// Known reports whether id names a report.
func Known(id string) bool { _, ok := runners[id]; return ok }

// Run computes one report. It reports false for an unknown id.
func Run(id string, f Facts, o Options) (Result, bool) {
	fn, ok := runners[id]
	if !ok {
		return Result{}, false
	}
	if o.Zone == nil {
		o.Zone = time.UTC
	}
	if o.Mapping == nil {
		o.Mapping = example
	}
	if o.Limit <= 0 {
		o.Limit = DefaultLimit
	}
	o.Limit = min(o.Limit, MaxLimit)
	r := &run{f: f, o: o, now: o.Now.In(o.Zone), cases: map[string]Case{},
		res: Result{ID: id, AsOf: o.Now, Stats: map[string]any{}, Series: map[string][]map[string]any{}, Rows: []map[string]any{}}}
	for _, c := range f.Cases {
		r.cases[c.ID] = c
	}
	fn(r)
	// Some runners count the full population but materialize only the
	// requested rows, avoiding a complete case history per dashboard hit.
	r.res.Total = max(r.res.Total, len(r.res.Rows))
	if len(r.res.Rows) > o.Limit {
		r.res.Rows = r.res.Rows[:o.Limit]
	}
	r.res.Shown = len(r.res.Rows)
	return r.res, true
}

type run struct {
	f     Facts
	o     Options
	now   time.Time
	cases map[string]Case
	res   Result
}

// PracticeLabels name the practice areas.
var PracticeLabels = map[string]string{
	"criminal":                     "Criminal",
	"civil":                        "Civil",
	"family":                       "Family",
	"probate":                      "Probate",
	"guardianship_conservatorship": "Guardianship and conservatorship",
}

var practiceOrder = []string{"guardianship_conservatorship", "probate", "civil", "family", "criminal"}

func practiceLabel(p string) string {
	if l, ok := PracticeLabels[p]; ok {
		return l
	}
	return p
}

// filed reports whether a case had been filed by now.
func (r *run) filed(c Case) bool { return !c.Filed.After(r.o.Now) }

// active reports whether a case is filed and not disposed by now.
func (r *run) active(c Case) bool {
	return r.filed(c) && (c.Disposed == nil || c.Disposed.After(r.o.Now))
}

// disposedIn reports whether a case was disposed in [from, to).
func disposedIn(c Case, from, to time.Time) bool {
	return c.Disposed != nil && !c.Disposed.Before(from) && c.Disposed.Before(to)
}

func in(t, from, to time.Time) bool { return !t.Before(from) && t.Before(to) }

// day is the start of the court's day of t.
func (r *run) day(t time.Time) time.Time {
	t = t.In(r.o.Zone)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, r.o.Zone)
}

// months are the first instants of the last n months, oldest first; the
// last is the current month.
func (r *run) months(n int) []time.Time {
	first := time.Date(r.now.Year(), r.now.Month(), 1, 0, 0, 0, 0, r.o.Zone)
	out := make([]time.Time, n)
	for i := range out {
		out[i] = first.AddDate(0, i-n+1, 0)
	}
	return out
}

// yearAgo is twelve months before now.
func (r *run) yearAgo() time.Time { return r.o.Now.AddDate(-1, 0, 0) }

func days(from, to time.Time) int { return int(to.Sub(from).Hours() / 24) }

func (r *run) localDate(t time.Time) string { return t.In(r.o.Zone).Format(time.DateOnly) }

func (r *run) caseRow(c Case) map[string]any {
	row := map[string]any{"kind": "case", "id": c.ID, "caseId": c.ID, "caseNumber": c.Number, "caption": c.Caption,
		"practice": practiceLabel(c.Practice), "caseType": c.Type, "status": c.Status, "judge": c.Judge, "county": c.County,
		"filed": r.localDate(c.Filed), "confidential": c.Confidential}
	if c.Disposed != nil && !c.Disposed.After(r.o.Now) {
		row["disposed"] = r.localDate(*c.Disposed)
		row["days"] = days(c.Filed, *c.Disposed)
	} else {
		row["ageDays"] = days(c.Filed, r.o.Now)
	}
	return row
}

func (r *run) hearingRow(h Hearing) map[string]any {
	c := r.cases[h.CaseID]
	return map[string]any{"kind": "hearing", "id": h.ID, "caseId": h.CaseID, "caseNumber": c.Number, "caption": c.Caption,
		"practice": practiceLabel(c.Practice), "hearingType": h.Type, "start": h.Start.Format(time.RFC3339),
		"courtroom": h.Courtroom, "judge": h.Judge, "status": h.Status, "statusLabel": statusLabels[h.Status]}
}

var statusLabels = map[string]string{"scheduled": "Scheduled", "held": "Held", "decided": "Decided", "continued": "Continued", "vacated": "Vacated"}

// counter counts by label and gives the counts as series points.
type counter struct {
	order []string
	n     map[string]int
}

func newCounter(order ...string) *counter { return &counter{order: order, n: map[string]int{}} }

func (c *counter) add(label string) {
	if label == "" {
		label = "None"
	}
	if _, ok := c.n[label]; !ok && !slices.Contains(c.order, label) {
		c.order = append(c.order, label)
	}
	c.n[label]++
}

// points gives the counts in the fixed order, leaving out labels never
// counted unless keepZero.
func (c *counter) points(keepZero bool) []map[string]any {
	out := []map[string]any{}
	for _, l := range c.order {
		if c.n[l] == 0 && !keepZero {
			continue
		}
		out = append(out, map[string]any{"label": l, "value": c.n[l]})
	}
	return out
}

// top gives the counts largest first, at most n, with the rest as "Other".
func (c *counter) top(n int) []map[string]any {
	labels := slices.Clone(c.order)
	sort.SliceStable(labels, func(i, j int) bool { return c.n[labels[i]] > c.n[labels[j]] })
	out := []map[string]any{}
	other := 0
	for i, l := range labels {
		if c.n[l] == 0 {
			continue
		}
		if i < n {
			out = append(out, map[string]any{"label": l, "value": c.n[l]})
		} else {
			other += c.n[l]
		}
	}
	if other > 0 {
		out = append(out, map[string]any{"label": "Other", "value": other})
	}
	return out
}

func practiceCounter() *counter {
	labels := make([]string, len(practiceOrder))
	for i, p := range practiceOrder {
		labels[i] = PracticeLabels[p]
	}
	return newCounter(labels...)
}

// ratio is a/b, or nil when b is zero, so a report never shows a rate of
// nothing as 0%.
func ratio(a, b int) any {
	if b == 0 {
		return nil
	}
	return float64(a) / float64(b)
}

// percentile is the p-th percentile (0 to 100) of sorted values, by the
// nearest rank; nil for none.
func percentile(sorted []int, p float64) any {
	if len(sorted) == 0 {
		return nil
	}
	rank := int(float64(len(sorted))*p/100+0.999999) - 1
	return sorted[max(0, min(rank, len(sorted)-1))]
}

func median(values []int) any {
	s := slices.Clone(values)
	slices.Sort(s)
	if len(s) == 0 {
		return nil
	}
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// sortCases orders cases by a key, breaking ties by case number.
func sortCases(cs []Case, less func(a, b Case) int) {
	slices.SortStableFunc(cs, func(a, b Case) int {
		if d := less(a, b); d != 0 {
			return d
		}
		return cmp.Compare(a.Number, b.Number)
	})
}

// ageBuckets are the age ranges of the age reports, in days.
var ageBuckets = []struct {
	label string
	upTo  int
}{{"Up to 90 days", 90}, {"91 to 180 days", 180}, {"181 to 365 days", 365}, {"1 to 2 years", 730}, {"Over 2 years", 1 << 30}}

func ageBucket(d int) string {
	for _, b := range ageBuckets {
		if d <= b.upTo {
			return b.label
		}
	}
	return ageBuckets[len(ageBuckets)-1].label
}

func bucketCounter() *counter {
	labels := make([]string, len(ageBuckets))
	for i, b := range ageBuckets {
		labels[i] = b.label
	}
	return newCounter(labels...)
}

// caseload: the active cases, by practice, status, and county.
func caseload(r *run) {
	var active []Case
	byPractice, byStatus, byCounty := practiceCounter(), newCounter(), newCounter()
	opened30, disposed30, confidential := 0, 0, 0
	from30 := r.o.Now.AddDate(0, 0, -30)
	for _, c := range r.f.Cases {
		if r.filed(c) && in(c.Filed, from30, r.o.Now.Add(time.Nanosecond)) {
			opened30++
		}
		if disposedIn(c, from30, r.o.Now.Add(time.Nanosecond)) {
			disposed30++
		}
		if !r.active(c) {
			continue
		}
		active = append(active, c)
		byPractice.add(practiceLabel(c.Practice))
		byStatus.add(c.Status)
		byCounty.add(c.County)
		if c.Confidential {
			confidential++
		}
	}
	r.res.Stats = map[string]any{"active": len(active), "opened30": opened30, "disposed30": disposed30, "confidential": confidential}
	r.res.Series["byPractice"] = byPractice.points(true)
	r.res.Series["byStatus"] = byStatus.top(8)
	r.res.Series["byCounty"] = byCounty.top(8)
	sortCases(active, func(a, b Case) int { return b.Filed.Compare(a.Filed) })
	for _, c := range active {
		r.res.Rows = append(r.res.Rows, r.caseRow(c))
	}
}

// filings: new cases by month over the last twelve, against the twelve before.
func filings(r *run) {
	months := r.months(12)
	start := months[0]
	byMonth := make([]int, 12)
	byPractice := practiceCounter()
	var filed []Case
	last12, prior12, thisMonth := 0, 0, 0
	yearAgo := r.yearAgo()
	for _, c := range r.f.Cases {
		if !r.filed(c) {
			continue
		}
		switch {
		case !c.Filed.Before(yearAgo):
			last12++
			filed = append(filed, c)
			byPractice.add(practiceLabel(c.Practice))
		case !c.Filed.Before(yearAgo.AddDate(-1, 0, 0)):
			prior12++
		}
		if !c.Filed.Before(start) {
			i := monthIndex(months, c.Filed)
			byMonth[i]++
			if i == 11 {
				thisMonth++
			}
		}
	}
	var change any
	if prior12 > 0 {
		change = float64(last12-prior12) / float64(prior12)
	}
	r.res.Stats = map[string]any{"last12": last12, "prior12": prior12, "change": change, "thisMonth": thisMonth}
	series := []map[string]any{}
	for i, m := range months {
		series = append(series, map[string]any{"label": m.Format("2006-01"), "value": byMonth[i]})
	}
	r.res.Series["byMonth"] = series
	r.res.Series["byPractice"] = byPractice.points(true)
	sortCases(filed, func(a, b Case) int { return b.Filed.Compare(a.Filed) })
	for _, c := range filed {
		r.res.Rows = append(r.res.Rows, r.caseRow(c))
	}
}

// monthIndex is the index in months of t's month; t must not be before months[0].
func monthIndex(months []time.Time, t time.Time) int {
	for i := len(months) - 1; i >= 0; i-- {
		if !t.Before(months[i]) {
			return i
		}
	}
	return 0
}

// pendingAge: how long the active cases have been pending (CourTools 4).
func pendingAge(r *run) {
	var active []Case
	var ages []int
	buckets := bucketCounter()
	byPractice := map[string][]int{}
	overYear := 0
	for _, c := range r.f.Cases {
		if !r.active(c) {
			continue
		}
		d := days(c.Filed, r.o.Now)
		active = append(active, c)
		ages = append(ages, d)
		buckets.add(ageBucket(d))
		byPractice[c.Practice] = append(byPractice[c.Practice], d)
		if d > 365 {
			overYear++
		}
	}
	slices.Sort(ages)
	var oldest any
	if len(ages) > 0 {
		oldest = ages[len(ages)-1]
	}
	r.res.Stats = map[string]any{"active": len(active), "medianDays": median(ages), "overYear": overYear,
		"overYearShare": ratio(overYear, len(active)), "oldestDays": oldest}
	r.res.Series["byAge"] = buckets.points(true)
	r.res.Series["medianByPractice"] = medians(byPractice)
	sortCases(active, func(a, b Case) int { return a.Filed.Compare(b.Filed) })
	for _, c := range active {
		r.res.Rows = append(r.res.Rows, r.caseRow(c))
	}
}

func medians(byPractice map[string][]int) []map[string]any {
	out := []map[string]any{}
	for _, p := range practiceOrder {
		if v := byPractice[p]; len(v) > 0 {
			out = append(out, map[string]any{"label": PracticeLabels[p], "value": median(v)})
		}
	}
	return out
}

// clearance: cases disposed against cases filed, by month (CourTools 2).
func clearance(r *run) {
	months := r.months(12)
	filedBy, disposedBy := make([]int, 12), make([]int, 12)
	type pair struct{ filed, disposed int }
	byPractice := map[string]*pair{}
	for _, p := range practiceOrder {
		byPractice[p] = &pair{}
	}
	yearAgo := r.yearAgo()
	end := r.o.Now.Add(time.Nanosecond)
	filed12, disposed12 := 0, 0
	for _, c := range r.f.Cases {
		p := byPractice[c.Practice]
		if p == nil {
			p = &pair{}
			byPractice[c.Practice] = p
		}
		if r.filed(c) && !c.Filed.Before(months[0]) {
			filedBy[monthIndex(months, c.Filed)]++
		}
		if disposedIn(c, months[0], end) {
			disposedBy[monthIndex(months, *c.Disposed)]++
		}
		if r.filed(c) && !c.Filed.Before(yearAgo) {
			filed12++
			p.filed++
		}
		if disposedIn(c, yearAgo, end) {
			disposed12++
			p.disposed++
		}
	}
	r.res.Stats = map[string]any{"rate": ratio(disposed12, filed12), "filed": filed12, "disposed": disposed12, "net": filed12 - disposed12}
	series := []map[string]any{}
	for i, m := range months {
		series = append(series, map[string]any{"label": m.Format("2006-01"), "filed": filedBy[i], "disposed": disposedBy[i]})
	}
	r.res.Series["byMonth"] = series
	rates := []map[string]any{}
	for _, p := range practiceOrder {
		if v := byPractice[p]; v.filed > 0 {
			rates = append(rates, map[string]any{"label": PracticeLabels[p], "value": ratio(v.disposed, v.filed)})
		}
	}
	r.res.Series["rateByPractice"] = rates
	for i := len(months) - 1; i >= 0; i-- {
		r.res.Rows = append(r.res.Rows, map[string]any{"kind": "month", "id": months[i].Format("2006-01"), "month": months[i].Format("2006-01"),
			"filed": filedBy[i], "disposed": disposedBy[i], "rate": ratio(disposedBy[i], filedBy[i])})
	}
}

// timeToDisposition: days from filing to disposition of the cases disposed
// in the last twelve months (CourTools 3).
func timeToDisposition(r *run) {
	var done []Case
	var all []int
	byPractice := map[string][]int{}
	buckets := bucketCounter()
	within365 := 0
	for _, c := range r.f.Cases {
		if !disposedIn(c, r.yearAgo(), r.o.Now.Add(time.Nanosecond)) {
			continue
		}
		d := days(c.Filed, *c.Disposed)
		done = append(done, c)
		all = append(all, d)
		byPractice[c.Practice] = append(byPractice[c.Practice], d)
		buckets.add(ageBucket(d))
		if d <= 365 {
			within365++
		}
	}
	slices.Sort(all)
	r.res.Stats = map[string]any{"disposed": len(done), "medianDays": median(all), "p90Days": percentile(all, 90),
		"within365": ratio(within365, len(done))}
	r.res.Series["medianByPractice"] = medians(byPractice)
	r.res.Series["byDuration"] = buckets.points(true)
	sortCases(done, func(a, b Case) int { return b.Disposed.Compare(*a.Disposed) })
	for _, c := range done {
		r.res.Rows = append(r.res.Rows, r.caseRow(c))
	}
}

// visibleHearings are the hearings on cases the facts hold.
func (r *run) visibleHearings(keep func(Hearing) bool) []Hearing {
	var out []Hearing
	for _, h := range r.f.Hearings {
		if _, ok := r.cases[h.CaseID]; ok && keep(h) {
			out = append(out, h)
		}
	}
	slices.SortStableFunc(out, func(a, b Hearing) int {
		if d := a.Start.Compare(b.Start); d != 0 {
			return d
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

func asScheduled(status string) bool { return status == "held" || status == "decided" }

// hearingCertainty: of the hearings set for the last 90 days, how many went
// ahead on the day set (CourTools 5).
func hearingCertainty(r *run) {
	from := r.o.Now.AddDate(0, 0, -90)
	past := r.visibleHearings(func(h Hearing) bool { return in(h.Start, from, r.o.Now) && h.Status != "scheduled" })
	byStatus := newCounter("Held", "Decided", "Continued", "Vacated")
	type pair struct{ held, all int }
	byType := map[string]*pair{}
	var types []string
	held, continued, vacated := 0, 0, 0
	var moved []Hearing
	for _, h := range past {
		byStatus.add(statusLabels[h.Status])
		p := byType[h.Type]
		if p == nil {
			p = &pair{}
			byType[h.Type] = p
			types = append(types, h.Type)
		}
		p.all++
		switch {
		case asScheduled(h.Status):
			held++
			p.held++
		case h.Status == "continued":
			continued++
			moved = append(moved, h)
		case h.Status == "vacated":
			vacated++
			moved = append(moved, h)
		}
	}
	r.res.Stats = map[string]any{"hearings": len(past), "certainty": ratio(held, len(past)), "continued": continued, "vacated": vacated}
	r.res.Series["byStatus"] = byStatus.points(false)
	sort.SliceStable(types, func(i, j int) bool { return byType[types[i]].all > byType[types[j]].all })
	rates := []map[string]any{}
	for _, t := range types {
		rates = append(rates, map[string]any{"label": t, "value": ratio(byType[t].held, byType[t].all)})
	}
	r.res.Series["certaintyByType"] = rates
	slices.Reverse(moved)
	for _, h := range moved {
		r.res.Rows = append(r.res.Rows, r.hearingRow(h))
	}
}

// upcomingHearings: the hearings of the next fourteen days.
func upcomingHearings(r *run) {
	today := r.day(r.o.Now)
	end := today.AddDate(0, 0, 14)
	hs := r.visibleHearings(func(h Hearing) bool { return in(h.Start, today, end) && h.Status != "vacated" })
	byDay := newCounter()
	for d := today; d.Before(end); d = d.AddDate(0, 0, 1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			byDay.order = append(byDay.order, d.Format(time.DateOnly))
		}
	}
	byRoom, byType := newCounter(), newCounter()
	rooms, cases := map[string]bool{}, map[string]bool{}
	todayCount := 0
	for _, h := range hs {
		byDay.add(r.localDate(h.Start))
		byRoom.add(h.Courtroom)
		byType.add(h.Type)
		rooms[h.Courtroom] = true
		cases[h.CaseID] = true
		if r.day(h.Start).Equal(today) {
			todayCount++
		}
	}
	r.res.Stats = map[string]any{"hearings": len(hs), "today": todayCount, "courtrooms": len(rooms), "cases": len(cases)}
	r.res.Series["byDay"] = byDay.points(true)
	r.res.Series["byCourtroom"] = byRoom.top(8)
	r.res.Series["byType"] = byType.top(8)
	for _, h := range hs {
		r.res.Rows = append(r.res.Rows, r.hearingRow(h))
	}
}

// judgeWorkload: each judge's active cases, filings and dispositions over
// twelve months, and hearings over the next thirty days.
func judgeWorkload(r *run) {
	type load struct {
		judge                               string
		active, filed, disposed, hearings30 int
	}
	byJudge := map[string]*load{}
	get := func(j string) *load {
		if j == "" {
			j = "Unassigned"
		}
		l := byJudge[j]
		if l == nil {
			l = &load{judge: j}
			byJudge[j] = l
		}
		return l
	}
	yearAgo, end := r.yearAgo(), r.o.Now.Add(time.Nanosecond)
	for _, c := range r.f.Cases {
		if !r.filed(c) {
			continue
		}
		l := get(c.Judge)
		if r.active(c) {
			l.active++
		}
		if !c.Filed.Before(yearAgo) {
			l.filed++
		}
		if disposedIn(c, yearAgo, end) {
			l.disposed++
		}
	}
	for _, h := range r.visibleHearings(func(h Hearing) bool {
		return in(h.Start, r.o.Now, r.o.Now.AddDate(0, 0, 30)) && h.Status == "scheduled"
	}) {
		get(r.cases[h.CaseID].Judge).hearings30++
	}
	loads := make([]*load, 0, len(byJudge))
	total := 0
	for _, l := range byJudge {
		loads = append(loads, l)
		total += l.active
	}
	slices.SortFunc(loads, func(a, b *load) int {
		if d := cmp.Compare(b.active, a.active); d != 0 {
			return d
		}
		return cmp.Compare(a.judge, b.judge)
	})
	var most any
	if len(loads) > 0 {
		most = loads[0].active
	}
	var avg any
	if len(loads) > 0 {
		avg = total / len(loads)
	}
	r.res.Stats = map[string]any{"judges": len(loads), "active": total, "averageActive": avg, "mostActive": most}
	active, hearings := []map[string]any{}, []map[string]any{}
	for _, l := range loads {
		active = append(active, map[string]any{"label": l.judge, "value": l.active})
		hearings = append(hearings, map[string]any{"label": l.judge, "value": l.hearings30})
		r.res.Rows = append(r.res.Rows, map[string]any{"kind": "judge", "id": l.judge, "judge": l.judge, "active": l.active,
			"filed": l.filed, "disposed": l.disposed, "clearance": ratio(l.disposed, l.filed), "hearings30": l.hearings30})
	}
	r.res.Series["activeByJudge"] = active
	r.res.Series["hearingsByJudge"] = hearings
}

// guardianship: the pilot's active guardianship and conservatorship cases,
// each with its next hearing.
func guardianship(r *run) {
	next := map[string]Hearing{}
	within90, without := 0, 0
	end := r.now.AddDate(0, 0, 90)
	for _, h := range r.visibleHearings(func(h Hearing) bool { return !h.Start.Before(r.o.Now) && h.Status == "scheduled" }) {
		c := r.cases[h.CaseID]
		if c.Practice != "guardianship_conservatorship" || !r.active(c) {
			continue
		}
		if h.Start.Before(end) {
			within90++
		}
		if _, ok := next[h.CaseID]; !ok {
			next[h.CaseID] = h
		}
	}
	var active []Case
	byStatus, byCounty := newCounter(), newCounter()
	for _, c := range r.f.Cases {
		if c.Practice != "guardianship_conservatorship" || !r.active(c) {
			continue
		}
		active = append(active, c)
		byStatus.add(c.Status)
		byCounty.add(c.County)
		if _, ok := next[c.ID]; !ok {
			without++
		}
	}
	r.res.Stats = map[string]any{"active": len(active), "hearings90": within90, "noHearing": without}
	r.res.Series["byStatus"] = byStatus.top(8)
	r.res.Series["byCounty"] = byCounty.top(8)
	far := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	nextOf := func(c Case) time.Time {
		if h, ok := next[c.ID]; ok {
			return h.Start
		}
		return far
	}
	sortCases(active, func(a, b Case) int { return nextOf(a).Compare(nextOf(b)) })
	for _, c := range active {
		row := r.caseRow(c)
		if h, ok := next[c.ID]; ok {
			row["nextHearing"] = h.Start.Format(time.RFC3339)
			row["nextHearingType"] = h.Type
		}
		r.res.Rows = append(r.res.Rows, row)
	}
}

// protectiveOrders: the orders in force, soonest to expire first.
func protectiveOrders(r *run) {
	var inForce []Order
	byType, byStatus := newCounter(), newCounter()
	expiring30, temporary := 0, 0
	for _, o := range r.f.Orders {
		if _, ok := r.cases[o.CaseID]; !ok {
			continue
		}
		if o.Issued.After(r.o.Now) || !o.Expires.After(r.o.Now) || (o.Status != "Active" && o.Status != "Temporary") {
			continue
		}
		inForce = append(inForce, o)
		byType.add(o.Type)
		byStatus.add(o.Status)
		if o.Expires.Before(r.o.Now.AddDate(0, 0, 30)) {
			expiring30++
		}
		if o.Status == "Temporary" {
			temporary++
		}
	}
	r.res.Stats = map[string]any{"inForce": len(inForce), "expiring30": expiring30, "temporary": temporary}
	r.res.Series["byType"] = byType.top(8)
	r.res.Series["byStatus"] = byStatus.points(false)
	slices.SortStableFunc(inForce, func(a, b Order) int {
		if d := a.Expires.Compare(b.Expires); d != 0 {
			return d
		}
		return cmp.Compare(a.Number, b.Number)
	})
	for _, o := range inForce {
		c := r.cases[o.CaseID]
		r.res.Rows = append(r.res.Rows, map[string]any{"kind": "order", "id": o.Number, "number": o.Number, "caseId": o.CaseID,
			"caseNumber": c.Number, "caption": c.Caption, "orderType": o.Type, "status": o.Status,
			"issued": r.localDate(o.Issued), "expires": r.localDate(o.Expires), "daysLeft": days(r.o.Now, o.Expires)})
	}
}

// String names a result for logs, without its data.
func (res Result) String() string {
	return fmt.Sprintf("report %s: %d of %d rows", res.ID, res.Shown, res.Total)
}
