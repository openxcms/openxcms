package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"openxcms/internal/api"
)

// Every read that takes a consistency token refuses one that is not a log
// position, and says "not yet" for a write the replica has not seen, rather
// than showing the record as it was before.
func TestReadsWaitForTheWrite(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	caseID, filingID := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	mustCommit(t, wp, clerk, map[string]any{"type": "hearing.set", "requestId": "h", "target": map[string]string{"list": caseID}})
	wp.waitReplica(t, "")
	one := func(sql string) (out string) {
		t.Helper()
		if err := wp.replica.Pool.QueryRow(wp.ctx, sql, caseID).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	hearing := one(`SELECT hearing_id::text FROM hearing WHERE case_id::text = $1 LIMIT 1`)
	party := one(`SELECT party_id::text FROM case_participation WHERE case_id::text = $1 LIMIT 1`)
	paths := []string{"/me", "/cases/" + caseID, "/cases/" + caseID + "/documents", "/cases/" + caseID + "/history", "/cases/" + caseID + "/order-draft?packet=GC-ORDER-PACKET",
		"/case-lists", "/case-lists/recent/cases", "/case-filter-options", "/hearings/" + hearing, "/hearings/" + hearing + "/history", "/hearing-week", "/calendars", "/calendar-filter-options",
		"/parties/" + party, "/party-lists", "/party-lists/frequent/parties", "/ledgers", "/ledgers/fees/accounts", "/deadline-lists", "/deadline-lists/overdue/cases", "/search?q=pet",
		"/queues", "/queues/intake/tasks", "/tasks/filing-" + filingID, "/filings/" + filingID, "/filings/" + filingID + "/items/1", "/conversations", "/conversations/court-notices"}
	asked := 0
	for _, path := range paths {
		join := "?"
		if strings.Contains(path, "?") {
			join = "&"
		}
		for _, token := range []string{"ñ", "0/", "/0", "0/0/0", "0/G", "' OR 1=1", "\u200b0/1", "０/1", strings.Repeat("F", 9) + "/0"} {
			code := clerk.do("GET", path+join+"lsn="+url.QueryEscape(token), "", nil, nil)
			if code == 200 { // this read takes no token
				break
			}
			if code != 400 {
				t.Errorf("%s with the token %q: %d", path, token, code)
			}
			asked++
		}
		if code := clerk.do("GET", path+join+"lsn=FFFFFFF/0", "", nil, nil); code != 503 && code != 200 {
			t.Errorf("%s ahead of the replica: %d", path, code)
		}
	}
	if asked < 15*9 {
		t.Errorf("only %d reads checked their token", asked)
	}
}

// What the stand-in refuses is passed on by every list that joins it. When
// there is no stand-in, as in production, the court's own records are listed.
func TestStandInRefuses(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.apiNow = wp.proc.Now
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(`{"error":"no té ñ"}`))
	}))
	defer hs.Close()
	u, _ := url.Parse(hs.URL)
	base := startAPIWith(t, wp, u)
	clerk := wp.client(t, base, rosaU)
	paths := []string{"/case-lists", "/case-lists/recent/cases", "/case-filter-options", "/calendar-filter-options", "/party-lists", "/party-lists/frequent/parties",
		"/deadline-lists", "/deadline-lists/overdue/cases", "/search?q=pet", "/conversations",
		"/dashboard/flags", "/dashboard/annotations", "/dashboard/changes", "/bookmarks", "/notices", "/hearing-week", "/calendars"}
	for _, path := range paths {
		var out map[string]any
		if code := clerk.do("GET", path, "", nil, &out); code != http.StatusTeapot || out["error"] != "no té ñ" {
			t.Errorf("%s: %d %v", path, code, out)
		}
	}
	hs.Close()
	for _, path := range paths {
		if code := clerk.do("GET", path, "", nil, nil); code != http.StatusOK {
			t.Errorf("%s without the stand-in: %d", path, code)
		}
	}
}

// Notes, annotations, and bookmarks at their edges: refused for a record
// that is not there or not to be seen, kept in order, and never lost.
func TestAnnotationEdges(t *testing.T) {
	wp := newWritePath(t)
	if wp.annot == nil {
		t.Skip("set OPENXCMS_TEST_ANNOTATION_URL (scripts/dev-db.sh env)")
	}
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	filer, clerk, manager := wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager)
	caseID, filingID := openCase(t, wp, filer, clerk, manager)
	mustCommit(t, wp, clerk, map[string]any{"type": "hearing.set", "requestId": "h", "target": map[string]string{"list": caseID}})
	wp.waitReplica(t, "")
	var hearing string
	if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT hearing_id::text FROM hearing WHERE case_id::text = $1 LIMIT 1`, caseID).Scan(&hearing); err != nil {
		t.Fatal(err)
	}
	n := 0
	run := func(c *apiClient, typ, id string, input map[string]any) map[string]any {
		t.Helper()
		n++
		code, cmd := c.command(map[string]any{"type": typ, "requestId": fmt.Sprint("ae-", n), "target": map[string]string{"list": id}, "input": input})
		if code != 202 {
			t.Fatalf("%s %v: %d", typ, input, code)
		}
		return c.outcome(cmd)
	}
	reason := func(ev map[string]any, want string) {
		t.Helper()
		if why, _ := ev["reason"].(string); ev["outcome"] != "rejected" || !strings.Contains(why, want) {
			t.Errorf("%v, want a rejection with %q", ev, want)
		}
	}
	mark := func(table, row string, on any) map[string]any {
		return map[string]any{"table": table, "row": row, "on": on}
	}
	task := "filing-" + filingID
	// Bookmarks list by kind, then by title whatever its capitals.
	for _, b := range [][2]string{{"task", task}, {"hearing", hearing}, {"court_case", caseID}} {
		if ev := run(clerk, "bookmark.set", b[1], mark(b[0], b[1], true)); ev["outcome"] != "committed" {
			t.Fatalf("bookmark %v: %v", b, ev)
		}
	}
	var marks []map[string]any
	clerk.do("GET", "/bookmarks", "", nil, &marks)
	var groups []string
	for _, m := range marks {
		groups = append(groups, m["group"].(string))
	}
	if !slices.Equal(groups, []string{"Cases", "Hearings", "Tasks"}) {
		t.Errorf("bookmarks by group: %v", groups)
	}
	reason(run(clerk, "bookmark.set", caseID, mark("court_case", caseID, "sí")), "whether it is on")
	reason(run(clerk, "bookmark.set", caseID, map[string]any{"table": "court_case", "row": caseID, "on": true, "ñ": 1}), "has only")

	// A full shelf takes no more, but still gives back.
	if _, err := wp.annot.Pool.Exec(wp.ctx, `INSERT INTO user_note (note_id, table_name, row_id, body, user_id, request_id, is_bookmark)
		SELECT g, 'court_case', g, '', $1, g, true FROM (SELECT gen_random_uuid() AS g FROM generate_series(1, $2)) x`, manager.user, api.MaxBookmarks); err != nil {
		t.Fatal(err)
	}
	reason(run(manager, "bookmark.set", caseID, mark("court_case", caseID, true)), "at most 200 bookmarks")
	if ev := run(manager, "bookmark.set", caseID, mark("court_case", caseID, false)); ev["outcome"] != "committed" {
		t.Errorf("taking back a bookmark: %v", ev)
	}
	marks = nil
	if manager.do("GET", "/bookmarks", "", nil, &marks); len(marks) != 0 {
		t.Errorf("bookmarks of records that are not there are listed: %d", len(marks))
	}

	// The dashboard shows the newest six, each cut at 80 characters.
	long := strings.Repeat("王", 81)
	for i := range 8 {
		run(manager, "note.flag", caseID, map[string]any{"table": "court_case", "text": fmt.Sprint(i, long)})
		run(manager, "annotation.set", caseID, map[string]any{"table": "court_case", "changes": []any{map[string]any{"column": "judge", "value": fmt.Sprint(i, long[:3*79])}}})
	}
	run(manager, "annotation.set", caseID, map[string]any{"table": "court_case", "changes": []any{map[string]any{"column": "judge", "value": " \t"}}})
	for path, first := range map[string]string{"/dashboard/flags": "7" + strings.Repeat("王", 79) + "…", "/dashboard/annotations": "Withdrew the annotation of Judge"} {
		var tiles []map[string]any
		clerk.do("GET", path, "", nil, &tiles)
		if len(tiles) != 6 {
			t.Errorf("%s has %d lines", path, len(tiles))
			continue
		}
		if raw, _ := json.Marshal(tiles[0]); !strings.Contains(string(raw), first) {
			t.Errorf("%s starts with %s", path, raw)
		}
	}
	reason(run(clerk, "annotation.set", task, map[string]any{"table": "task", "changes": []any{}}), "Only cases and parties")

	// Sealed: the clerk without that right can no longer add to it, and what
	// is on it leaves every list; the count of what is new leaves it out too.
	var before, after struct{ Count int }
	run(clerk, "note.flag", caseID, map[string]any{"table": "court_case", "text": "ñ"})
	manager.do("GET", "/notices", "", nil, &before)
	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "seal", "target": map[string]string{"list": caseID}, "input": map[string]string{"authority": "Fictional Order"}})
	wp.waitReplica(t, "")
	hidden := manager // an examiner is outside a seal's audience
	if code := hidden.do("GET", "/cases/"+caseID, "", nil, nil); code != 404 {
		t.Fatalf("an examiner reads the sealed case: %d", code)
	}
	for _, b := range [][2]string{{"court_case", caseID}, {"hearing", hearing}, {"task", task}} {
		reason(run(hidden, "bookmark.set", b[1], mark(b[0], b[1], true)), "only a record you can see")
	}
	reason(run(hidden, "annotation.set", caseID, map[string]any{"table": "court_case", "changes": []any{map[string]any{"column": "judge", "value": "x"}}}), "known case or party")
	reason(run(hidden, "note.add", caseID, map[string]any{"table": "court_case", "text": "x"}), "known case, party, or task")
	reason(run(hidden, "task.pause", task, map[string]any{"until": "2027-02-03", "reason": "x"}), "Only a task you can see")
	reason(run(hidden, "concern.clear", task, map[string]any{"code": "x", "reason": "x"}), "Only a filing you can see")
	hidden.do("GET", "/notices", "", nil, &after)
	for _, path := range []string{"/dashboard/flags", "/dashboard/annotations", "/bookmarks"} {
		var tiles []any
		if hidden.do("GET", path, "", nil, &tiles); len(tiles) != 0 {
			t.Errorf("%s shows a sealed case: %v", path, tiles)
		}
	}
	if before.Count == 0 || after.Count >= before.Count {
		t.Errorf("%d notices of a sealed case, %d before", after.Count, before.Count)
	}
}

// Finding groups and roles by any part of their names, and what a group or
// role page counts.
func TestAdminLists(t *testing.T) {
	wp := newWritePath(t)
	wp.enforceRoles = true
	base := startAPI(t, wp)
	admin := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, systemAdmin)}
	ids := map[string]string{}
	for _, name := range []string{"Turno de noche ñ", "夜間受付", "Zoë's \"desk\" <b>"} {
		ids[name] = fmt.Sprint(admin.must("group.create", "", map[string]any{"name": name, "description": "Descripción de " + name})["groupId"])
	}
	list := func(path string) (out []map[string]any) {
		t.Helper()
		if code := admin.do("GET", path, "", nil, &out); code != 200 {
			t.Errorf("%s: %d", path, code)
		}
		return out
	}
	for q, want := range map[string]int{"turno": 1, "TURNO": 1, "夜間": 1, "desk": 1, "zoë": 1, "nada que ver": 0, "%": 0, "_": 0} {
		if got := list("/admin/search?kind=group&q=" + url.QueryEscape(q)); len(got) != want {
			t.Errorf("groups like %q: %v", q, got)
		}
	}
	if got := list("/admin/search?kind=role&q=cle"); len(got) == 0 {
		t.Error("no role starts with cle")
	}
	counts := map[string]float64{}
	for _, l := range list("/admin/group-lists") {
		counts[l["id"].(string)] = l["count"].(float64)
	}
	for id, n := range counts {
		if got := list("/admin/group-lists/" + id + "/groups"); float64(len(got)) != n {
			t.Errorf("the list %s has %d groups and says %v", id, len(got), n)
		}
	}
	if counts["empty"] < 3 || counts["no-roles"] < 3 {
		t.Errorf("new groups are not counted: %v", counts)
	}
	for _, g := range list("/admin/group-lists/no-roles/groups") {
		if g["roles"] != "No roles" {
			t.Errorf("a group without roles gives %v", g["roles"])
		}
	}
	for _, l := range list("/admin/role-lists") {
		for _, r := range list("/admin/role-lists/" + l["id"].(string) + "/roles") {
			admin.read("/admin/roles/" + url.PathEscape(r["id"].(string)))
		}
	}
	for _, id := range ids {
		if id != "<nil>" {
			admin.read("/admin/groups/" + id)
		}
	}
}
