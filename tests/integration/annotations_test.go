package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"openxcms/internal/engine"
)

// Notes, flags, annotations, and bookmarks on records of the write path
// (ADR 0018, ADR 0027): the API writes them to the court's annotation
// database directly, pushes them live to users who may see the record, and
// shows them on the record and the dashboard. The court's notices to a
// filer are kept for the filer's inbox.
func TestAnnotationsOnTheWritePath(t *testing.T) {
	wp := newWritePath(t)
	if wp.annot == nil {
		t.Skip("set OPENXCMS_TEST_ANNOTATION_URL (scripts/dev-db.sh env)")
	}
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	filer := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	examiner := wp.client(t, base, configManager)
	watch := wp.client(t, base, configManager) // the examiner's second window
	run := func(c *apiClient, typ, req string, target map[string]string, input map[string]any) map[string]any {
		t.Helper()
		cmd := map[string]any{"type": typ, "requestId": req, "target": target}
		if input != nil {
			cmd["input"] = input
		}
		code, id := c.command(cmd)
		if code != 202 {
			t.Fatalf("%s: %d", typ, code)
		}
		return c.outcome(id)
	}
	d := mustJSON(t, "../../definitions/examples/conservatorship-estate.v3.yaml")
	if ev := run(examiner, "caseType.publish", "pub", map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}, map[string]any{"definition": d}); ev["outcome"] != "committed" {
		t.Fatalf("publish %v", ev)
	}
	_, id := filer.command(map[string]any{"type": "filing.submit", "requestId": "pet", "input": wp.packet(t, "GC-PETITION-PACKET")})
	task := "filing-" + filer.outcome(id)["filingId"].(string)
	// Rosa sets the task aside until Wednesday: last in her list, unchanged
	// in the examiner's, and back when she takes it up again.
	mine := func(c *apiClient) map[string]any {
		t.Helper()
		var rows []map[string]any
		c.do("GET", "/queues/intake/tasks", "", nil, &rows)
		for _, r := range rows {
			if r["id"] == task {
				return r
			}
		}
		t.Fatalf("no task in %v", rows)
		return nil
	}
	aside := map[string]any{"until": "2027-02-03", "reason": "Fictional: waiting for the filer."}
	if ev := run(clerk, "task.pause", "pause0", map[string]string{"list": task}, map[string]any{"until": "2027-02-01"}); ev["outcome"] != "rejected" {
		t.Errorf("set aside until today: %v", ev)
	}
	for range 2 { // the same request again changes nothing
		if ev := run(clerk, "task.pause", "pause1", map[string]string{"list": task}, aside); ev["outcome"] != "committed" {
			t.Fatalf("pause %v", ev)
		}
	}
	if r := mine(clerk); r["paused"] != true || r["dueGroup"] != "Set aside" || r["pausedUntil"] != "2027-02-03" {
		t.Errorf("set aside %v", r)
	}
	if r := mine(examiner); r["paused"] != nil {
		t.Errorf("the examiner sees that Rosa set it aside: %v", r)
	}
	if ev := run(clerk, "task.resume", "resume1", map[string]string{"list": task}, nil); ev["outcome"] != "committed" {
		t.Errorf("resume %v", ev)
	}
	if r := mine(clerk); r["paused"] != nil {
		t.Errorf("still set aside %v", r)
	}
	ev := run(clerk, "filing.accept", "acc", map[string]string{"list": task}, nil)
	caseID, lsn := ev["caseId"].(string), ev["lsn"].(string)
	clerk.do("GET", "/cases/"+caseID+"?lsn="+lsn, "", nil, nil)

	// A note on the case: the examiner's window that shows it hears of it,
	// with a notice; reading the case marks it seen.
	if err := watch.events.Write(wp.ctx, websocket.MessageText, []byte(`{"type":"subscribe","pane":"cases/reading","rows":[{"table":"court_case","row":"`+caseID+`"}]}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	var before struct{ Count int }
	examiner.do("GET", "/notices", "", nil, &before)
	note := run(clerk, "note.add", "n1", map[string]string{"list": caseID}, map[string]any{"table": "court_case", "text": "Fictional: call the petitioner about the bond."})
	if note["outcome"] != "committed" {
		t.Fatalf("note %v", note)
	}
	again := run(clerk, "note.add", "n1", map[string]string{"list": caseID}, map[string]any{"table": "court_case", "text": "Fictional: call the petitioner about the bond."})
	if again["commandId"] != note["commandId"] || again["outcome"] != "committed" {
		t.Errorf("repeat %v, first %v", again, note)
	}
	rc := watch.next("recordChanged", 5*time.Second, func(ev map[string]any) bool { return recordChangedFor(ev, "court_case", caseID) })
	if _, has := rc["lsn"]; has {
		t.Errorf("an annotation change carries an LSN: %v", rc)
	}
	watch.next("note notice", 5*time.Second, func(ev map[string]any) bool {
		return ev["type"] == "notice" && strings.Contains(ev["text"].(string), "Rosa Okafor added a note to GC-CONS-ESTATE-2027-000001")
	})
	var after struct{ Count int }
	examiner.do("GET", "/notices", "", nil, &after)
	if after.Count != before.Count+1 {
		t.Errorf("notices %d then %d", before.Count, after.Count)
	}
	var cs map[string]any
	examiner.do("GET", "/cases/"+caseID, "", nil, &cs)
	notes := cs["notes"].([]any)
	if len(notes) != 1 || notes[0].(map[string]any)["author"] != "Rosa Okafor" || notes[0].(map[string]any)["mine"] != false {
		t.Errorf("notes %v", notes)
	}
	examiner.do("GET", "/notices", "", nil, &after)
	if after.Count != before.Count {
		t.Errorf("after reading, notices %d, want %d", after.Count, before.Count)
	}
	var out map[string]any
	clerk.do("GET", "/commands/"+note["commandId"].(string), "", nil, &out)
	if out["outcome"] != "committed" {
		t.Errorf("GET outcome %v", out)
	}

	// A flag on the task to the filer alone.
	if ev := run(clerk, "note.add", "n2", map[string]string{"list": caseID}, map[string]any{"table": "court_case", "text": "x", "recipients": []any{}}); ev["outcome"] != "rejected" {
		t.Errorf("note with recipients %v", ev)
	}
	flag := run(clerk, "note.flag", "f1", map[string]string{"list": task}, map[string]any{"table": "task", "text": "Fictional: the bond amount looks low.",
		"recipients": []any{map[string]string{"kind": "user", "id": celia}}})
	if flag["outcome"] != "committed" {
		t.Fatalf("flag %v", flag)
	}
	filer.notice("Rosa Okafor flagged")
	var flags []map[string]any
	filer.do("GET", "/dashboard/flags", "", nil, &flags)
	if len(flags) == 0 || flags[0]["id"] != task || flags[0]["unseen"] != true || flags[0]["by"] != "Rosa Okafor" {
		t.Errorf("filer's flags %v", flags)
	}
	examiner.do("GET", "/dashboard/flags", "", nil, &flags)
	for _, f := range flags {
		if f["id"] == task {
			t.Errorf("the examiner sees a flag to the filer: %v", f)
		}
	}
	var detail map[string]any
	filer.do("GET", "/tasks/"+task, "", nil, &detail)
	if ns := detail["notes"].([]any); len(ns) != 1 || ns[0].(map[string]any)["tag"] != "Flagged to Celia Moreno" {
		t.Errorf("task notes %v", detail["notes"])
	}

	// An annotation of the case's judge, then a bookmark, on and off.
	if ev := run(clerk, "annotation.set", "a1", map[string]string{"list": caseID}, map[string]any{"table": "court_case",
		"changes": []any{map[string]string{"column": "judge", "value": "Fictional: Hon. A. Example"}}}); ev["outcome"] != "committed" {
		t.Fatalf("annotate %v", ev)
	}
	if ev := run(filer, "annotation.set", "a2", map[string]string{"list": caseID}, map[string]any{"table": "court_case",
		"changes": []any{map[string]string{"column": "judge", "value": "x"}}}); ev["outcome"] != "rejected" {
		t.Errorf("annotation without the right %v", ev)
	}
	clerk.do("GET", "/cases/"+caseID, "", nil, &cs)
	if a, _ := cs["annotations"].(map[string]any)["judge"].(map[string]any); a == nil || a["value"] != "Fictional: Hon. A. Example" || a["by"] != "Rosa Okafor" {
		t.Errorf("annotations %v", cs["annotations"])
	}
	var tile []map[string]any
	examiner.do("GET", "/dashboard/annotations", "", nil, &tile)
	if len(tile) == 0 || !strings.Contains(tile[0]["what"].(string), "Annotated Judge") {
		t.Errorf("annotations tile %v", tile)
	}
	for i, on := range []bool{true, false} {
		if ev := run(clerk, "bookmark.set", "b"+string(rune('0'+i)), map[string]string{"list": caseID}, map[string]any{"table": "court_case", "row": caseID, "on": on}); ev["outcome"] != "committed" {
			t.Fatalf("bookmark %v: %v", on, ev)
		}
		var bms []map[string]any
		clerk.do("GET", "/bookmarks", "", nil, &bms)
		if has := len(bms) == 1 && bms[0]["id"] == caseID && bms[0]["group"] == "Cases"; has != on {
			t.Errorf("bookmarks after %v: %v", on, bms)
		}
	}

	// The court's notice to the filer is kept for the filer's inbox.
	_, id = filer.command(map[string]any{"type": "filing.submit", "requestId": "pet2", "input": wp.packet(t, "GC-PETITION-PACKET")})
	second := "filing-" + filer.outcome(id)["filingId"].(string)
	ev = run(clerk, "filing.return", "ret", map[string]string{"list": second}, map[string]any{"reason": "Fictional: sign page 2."})
	var convs []map[string]any
	filer.do("GET", "/conversations?lsn="+ev["lsn"].(string), "", nil, &convs)
	unread := -1.0
	for _, c := range convs {
		if c["id"] == "court-notices" {
			unread = c["unread"].(float64)
		}
	}
	if unread != 1 {
		t.Errorf("court notices unread %v in %v", unread, convs)
	}
	var thread map[string]any
	filer.do("GET", "/conversations/court-notices", "", nil, &thread)
	if ms := thread["messages"].([]any); len(ms) != 1 || !strings.Contains(ms[0].(map[string]any)["text"].(string), "Fictional: sign page 2.") {
		t.Errorf("court notices %v", thread)
	}
	filer.do("GET", "/conversations", "", nil, &convs)
	for _, c := range convs {
		if c["id"] == "court-notices" && c["unread"] != float64(0) {
			t.Errorf("after reading %v", c)
		}
	}
}

// mustJSON loads a case type definition as JSON, for caseType.publish.
func mustJSON(t *testing.T, path string) json.RawMessage {
	t.Helper()
	d, err := engineLoad(path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(d)
	return b
}

var engineLoad = func(path string) (any, error) { return engine.Load(path) }

// TestOpenedTasksAreNoLongerNew: a waiting filing is new (bold) in each
// staff user's queue until that user opens it; the annotation database
// keeps who has opened what.
func TestOpenedTasksAreNoLongerNew(t *testing.T) {
	wp := newWritePath(t)
	if wp.annot == nil {
		t.Skip("set OPENXCMS_TEST_ANNOTATION_URL (scripts/dev-db.sh env)")
	}
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	filer := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	examiner := wp.client(t, base, configManager)
	_, id := filer.command(map[string]any{"type": "filing.submit", "requestId": "pet", "input": wp.packet(t, "GC-PETITION-PACKET")})
	ev := filer.outcome(id)
	filingID := ev["filingId"].(string)
	task := "filing-" + filingID
	var queue string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT queue FROM filing WHERE filing_id = $1`, filingID).Scan(&queue); err != nil {
		t.Fatal(err)
	}
	isNew := func(c *apiClient) bool {
		t.Helper()
		var rows []map[string]any
		c.do("GET", "/queues/"+queue+"/tasks?lsn="+ev["lsn"].(string), "", nil, &rows)
		for _, r := range rows {
			if r["id"] == task {
				return r["isNew"] == true
			}
		}
		t.Fatalf("%s is not in queue %s: %v", task, queue, rows)
		return false
	}
	if !isNew(clerk) || !isNew(examiner) {
		t.Fatal("a waiting filing should start new to every staff user")
	}
	clerk.do("GET", "/tasks/"+task, "", nil, nil)
	if isNew(clerk) {
		t.Error("the filing is still new to the clerk who opened it")
	}
	if !isNew(examiner) {
		t.Error("the clerk's opening made the filing read for the examiner")
	}
	if n := wp.count(t, wp.annot.Pool, `SELECT count(*) FROM user_record_seen WHERE table_name = 'task' AND row_id = $1`, filingID); n != 1 {
		t.Errorf("user_record_seen has %d rows for the filing, want 1", n)
	}
	clerk.do("GET", "/tasks/"+task, "", nil, nil) // opening again changes nothing
	if n := wp.count(t, wp.annot.Pool, `SELECT count(*) FROM user_record_seen WHERE table_name = 'task' AND row_id = $1`, filingID); n != 1 {
		t.Errorf("a second opening added a row: %d", n)
	}
}
