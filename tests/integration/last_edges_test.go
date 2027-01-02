package integration

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/history"
	"openxcms/internal/oidc/devissuer"
	"openxcms/internal/queue"
)

const nowhere = "00000000-0000-4000-8000-000000000000"

// A command about something that is not there, or not the sender's to do,
// is refused by name and leaves the record as it was.
func TestCommandsAboutNothing(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-01 09:00") }
	base := startAPI(t, wp)
	filer, clerk := wp.client(t, base, celia), wp.client(t, base, rosaU)
	caseID, _ := openCase(t, wp, filer, clerk, wp.client(t, base, configManager))
	waiting := mustCommit(t, wp, filer, m{"type": "filing.submit", "requestId": "again", "input": wp.packet(t, "GC-PETITION-PACKET")})["filingId"].(string)
	key := ""
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT participant_key FROM case_participation WHERE case_id::text = $1 LIMIT 1`, caseID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	def := func(edit func(*engine.Definition)) m {
		d, err := engine.Load("../../definitions/examples/criminal-felony-counts.v1.yaml")
		if err != nil {
			t.Fatal(err)
		}
		edit(d)
		return m{"definition": d}
	}
	code := def(func(*engine.Definition) {})["definition"].(*engine.Definition).CaseType.Code
	before := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM case_event`)
	on := func(id string) m { return m{"caseId": id} }
	for _, c := range []struct {
		name, who, typ, key string
		target, input       any
		want                string
	}{
		{"a definition of something else", configManager, "caseType.publish", "caseType:EXAMPLE-PROBATE:Ñ", m{"court": "EXAMPLE-PROBATE", "caseType": "Ñ"}, def(func(*engine.Definition) {}), "not Ñ"},
		{"a definition with a guard that is no rule", configManager, "caseType.publish", "caseType:EXAMPLE-PROBATE:" + code, m{"court": "EXAMPLE-PROBATE", "caseType": code}, def(func(d *engine.Definition) { d.Events[0].Guard = "¿puede?" }), ""},
		{"a definition for no court", configManager, "caseType.publish", "caseType:Ñ:" + code, m{"court": "Ñ", "caseType": code}, def(func(*engine.Definition) {}), "no court Ñ"},
		{"a hearing in no case", rosaU, "hearing.set", nowhere, on(nowhere), m{}, "Choose a case to set a hearing in."},
		{"one case named, another sent", rosaU, "hearing.set", caseID, on(nowhere), m{}, "Choose a case to set a hearing in."},
		{"no case to look into", danielU, "access.breakGlass", nowhere, on(nowhere), m{"reason": "Necesito revisar el expediente"}, "There is no such case."},
		{"a case that is a word", danielU, "access.breakGlass", "expediente", on("expediente"), m{"reason": "Necesito revisar el expediente"}, "case"},
		{"an attorney who never came", rosaU, "appearance.withdraw", caseID, on(caseID), m{"userId": celia, "participantKey": key, "reason": "Fictional"}, "does not appear"},
		{"no fee to pay", rosaU, "payment.record", caseID, m{"caseId": caseID, "obligationId": nowhere}, m{"amount": "1.00"}, "Choose a fee on this case."},
		{"a fee that is a word", rosaU, "payment.record", caseID, m{"caseId": caseID, "obligationId": "la tasa"}, m{"amount": "1.00"}, "Choose a fee on this case."},
		{"no fee to waive", rosaU, "fee.waive", caseID, m{"caseId": caseID, "obligationId": nowhere}, m{"orderDocument": nowhere}, "on this case"},
		{"a judge chosen by an examiner", danielU, "filing.assignJudge", waiting, m{"filingId": waiting}, m{"judgeId": celia}, "role cannot do this"},
		{"a kind of command nobody has", rosaU, "court.levitate", caseID, on(caseID), m{}, "does not accept court.levitate commands yet"},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := wp.settle(t, c.who, c.typ, c.key, c.target, c.input)
			if st.State != "rejected" || st.Reason == "" || !strings.Contains(st.Reason, c.want) {
				t.Errorf("%s %q %q, want %q", st.State, st.Reason, st.LastError, c.want)
			}
		})
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM case_event`); n != before {
		t.Errorf("%d events came of commands about nothing", n-before)
	}
}

// The primary remembers a request after the queue has purged it: the same
// request gets its first answer, and its ID is no use for anything else.
func TestRequestIDsOutliveTheQueue(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-01 09:00") }
	send := func(id, reason string) queue.Status {
		t.Helper()
		input, _ := json.Marshal(m{"reason": reason})
		target, _ := json.Marshal(m{"caseId": nowhere})
		cmd, err := queue.Enqueue(wp.ctx, wp.queue, queue.Submission{Authority: danielU, RequestID: id, PartitionKey: nowhere, Body: queue.Body{Type: "access.breakGlass", Target: target, Input: input}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
			t.Fatal(err)
		}
		st := wp.status(t, cmd.ID)
		if _, err := wp.queue.Pool.Exec(wp.ctx, `DELETE FROM command WHERE command_id = $1`, cmd.ID); err != nil {
			t.Fatal(err)
		}
		return st
	}
	const id = "pedido-ñ-1"
	first := send(id, "Necesito revisar el expediente")
	if first.State != "rejected" || first.Reason != "There is no such case." {
		t.Fatalf("%+v", first)
	}
	if again := send(id, "Necesito revisar el expediente"); again.State != "rejected" || again.Reason != first.Reason {
		t.Errorf("the same request again: %+v", again)
	}
	// The same letters, composed another way, are other content.
	if other := send(id, "Necesito revisar el expediente\u0301"); other.State != "rejected" || !strings.Contains(other.Reason, "already used for a different command") {
		t.Errorf("the ID used for something else: %+v", other)
	}
}

// A name nobody had on a date cannot be changed or corrected on it.
func TestHistoryNeedsAValueToChange(t *testing.T) {
	wp := newWritePath(t)
	tx, err := wp.primary.Pool.Begin(wp.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(wp.ctx)
	for name, f := range map[string]func() (uuid.UUID, error){
		"change": func() (uuid.UUID, error) {
			return history.Change(wp.ctx, tx, history.PartyName, "party_id = $1", []any{uuid.New()}, calendar.Date{Year: 2027, Month: 3, Day: 1}, map[string]any{"full_name": "Ñ"}, history.Source{}, time.Now())
		},
		"correct": func() (uuid.UUID, error) {
			return history.Correct(wp.ctx, tx, history.PartyName, "party_id = $1", []any{uuid.New()}, calendar.Date{Year: 2027, Month: 3, Day: 1}, map[string]any{"full_name": "Ñ"}, history.Source{}, time.Now())
		},
	} {
		if id, err := f(); !errors.Is(err, history.ErrNoCurrent) || id != uuid.Nil {
			t.Errorf("%s: %v %v", name, id, err)
		}
	}
}

// The provider's answer is not taken on trust: a refusal, a code it never
// gave, and a proof by somebody else all end without a session.
func TestSignInAnswersThatFail(t *testing.T) {
	e := newSignInEnv(t)
	start := func(c *http.Client, query string) string {
		t.Helper()
		status, h := e.get(c, "/api/v1/auth/signin?return=/"+query, nil)
		u, err := url.Parse(h.Get("Location"))
		if status != http.StatusFound || err != nil {
			t.Fatalf("sign-in: %d %v", status, err)
		}
		return u.Query().Get("state")
	}
	for name, c := range map[string]struct {
		query string
		want  int
	}{
		"refused":               {"&error=access_denied", 401},
		"refused, with a code":  {"&error=access_denied&code=x", 401},
		"no code":               {"", 401},
		"a code never given":    {"&code=" + url.QueryEscape("ñ/王?&="), 401},
		"a code of white space": {"&code=%20", 401},
	} {
		b := e.browser()
		state := start(b, "")
		if s, _ := e.get(b, "/api/v1/auth/callback?state="+url.QueryEscape(state)+c.query, nil); s != c.want || e.sessionToken(b) != "" {
			t.Errorf("%s: %d", name, s)
		}
		if s, _ := e.get(b, "/api/v1/auth/callback?state="+url.QueryEscape(state)+c.query, nil); s != 400 {
			t.Errorf("%s, sent twice: %d", name, s)
		}
	}
	if s, _ := e.get(e.browser(), "/api/v1/auth/callback", nil); s != 400 {
		t.Errorf("a callback with nothing: %d", s)
	}
	// Rosa's session is not proved again by someone else.
	rosa := e.browser()
	if s, _ := e.signIn(rosa, "rosa.okafor", ""); s != 303 {
		t.Fatalf("sign-in: %d", s)
	}
	var other string
	if err := e.wp.primary.Pool.QueryRow(e.wp.ctx, `SELECT u.oidc_subject FROM app_user u JOIN app_user r ON r.oidc_issuer = u.oidc_issuer AND r.oidc_subject = 'rosa.okafor'
		WHERE u.user_id <> r.user_id LIMIT 1`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	e.iss.Users = append(e.iss.Users, devissuer.User{Subject: other, Name: "Someone Else"})
	if s, _ := e.signIn(rosa, other, "&stepUp=1"); s != 403 {
		t.Errorf("someone else's proof: %d", s)
	}
	var me map[string]any
	if s, _ := e.get(rosa, "/api/v1/me", &me); s != 200 || me["userId"] != rosaU {
		t.Errorf("the session is still Rosa's: %d %v", s, me["userId"])
	}
}

// What the public sees of a person is only their published cases, and a
// long list stops at its limit while its total does not.
func TestPublicPeopleAndLongLists(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.proc.Project = pilotPolicy.Project
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	caseID, filingID := accessCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, danielU))
	wp.waitReplica(t, "")
	pub := &apiClient{t: t, base: base}
	var party, name string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT party_id::text, name FROM public_party WHERE case_id::text = $1 ORDER BY name LIMIT 1`, caseID).Scan(&party, &name); err != nil {
		t.Fatal(err)
	}
	var who struct {
		Name  string
		Cases []map[string]string
	}
	if code := pub.do("GET", "/public/parties/"+party, "", nil, &who); code != 200 || who.Name != name || len(who.Cases) != 1 || who.Cases[0]["caseId"] != caseID {
		t.Errorf("a person in the public record: %d %+v", code, who)
	}
	for _, id := range []string{nowhere, "ñ", "%27", strings.ToUpper(caseID)} {
		if code := pub.do("GET", "/public/parties/"+url.PathEscape(id), "", nil, nil); code != 404 {
			t.Errorf("the person %q: %d", id, code)
		}
	}
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO public_party SELECT (jsonb_populate_record(p, jsonb_build_object('party_id', gen_random_uuid(), 'participant_key', 'eco-' || g, 'name', 'Ñandú Eco ' || g))).*
		FROM public_party p, generate_series(1, 130) g WHERE p.party_id::text = $1`, party); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	for path, limit := range map[string]int{"/public/search?q=" + url.QueryEscape("ñandú eco"): 50, "/public/search/advanced?type=party&q=" + url.QueryEscape("ÑANDÚ"): 100} {
		var out struct {
			Total   int
			Results []any
		}
		if code := pub.do("GET", path, "", nil, &out); code != 200 || len(out.Results) != limit || out.Total < 130 {
			t.Errorf("%s: %d, %d of %d", path, code, len(out.Results), out.Total)
		}
	}
	// A filing still waiting is found by a clerk, and by no one of the public.
	filed := mustCommit(t, wp, wp.client(t, base, celia), m{"type": "filing.submit", "requestId": "w", "input": wp.packet(t, "GC-PETITION-PACKET")})
	wp.waitReplica(t, "")
	var caption string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT caption FROM filing WHERE filing_id::text = $1`, filed["filingId"]).Scan(&caption); err != nil {
		t.Fatal(err)
	}
	if _, b := body(clerk, "/search?kind=task&q="+url.QueryEscape(strings.ToUpper(caption))); !strings.Contains(b, "filing-"+filed["filingId"].(string)) || strings.Contains(b, "filing-"+filingID) {
		t.Errorf("the clerk's search: %s", b)
	}
	if code := clerk.do("GET", "/search?q="+url.QueryEscape("\u200b \u00a0—"), "", nil, nil); code != 200 {
		t.Errorf("a search for nothing: %d", code)
	}
	if code := pub.do("POST", "/dev/session", "application/json", []byte("ñ"), nil); code != 400 && code != 404 {
		t.Errorf("a session for no user: %d", code)
	}
}

// The bench's own refusals, and the order its hearings come in.
func TestBenchEdges(t *testing.T) {
	wp := newWritePath(t)
	wp.judges = officeDB(t, wp.ctx, "judges")
	wp.apiNow = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.proc.Now = wp.apiNow
	base := startAPI(t, wp)
	wp.waitReplica(t, "")
	as := func(user, judge string) *benchUser {
		return &benchUser{apiClient: wp.client(t, base, user), judge: judge}
	}
	for _, id := range []string{nowhere, "ñ", rosaU, strings.Repeat("0", 32) + "z"} {
		if code := as(celia, url.PathEscape(id)).send("GET", "/desk", nil, nil); code != 404 {
			t.Errorf("the bench of %q: %d", id, code)
		}
	}
	judge := as(celia, celia)
	judge.must("grant", nil, vals{"userId": danielU})
	if code, out := judge.add("grant", nil, vals{"userId": danielU}); code != 409 {
		t.Errorf("let in twice: %d %v", code, out)
	}
	judge.must("work", nil, vals{"title": "Leer ñ", "dueOn": "2027-01-31"})
	folder := judge.must("folder", nil, vals{"name": "Carpeta ñ"})
	if code, out := judge.change("folder", folder, vals{}); code != 200 || fmt.Sprint(out["revision"]) != fmt.Sprint(folder["revision"]) {
		t.Errorf("nothing changed: %d %v", code, out)
	}
	judge.must("work", nil, vals{"title": "Esperar 王", "dueOn": "2027-02-01", "pausedUntil": "2027-02-10"})
	var desk struct{ Work []map[string]any }
	if code := judge.send("GET", "/desk", nil, &desk); code != 200 || len(desk.Work) != 2 {
		t.Fatalf("the desk: %d %+v", code, desk)
	}
	if a, b := desk.Work[0], desk.Work[1]; a["overdue"] != true || a["paused"] == true || b["overdue"] == true || b["paused"] != true {
		t.Errorf("late and paused work: %v %v", a, b)
	}
	for _, id := range []string{nowhere, "ñ"} {
		if code := judge.send("GET", "/cases/"+url.PathEscape(id), nil, nil); code != 404 {
			t.Errorf("the papers of case %q: %d", id, code)
		}
	}
}
