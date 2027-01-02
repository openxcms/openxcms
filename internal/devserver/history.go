package devserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"openxcms/internal/devdata"
)

// change is one recorded change to a record: a field going from one value to
// another, or an event with no field such as "Case opened". Annotations are
// changes too (user_note rows with a column name); they overlay the recorded
// value and never change it.
type change struct {
	Table, Row string
	At         time.Time
	User       string // display name of who made it
	Column     string // field path; "" for an event
	Label      string
	From, To   string
	What       string
	Annotation bool
}

// history holds every change, by record and overall, oldest first. Guarded by Server.mu.
type history struct {
	byRow map[string][]change
	all   []change
}

func rowKey(table, row string) string { return table + "/" + row }

// push appends a change during generation; sort orders everything afterwards.
func (h *history) push(c change) {
	k := rowKey(c.Table, c.Row)
	h.byRow[k] = append(h.byRow[k], c)
	h.all = append(h.all, c)
}

// clone is a history that can grow without changing h. The lists have no
// spare room, so adding to one copies it first.
func (h *history) clone() *history {
	out := &history{byRow: make(map[string][]change, len(h.byRow)), all: slices.Clip(h.all)}
	for k, list := range h.byRow {
		out.byRow[k] = slices.Clip(list)
	}
	return out
}

// add records a change, keeping both lists in time order.
func (h *history) add(c change) {
	k := rowKey(c.Table, c.Row)
	h.byRow[k] = insertByTime(h.byRow[k], c)
	h.all = insertByTime(h.all, c)
}

func insertByTime(list []change, c change) []change {
	i := sort.Search(len(list), func(i int) bool { return list[i].At.After(c.At) })
	list = append(list, change{})
	copy(list[i+1:], list[i:])
	list[i] = c
	return list
}

func (h *history) sort() {
	for k := range h.byRow {
		sort.SliceStable(h.byRow[k], func(a, b int) bool { return h.byRow[k][a].At.Before(h.byRow[k][b].At) })
	}
	sort.SliceStable(h.all, func(a, b int) bool { return h.all[a].At.Before(h.all[b].At) })
}

const systemUser = "Case management system"

// actor picks who made a generated change: a development user or the system.
func actor(id string, k uint64) string {
	names := []string{"Rosa Okafor", "Daniel Whitfield", systemUser}
	return names[(devdata.Hash(id)+k)%uint64(len(names))]
}

// courtZone is the fixture court's time zone (Pacific daylight time in March 2027).
var courtZone = time.FixedZone("PDT", -7*3600)

// historyEnd is when generated history stops: the close of the fixture's last
// full day, so anything users do afterwards is newer.
var historyEnd = devdata.FixtureNow.Add(-24 * time.Hour)

// current is the instant used when no time slice is asked for: everything recorded.
var current = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// between returns an instant a fraction of the way from a to b, moved to
// office hours (8:00 to 17:00 court time) on that day, and never after the
// fixture's "now".
func between(a, b time.Time, num, den int64, seed string) time.Time {
	t := a
	if b.After(a) {
		t = a.Add(time.Duration(int64(b.Sub(a)) * num / den))
	}
	day := t.UTC() // generated dates are calendar days at midnight UTC
	h := devdata.Hash(seed) + uint64(num)*131
	t = time.Date(day.Year(), day.Month(), day.Day(), 8, 0, 0, 0, courtZone).Add(time.Duration(h%(9*60)) * time.Minute)
	if t.After(historyEnd) {
		t = historyEnd.Add(-time.Duration(1+h%480) * time.Minute)
	}
	return t
}

func fieldChange(table, row string, at time.Time, user, column, label, from, to string) change {
	return change{Table: table, Row: row, At: at, User: user, Column: column, Label: label, From: from, To: to,
		What: label + ": " + from + " → " + to}
}

// buildHistory generates plausible, deterministic histories for the fixture:
// state changes and judge reassignments on cases; name, address, and phone
// changes on parties; settings changes on hearings.
func buildHistory(d *devdata.Data, hearings map[string]hearing) *history {
	h := &history{byRow: map[string][]change{}}
	judges := devdata.Judges()
	for _, c := range d.Cases {
		end := historyEnd
		if last := c.Docket[len(c.Docket)-1].Entered; last.Before(end) {
			end = last
		}
		h.push(change{Table: "court_case", Row: c.ID, At: between(c.Opened, c.Opened, 0, 1, c.ID), User: systemUser, What: "Case opened: " + c.Number})
		states := devdata.PracticeStates(c.Practice)
		idx := 0
		for i, st := range states {
			if st == c.State {
				idx = i
			}
		}
		for k := 1; k <= idx; k++ {
			at := between(c.Opened, end, int64(k), int64(idx+1), c.ID)
			h.push(fieldChange("court_case", c.ID, at, actor(c.ID, uint64(k)), "stateLabel", "State", states[k-1], states[k]))
		}
		if devdata.Hash(c.ID)%3 == 0 {
			prev := judges[devdata.Hash(c.ID)/5%uint64(len(judges))]
			if prev == c.Judge {
				prev = judges[(devdata.Hash(c.ID)/5+1)%uint64(len(judges))]
			}
			h.push(fieldChange("court_case", c.ID, between(c.Opened, end, 1, 3, c.ID+"j"), systemUser, "judge", "Judge", prev, c.Judge))
		}
	}
	for _, p := range d.Parties {
		cases := d.CasesOf(p.ID)
		if len(cases) == 0 {
			continue
		}
		first := d.Cases[cases[len(cases)-1]].Opened
		end := historyEnd
		hash := devdata.Hash(p.ID)
		h.push(change{Table: "party", Row: p.ID, At: between(first, first, 0, 1, p.ID), User: systemUser, What: "Party added: " + p.Name()})
		if former := devdata.FormerFamilyName(p.ID); hash%5 == 0 && former != p.Family {
			h.push(fieldChange("party", p.ID, between(first, end, 1, 2, p.ID), actor(p.ID, 1), "name", "Name", p.GivenName+" "+former, p.Name()))
		}
		if hash%3 == 0 {
			h.push(fieldChange("party", p.ID, between(first, end, 1, 3, p.ID), actor(p.ID, 2), "address", "Address", devdata.AddressOf(p.ID, 1), devdata.AddressOf(p.ID, 0)))
		}
		if hash%4 == 0 {
			h.push(fieldChange("party", p.ID, between(first, end, 2, 3, p.ID), actor(p.ID, 3), "phone", "Phone", devdata.PhoneOf(p.ID, 1), devdata.PhoneOf(p.ID, 0)))
		}
	}
	for _, hr := range hearings {
		start := hr.Start
		h.push(change{Table: "hearing", Row: hr.ID, At: start.AddDate(0, 0, -30), User: "Rosa Okafor", What: "Hearing set: " + hr.Title})
		if cur, _ := hr.Values["courtroom"].(string); cur != "" && cur != "Dept. 12" && devdata.Hash(hr.ID)%2 == 0 {
			h.push(fieldChange("hearing", hr.ID, start.AddDate(0, 0, -12), "Daniel Whitfield", "courtroom", "Courtroom", "Dept. 12", cur))
		}
		if cur, _ := hr.Values["interpreter"].(string); cur != "" {
			h.push(fieldChange("hearing", hr.ID, start.AddDate(0, 0, -6), "Rosa Okafor", "interpreter", "Interpreter", "Not requested", cur))
		}
	}
	h.sort()
	return h
}

// valuesAt rewinds a record's current values to instant t by undoing every
// recorded (not annotation) change after t, newest first.
func (h *history) valuesAt(table, row string, current map[string]any, t time.Time) map[string]any {
	out := make(map[string]any, len(current))
	for k, v := range current {
		out[k] = v
	}
	changes := h.byRow[rowKey(table, row)]
	for i := len(changes) - 1; i >= 0; i-- {
		c := changes[i]
		if c.At.After(t) && c.Column != "" && !c.Annotation {
			out[c.Column] = c.From
		}
	}
	return out
}

// annotationsAt returns the annotations in effect at t: field → { value, by, at }.
func (h *history) annotationsAt(table, row string, t time.Time) map[string]any {
	out := map[string]any{}
	for _, c := range h.byRow[rowKey(table, row)] {
		if !c.Annotation || c.At.After(t) {
			continue
		}
		if c.To == "" {
			delete(out, c.Column)
		} else {
			out[c.Column] = map[string]any{"value": c.To, "by": c.User, "at": c.At}
		}
	}
	return out
}

// asOf reads the optional ?asOf= instant. ok is false when the parameter is
// absent; err is set when it is malformed.
func asOf(r *http.Request) (t time.Time, ok bool, err error) {
	v := r.URL.Query().Get("asOf")
	if v == "" {
		return time.Time{}, false, nil
	}
	t, err = time.Parse(time.RFC3339Nano, v)
	return t, err == nil, err
}

type historyItem struct {
	At         time.Time `json:"at"`
	User       string    `json:"user"`
	What       string    `json:"what"`
	Column     string    `json:"column,omitempty"`
	From       string    `json:"from,omitempty"`
	To         string    `json:"to,omitempty"`
	Annotation bool      `json:"annotation,omitempty"`
}

// handleHistory lists a record's changes, newest first.
func (s *Server) handleHistory(table string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		row := r.PathValue("id")
		if !s.canSee(me(s, r), table, row) {
			fail(w, 404, "not found")
			return
		}
		viewer := s.current(r)
		s.mu.Lock()
		changes := s.hist.byRow[rowKey(table, row)]
		out := make([]historyItem, 0, len(changes))
		for i := len(changes) - 1; i >= 0; i-- {
			c := changes[i]
			if !s.canViewField(viewer, table, c.Column) {
				continue // a change to a field the viewer's roles do not show
			}
			out = append(out, historyItem{c.At, c.User, c.What, c.Column, c.From, c.To, c.Annotation})
		}
		s.mu.Unlock()
		writeJSON(w, 200, out)
	}
}

// canSee reports whether a user may see a record. Hearings are visible to all
// development users; cases and parties follow the user's records.
func (s *Server) canSee(userID, table, row string) bool {
	if table == "hearing" {
		_, ok := s.hearings[row]
		return ok
	}
	return s.hasRow(userID, table, row)
}

// annotatable lists the fields that may be annotated, by table, with labels.
var annotatable = map[string]map[string]string{
	"court_case": {"opened": "Opened", "judge": "Judge", "caseType": "Case type", "stateLabel": "State"},
	"party":      {"name": "Name", "birthYear": "Born", "address": "Address", "phone": "Phone"},
}

// MaxAnnotationRunes limits an annotated value.
const MaxAnnotationRunes = 500

// recordedValues are a case's or party's current recorded field values.
func (s *Server) recordedValues(table, row string) map[string]any {
	d := s.allRecords
	switch table {
	case "court_case":
		if c, ok := s.cases.lookup(row); ok {
			return map[string]any{"opened": c.Opened.Format("2006-01-02"), "judge": c.Judge, "caseType": c.TypeLabel, "stateLabel": "Open"}
		}
		c := d.cases[row]
		return map[string]any{"opened": c.Opened.Format("2006-01-02"), "judge": c.Judge, "caseType": c.TypeLabel, "stateLabel": c.State}
	case "party":
		p := d.parties[row]
		return map[string]any{"name": p.Name(), "birthYear": p.BirthYear, "address": devdata.AddressOf(row, 0), "phone": devdata.PhoneOf(row, 0)}
	}
	return nil
}

// annotate applies annotation.set: each changed field becomes a user note
// with a column name, shown in place of the recorded value. It returns a
// rejection reason, or "" on success.
func (s *Server) annotate(author user, cmd command) string {
	if !author.has("annotate") {
		return "You do not have the right to annotate."
	}
	table, _ := cmd.Input["table"].(string)
	row := cmd.Target["list"]
	fields := annotatable[table]
	if fields == nil {
		return "Only cases and parties can be annotated."
	}
	if !s.canSee(author.UserID, table, row) {
		return "Annotations can be added to a known case or party."
	}
	list, _ := cmd.Input["changes"].([]any)
	if len(list) == 0 || len(list) > len(fields) {
		return "Send between one and " + strconv.Itoa(len(fields)) + " changes."
	}
	type edit struct{ column, value string }
	var edits []edit
	seen := map[string]bool{}
	for _, item := range list {
		m, _ := item.(map[string]any)
		col, _ := m["column"].(string)
		val, _ := m["value"].(string)
		val = strings.TrimSpace(val)
		if _, ok := fields[col]; !ok || seen[col] {
			return fmt.Sprintf("%q cannot be annotated.", col)
		}
		if !s.canEdit(author, table, col) { // the role file's edit fields
			return fmt.Sprintf("Your role cannot edit %q.", col)
		}
		if utf8.RuneCountInString(val) > MaxAnnotationRunes {
			return "Annotations are limited to " + strconv.Itoa(MaxAnnotationRunes) + " characters."
		}
		seen[col] = true
		edits = append(edits, edit{col, val})
	}
	recorded := s.recordedValues(table, row)
	now := s.cfg.Now()
	s.mu.Lock()
	inEffect := s.hist.annotationsAt(table, row, current)
	added := 0
	for _, e := range edits {
		from := fmt.Sprint(recorded[e.column])
		if a, ok := inEffect[e.column].(map[string]any); ok {
			from = a["value"].(string)
		}
		_, annotated := inEffect[e.column]
		if e.value == from || (e.value == "" && !annotated) {
			continue // nothing changes
		}
		label := fields[e.column]
		what := "Annotated " + label + ": " + from + " → " + e.value
		if e.value == "" {
			what = "Removed the annotation on " + label + " (recorded value: " + fmt.Sprint(recorded[e.column]) + ")"
		}
		s.hist.add(change{Table: table, Row: row, At: now, User: author.DisplayName, Column: e.column, Label: label,
			From: from, To: e.value, What: what, Annotation: true})
		added++
	}
	users := append([]user(nil), s.users...)
	s.mu.Unlock()
	if added == 0 {
		return "Nothing changed."
	}
	path := rowPath(table, row)
	paths := []string{path, path + "/history", "/api/v1/dashboard/annotations", "/api/v1/dashboard/changes"}
	for _, u := range users {
		if s.canSee(u.UserID, table, row) {
			s.push(u.UserID, map[string]any{"type": "changed", "paths": paths})
		}
	}
	return ""
}

func (u user) has(permission string) bool {
	for _, p := range u.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}

// hearing is a hearing setting from the preview data's calendars.
type hearing struct {
	ID, Title string
	Start     time.Time
	Values    map[string]any // the detail, or the calendar row when there is no detail
}

// previewHearings collects the hearings on the preview data's calendars.
func previewHearings(preview map[string]json.RawMessage) map[string]hearing {
	out := map[string]hearing{}
	for path, raw := range preview {
		if !strings.HasPrefix(path, "/api/v1/calendars/") || !strings.HasSuffix(path, "/settings") {
			continue
		}
		var items []map[string]any
		if json.Unmarshal(raw, &items) != nil {
			continue
		}
		for _, item := range items {
			id, _ := item["id"].(string)
			if id == "" {
				continue
			}
			values := item
			if detail, ok := preview["/api/v1/hearings/"+id]; ok {
				var d map[string]any
				if json.Unmarshal(detail, &d) == nil {
					values = d
				}
			}
			startText, _ := values["start"].(string)
			start, _ := time.Parse(time.RFC3339, startText)
			caption, _ := values["caseCaption"].(string)
			kind, _ := values["hearingType"].(string)
			out[id] = hearing{ID: id, Title: caption + " · " + kind, Start: start, Values: values}
		}
	}
	return out
}

// handleHearing returns a hearing, or with ?asOf= the hearing as it was then.
func (s *Server) handleHearing(w http.ResponseWriter, r *http.Request) {
	hr, ok := s.hearings[r.PathValue("id")]
	if !ok {
		// A hearing set in this session, on a case the viewer may see.
		if out, ok := s.sessionHearingDetail(r.PathValue("id"), me(s, r)); ok {
			writeJSON(w, 200, out)
			return
		}
		fail(w, 404, "no such hearing")
		return
	}
	t, sliced, err := asOf(r)
	if err != nil {
		fail(w, 400, "asOf must be an RFC 3339 instant")
		return
	}
	if !sliced {
		t = current
	}
	s.mu.Lock()
	out := s.hist.valuesAt("hearing", hr.ID, hr.Values, t)
	out["annotations"] = s.hist.annotationsAt("hearing", hr.ID, t)
	s.mu.Unlock()
	writeJSON(w, 200, out)
}

// weekZone is the fictional court's time zone with its daylight saving, as the workspace spec's
// app.timeZone gives it.
var weekZone = func() *time.Location {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return time.UTC
	}
	return loc
}()

// handleHearingWeek is the Hearing week grid: the preview calendars'
// hearings and those set in this session, for seven days from ?week= (or
// this week), on cases the viewer may see.
func (s *Server) handleHearingWeek(w http.ResponseWriter, r *http.Request) {
	from, ok := weekStart(r.URL.Query().Get("week"), s.cfg.Now(), weekZone)
	to := from.AddDate(0, 0, 7)
	month := r.URL.Query().Get("month")
	if month != "" {
		day, err := time.ParseInLocation(time.DateOnly, month, weekZone)
		if month == "now" {
			day, err = s.cfg.Now().In(weekZone), nil
		}
		from, ok = time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, weekZone), err == nil
		to = from.AddDate(0, 1, 0)
	}
	if !ok {
		fail(w, 400, "week and month must be a date, YYYY-MM-DD")
		return
	}
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	viewer := me(s, r)
	a := s.accessOf(s.current(r))
	items := []map[string]any{}
	add := func(m map[string]any) {
		if a != nil {
			m = a.role.Redact(s.cfg.Roles, "hearing", m)
		}
		items = append(items, m)
	}
	s.mu.Lock()
	for _, h := range s.hearings {
		if !in(h.Start) {
			continue
		}
		m := map[string]any{"id": h.ID}
		for _, k := range []string{"caseId", "caseCaption", "caseNumber", "hearingType", "courtroom", "officer", "start", "status", "statusLabel"} {
			if v, ok := h.Values[k]; ok {
				m[k] = v
			}
		}
		add(m)
	}
	s.mu.Unlock()
	s.cases.mu.RLock()
	var mine []struct {
		caseID string
		h      sessionHearing
	}
	for caseID, hs := range s.cases.hearings {
		for _, h := range hs {
			if in(h.Start) {
				mine = append(mine, struct {
					caseID string
					h      sessionHearing
				}{caseID, h})
			}
		}
	}
	s.cases.mu.RUnlock()
	for _, x := range mine {
		if d, ok := s.sessionHearingDetail(x.h.ID, viewer); ok {
			d["id"] = x.h.ID
			delete(d, "matters")
			add(d)
		}
	}
	sort.Slice(items, func(i, j int) bool { return fmt.Sprint(items[i]["start"]) < fmt.Sprint(items[j]["start"]) })
	out := map[string]any{"week": from.Format(time.DateOnly), "items": items}
	if month != "" {
		out["month"] = from.Format("2006-01")
	}
	writeJSON(w, 200, out)
}

// weekStart is the first day of a calendar week: the date given, or the
// Monday of now's week in loc.
func weekStart(given string, now time.Time, loc *time.Location) (time.Time, bool) {
	if given != "" {
		d, err := time.ParseInLocation(time.DateOnly, given, loc)
		return d, err == nil
	}
	n := now.In(loc)
	d := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)), true
}
