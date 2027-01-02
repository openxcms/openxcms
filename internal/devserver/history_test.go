package devserver

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"openxcms/internal/devdata"
)

// harnessWithoutAnnotate is a harness whose users lack the annotate right.
func harnessWithoutAnnotate(t *testing.T) *harness {
	t.Helper()
	raw, err := os.ReadFile("../../ui/preview/clerk.preview.json")
	if err != nil {
		t.Fatal(err)
	}
	var preview map[string]json.RawMessage
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	var users []map[string]any
	_ = json.Unmarshal(preview["/api/v1/dev/users"], &users)
	for _, u := range users {
		delete(u, "permissions")
	}
	preview["/api/v1/dev/users"], _ = json.Marshal(users)
	s, err := New(Config{Base: "/workspace", Preview: preview, Data: testData})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, srv: httptest.NewServer(s.Handler())}
	t.Cleanup(h.srv.Close)
	return h
}

// caseWithJudgeChange finds a nonconfidential case whose generated history
// reassigns the judge and moves the state on.
func caseWithJudgeChange(t *testing.T) (devdata.Case, []string) {
	for _, c := range testData.Cases {
		states := devdata.PracticeStates(c.Practice)
		if c.Confidential || devdata.Hash(c.ID)%3 != 0 || len(states) == 0 || c.State == states[0] {
			continue
		}
		return c, states
	}
	t.Fatal("no case with a judge reassignment and a state change")
	return devdata.Case{}, nil
}

func asOfPath(path string, at time.Time) string {
	return path + "?asOf=" + url.QueryEscape(at.Format(time.RFC3339Nano))
}

func TestCaseHistoryAndTimeSlices(t *testing.T) {
	h := newHarness(t)
	daniel := h.as(danielID)
	c, states := caseWithJudgeChange(t)

	var changes []historyItem
	daniel.do("GET", "/cases/"+c.ID+"/history", nil, &changes)
	if len(changes) < 3 {
		t.Fatalf("history %+v", changes)
	}
	for i := 1; i < len(changes); i++ {
		if changes[i].At.After(changes[i-1].At) {
			t.Fatal("history is not newest first")
		}
	}
	if oldest := changes[len(changes)-1]; !strings.HasPrefix(oldest.What, "Case opened") {
		t.Fatalf("oldest change %+v", oldest)
	}
	var judge historyItem
	for _, ch := range changes {
		if ch.Column == "judge" {
			judge = ch
		}
	}
	if judge.To != c.Judge || judge.From == c.Judge || judge.User == "" {
		t.Fatalf("judge change %+v", judge)
	}

	var now, before, opening map[string]any
	daniel.do("GET", "/cases/"+c.ID, nil, &now)
	daniel.do("GET", asOfPath("/cases/"+c.ID, judge.At.Add(-time.Second)), nil, &before)
	daniel.do("GET", asOfPath("/cases/"+c.ID, c.Opened), nil, &opening)
	if now["judge"] != c.Judge || before["judge"] != judge.From {
		t.Fatalf("judge now %v, before reassignment %v; want %s and %s", now["judge"], before["judge"], c.Judge, judge.From)
	}
	if opening["stateLabel"] != states[0] || now["stateLabel"] != c.State {
		t.Fatalf("state at opening %v, now %v", opening["stateLabel"], now["stateLabel"])
	}
	if len(opening["docket"].([]any)) >= len(now["docket"].([]any)) {
		t.Fatal("a time slice should hide docket entries entered later")
	}
	if code := daniel.do("GET", "/cases/"+c.ID+"?asOf=yesterday", nil, nil); code != 400 {
		t.Fatalf("malformed asOf: HTTP %d", code)
	}
}

func TestAnnotationsOverlayAndHistory(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	c, _ := caseWithJudgeChange(t)
	target := map[string]string{"view": "cases", "list": c.ID}
	daniel.subscribe("cases/reading", "court_case/"+c.ID)

	rosa.command("annotation.set", "a-1", target, map[string]any{"table": "court_case", "changes": []any{
		map[string]any{"column": "judge", "value": "Hon. T. Annotated"},
	}})
	if ev := rosa.wait("outcome", rosa.outcomeOf("a-1")); ev["outcome"] != "committed" {
		t.Fatalf("outcome %v", ev)
	}
	daniel.wait("case changed", recordChangedHas("court_case/"+c.ID))

	var detail struct {
		Judge       string
		Annotations map[string]struct {
			Value, By string
			At        time.Time
		}
	}
	daniel.do("GET", "/cases/"+c.ID, nil, &detail)
	ann := detail.Annotations["judge"]
	if detail.Judge != c.Judge || ann.Value != "Hon. T. Annotated" || ann.By != "Rosa Okafor" {
		t.Fatalf("recorded judge %q, annotation %+v", detail.Judge, ann)
	}

	var changes []historyItem
	daniel.do("GET", "/cases/"+c.ID+"/history", nil, &changes)
	var annChange historyItem
	for _, ch := range changes {
		if ch.Annotation {
			annChange = ch
		}
	}
	if annChange.From != c.Judge || annChange.To != "Hon. T. Annotated" || !strings.HasPrefix(annChange.What, "Annotated Judge") {
		t.Fatalf("annotation in history: %+v", annChange)
	}

	// A time slice before the annotation shows no annotation.
	var before struct{ Annotations map[string]any }
	daniel.do("GET", asOfPath("/cases/"+c.ID, annChange.At.Add(-time.Second)), nil, &before)
	if len(before.Annotations) != 0 {
		t.Fatalf("annotation visible before it was made: %v", before.Annotations)
	}

	// The dashboard's annotations tile lists it.
	var tile []tileItem
	daniel.do("GET", "/dashboard/annotations", nil, &tile)
	if len(tile) == 0 || tile[0].ID != c.ID || tile[0].Kind != "case" || tile[0].User != "Rosa Okafor" {
		t.Fatalf("annotations tile %+v", tile)
	}

	// Clearing it restores the recorded value and is itself in the history.
	daniel.command("annotation.set", "a-2", target, map[string]any{"table": "court_case", "changes": []any{map[string]any{"column": "judge", "value": ""}}})
	if ev := daniel.wait("clear", daniel.outcomeOf("a-2")); ev["outcome"] != "committed" {
		t.Fatalf("clear: %v", ev)
	}
	detail.Annotations = nil
	daniel.do("GET", "/cases/"+c.ID, nil, &detail)
	if len(detail.Annotations) != 0 {
		t.Fatalf("annotation not cleared: %+v", detail.Annotations)
	}
	daniel.do("GET", "/cases/"+c.ID+"/history", nil, &changes)
	if !strings.HasPrefix(changes[0].What, "Removed the annotation on Judge") || changes[0].User != "Daniel Whitfield" {
		t.Fatalf("newest change %+v", changes[0])
	}

	// Rejections.
	rejects := map[string]map[string]any{
		"unknown column":   {"table": "court_case", "changes": []any{map[string]any{"column": "caption", "value": "x"}}},
		"not annotatable":  {"table": "task", "changes": []any{map[string]any{"column": "title", "value": "x"}}},
		"too long":         {"table": "court_case", "changes": []any{map[string]any{"column": "judge", "value": strings.Repeat("x", MaxAnnotationRunes+1)}}},
		"nothing changes":  {"table": "court_case", "changes": []any{map[string]any{"column": "judge", "value": c.Judge}}},
		"no changes given": {"table": "court_case"},
	}
	for name, input := range rejects {
		id := "r-" + name
		rosa.command("annotation.set", id, target, input)
		if ev := rosa.wait(name, rosa.outcomeOf(id)); ev["outcome"] != "rejected" {
			t.Errorf("%s accepted: %v", name, ev)
		}
	}
}

func TestAnnotateNeedsTheRight(t *testing.T) {
	h := harnessWithoutAnnotate(t)
	rosa := h.as(rosaID)
	var me struct{ Permissions []string }
	rosa.do("GET", "/me", nil, &me)
	if len(me.Permissions) != 0 {
		t.Fatalf("permissions %v", me.Permissions)
	}
	c, _ := caseWithJudgeChange(t)
	rosa.command("annotation.set", "p-1", map[string]string{"list": c.ID}, map[string]any{"table": "court_case", "changes": []any{map[string]any{"column": "judge", "value": "x"}}})
	if ev := rosa.wait("outcome", rosa.outcomeOf("p-1")); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "right to annotate") {
		t.Fatalf("annotation without the right: %v", ev)
	}
}

func TestPartyAndHearingHistory(t *testing.T) {
	h := newHarness(t)
	daniel := h.as(danielID)
	var p devdata.Party
	for _, x := range testData.Parties {
		if len(testData.CasesOf(x.ID)) > 0 && devdata.Hash(x.ID)%3 == 0 {
			p = x
			break
		}
	}
	var changes []historyItem
	daniel.do("GET", "/parties/"+p.ID+"/history", nil, &changes)
	var moved historyItem
	for _, ch := range changes {
		if ch.Column == "address" {
			moved = ch
		}
	}
	if moved.To != devdata.AddressOf(p.ID, 0) {
		t.Fatalf("address change %+v in %+v", moved, changes)
	}
	var now, before map[string]any
	daniel.do("GET", "/parties/"+p.ID, nil, &now)
	daniel.do("GET", asOfPath("/parties/"+p.ID, moved.At.Add(-time.Second)), nil, &before)
	if now["address"] != moved.To || before["address"] != moved.From || now["phone"] == "" {
		t.Fatalf("address now %v, before %v", now["address"], before["address"])
	}

	// Hearings from the preview data have histories and time slices too.
	var hearing map[string]any
	daniel.do("GET", "/hearings/h-7", nil, &hearing)
	daniel.do("GET", "/hearings/h-7/history", nil, &changes)
	var interp historyItem
	for _, ch := range changes {
		if ch.Column == "interpreter" {
			interp = ch
		}
	}
	if interp.To == "" || hearing["interpreter"] != interp.To {
		t.Fatalf("hearing %v, interpreter change %+v", hearing["interpreter"], interp)
	}
	daniel.do("GET", asOfPath("/hearings/h-7", interp.At.Add(-time.Second)), nil, &hearing)
	if hearing["interpreter"] != "Not requested" {
		t.Fatalf("interpreter before the request: %v", hearing["interpreter"])
	}
	if code := daniel.do("GET", "/hearings/nope", nil, nil); code != 404 {
		t.Fatalf("unknown hearing: HTTP %d", code)
	}
}

func TestDashboardTiles(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)

	var msgs []tileItem
	rosa.do("GET", "/dashboard/messages", nil, &msgs)
	if len(msgs) == 0 || msgs[0].Conv != "u-"+danielID || !msgs[0].Unread || msgs[0].Author != "Daniel Whitfield" {
		t.Fatalf("messages tile %+v", msgs)
	}

	daniel.command("note.flag", "d-1", map[string]string{"list": "t-103"}, map[string]any{"table": "task", "text": "Check the fee.", "recipients": []any{map[string]any{"kind": "user", "id": rosaID}}})
	daniel.wait("flag", daniel.outcomeOf("d-1"))
	rosa.wait("flags tile changed", changedHas("/api/v1/dashboard/flags"))
	var flags []tileItem
	rosa.do("GET", "/dashboard/flags", nil, &flags)
	if len(flags) != 1 || flags[0].Kind != "task" || flags[0].ID != "t-103" || !flags[0].Unseen || flags[0].By != "Daniel Whitfield" {
		t.Fatalf("flags tile %+v", flags)
	}
	daniel.do("GET", "/dashboard/flags", nil, &flags)
	if len(flags) != 0 {
		t.Fatalf("a flag to Rosa shows on Daniel's dashboard: %+v", flags)
	}

	var changes []tileItem
	rosa.do("GET", "/dashboard/changes", nil, &changes)
	if len(changes) != dashboardLimit {
		t.Fatalf("changes tile has %d lines", len(changes))
	}
	for i := 1; i < len(changes); i++ {
		if changes[i].At.After(changes[i-1].At) {
			t.Fatal("changes tile is not newest first")
		}
	}
	// Daniel cannot see confidential cases, so their changes are not on his dashboard.
	daniel.do("GET", "/dashboard/changes", nil, &changes)
	for _, ch := range changes {
		if ch.Kind == "case" {
			for _, c := range testData.Cases {
				if c.ID == ch.ID && c.Confidential {
					t.Fatalf("confidential case %s on Daniel's dashboard", c.Number)
				}
			}
		}
	}
}

func TestHistoricalReadOnlyMarksReturnedNotesSeen(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	c, _ := caseWithJudgeChange(t)
	for _, tc := range []struct{ table, row, path string }{
		{"court_case", c.ID, "/cases/" + c.ID}, {"party", c.Parties[0].PartyID, "/parties/" + c.Parties[0].PartyID},
	} {
		before := daniel.notices()
		rosa.command("note.add", tc.table, map[string]string{"list": tc.row}, map[string]any{"table": tc.table, "text": "A new fictional note."})
		if ev := rosa.wait("note", rosa.outcomeOf(tc.table)); ev["outcome"] != "committed" {
			t.Fatal(ev)
		}
		var view struct{ Notes []threadNote }
		daniel.do("GET", asOfPath(tc.path, c.Opened), nil, &view)
		if len(view.Notes) != 0 || daniel.notices() != before+1 {
			t.Fatalf("%s historical read consumed an unread note", tc.table)
		}
		daniel.do("GET", tc.path, nil, &view)
		if len(view.Notes) != 1 || daniel.notices() != before {
			t.Fatalf("%s current read failed to mark note seen", tc.table)
		}
	}
}

func TestHearingWeek(t *testing.T) {
	h := newHarness(t)
	daniel := h.as(danielID)
	var week struct {
		Week  string           `json:"week"`
		Items []map[string]any `json:"items"`
	}
	if code := daniel.do("GET", "/hearing-week?week=2027-03-15", nil, &week); code != 200 {
		t.Fatalf("hearing week: %d", code)
	}
	if week.Week != "2027-03-15" || len(week.Items) < 4 {
		t.Fatalf("week %q has %d hearings, want the four on 16 March", week.Week, len(week.Items))
	}
	ids := map[any]bool{}
	for i, it := range week.Items {
		ids[it["id"]] = true
		if i > 0 && it["start"].(string) < week.Items[i-1]["start"].(string) {
			t.Errorf("hearings are not in time order: %v", week.Items)
		}
	}
	if !ids["h-7"] || !ids["h-10"] {
		t.Errorf("hearing week lacks h-7 or h-10: %v", ids)
	}
	if daniel.do("GET", "/hearing-week?week=2027-03-22", nil, &week); len(week.Items) != 0 && week.Items[0]["id"] == "h-7" {
		t.Errorf("the next week shows 16 March's hearings")
	}
	if code := daniel.do("GET", "/hearing-week?week=March", nil, nil); code != 400 {
		t.Errorf("a bad week answered %d, want 400", code)
	}
	// Without a week, the Monday of the current week.
	daniel.do("GET", "/hearing-week", nil, &week)
	d, err := time.Parse(time.DateOnly, week.Week)
	if err != nil || d.Weekday() != time.Monday {
		t.Errorf("default week %q is not a Monday", week.Week)
	}
}

func TestWeekStart(t *testing.T) {
	la, _ := time.LoadLocation("America/Los_Angeles")
	// Sunday evening in Los Angeles is Monday in UTC: the week is still the one before.
	sun := time.Date(2027, 3, 22, 3, 0, 0, 0, time.UTC)
	if d, _ := weekStart("", sun, la); d.Format(time.DateOnly) != "2027-03-15" {
		t.Errorf("week of Sunday 21 March = %s, want 2027-03-15", d.Format(time.DateOnly))
	}
	if d, _ := weekStart("", time.Date(2027, 3, 15, 12, 0, 0, 0, la), la); d.Format(time.DateOnly) != "2027-03-15" {
		t.Errorf("week of a Monday = %s", d.Format(time.DateOnly))
	}
}

// TestOpenedTasksAreNoLongerNew: a task is new (bold) to each user until
// that user opens it.
func TestOpenedTasksAreNoLongerNew(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	isNew := func(ss *session) bool {
		t.Helper()
		var rows []map[string]any
		ss.do("GET", "/queues/intake/tasks", nil, &rows)
		for _, r := range rows {
			if r["id"] == "t-102" {
				return r["isNew"] == true
			}
		}
		t.Fatal("t-102 is not in the intake queue")
		return false
	}
	if !isNew(rosa) || !isNew(daniel) {
		t.Fatal("t-102 should start new to both users")
	}
	rosa.do("GET", "/tasks/t-102", nil, nil)
	rosa.wait("queue list changed", changedHas("/api/v1/queues/intake/tasks"))
	if isNew(rosa) {
		t.Error("t-102 is still new to the user who opened it")
	}
	if !isNew(daniel) {
		t.Error("opening t-102 made it read for another user")
	}
}

// TestCourtOnlyCommandsAreRejected: the stand-in does not pretend to record
// hearing outcomes or deadlines on its example cases.
func TestCourtOnlyCommandsAreRejected(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	rosa.command("deadline.satisfy", "ds-1", map[string]string{"view": "cases", "list": "c-42"}, map[string]any{"deadline": "x"})
	ev := rosa.wait("outcome", rosa.outcomeOf("ds-1"))
	if ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "Example cases") {
		t.Fatalf("deadline.satisfy on an example case: %v", ev)
	}
}

// Servers in the tests share one generated history. A change on one must not
// reach another, whichever list it lands in.
func TestHistoryCloneIsIndependent(t *testing.T) {
	at := func(d int) time.Time { return time.Date(2027, 1, d, 9, 0, 0, 0, time.UTC) }
	h := &history{byRow: map[string][]change{}}
	h.all = make([]change, 0, 20) // room to grow in place, which must not be used
	h.push(change{Table: "court_case", Row: "a", At: at(1), What: "first"})
	h.push(change{Table: "court_case", Row: "a", At: at(5), What: "last"})
	one, two := h.clone(), h.clone()
	one.add(change{Table: "court_case", Row: "a", At: at(3), What: "only in one"})
	two.add(change{Table: "court_case", Row: "b", At: at(2), What: "only in two"})
	if len(h.all) != 2 || h.all[1].What != "last" || len(h.byRow) != 1 || len(h.byRow["court_case/a"]) != 2 {
		t.Errorf("the original changed: %+v", h)
	}
	if len(one.all) != 3 || one.all[1].What != "only in one" || len(one.byRow["court_case/a"]) != 3 || len(two.byRow["court_case/a"]) != 2 || two.all[1].What != "only in two" {
		t.Errorf("the copies mixed: %+v %+v", one, two)
	}
}
