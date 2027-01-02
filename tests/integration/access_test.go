package integration

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"openxcms/internal/api"
	"openxcms/internal/engine"
	"openxcms/internal/forms"
	"openxcms/internal/intake"
	"openxcms/internal/publicview"
	"openxcms/internal/store"
)

const danielU = configManager // an examiner: staff, but outside a seal's audience (clerk, judge)

// pilotPolicy publishes guardianship cases too, so the pilot's one case
// type shows on the public side until it is sealed (fictional policy).
var pilotPolicy = publicview.Policy{Practices: []string{"probate", "guardianship_conservatorship"}, County: "Fictional"}

// waitReplica waits until the replica has replayed lsn.
func (wp *writePath) waitReplica(t *testing.T, lsn string) {
	t.Helper()
	if lsn == "" {
		lsn = wp.lastLSN(t)
	}
	if err := wp.replica.WaitFor(wp.ctx, lsn, 5*time.Second); err != nil {
		t.Fatalf("replica did not reach %s: %v", lsn, err)
	}
}

// accessCase publishes the example case type and opens a case on a petition
// the judge files and the clerk accepts. It returns the case and its filing.
func accessCase(t *testing.T, wp *writePath, filer, clerk, manager *apiClient) (caseID, filingID string) {
	t.Helper()
	d, err := engine.Load("../../definitions/examples/conservatorship-estate.v3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	def, _ := json.Marshal(d)
	_, id := manager.command(map[string]any{"type": "caseType.publish", "requestId": "acc-pub", "target": map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"},
		"input": map[string]any{"definition": json.RawMessage(def)}})
	if ev := manager.outcome(id); ev["outcome"] != "committed" {
		t.Fatalf("publish %v", ev)
	}
	_, id = filer.command(map[string]any{"type": "filing.submit", "requestId": "acc-file", "input": wp.packet(t, "GC-PETITION-PACKET")})
	ev := filer.outcome(id)
	filingID = ev["filingId"].(string)
	_, id = clerk.command(map[string]any{"type": "filing.accept", "requestId": "acc-accept", "target": map[string]string{"list": "filing-" + filingID}})
	if ev := clerk.outcome(id); ev["outcome"] != "committed" {
		t.Fatalf("accept %v", ev)
	}
	return intake.CaseIDFor(uuid.MustParse(filingID)).String(), filingID
}

// mustCommit sends a command and waits for it to commit and reach the replica.
func mustCommit(t *testing.T, wp *writePath, c *apiClient, cmd map[string]any) map[string]any {
	t.Helper()
	code, id := c.command(cmd)
	if code != 202 {
		t.Fatalf("%v: %d", cmd["type"], code)
	}
	ev := c.outcome(id)
	if ev["outcome"] != "committed" {
		t.Fatalf("%v: %v", cmd["type"], ev)
	}
	lsn, _ := ev["lsn"].(string)
	wp.waitReplica(t, lsn)
	return ev
}

// body reads a path, returning its status and body text.
func body(c *apiClient, path string) (int, string) {
	c.t.Helper()
	var b []byte
	code := c.raw("GET", path, &b)
	return code, string(b)
}

// readPaths are every read path that can name a case, a filing, its
// parties, or its hearing, for one case: what an unauthorized user must
// find nothing on.
func readPaths(caseID, filingID, partyID, hearingID, number, word string) []string {
	return []string{
		"/cases/" + caseID, "/cases/" + caseID + "/history", "/cases/" + caseID + "/documents",
		"/hearings/" + hearingID, "/hearings/" + hearingID + "/history",
		"/case-lists/recent/cases", "/case-lists/open/cases", "/case-lists/all/cases",
		"/search?q=" + url.QueryEscape(word), "/search?q=" + url.QueryEscape(number), "/search?kind=party&q=" + url.QueryEscape(word),
		"/search?kind=task&q=" + url.QueryEscape(word),
		"/parties/" + partyID, "/queues", "/tasks/filing-" + filingID, "/filings/" + filingID, "/filings/" + filingID + "/items/1",
		"/calendars", "/hearing-week", "/dashboard/changes", "/dashboard/annotations", "/dashboard/flags", "/bookmarks", "/notices",
		"/ledgers", "/case-filter-options",
	}
}

// absent checks that no read path tells the user of the case.
func absent(t *testing.T, c *apiClient, what string, paths []string, secrets ...string) {
	t.Helper()
	for _, p := range paths {
		code, b := body(c, p)
		for _, s := range secrets {
			if s != "" && strings.Contains(strings.ToLower(b), strings.ToLower(s)) {
				t.Errorf("%s: GET %s (%d) shows %q", what, p, code, s)
			}
		}
	}
}

// publicAbsent checks that the public API does not show the case.
func publicAbsent(t *testing.T, pub *apiClient, what, caseID, partyID, hearingID, number, word string) {
	t.Helper()
	if code, _ := body(pub, "/public/cases/"+caseID); code != 404 {
		t.Errorf("%s: public case %d", what, code)
	}
	if code, _ := body(pub, "/public/hearings/"+hearingID); code != 404 {
		t.Errorf("%s: public hearing %d", what, code)
	}
	if code, _ := body(pub, "/public/parties/"+partyID); code != 404 {
		t.Errorf("%s: public party %d", what, code)
	}
	for _, q := range []string{"/public/search?q=" + url.QueryEscape(number), "/public/search?q=" + url.QueryEscape(word),
		"/public/search/advanced?type=case&q=" + url.QueryEscape(word), "/public/search/advanced?type=party&q=" + url.QueryEscape(word)} {
		if _, b := body(pub, q); strings.Contains(b, caseID) || strings.Contains(b, number) {
			t.Errorf("%s: %s shows the case", what, q)
		}
	}
}

func auditCount(t *testing.T, wp *writePath, action, row string) int {
	t.Helper()
	return wp.count(t, wp.primary.Pool, `SELECT count(*) FROM audit_entry WHERE action = $1 AND row_id = $2`, action, row)
}

// eventually runs the processor until cond holds (audited reads are
// commands it records after the read is released).
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Errorf("never: %s", what)
}

// For each restriction type (a seal, an expungement, a confidential filing
// and its documents), restricted records are absent from every read path
// for an unauthorized user, including live events and the public API;
// authorized reads of restricted material are audited first; break-glass
// opens a case for a stated reason, for a limited time.
func TestAccessSealingAndThePublicProjection(t *testing.T) {
	wp := newWritePath(t)
	addOutsider(t, wp)
	var clock atomic.Value
	clock.Store(pacific("2027-02-01 09:00"))
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	wp.proc.Project = pilotPolicy.Project
	base := startAPI(t, wp)
	judge := wp.client(t, base, celia)      // files the petition: a participant
	clerk := wp.client(t, base, rosaU)      // in the seal's audience
	examiner := wp.client(t, base, danielU) // staff outside it
	outside := wp.client(t, base, outsider) // no role
	pub := &apiClient{t: t, base: base}     // the public

	caseID, filingID := accessCase(t, wp, judge, clerk, examiner)
	// A hearing, so the hearing read paths are checked as well.
	if _, id := clerk.command(map[string]any{"type": "hearing.set", "requestId": "acc-hearing", "target": map[string]string{"list": caseID}}); clerk.outcome(id)["outcome"] != "committed" {
		t.Fatal("hearing.set did not commit")
	}
	wp.waitReplica(t, "")

	// Before any restriction: the examiner and the public see the case.
	var detail struct {
		Caption, CaseNumber string
		Sealed              bool
		Parties             []struct{ PartyID, Name string }
	}
	if code := clerk.do("GET", "/cases/"+caseID, "", nil, &detail); code != 200 || len(detail.Parties) == 0 {
		t.Fatalf("clerk reads the case: %d %+v", code, detail)
	}
	number, caption, partyID, partyName := detail.CaseNumber, detail.Caption, detail.Parties[0].PartyID, detail.Parties[0].Name
	word := strings.Fields(partyName)[len(strings.Fields(partyName))-1]
	if code, _ := body(examiner, "/cases/"+caseID); code != 200 {
		t.Fatalf("examiner before the seal: %d", code)
	}
	if code, b := body(pub, "/public/cases/"+caseID); code != 200 || !strings.Contains(b, number) || !strings.Contains(b, partyName) {
		t.Fatalf("public case before the seal: %d %s", code, b)
	}
	if _, b := body(pub, "/public/search?q="+url.QueryEscape(word)); !strings.Contains(b, caseID) {
		t.Errorf("public search before the seal: %s", b)
	}
	var publicCase struct{ Hearings []struct{ ID string } }
	if _, b := body(pub, "/public/cases/"+caseID); json.Unmarshal([]byte(b), &publicCase) != nil || len(publicCase.Hearings) != 1 {
		t.Fatalf("public case before the seal lists no hearing: %s", b)
	}
	hearingID := publicCase.Hearings[0].ID
	if code, b := body(pub, "/public/hearings/"+hearingID); code != 200 || !strings.Contains(b, number) {
		t.Errorf("public hearing before the seal: %d %s", code, b)
	}
	// So that the hearing paths' absence after the seal means something.
	if code, b := body(examiner, "/hearings/"+hearingID); code != 200 || !strings.Contains(b, number) {
		t.Errorf("examiner's hearing before the seal: %d %s", code, b)
	}
	if code, _ := body(clerk, "/cases/"+caseID); code != 200 || auditCount(t, wp, "read.sealed.case", caseID) != 0 {
		t.Errorf("an open case's read is not audited")
	}

	// The examiner's window shows the case when it is sealed.
	if err := examiner.events.Write(wp.ctx, websocket.MessageText, []byte(`{"type":"subscribe","pane":"cases/detail","rows":[{"table":"court_case","row":"`+caseID+`"}]}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)

	// Only staff and judicial officers seal, citing an authority.
	if code, id := outside.command(map[string]any{"type": "case.seal", "requestId": "seal-0", "target": map[string]string{"list": caseID}, "input": map[string]string{"authority": "Fictional order"}}); code == 202 {
		if ev := outside.outcome(id); ev["outcome"] != "rejected" {
			t.Errorf("an outsider sealed: %v", ev)
		}
	}
	if _, id := clerk.command(map[string]any{"type": "case.seal", "requestId": "seal-1", "target": map[string]string{"list": caseID}, "input": map[string]string{}}); clerk.outcome(id)["outcome"] != "rejected" {
		t.Errorf("a seal without authority")
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "seal-2", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of February 1, 2027"}})
	examiner.next("withdrawal", 5*time.Second, func(ev map[string]any) bool { return recordChangedFor(ev, "court_case", caseID) })

	// Sealed: hidden from the examiner and the outsider on every read path.
	paths := readPaths(caseID, filingID, partyID, hearingID, number, word)
	for _, who := range []*apiClient{examiner, outside} {
		absent(t, who, "sealed, "+who.user, paths, caseID, number, caption, partyName)
		if code, _ := body(who, "/cases/"+caseID); code != 404 {
			t.Errorf("sealed case for %s: %d", who.user, code)
		}
	}
	publicAbsent(t, pub, "sealed", caseID, partyID, hearingID, number, word)
	if n := wp.count(t, wp.replica.Pool, `SELECT count(*) FROM public_party WHERE party_id::text = $1`, partyID); n != 0 {
		t.Errorf("sealed: %d public_party rows", n)
	}

	// The clerk sees it listed, masked, and found only by its number.
	if _, b := body(clerk, "/case-lists/recent/cases"); !strings.Contains(b, caseID) || strings.Contains(b, caption) || !strings.Contains(b, "Sealed case") {
		t.Errorf("clerk's list of a sealed case: %s", b)
	}
	if _, b := body(clerk, "/search?q="+url.QueryEscape(word)); strings.Contains(b, caseID) {
		t.Errorf("a sealed case found by a party's name: %s", b)
	}
	if _, b := body(clerk, "/search?q="+url.QueryEscape(number)); !strings.Contains(b, caseID) {
		t.Errorf("a sealed case not found by its number: %s", b)
	}
	// The clerk's read of the case is audited before it is released.
	if code := clerk.do("GET", "/cases/"+caseID, "", nil, &detail); code != 200 || !detail.Sealed || detail.Caption != caption {
		t.Errorf("clerk reads the sealed case: %d %+v", code, detail)
	}
	eventually(t, "the audited read", func() bool { return auditCount(t, wp, "read.sealed.case", caseID) == 1 })
	if code, _ := body(clerk, "/cases/"+caseID+"/history"); code != 200 {
		t.Errorf("clerk reads the sealed history: %d", code)
	}
	eventually(t, "the audited history read", func() bool { return auditCount(t, wp, "read.sealed.history", caseID) == 1 })
	// The judge filed it: a participant, so in the audience.
	if code, _ := body(judge, "/cases/"+caseID); code != 200 {
		t.Errorf("the judge, who filed it: %d", code)
	}
	// Audited reads are the API's own: no outcome reaches the user.
	// (quiet closes the socket it reads, so it reads a second window.)
	watch := wp.client(t, base, rosaU)
	if code, _ := body(clerk, "/cases/"+caseID); code != 200 {
		t.Errorf("clerk reads again: %d", code)
	}
	watch.quiet("an audit outcome", 500*time.Millisecond, func(ev map[string]any) bool { return ev["type"] == "commandOutcome" })

	// A read whose audit cannot be queued is refused.
	closed, err := store.OpenQueue(wp.ctx, os.Getenv("OPENXCMS_TEST_QUEUE_URL"), store.Options{SearchPath: "natcms_missing_schema"})
	if err != nil {
		t.Fatal(err)
	}
	closed.Pool.Close()
	broken := httptestServer(t, api.Config{Queue: closed, Replica: wp.replica, Staging: shaky{wp.objects}, Objects: shaky{wp.objects}, Forms: wp.lib, Auth: api.DevSessions{Replica: wp.replica}})
	bc := &apiClient{t: t, base: broken, user: rosaU}
	if code, b := body(bc, "/cases/"+caseID); code != 503 || strings.Contains(b, caption) {
		t.Errorf("unaudited read released: %d %s", code, b)
	}
	if code, _ := body(bc, "/case-lists/recent/cases"); code != 200 {
		t.Errorf("a list needs no audit: %d", code)
	}

	// Break-glass: a stated reason opens the case for a limited time.
	if _, id := examiner.command(map[string]any{"type": "access.breakGlass", "requestId": "bg-0", "input": map[string]string{"caseNumber": number, "reason": "short"}}); examiner.outcome(id)["outcome"] != "rejected" {
		t.Errorf("break-glass with a short reason")
	}
	if code, _ := outside.command(map[string]any{"type": "access.breakGlass", "requestId": "bg-1", "input": map[string]string{"caseNumber": number, "reason": "Fictional: I want to look."}}); code == 202 {
		// accepted for processing; the processor rejects a user with no role
	}
	mustCommit(t, wp, examiner, map[string]any{"type": "access.breakGlass", "requestId": "bg-2",
		"input": map[string]string{"caseNumber": number, "reason": "Fictional: covering the emergency calendar for the assigned examiner."}})
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM user_notice WHERE user_id::text = $1 AND text LIKE 'You may open %'`, danielU); n != 1 {
		t.Errorf("break-glass notices: %d", n)
	}
	if code := examiner.do("GET", "/cases/"+caseID, "", nil, &detail); code != 200 || detail.Caption != caption {
		t.Errorf("break-glass read: %d", code)
	}
	if n := auditCount(t, wp, "access.breakGlass", caseID); n != 1 {
		t.Errorf("break-glass audit entries: %d", n)
	}
	// The clerk read it twice, the judge once, and now the examiner.
	eventually(t, "the break-glass read audited", func() bool { return auditCount(t, wp, "read.sealed.case", caseID) == 4 })
	if code, _ := body(outside, "/cases/"+caseID); code != 404 {
		t.Errorf("the outsider's break-glass opened it: %d", code)
	}
	// The grant expires (moved into the past here, as time would).
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE access_grant SET effective = tstzrange(now() - interval '3 hours', now() - interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	if code, _ := body(examiner, "/cases/"+caseID); code != 404 {
		t.Errorf("after the grant expired: %d", code)
	}

	// Unsealing brings it back, the public projection too.
	mustCommit(t, wp, judge, map[string]any{"type": "case.unseal", "requestId": "unseal-1", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of March 1, 2027"}})
	if code, _ := body(examiner, "/cases/"+caseID); code != 200 {
		t.Errorf("examiner after unsealing: %d", code)
	}
	if code, b := body(pub, "/public/cases/"+caseID); code != 200 || !strings.Contains(b, "Seal lifted") {
		t.Errorf("public after unsealing: %d %s", code, b)
	}

	// A confidential filing (a fee waiver): its filer and the clerk's
	// restricted role only; the clerk's reads are audited, the filer's not.
	waiver := wp.packet(t, "FW-WAIVER-PACKET")
	for i := range waiver.Forms {
		if _, ok := waiver.Forms[i].Values["case_number"]; ok {
			waiver.Forms[i].Values["case_number"] = forms.Value{Text: number}
		}
	}
	ev := mustCommit(t, wp, judge, map[string]any{"type": "filing.submit", "requestId": "fw-1", "input": waiver})
	fw := ev["filingId"].(string)
	fwPaths := []string{"/queues", "/tasks/filing-" + fw, "/filings/" + fw, "/filings/" + fw + "/items/1", "/search?kind=task&q=fee"}
	absent(t, examiner, "confidential filing", fwPaths, fw)
	absent(t, outside, "confidential filing", fwPaths, fw)
	if code, _ := body(judge, "/filings/"+fw); code != 200 {
		t.Errorf("the filer reads their filing: %d", code)
	}
	if code, _ := body(clerk, "/tasks/filing-"+fw); code != 200 {
		t.Errorf("the clerk reads the confidential task: %d", code)
	}
	if code, _ := body(clerk, "/filings/"+fw+"/items/1/file"); code != 200 {
		t.Errorf("the clerk downloads its document: %d", code)
	}
	eventually(t, "audited confidential reads", func() bool {
		return auditCount(t, wp, "read.confidential.task", fw) == 1 && auditCount(t, wp, "read.confidential.document", fw+"/1") == 1
	})
	if n := auditCount(t, wp, "read.confidential.task", fw); n != 1 {
		t.Errorf("the filer's own reads are audited too: %d", n)
	}
	// An expungement hides it from everyone, the clerk and break-glass included.
	mustCommit(t, wp, clerk, map[string]any{"type": "case.expunge", "requestId": "exp-1", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of April 1, 2027"}})
	for _, who := range []*apiClient{clerk, examiner, judge, outside} {
		absent(t, who, "expunged, "+who.user, paths, caseID, caption, partyName)
	}
	publicAbsent(t, pub, "expunged", caseID, partyID, hearingID, number, word)
	if code, id := examiner.command(map[string]any{"type": "access.breakGlass", "requestId": "bg-3", "input": map[string]string{"caseNumber": number, "reason": "Fictional: covering the emergency calendar."}}); code == 202 {
		if ev := examiner.outcome(id); ev["outcome"] != "rejected" {
			t.Errorf("break-glass into an expunged case: %v", ev)
		}
	}
	if _, id := clerk.command(map[string]any{"type": "case.unseal", "requestId": "unseal-2", "target": map[string]string{"list": caseID}, "input": map[string]string{"authority": "x"}}); clerk.outcome(id)["outcome"] != "rejected" {
		t.Errorf("unsealed an expunged case")
	}

	if n := wp.count(t, wp.replica.Pool, `SELECT count(*) FROM public_case WHERE $1::text IS NOT NULL`, ""); n != 0 {
		t.Errorf("public cases after expungement: %d", n)
	}
}

// httptestServer starts an API of its own config (no processor).
func httptestServer(t *testing.T, cfg api.Config) string {
	t.Helper()
	cfg.ReadWait = 300 * time.Millisecond
	hs := httptest.NewServer(sweepReads(t, api.New(cfg)))
	t.Cleanup(hs.Close)
	return hs.URL
}

// A changed policy rebuilds the projection; the same policy does not.
func TestPublicProjectionRebuild(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Project = publicview.DefaultPolicy.Project // guardianship is not public
	base := startAPI(t, wp)
	judge, clerk, manager := wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	caseID, _ := accessCase(t, wp, judge, clerk, manager)
	cases := func() int {
		return wp.count(t, wp.primary.Pool, `SELECT count(*) FROM public_case WHERE case_id::text = $1`, caseID)
	}
	if cases() != 0 {
		t.Fatal("the default policy published a guardianship case")
	}
	pool := wp.primary.Pool
	for i, p := range []publicview.Policy{pilotPolicy, pilotPolicy, publicview.DefaultPolicy} {
		rebuilt, err := p.Rebuild(wp.ctx, pool, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if want := i != 1; rebuilt != want {
			t.Errorf("policy %d rebuilt %v", i, rebuilt)
		}
		if want := map[bool]int{true: 1, false: 0}[p.Digest() == pilotPolicy.Digest()]; cases() != want {
			t.Errorf("policy %d: %d public cases", i, cases())
		}
	}
}

// The public API's SQL names no table but the projection's.
func TestPublicReadsOnlyTheProjection(t *testing.T) {
	src, err := os.ReadFile("../../internal/api/public.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, kw := range []string{"FROM ", "JOIN "} {
		for _, part := range strings.Split(string(src), kw)[1:] {
			table := strings.FieldsFunc(part, func(r rune) bool { return r == ' ' || r == '\n' || r == '\t' || r == '(' || r == ')' })[0]
			if !strings.HasPrefix(table, "public_") && table != "unnest" && table != "SELECT" { // a subquery
				t.Errorf("the public API reads %q", table)
			}
		}
	}
}
