package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/devdata"
	"openxcms/internal/devserver"
	"openxcms/internal/forms"
)

const (
	samuel  = "0c9e3b7d-5a1f-4e2c-9b8d-6e4a2f8c1b99" // a judge
	naomiT  = "a8d2f6b4-1c7e-4a5d-8e3b-9f1c5a7d4eaa" // a judge
	signing = "RULING-ORDER-PACKET"
)

// benchUser is someone on a judge's bench (ADR 0065).
type benchUser struct {
	*apiClient
	judge string
	n     int
}

func (u *benchUser) send(method, path string, in, out any) int {
	u.t.Helper()
	var b []byte
	if in != nil {
		b, _ = json.Marshal(in)
	}
	return u.do(method, "/bench/"+u.judge+path, "application/json", b, out)
}

func (u *benchUser) add(kind string, private any, values map[string]any) (int, map[string]any) {
	u.t.Helper()
	u.n++
	in := map[string]any{"requestId": fmt.Sprintf("%s-%d", kind, u.n), "values": values}
	if private != nil {
		in["private"] = private
	}
	var out map[string]any
	return u.send("POST", "/records/"+kind, in, &out), out
}

func (u *benchUser) must(kind string, private any, values map[string]any) map[string]any {
	u.t.Helper()
	code, out := u.add(kind, private, values)
	if code != 200 {
		u.t.Fatalf("add %s: %d %v", kind, code, out)
	}
	return out
}

func (u *benchUser) change(kind string, rec map[string]any, values map[string]any) (int, map[string]any) {
	u.t.Helper()
	var out map[string]any
	return u.send("PATCH", "/records/"+kind+"/"+rec["recordId"].(string), map[string]any{"revision": rec["revision"], "values": values}, &out), out
}

func (u *benchUser) list(kind string) (rows []map[string]any, hidden int, code int) {
	u.t.Helper()
	var out struct {
		Records []map[string]any
		Hidden  int
	}
	code = u.send("GET", "/records/"+kind, nil, &out)
	return out.Records, out.Hidden, code
}

func text(v any) string { b, _ := json.Marshal(v); return string(b) }

// The judges' bench, over the real API, replica, and judges' database: one
// judge's papers are closed to every other person, a judge can let someone
// in to what is not private and for a time, a case the reader may not see
// takes its papers with it, and signing goes through the court's own
// order.sign command, once.
func TestJudgesBench(t *testing.T) {
	wp := newWritePath(t)
	wp.judges = officeDB(t, wp.ctx, "judges")
	var clock atomic.Value
	clock.Store(pacific("2027-02-01 09:00"))
	wp.apiNow = func() time.Time { return clock.Load().(time.Time) }
	wp.proc.Now = wp.apiNow
	addOutsider(t, wp)
	base := startAPI(t, wp)
	filer := wp.client(t, base, samuel) // the petition's filer may see it whatever is sealed
	clerk, manager := wp.client(t, base, rosaU), wp.client(t, base, configManager)
	caseID, _ := accessCase(t, wp, filer, clerk, manager)
	wp.waitReplica(t, "")
	as := func(user, judge string) *benchUser {
		return &benchUser{apiClient: wp.client(t, base, user), judge: judge}
	}
	judge, other, helper := as(celia, celia), as(naomiT, celia), as(danielU, celia)

	// What the case holds to read: every filed document, on the docket.
	var docs struct {
		CaseNumber, Caption, LastEntered string
		LastEntry                        int
		Documents                        []struct {
			ID, Title, Kind, Href string
			Entry                 int
		}
	}
	if code := judge.do("GET", "/cases/"+caseID+"/documents", "", nil, &docs); code != 200 || len(docs.Documents) == 0 || docs.CaseNumber == "" || docs.LastEntry == 0 {
		t.Fatalf("documents: %d %+v", code, docs)
	}
	document := docs.Documents[0].Href
	if code, b := body(judge.apiClient, strings.TrimPrefix(document, "/api/v1")); code != 200 || !strings.Contains(b, "<svg") {
		t.Errorf("a listed document does not open: %d %.80s", code, b)
	}

	// Who has a bench.
	var benches struct {
		Benches []struct {
			UserID, UntilOn string
			Own, MayChange  bool
		}
	}
	mine := func(c *apiClient) int {
		benches.Benches = nil
		if code := c.do("GET", "/bench", "", nil, &benches); code != 200 {
			t.Fatalf("benches: %d", code)
		}
		return len(benches.Benches)
	}
	if mine(judge.apiClient) != 1 || !benches.Benches[0].Own || mine(helper.apiClient) != 0 {
		t.Errorf("benches before any grant: %+v", benches)
	}
	if code := as(danielU, danielU).send("GET", "", nil, nil); code != 404 {
		t.Errorf("someone who is not a judge has a bench: %d", code)
	}
	if code := (&apiClient{t: t, base: base}).do("GET", "/bench", "", nil, nil); code != 401 {
		t.Errorf("a stranger: %d", code)
	}

	// Notes are private unless the judge says otherwise, and a repeat of a
	// request adds nothing.
	secret := judge.must("note", nil, map[string]any{"caseId": caseID, "kind": "note", "body": "Fictional private thought"})
	judge.must("note", false, map[string]any{"caseId": caseID, "kind": "bookmark", "document": document, "documentTitle": docs.Documents[0].Title, "page": 1, "body": "Fictional shared bookmark"})
	judge.must("note", true, map[string]any{"caseId": caseID, "kind": "highlight", "document": document, "page": 1, "x": 0.1, "y": 0.2, "w": 0.5, "h": 0.05, "color": "green"})
	judge.n -= 3
	if again := judge.must("note", nil, map[string]any{"caseId": caseID, "kind": "note", "body": "Fictional private thought"}); again["recordId"] != secret["recordId"] || secret["private"] != true {
		t.Errorf("a repeat made another note, or a note was not private: %v", again)
	}
	judge.n += 2
	for name, bad := range map[string]map[string]any{
		"no text": {"caseId": caseID, "kind": "note"}, "a highlight nowhere": {"caseId": caseID, "kind": "highlight", "body": "x"},
		"no such case": {"caseId": "11111111-2222-4333-8444-555555555555", "body": "x"}, "an unknown field": {"caseId": caseID, "body": "x", "judge_id": naomiT},
		"off the page": {"caseId": caseID, "kind": "highlight", "document": document, "x": 0.9, "y": 0.2, "w": 0.5, "h": 0.05},
	} {
		if code, out := judge.add("note", nil, bad); code != 422 {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	judge.must("recusal", nil, map[string]any{"name": "Fictional Relative"})
	judge.must("watch", nil, map[string]any{"caseId": caseID})

	// Nobody else: not another judge, not staff, and not by asking for a
	// record by its ID.
	closed := func(what string, u *benchUser) {
		t.Helper()
		for _, p := range []string{"", "/day", "/desk", "/advisement", "/cases/" + caseID, "/search?q=fictional", "/records/note", "/records/recusal", "/calendar.ics", "/export"} {
			if code := u.send("GET", p, nil, nil); code != 404 {
				t.Errorf("%s: GET %s: %d", what, p, code)
			}
		}
		if code, _ := u.add("note", nil, map[string]any{"caseId": caseID, "body": "x"}); code != 404 {
			t.Errorf("%s: added a note: %d", what, code)
		}
		if code, _ := u.change("note", secret, map[string]any{"body": "x"}); code != 404 {
			t.Errorf("%s: changed a note: %d", what, code)
		}
	}
	closed("another judge", other)
	closed("staff", helper)
	closed("no role", as(outsider, celia))

	// Let in to read, then to change, until a day.
	grant := judge.must("grant", nil, map[string]any{"userId": danielU, "untilOn": "2027-02-10"})
	if mine(helper.apiClient) != 1 || benches.Benches[0].MayChange || benches.Benches[0].UntilOn != "2027-02-10" {
		t.Errorf("after the grant: %+v", benches)
	}
	rows, _, _ := helper.list("note")
	if len(rows) != 1 || rows[0]["body"] != "Fictional shared bookmark" {
		t.Errorf("the reader sees: %v", rows)
	}
	for _, p := range []string{"", "/desk", "/cases/" + caseID, "/search?q=fictional"} {
		var out any
		if code := helper.send("GET", p, nil, &out); code != 200 || strings.Contains(text(out), "private thought") || strings.Contains(text(out), "Fictional Relative") {
			t.Errorf("GET %s for the reader: %d %s", p, code, text(out))
		}
	}
	if code, _ := helper.add("work", nil, map[string]any{"title": "x"}); code != 403 {
		t.Errorf("a reader added work: %d", code)
	}
	if code, _ := judge.change("grant", grant, map[string]any{"mayChange": true}); code != 200 {
		t.Fatalf("change the grant: %d", code)
	}
	for _, kind := range []string{"recusal", "watch", "grant"} {
		if _, _, code := helper.list(kind); code != 404 {
			t.Errorf("%s is the judge's alone: %d", kind, code)
		}
	}
	if code := helper.send("GET", "/export", nil, nil); code != 403 {
		t.Errorf("staff exported the bench: %d", code)
	}
	if code := helper.send("POST", "/erase", map[string]string{"confirm": "ERASE"}, nil); code != 403 {
		t.Errorf("staff erased the bench: %d", code)
	}
	if code, _ := helper.add("note", true, map[string]any{"caseId": caseID, "body": "x"}); code != 403 {
		t.Errorf("staff made a note the judge alone could see: %d", code)
	}
	given := judge.must("work", nil, map[string]any{"title": "Fictional research", "kind": "Research", "caseId": caseID, "assignedTo": danielU, "dueOn": "2027-01-29"})
	if given["private"] != false {
		t.Errorf("work given to someone stayed private: %v", given)
	}
	if code, _ := judge.add("work", nil, map[string]any{"title": "x", "kind": "Other", "assignedTo": rosaU}); code != 422 {
		t.Errorf("work given to someone with no access: %d", code)
	}
	if code, out := helper.change("work", given, map[string]any{"status": "done"}); code != 200 || out["doneOn"] != "2027-02-01" {
		t.Errorf("done: %d %v", code, out)
	}
	if code, _ := judge.change("work", given, map[string]any{"title": "late"}); code != 409 {
		t.Errorf("a stale change: %d", code)
	}
	if code := helper.send("DELETE", "/records/work/"+given["recordId"].(string), map[string]any{}, nil); code != 403 {
		t.Errorf("staff removed the judge's record: %d", code)
	}

	// A case under advisement: the days run from submission, and the
	// monthly report names what is past its time.
	if code, _ := judge.add("advisement", false, map[string]any{"caseId": caseID, "matter": "x", "takenOn": "2027-02-02"}); code != 422 {
		t.Errorf("submitted tomorrow: %d", code)
	}
	matter := judge.must("advisement", false, map[string]any{"caseId": caseID, "matter": "Fictional motion", "takenOn": "2026-11-15", "waitingFor": "Transcript"})
	var log struct {
		AsOf    string
		Matters []map[string]any
		Report  []map[string]any
	}
	if judge.send("GET", "/advisement?month=2026-12", nil, &log); len(log.Report) != 0 || log.AsOf != "2026-12-31" {
		t.Errorf("46 days are not past 60: %+v", log)
	}
	if judge.send("GET", "/advisement", nil, &log); len(log.Report) != 1 || log.AsOf != "2027-02-01" || log.Report[0]["waitedThen"] != 78.0 || log.Matters[0]["overdue"] != true {
		t.Errorf("78 days: %+v", log)
	}
	if code, _ := judge.change("advisement", matter, map[string]any{"decidedOn": "2027-02-01", "decision": "Granted"}); code != 200 {
		t.Errorf("decided: %d", code)
	}
	log.Report = nil
	if judge.send("GET", "/advisement", nil, &log); len(log.Report) != 0 {
		t.Errorf("a decided matter is still reported: %+v", log)
	}

	// The day: its lines, marks, and the time the judge keeps.
	if _, id := clerk.command(map[string]any{"type": "hearing.set", "requestId": "bench-hearing", "target": map[string]string{"list": caseID}}); clerk.outcome(id)["outcome"] != "committed" {
		t.Fatal("hearing.set did not commit")
	}
	wp.waitReplica(t, "")
	var starts time.Time
	var hearing string
	if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT h.hearing_id::text, cs.starts_at FROM hearing h JOIN calendar_session cs USING (session_id) WHERE h.case_id = $1`, caseID).Scan(&hearing, &starts); err != nil {
		t.Fatal(err)
	}
	on := starts.In(pacific("2027-02-01 09:00").Location()).Format(time.DateOnly)
	judge.must("block", nil, map[string]any{"title": "Fictional calendar", "kind": "hearings", "startsOn": on, "startTime": "00:01", "endTime": "23:59", "repeats": "weekly", "capacity": 0})
	mark := map[string]any{"caseId": caseID, "checkedIn": true, "heard": false, "shortNote": "Fictional: needs interpreter"}
	if code := helper.send("PUT", "/marks/"+hearing, mark, nil); code != 200 {
		t.Errorf("mark: %d", code)
	}
	var day struct {
		Lines []struct {
			Line      int
			ID        string
			Officer   string
			CheckedIn bool
			ShortNote string
		}
		Blocks []map[string]any
	}
	if judge.send("GET", "/day?date="+on, nil, &day); len(day.Lines) != 1 || !day.Lines[0].CheckedIn || day.Lines[0].ShortNote != "Fictional: needs interpreter" || day.Lines[0].Line != 1 || len(day.Blocks) != 1 {
		t.Errorf("day: %+v", day)
	}
	if code, ics := body(judge.apiClient, "/bench/"+celia+"/calendar.ics"); code != 200 || !strings.Contains(ics, "SUMMARY:Fictional calendar") || strings.Contains(ics, docs.Caption) {
		t.Errorf("calendar file: %d %s", code, ics)
	}

	// The grant ends by itself, and the bench is closed again.
	clock.Store(pacific("2027-02-11 09:00"))
	closed("after the grant ended", helper)

	// Orders: prepared by staff, signed by the judge, once.
	if g, _, _ := judge.list("grant"); len(g) == 1 {
		if code, _ := judge.change("grant", g[0], map[string]any{"untilOn": ""}); code != 200 {
			t.Fatalf("extend the grant: %d", code)
		}
	}
	p, _ := wp.lib.Packet(signing)
	f := wp.lib.Forms[p.Forms[0].Form]
	answers := map[string]any{"moving_party": "Fictional petitioner", "motion_title": "Motion to continue"}
	order := func(more map[string]any) map[string]any {
		out := map[string]any{"caseId": caseID, "packet": signing, "title": p.Title, "forms": []any{map[string]any{"code": f.Code, "edition": f.Edition, "values": answers}}, "lang": "en"}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	if code, out := helper.add("draft", nil, order(map[string]any{"status": "ready", "stamp": "granted"})); code != 422 || out["error"] != "incomplete" {
		t.Errorf("an incomplete order was ready to sign: %d %v", code, out)
	}
	draft := helper.must("draft", nil, order(nil))
	answers["proposed_order"], answers["judge"], answers["ordered_on"] = "Fictional: the hearing is continued.", "Someone Else", "2027-01-01"
	ready := order(map[string]any{"status": "ready", "stamp": "granted"})
	code, draft := helper.change("draft", draft, map[string]any{"forms": ready["forms"], "status": "ready", "stamp": "granted"})
	if code != 200 || draft["status"] != "ready" {
		t.Fatalf("ready: %d %v", code, draft)
	}
	if code, svg := body(judge.apiClient, "/bench/"+celia+"/drafts/"+draft["recordId"].(string)+"/preview"); code != 200 || !strings.Contains(svg, "Motion to continue") || !strings.Contains(svg, "Not signed") {
		t.Errorf("preview: %d %.120s", code, svg)
	}
	if code, _ := helper.change("draft", draft, map[string]any{"status": "returned", "reason": "x"}); code != 403 {
		t.Errorf("staff returned an order: %d", code)
	}
	if code, _ := helper.change("draft", draft, map[string]any{"status": "signed", "commandId": "x"}); code != 403 {
		t.Errorf("staff marked an order signed: %d", code)
	}
	sign := map[string]any{"type": "order.sign", "requestId": fmt.Sprintf("bench-%v-%v", draft["recordId"], draft["revision"]), "target": map[string]string{"caseId": caseID},
		"input": map[string]any{"packet": signing, "lang": "en", "stamp": "granted", "forms": draft["forms"]}}
	signed := mustCommit(t, wp, judge.apiClient, sign)
	if _, id := judge.command(sign); id != signed["commandId"] {
		t.Errorf("signing the same draft again was another signature: %s", id)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM court_order WHERE case_id::text = $1`, caseID); n != 1 {
		t.Errorf("%d orders", n)
	}
	code, draft = judge.change("draft", draft, map[string]any{"status": "signed", "commandId": signed["commandId"]})
	if code != 200 {
		t.Fatalf("mark signed: %d %v", code, draft)
	}
	if code, _ := judge.change("draft", draft, map[string]any{"title": "x"}); code != 422 {
		t.Errorf("a signed order's draft was changed: %d", code)
	}
	if judge.do("GET", "/cases/"+caseID+"/documents", "", nil, &docs); docs.Documents[0].Kind != "order" {
		t.Errorf("the signed order is not listed first: %+v", docs.Documents[0])
	}

	// Something new on a watched case, once the clerk enters the order.
	mustCommit(t, wp, clerk, map[string]any{"type": "order.enter", "requestId": "bench-enter", "target": map[string]string{"list": caseID}, "input": map[string]any{"orderId": signed["orderId"]}})
	var desk struct {
		Watch, Work, Drafts []map[string]any
		Hidden              int
	}
	if judge.send("GET", "/desk", nil, &desk); len(desk.Watch) != 1 || desk.Watch[0]["new"].(float64) < 1 {
		t.Errorf("watch: %+v", desk.Watch)
	}

	// The court's own annotation tables and other judges' rows: nothing.
	if n := wp.count(t, wp.judges.Pool, `SELECT count(*) FROM judge_note WHERE $1 = ''`, ""); n != 0 {
		t.Errorf("rows show with no bench named: %d", n)
	}
	if err := pgx.BeginFunc(wp.ctx, wp.judges.Pool, func(tx pgx.Tx) error {
		var n int
		_, _ = tx.Exec(wp.ctx, `SELECT set_config('judge.id', $1, true), set_config('judge.user', $2, true)`, celia, naomiT)
		if err := tx.QueryRow(wp.ctx, `SELECT count(*) FROM judge_note`).Scan(&n); err != nil || n != 0 {
			t.Errorf("the database shows another judge %d notes: %v", n, err)
		}
		tag, err := tx.Exec(wp.ctx, `DELETE FROM judge_note`)
		if err != nil || tag.RowsAffected() != 0 {
			t.Errorf("the database let another judge remove notes: %v %v", tag, err)
		}
		if _, err := tx.Exec(wp.ctx, `INSERT INTO judge_grant (record_id, request_id, user_id) VALUES (gen_random_uuid(), 'x', $1)`, naomiT); err == nil {
			t.Error("the database let a judge into another's bench by their own grant")
		}
		return nil
	}); err != nil && !strings.Contains(err.Error(), "rollback") {
		t.Fatal(err)
	}

	// Sealing the case hides its papers from whoever may no longer see it.
	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "bench-seal", "target": map[string]string{"list": caseID}, "input": map[string]string{"authority": "Fictional Order"}})
	if rows, hidden, _ := helper.list("note"); len(rows) != 0 || hidden != 1 {
		t.Errorf("a sealed case's note: %v, hidden %d", rows, hidden)
	}
	if code := helper.send("GET", "/cases/"+caseID, nil, nil); code != 404 {
		t.Errorf("a sealed case on the bench: %d", code)
	}
	var out any
	if helper.send("GET", "/desk", nil, &out); strings.Contains(text(out), docs.CaseNumber) || strings.Contains(text(out), docs.Caption) {
		t.Errorf("the desk names a sealed case: %s", text(out))
	}

	// Everything, then nothing.
	if code, b := body(judge.apiClient, "/bench/"+celia+"/export"); code != 200 || !strings.Contains(b, "Fictional Relative") {
		t.Errorf("export: %d", code)
	}
	if code := judge.send("POST", "/erase", map[string]string{"confirm": "yes"}, nil); code != 422 {
		t.Errorf("erased without the word: %d", code)
	}
	if code := judge.send("POST", "/erase", map[string]string{"confirm": "ERASE"}, nil); code != 200 {
		t.Errorf("erase: %d", code)
	}
	if rows, hidden, _ := judge.list("recusal"); len(rows)+hidden != 0 {
		t.Errorf("after erasing: %v", rows)
	}
	if mine(helper.apiClient) != 0 {
		t.Error("a grant outlived the bench")
	}
}

// A change another site's page could send is refused.
func TestBenchRefusesOtherSites(t *testing.T) {
	wp := newWritePath(t)
	wp.judges = officeDB(t, wp.ctx, "judges")
	base := startAPI(t, wp)
	for _, h := range []http.Header{{"Content-Type": {"text/plain"}}, {"Content-Type": {"application/json"}, "Sec-Fetch-Site": {"cross-site"}}} {
		req, _ := http.NewRequest("POST", base+"/api/v1/bench/"+celia+"/records/link", strings.NewReader(`{"requestId":"a","values":{"name":"x","url":"https://example.org"}}`))
		req.Header = h
		req.AddCookie(&http.Cookie{Name: "natcms_dev_user", Value: celia})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Errorf("%v: %d", h, res.StatusCode)
		}
	}
}

// In development the stand-in's cases, whose IDs are not UUIDs, can be on a
// bench too.
func TestBenchWithTheStandIn(t *testing.T) {
	wp := newWritePath(t)
	wp.judges = officeDB(t, wp.ctx, "judges")
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	data := devdata.Generate(7, 300)
	raw, err := os.ReadFile("../../ui/preview/clerk.preview.json")
	if err != nil {
		t.Fatal(err)
	}
	var preview map[string]json.RawMessage
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	stand, err := devserver.New(devserver.Config{Preview: preview, Data: data, Forms: lib, Now: func() time.Time { return pacific("2027-02-01 09:00") }})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(stand.Handler())
	t.Cleanup(hs.Close)
	u, _ := url.Parse(hs.URL)
	judge := &benchUser{apiClient: wp.client(t, startAPIWith(t, wp, u), celia), judge: celia}
	c := data.Cases[slices.IndexFunc(data.Cases, func(c devdata.Case) bool { return !c.Confidential && len(c.Docket) > 0 })]
	judge.must("note", nil, map[string]any{"caseId": c.ID, "body": "Fictional note"})
	judge.must("watch", nil, map[string]any{"caseId": c.ID})
	rows, _, _ := judge.list("note")
	if len(rows) != 1 || rows[0]["case"].(map[string]any)["number"] != c.Number {
		t.Errorf("a stand-in case's note: %v", rows)
	}
	if code, _ := judge.add("note", nil, map[string]any{"caseId": "no-such-case", "body": "x"}); code != 422 {
		t.Errorf("a case nobody has: %d", code)
	}
	var desk struct{ Watch []map[string]any }
	if judge.send("GET", "/desk", nil, &desk); len(desk.Watch) != 1 || desk.Watch[0]["new"] != 0.0 {
		t.Errorf("watch: %+v", desk)
	}
}
