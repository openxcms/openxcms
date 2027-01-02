package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/forms"
	"openxcms/internal/office"
	"openxcms/internal/processor"
	"openxcms/internal/queue"
	"openxcms/internal/store"
)

// A client that sends one request many times at once, as a page does when a
// connection stutters, has made one command, whichever copy came first.
func TestOneRequestSentManyTimesAtOnce(t *testing.T) {
	wp := newWritePath(t)
	for round := range 5 {
		s := queue.Submission{Authority: rosaU, RequestID: fmt.Sprintf("a-la-vez-ñ-%d", round), PartitionKey: "ñ" + uuid.NewString(),
			Body: queue.Body{Type: "task.assign", Target: json.RawMessage(`{"n":"王"}`)}}
		ids := make([]uuid.UUID, 12)
		var all sync.WaitGroup
		for i := range ids {
			all.Add(1)
			go func() {
				defer all.Done()
				c, err := queue.Enqueue(wp.ctx, wp.queue, s)
				if err != nil {
					t.Error(err)
				}
				ids[i] = c.ID
			}()
		}
		all.Wait()
		for _, id := range ids {
			if id != ids[0] || id == uuid.Nil {
				t.Fatalf("one request became several commands: %v", ids)
			}
		}
		if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE request_id = $1`, s.RequestID); n != 1 {
			t.Errorf("%d commands", n)
		}
	}
}

// A command that failed waits its turn, and the ones behind it wait too, so
// a case's commands stay in order.
func TestALaterCommandWaitsForTheRetry(t *testing.T) {
	wp := newWritePath(t)
	var ran []string
	wp.proc.Retry = queue.Retry{MaxAttempts: 3, Backoff: func(int) time.Duration { return time.Hour }}
	wp.proc.Handlers = map[string]processor.Handler{"task.assign": func(_ context.Context, env *processor.Env) (any, string, error) {
		ran = append(ran, env.Command.RequestID)
		if env.Command.RequestID == "primero" && len(ran) == 1 {
			return nil, "", fmt.Errorf("fictional failure")
		}
		return nil, "", nil
	}}
	for _, id := range []string{"primero", "segundo"} {
		if _, err := queue.Enqueue(wp.ctx, wp.queue, queue.Submission{Authority: rosaU, RequestID: id, PartitionKey: "ñ", Body: queue.Body{Type: "task.assign"}}); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
			t.Fatal(err)
		}
	}
	l, err := wp.proc.Take(wp.ctx, queue.Partition("ñ"))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := wp.proc.Drain(wp.ctx, l); n != 0 || err != nil {
		t.Errorf("before the retry is due: %d done, %v", n, err)
	}
	if fmt.Sprint(ran) != "[primero]" {
		t.Errorf("ran %v", ran)
	}
	if _, err := wp.queue.Pool.Exec(wp.ctx, `UPDATE command_status SET next_attempt_at = now()`); err != nil {
		t.Fatal(err)
	}
	if n, err := wp.proc.Drain(wp.ctx, l); n != 2 || err != nil || fmt.Sprint(ran) != "[primero primero segundo]" {
		t.Errorf("when it is due: %d done, %v, ran %v", n, err, ran)
	}
	l.Release(wp.ctx)
	if n, err := wp.proc.Drain(wp.ctx, l); n != 0 || err == nil {
		t.Errorf("with the partition given up: %d done, %v", n, err)
	}
}

// Each connection is to the database it says, or to none, and no error
// repeats the address, which holds a password.
func TestConnectionsToTheWrongPlace(t *testing.T) {
	wp := newWritePath(t)
	replica := os.Getenv("OPENXCMS_TEST_REPLICA_URL")
	if p, err := store.OpenPrimary(wp.ctx, replica, store.Options{}); err == nil {
		p.Pool.Close()
		t.Error("a replica was taken for the primary")
	}
	x, err := store.OpenExternal(wp.ctx, replica, store.Options{MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	x.Pool.Close()
	const secret = "contraseña-ficticia"
	for _, u := range []string{"postgres://u:" + url.QueryEscape(secret) + "@127.0.0.1:1/x?connect_timeout=2", "postgres://u:" + secret + "@[::bad/x", "ñ"} {
		_, err1 := store.OpenPrimary(wp.ctx, u, store.Options{})
		_, err2 := store.OpenExternal(wp.ctx, u, store.Options{})
		_, err3 := store.OpenConfig(wp.ctx, u, store.Options{})
		for _, err := range []error{err1, err2, err3} {
			if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), url.QueryEscape(secret)) {
				t.Errorf("%.12s…: %v", u, err)
			}
		}
	}
}

// Filings that are wrong in many places, or worked at the wrong time.
func TestFilingsAtTheWrongTime(t *testing.T) {
	wp := newWritePath(t)
	at := pacific("2027-03-01 09:00")
	wp.proc.Now = func() time.Time { return at }
	base := startAPI(t, wp)
	filer, clerk := wp.client(t, base, celia), wp.client(t, base, rosaU)
	caseID, _ := openCase(t, wp, filer, clerk, wp.client(t, base, configManager))
	refused := func(what, who, typ, key string, target, input any, want string) {
		t.Helper()
		if st := wp.settle(t, who, typ, key, target, input); st.State != "rejected" || !strings.Contains(st.Reason, want) {
			t.Errorf("%s: %s %q %q, want %q", what, st.State, st.Reason, st.LastError, want)
		}
	}
	empty := wp.packet(t, "GC-PETITION-PACKET")
	for i := range empty.Forms {
		empty.Forms[i].Values = map[string]forms.Value{}
	}
	id := uuid.NewString()
	refused("a filing with nothing filled in", celia, "filing.submit", id, m{"filingId": id}, empty, "more")
	refused("a filing whose ID is a word", celia, "filing.submit", "petición", m{"filingId": "petición"}, empty, "no filing ID")

	up, err := wp.objects.Stage(wp.ctx, celia, "ñ.pdf", "application/pdf", []byte("%PDF-1.7 ficticio"))
	if err != nil {
		t.Fatal(err)
	}
	for what, sha := range map[string]string{"a file that changed on the way": strings.Repeat("0", 64), "a file never sent": strings.Repeat("1", 64)} {
		sub := wp.packet(t, "GC-PETITION-PACKET")
		upload, want := up.ID, "does not match the file"
		if strings.Contains(what, "never") {
			upload, want = "AAAAAAAAAAAAAAAAAAAAAAAAAA", "no longer on the court's server"
		}
		sub.Attachments = []forms.Attachment{{Title: "Anexo ñ", Upload: upload, SHA256: sha}}
		id := uuid.NewString()
		refused(what, celia, "filing.submit", id, m{"filingId": id}, sub, want)
	}

	waiting := mustCommit(t, wp, clerk, m{"type": "filing.submit", "requestId": "mine", "input": wp.packet(t, "GC-PETITION-PACKET")})["filingId"].(string)
	on := m{"filingId": waiting}
	refused("a review nobody asked for", danielU, "review.recommend", waiting, on, m{"recommendation": "accept", "note": "ñ"}, "")
	mustCommit(t, wp, clerk, m{"type": "filing.issue", "requestId": "issue", "target": m{"list": "filing-" + waiting}})
	refused("a judge chosen after the papers", rosaU, "filing.assignJudge", waiting, on, m{"judgeId": celia}, "before issuing")

	// One does not review one's own filing.
	clear := m{"type": "concern.clear", "requestId": uuid.NewString(), "target": m{"list": "filing-" + waiting}, "input": m{"concern": "paid_over_received", "reason": "Fictional"}}
	if code, id := clerk.command(clear); code != 202 {
		t.Logf("own concern: %d", code)
	} else if ev := clerk.outcome(id); ev["outcome"] != "rejected" {
		t.Errorf("the filer cleared a concern about their own filing: %v", ev)
	}

	// A document saved to disk is served as a file.
	var doc string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT document_version_id::text FROM docket_entry_document WHERE case_id::text = $1 LIMIT 1`, caseID).Scan(&doc); err != nil {
		t.Fatal(err)
	}
	if code := clerk.raw("GET", "/cases/"+caseID+"/documents/"+doc+"?download=1", new([]byte)); code != 200 {
		t.Errorf("download: %d", code)
	}
}

// The bench's day puts the judge's own hearings first, each group by the
// clock, and marks the afternoon.
func TestTheOrderOfTheDay(t *testing.T) {
	wp := newWritePath(t)
	wp.judges = officeDB(t, wp.ctx, "judges")
	at := pacific("2027-03-01 09:00")
	wp.apiNow = func() time.Time { return at }
	wp.proc.Now = wp.apiNow
	base := startAPI(t, wp)
	filer, clerk := wp.client(t, base, celia), wp.client(t, base, rosaU)
	first, _ := openCase(t, wp, filer, clerk, wp.client(t, base, configManager))
	cases := []string{first}
	for i := range 3 {
		filed := mustCommit(t, wp, filer, m{"type": "filing.submit", "requestId": fmt.Sprint("f", i), "input": wp.packet(t, "GC-PETITION-PACKET")})["filingId"].(string)
		cases = append(cases, mustCommit(t, wp, clerk, m{"type": "filing.accept", "requestId": fmt.Sprint("a", i), "target": m{"list": "filing-" + filed}})["caseId"].(string))
	}
	for i, c := range cases {
		mustCommit(t, wp, clerk, m{"type": "hearing.set", "requestId": fmt.Sprint("h", i), "target": m{"list": c}})
		// The last ones first: 15:00, 14:00, 09:30, 09:00.
		if _, err := wp.primary.Pool.Exec(wp.ctx, `WITH s AS (INSERT INTO calendar_session (session_id, court_id, starts_at, location, command_id)
			SELECT gen_random_uuid(), cs.court_id, (date_trunc('day', cs.starts_at AT TIME ZONE 'America/Los_Angeles') + $2::interval) AT TIME ZONE 'America/Los_Angeles', cs.location, cs.command_id
			FROM hearing h JOIN calendar_session cs USING (session_id) WHERE h.case_id::text = $1 RETURNING session_id)
			UPDATE hearing SET session_id = s.session_id FROM s WHERE case_id::text = $1`,
			c, []string{"15 hours", "14 hours", "9 hours 30 minutes", "9 hours"}[i]); err != nil {
			t.Fatal(err)
		}
	}
	for _, i := range []int{0, 2} {
		mustCommit(t, wp, clerk, m{"type": "case.assignJudge", "requestId": fmt.Sprint("j", i), "target": m{"list": cases[i]}, "input": m{"judgeId": celia}})
	}
	wp.waitReplica(t, wp.lastLSN(t))
	var on, session string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT (starts_at AT TIME ZONE 'America/Los_Angeles')::date::text, session_id::text FROM hearing JOIN calendar_session USING (session_id) ORDER BY starts_at DESC LIMIT 1`).Scan(&on, &session); err != nil {
		t.Fatal(err)
	}
	// The lists of deadlines are in the order they fall due.
	for i, due := range []string{"2027-05-02", "2027-04-01", "2027-05-02", "2027-04-20"} {
		if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO deadline (deadline_id, case_id, rule, authority, responsible_role, due, trace, created_event_id)
			SELECT gen_random_uuid(), case_id, $1, 'Fictional Rule 7', 'conservator', $2::date, '{}', max(case_event_id) FROM case_event WHERE case_id::text = $3 GROUP BY case_id`, fmt.Sprintf("duty_%d", i), due, cases[i]); err != nil {
			t.Fatal(err)
		}
	}
	wp.waitReplica(t, wp.lastLSN(t))
	var lists []struct{ ID string }
	clerk.do("GET", "/deadline-lists", "", nil, &lists)
	seen := 0
	for _, l := range lists {
		var rows []struct{ Due string }
		if code := clerk.do("GET", "/deadline-lists/"+l.ID+"/cases", "", nil, &rows); code != 200 {
			t.Errorf("deadlines %s: %d", l.ID, code)
		}
		for i := 1; i < len(rows); i++ {
			seen++
			if rows[i].Due < rows[i-1].Due {
				t.Errorf("%s: %s after %s", l.ID, rows[i].Due, rows[i-1].Due)
			}
		}
	}
	if seen == 0 {
		t.Error("no list held two deadlines")
	}

	judge := &benchUser{apiClient: filer, judge: celia}
	var day struct {
		Lines []struct {
			Mine  bool
			Start time.Time
			Line  int
		}
	}
	for _, q := range []string{"", "&all=1"} {
		if code := judge.send("GET", "/day?date="+on+q, nil, &day); code != 200 || len(day.Lines) == 0 {
			t.Errorf("the day %q: %d, %d lines", q, code, len(day.Lines))
		}
		for i := 1; i < len(day.Lines); i++ {
			a, b := day.Lines[i-1], day.Lines[i]
			if !a.Mine && b.Mine || a.Mine == b.Mine && b.Start.Before(a.Start) || b.Line != a.Line+1 {
				t.Errorf("out of order: %+v then %+v", a, b)
			}
		}
	}
	var settings []struct{ Day, Start string }
	if code := clerk.do("GET", "/calendars/"+session+"/settings", "", nil, &settings); code != 200 {
		t.Errorf("the calendar: %d", code)
	}
	for _, s := range settings {
		if (s.Start[11:13] >= "12") != (s.Day == "Afternoon") {
			t.Errorf("%s is called %s", s.Start, s.Day)
		}
	}
}

// Changes an office refuses or passes over late in the work.
func TestOfficeLateRefusals(t *testing.T) {
	e := newOfficeEnv(t)
	_, as := e.office("Condado ñ", naomi, "attorney", julian, "staff", tomas)
	boss, staff := as(naomi), as(tomas)
	mat := boss.matter("Pueblo v. Ñ", vals{"side": "prosecution"})
	other := boss.matter("Otro ñ")

	// Evidence that was withheld after it was chosen does not go out.
	to := boss.add("contact", "", vals{"name": "Defensa Ficticia"})
	prod := boss.add("production", id(mat), vals{"title": "Primera", "direction": "sent", "contact": id(to)})
	ev := boss.add("evidence", id(mat), vals{"tag": "Ñ-1", "description": "Grabación", "kind": "video"})
	boss.add("productionItem", id(mat), vals{"production": id(prod), "evidence": id(ev)})
	code, out := boss.change("evidence", ev, vals{"discoverable": "no"})
	if code == 200 {
		code, out = boss.call("POST", "/productions/"+id(prod)+"/send", m{"requestId": uuid.NewString(), "revision": prod["revision"]})
		e.refused("withheld evidence sent", code, out, 422, "withheld", "")
	} else if code != 422 {
		t.Errorf("withholding evidence: %d %v", code, out)
	}
	for _, body := range []any{"ñ", m{"requestId": "c1", "values": m{}}, m{"requestId": "c2", "values": m{"action": "ñ"}}, m{"requestId": "c3", "ñ": 1}} {
		if code, _ := boss.call("POST", "/evidence/"+id(ev)+"/custody", body); code < 400 || code >= 500 {
			t.Errorf("custody %v: %d", body, code)
		}
	}
	for _, x := range []string{"ñ", "%20"} {
		if code, _, _ := boss.send("GET", "/cases/"+x+"/notes", "", nil); code != 404 {
			t.Errorf("notes of case %q: %d", x, code)
		}
	}

	// What only a lawyer writes about a person.
	code, out = staff.create("contact", "", vals{"name": "Oficial Ñ", "credibility": "x"})
	e.refused("staff on credibility", code, out, 403, "notYourRole", "")
	for _, v := range []vals{{"credibility": "x"}, {"doNotRepresentReason": "x"}, {"doNotRepresent": true}} {
		code, out = staff.change("contact", to, v)
		e.refused(fmt.Sprint("staff changes ", v), code, out, 403, "notYourRole", "")
	}

	// A caseload moved to someone who already has part of it.
	for _, x := range []string{id(mat), id(other)} {
		if code, _ := boss.create("assignment", x, vals{"member": julian, "role": "lead"}); code != 200 && code != 409 && code != 422 {
			t.Errorf("assign: %d", code)
		}
	}
	code, out = boss.call("POST", "/batch", m{"requestId": uuid.NewString(), "matterIds": []string{id(mat), id(other)}, "from": naomi, "to": julian})
	if code != 200 {
		t.Errorf("moving to someone on the team: %d %v", code, out)
	}
	for _, x := range []string{id(mat), id(other)} {
		n := 0
		for _, a := range boss.records(x, "assignment") {
			if a["member"] == julian && a["toOn"] == nil {
				n++
			}
		}
		if n != 1 {
			t.Errorf("on the team %d times", n)
		}
	}

	// A phase is entered once, and corrected without starting another.
	_, agency := e.officeOf(office.Supervision, "Agencia ñ", dana)
	chief := agency(dana)
	chief.add("instrument", "", vals{"name": "Riesgo ñ", "questions": "¿Trabaja?: sí=0, no=2", "levels": "minimum: 0-1\nmaximum: 2-2"})
	if raw := fmt.Sprint(chief.get("")); !strings.Contains(raw, "¿Trabaja?") {
		t.Errorf("the agency's instruments: %.300s", raw)
	}
}
