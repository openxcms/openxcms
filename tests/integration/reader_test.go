package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"openxcms/internal/api"
	"openxcms/internal/oidc"
	"openxcms/internal/oidc/devissuer"
	"openxcms/internal/reader"
	"openxcms/internal/store"
	"openxcms/internal/websession"
)

const marcus = "3f6d2b8a-1c4e-4a7f-9b2d-8e5c1a7f4d44" // a fictional attorney (dev-seed 0007)

// readerEnv is the external reader service in front of a development
// identity provider, beside the workspace API with development sessions.
type readerEnv struct {
	*signInEnv
}

func newReaderEnv(t *testing.T, wp *writePath) *readerEnv {
	iss := &devissuer.Issuer{ClientID: "reader", ClientSecret: "fictional-reader-secret",
		Users: []devissuer.User{{Subject: "marcus.bellamy", Name: "Marcus Bellamy"}, {Subject: "rosa.okafor", Name: "Rosa Okafor"}}}
	is := httptest.NewServer(iss)
	t.Cleanup(is.Close)
	iss.Issuer = is.URL
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE app_user SET oidc_issuer = $1`, is.URL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return wp.count(t, wp.replica.Pool, `SELECT count(*) FROM app_user WHERE oidc_issuer = $1`, is.URL) > 0
	})
	hs := httptest.NewUnstartedServer(nil)
	hs.StartTLS()
	t.Cleanup(hs.Close)
	redirect := hs.URL + "/api/v1/auth/callback"
	iss.Redirects = []string{redirect}
	p, err := oidc.Discover(wp.ctx, oidc.Config{Issuer: is.URL, ClientID: "reader", ClientSecret: "fictional-reader-secret", RedirectURL: redirect, AMR: []string{"hwk"}})
	if err != nil {
		t.Fatal(err)
	}
	ext := &store.External{Pool: wp.replica.Pool} // in deployments, a role that may only call external_* functions
	sessions := &websession.Manager{Provider: p, Queue: wp.queue, Accounts: reader.Accounts{External: ext}, Client: "reader", Origin: hs.URL}
	hs.Config.Handler = sweepReads(t, reader.New(reader.Config{Sessions: sessions, External: ext, Queue: wp.queue, Objects: shaky{wp.objects}}))
	return &readerEnv{&signInEnv{t: t, wp: wp, iss: iss, hs: hs}}
}

func TestExternalReader(t *testing.T) {
	wp := newWritePath(t)
	base := startAPI(t, wp)
	judge, clerk, manager := wp.client(t, base, celia), wp.client(t, base, rosaU), wp.client(t, base, configManager)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	caseID, _ := accessCase(t, wp, judge, clerk, manager)
	e := newReaderEnv(t, wp)

	// Staff cannot sign in to the reader service, nor external readers to
	// the workspace.
	staff := e.browser()
	if s, _ := e.signIn(staff, "rosa.okafor", ""); s != http.StatusForbidden || e.sessionToken(staff) != "" {
		t.Fatalf("staff at the reader service: %d", s)
	}
	if id, err := (api.StaffAccounts{Replica: wp.replica}).Find(wp.ctx, e.iss.Issuer, "marcus.bellamy"); err != nil || id != "" {
		t.Fatalf("an external reader found as staff: %q %v", id, err)
	}

	att := e.browser()
	if s, back := e.signIn(att, "marcus.bellamy", ""); s != http.StatusSeeOther || back != "/workspace/#view=cases" && back != "/" {
		t.Fatalf("attorney sign-in: %d %q", s, back)
	}
	var me map[string]string
	if s, _ := e.get(att, "/api/v1/me", &me); s != http.StatusOK || me["userId"] != marcus || me["roleTitle"] != "Attorney" {
		t.Fatalf("/me: %d %v", s, me)
	}
	// A reader session is no workspace session, though the cookie were carried there.
	hash := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM web_session WHERE user_id = $1 AND client = 'reader'`, marcus)
	if hash != 1 {
		t.Fatalf("reader sessions: %d", hash)
	}
	// No command endpoint, and nothing but GET and sign-out.
	if s := e.post(att, "/api/v1/commands", e.hs.URL, `{"type":"docket.addEntry","requestId":"x"}`); s != http.StatusNotFound && s != http.StatusMethodNotAllowed {
		t.Fatalf("a command at the reader service: %d", s)
	}

	cases := func() []map[string]any {
		var out struct{ Cases []map[string]any }
		if s, _ := e.get(att, "/api/v1/cases", &out); s != http.StatusOK {
			t.Fatalf("cases: %d", s)
		}
		return out.Cases
	}
	// Without an appearance the case does not exist for the attorney.
	if len(cases()) != 0 {
		t.Fatal("a case before any appearance")
	}
	if s, _ := e.get(att, "/api/v1/cases/"+caseID, nil); s != http.StatusNotFound {
		t.Fatalf("a case without appearance: %d", s)
	}

	var key string
	if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT participant_key FROM case_participation WHERE case_id::text = $1 ORDER BY role LIMIT 1`, caseID).Scan(&key); err != nil {
		t.Fatal(err)
	}
	// Only court staff enter appearances, and only for external accounts.
	if _, id := judge.command(map[string]any{"type": "appearance.enter", "requestId": "ap-0", "target": map[string]string{"list": caseID},
		"input": map[string]string{"userId": rosaU, "participantKey": key}}); judge.outcome(id)["outcome"] != "rejected" {
		t.Fatal("a staff account entered as counsel")
	}
	refused := func(typ, request string, input map[string]string, want string) {
		t.Helper()
		_, id := clerk.command(map[string]any{"type": typ, "requestId": request, "target": map[string]string{"list": caseID}, "input": input})
		if ev := clerk.outcome(id); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), want) {
			t.Fatalf("%s %v: %v", typ, input, ev)
		}
	}
	refused("appearance.enter", "ap-future", map[string]string{"userId": marcus, "participantKey": key, "effectiveOn": "2027-02-02"}, "no later than today")
	// The lawyer took the case, for one purpose, before the court entered it.
	mustCommit(t, wp, clerk, map[string]any{"type": "appearance.enter", "requestId": "ap-1", "target": map[string]string{"list": caseID},
		"input": map[string]string{"userId": marcus, "participantKey": key, "effectiveOn": "2027-01-20", "limitedTo": "the first hearing"}})
	represented := func(day, want string) {
		t.Helper()
		var got string
		if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT representation_on($1, $2, $3::date)`, caseID, key, day).Scan(&got); err != nil || got != want {
			t.Errorf("representation on %s: %q %v, want %q", day, got, err, want)
		}
	}
	represented("2027-01-19", "none")
	represented("2027-01-20", "limited")
	represented("2027-02-01", "limited")
	list := cases()
	if len(list) != 1 || list[0]["caseId"] != caseID || list[0]["represents"] != key || list[0]["sealed"] != false {
		t.Fatalf("cases after the appearance: %v", list)
	}
	var detail struct {
		Case     map[string]any
		Parties  []map[string]any
		Docket   []map[string]any
		Hearings []map[string]any
	}
	if s, _ := e.get(att, "/api/v1/cases/"+caseID, &detail); s != http.StatusOK || len(detail.Parties) == 0 || len(detail.Docket) == 0 {
		t.Fatalf("the case: %d %+v", s, detail)
	}
	last := detail.Docket[len(detail.Docket)-1]
	if !strings.Contains(last["text"].(string), "Appearance of counsel") || !strings.Contains(last["text"].(string), "limited to the first hearing") {
		t.Errorf("the appearance's docket entry: %v", last)
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE command_type = 'audit.read' AND authority = $1`, marcus); n != 0 {
		t.Errorf("an open case's read was audited: %d", n)
	}
	// Its documents download.
	var documents []string
	for _, en := range detail.Docket {
		for _, d := range en["documents"].([]any) {
			id := d.(map[string]any)["documentId"].(string)
			documents = append(documents, id)
			if s, _ := e.get(att, "/api/v1/cases/"+caseID+"/documents/"+id, nil); s != http.StatusOK {
				t.Errorf("document %s: %d", id, s)
			}
		}
	}

	for _, id := range documents {
		e.sweepNow(att, "/api/v1/cases/"+caseID+"/documents/"+id)
	}

	// A document a filing holds as confidential is withheld from counsel.
	// (The fixture marks one of the case's docketed documents so.)
	var secret string
	err := wp.primary.Pool.QueryRow(wp.ctx, `INSERT INTO filing_document (filing_id, position, kind, title, confidential, document_version_id)
		SELECT c.filing_id, (SELECT max(position) + 1 FROM filing_document WHERE filing_id = c.filing_id), 'attachment', 'Fictional confidential copy', true, dd.document_version_id
		FROM docket_entry_document dd JOIN court_case c USING (case_id) WHERE dd.case_id::text = $1 LIMIT 1
		RETURNING document_version_id::text`, caseID).Scan(&secret)
	if err != nil {
		t.Fatalf("no docketed document to restrict: %v", err)
	}
	waitFor(t, func() bool {
		return wp.count(t, wp.replica.Pool, `SELECT count(*) FROM filing_document WHERE document_version_id::text = $1 AND confidential`, secret) > 0
	})
	if raw := readBody(t, e, att, "/api/v1/cases/"+caseID); strings.Contains(raw, secret) {
		t.Errorf("a confidential document is listed for counsel")
	}
	if s, _ := e.get(att, "/api/v1/cases/"+caseID+"/documents/"+secret, nil); s != http.StatusNotFound {
		t.Errorf("a confidential document downloads: %d", s)
	}

	// Sealed, the case stays with counsel (a participant), its caption only
	// in an audited read; the read is released only once its audit is queued.
	mustCommit(t, wp, clerk, map[string]any{"type": "case.seal", "requestId": "rd-seal", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of May 1, 2027"}})
	list = cases()
	if len(list) != 1 || list[0]["sealed"] != true || list[0]["caption"] != "Sealed case" {
		t.Fatalf("a sealed case in the list: %v", list)
	}
	if s, _ := e.get(att, "/api/v1/cases/"+caseID, nil); s != http.StatusOK {
		t.Fatalf("counsel reads the sealed case: %d", s)
	}
	eventually(t, "the sealed read's audit", func() bool { return auditCount(t, wp, "read.sealed.case", caseID) >= 1 })
	e.sweepNow(att, "/api/v1/cases", "/api/v1/cases/"+caseID)
	for _, path := range []string{"/api/v1/cases/ñ", "/api/v1/cases/" + marcus, "/api/v1/cases/" + caseID + "/documents/ñ", "/api/v1/cases/" + caseID + "/documents/" + marcus} {
		if s, _ := e.get(att, path, nil); s != http.StatusNotFound {
			t.Errorf("%s: %d", path, s)
		}
	}
	if s, _ := e.get(att, "/api/v1/cases/%00", nil); s != http.StatusBadRequest {
		t.Errorf("a null character: %d", s)
	}

	// Withdrawn, the attorney loses the case at once.
	refused("appearance.withdraw", "wd-early", map[string]string{"userId": marcus, "endedOn": "2027-01-19"}, "from 2027-01-20 to today")
	mustCommit(t, wp, clerk, map[string]any{"type": "appearance.withdraw", "requestId": "ap-2", "target": map[string]string{"list": caseID},
		"input": map[string]string{"userId": marcus, "endedOn": "2027-01-29"}})
	represented("2027-01-29", "limited")
	represented("2027-01-30", "none")
	if len(cases()) != 0 {
		t.Fatal("a case after withdrawal")
	}
	if s, _ := e.get(att, "/api/v1/cases/"+caseID, nil); s != http.StatusNotFound {
		t.Fatalf("the case after withdrawal: %d", s)
	}
	// Entered again, then expunged: gone for counsel too.
	mustCommit(t, wp, clerk, map[string]any{"type": "appearance.enter", "requestId": "ap-3", "target": map[string]string{"list": caseID},
		"input": map[string]string{"userId": marcus, "participantKey": key}})
	if len(cases()) != 1 {
		t.Fatal("the case after a new appearance")
	}
	represented("2027-02-01", "full")
	represented("2027-01-31", "none")
	represented("2027-01-29", "limited") // the earlier period is kept
	// Representation needs no published court calendar.
	wp.proc.Now = func() time.Time { return pacific("2035-02-01 09:00") }
	mustCommit(t, wp, clerk, map[string]any{"type": "appearance.withdraw", "requestId": "ap-4", "target": map[string]string{"list": caseID},
		"input": map[string]string{"userId": marcus}})
	mustCommit(t, wp, clerk, map[string]any{"type": "appearance.enter", "requestId": "ap-5", "target": map[string]string{"list": caseID},
		"input": map[string]string{"userId": marcus, "participantKey": key}})
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	mustCommit(t, wp, clerk, map[string]any{"type": "case.expunge", "requestId": "rd-exp", "target": map[string]string{"list": caseID},
		"input": map[string]string{"authority": "Fictional Order of June 1, 2027"}})
	if len(cases()) != 0 {
		t.Fatal("an expunged case for counsel")
	}

	// Disabling the account ends its session (account.disable, by an account manager).
	if _, id := judge.command(map[string]any{"type": "account.disable", "requestId": "dis-0", "target": map[string]string{"userId": marcus},
		"input": map[string]string{"reason": "Fictional suspension"}}); judge.outcome(id)["outcome"] != "rejected" {
		t.Fatal("a judge without the account manager role disabled an account")
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "account.disable", "requestId": "dis-1", "target": map[string]string{"userId": marcus},
		"input": map[string]string{"reason": "Fictional suspension"}})
	if s, _ := e.get(att, "/api/v1/me", nil); s != http.StatusUnauthorized {
		t.Fatalf("a disabled reader: %d", s)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM audit_entry WHERE action = 'account.disable' AND row_id = $1`, marcus); n != 1 {
		t.Errorf("the disabling was not audited: %d", n)
	}
}

// sweepNow repeats a signed-in person's reads with each query failing in
// turn, while they may still make them: the sweep at a test's end finds
// nothing to read once the test has ended the account. A sealed case must
// never be released when its audit was not stored.
func (e *readerEnv) sweepNow(c *http.Client, paths ...string) {
	e.t.Helper()
	if sweepsOff {
		return
	}
	u, _ := url.Parse(e.hs.URL)
	for _, path := range paths {
		req := httptest.NewRequest("GET", e.hs.URL+path, nil)
		for _, k := range c.Jar.Cookies(u) {
			req.AddCookie(k)
		}
		for i := 1; ; i++ {
			ctx, p := withPlan(context.Background(), i)
			w := httptest.NewRecorder()
			e.hs.Config.Handler.ServeHTTP(w, req.Clone(ctx))
			_, hit := p.queries()
			if hit == "" {
				if w.Code != http.StatusOK || i < 3 {
					e.t.Errorf("%s with nothing failing: %d after %d queries", path, w.Code, i-1)
				}
				break
			}
			if w.Code < 500 && w.Code != http.StatusUnauthorized { // a session that cannot be read asks to sign in, showing nothing
				e.t.Errorf("%s, query %d failed: %d (%s)", path, i, w.Code, strings.Join(strings.Fields(hit), " "))
			}
		}
	}
}

func readBody(t *testing.T, e *readerEnv, c *http.Client, path string) string {
	t.Helper()
	res, err := c.Get(e.hs.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return b.String()
}

// Enrollment: an account manager enrolls an attorney linked to their
// sign-in, relinks it, and its old sign-in's sessions end.
func TestAccountEnrollment(t *testing.T) {
	wp := newWritePath(t)
	base := startAPI(t, wp)
	clerk, examiner := wp.client(t, base, rosaU), wp.client(t, base, configManager)
	e := newReaderEnv(t, wp)
	e.iss.Users = append(e.iss.Users, devissuer.User{Subject: "lena.ortiz", Name: "Lena Ortiz"}, devissuer.User{Subject: "lena.ortiz.2", Name: "Lena Ortiz"})
	create := map[string]any{"type": "account.create", "requestId": "enroll-1", "input": map[string]string{"kind": "external", "displayName": "Lena Ortiz",
		"initials": "lo", "roleTitle": "Attorney", "issuer": e.iss.Issuer, "subject": "lena.ortiz"}}
	if _, id := examiner.command(create); examiner.outcome(id)["outcome"] != "rejected" {
		t.Fatal("an examiner enrolled an account")
	}
	// The issuer must be https: the test provider's loopback address is not, so link it after.
	ev := clerk.outcome(func() string {
		in := create["input"].(map[string]string)
		in["issuer"] = "https://login.dev.natcms.invalid"
		create["requestId"] = "enroll-2"
		_, id := clerk.command(create)
		return id
	}())
	if ev["outcome"] != "committed" {
		t.Fatalf("enroll: %v", ev)
	}
	var userID string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT user_id::text FROM app_user WHERE oidc_subject = 'lena.ortiz' AND kind = 'external' AND initials = 'LO'`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if ev["userId"] != userID {
		t.Errorf("the outcome names account %v, not %s", ev["userId"], userID)
	}
	// The same sign-in cannot link two accounts.
	create["requestId"] = "enroll-3"
	if _, id := clerk.command(create); clerk.outcome(id)["outcome"] != "rejected" {
		t.Fatal("one sign-in linked to two accounts")
	}
	// Linked to the test provider (as after a change of provider), she signs in.
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE app_user SET oidc_issuer = $1 WHERE user_id = $2`, e.iss.Issuer, userID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		return wp.count(t, wp.replica.Pool, `SELECT count(*) FROM app_user WHERE user_id = $1 AND oidc_issuer = $2`, userID, e.iss.Issuer) == 1
	})
	lena := e.browser()
	if s, _ := e.signIn(lena, "lena.ortiz", ""); s != http.StatusSeeOther {
		t.Fatalf("the enrolled attorney signs in: %d", s)
	}
	if s, _ := e.get(lena, "/api/v1/me", nil); s != http.StatusOK {
		t.Fatalf("/me: %d", s)
	}
	// Relinked to a new subject: the old sign-in's session ends.
	ev2 := mustCommitRaw(t, wp, clerk, map[string]any{"type": "account.link", "requestId": "link-1", "target": map[string]string{"userId": userID},
		"input": map[string]string{"issuer": "https://login.dev.natcms.invalid", "subject": "lena.ortiz.2"}})
	if ev2["outcome"] != "committed" {
		t.Fatalf("link: %v", ev2)
	}
	if s, _ := e.get(lena, "/api/v1/me", nil); s != http.StatusUnauthorized {
		t.Fatalf("a session of the old sign-in: %d", s)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM audit_entry WHERE action IN ('account.create', 'account.link') AND row_id = $1`, userID); n != 2 {
		t.Errorf("enrollment audits: %d", n)
	}
}

func mustCommitRaw(t *testing.T, wp *writePath, c *apiClient, cmd map[string]any) map[string]any {
	t.Helper()
	_, id := c.command(cmd)
	ev := c.outcome(id)
	lsn, _ := ev["lsn"].(string)
	wp.waitReplica(t, lsn)
	return ev
}

// The reader service reads the record only through the external_*
// functions: its SQL names no table.
func TestReaderReadsOnlyExternalFunctions(t *testing.T) {
	src, err := os.ReadFile("../../internal/reader/reader.go")
	if err != nil {
		t.Fatal(err)
	}
	queries := regexp.MustCompile("(?s)`(SELECT[^`]*)`").FindAllStringSubmatch(string(src), -1)
	if len(queries) < 5 {
		t.Fatalf("found %d queries", len(queries))
	}
	from := regexp.MustCompile(`(?i)\bFROM\s+([a-z_]+)`)
	for _, q := range queries {
		for _, m := range from.FindAllStringSubmatch(q[1], -1) {
			if !strings.HasPrefix(m[1], "external_") {
				t.Errorf("the reader reads %s: %s", m[1], q[1])
			}
		}
		if regexp.MustCompile(`(?i)\b(JOIN|INSERT|UPDATE|DELETE)\b`).MatchString(q[1]) {
			t.Errorf("the reader's query does more than call a function: %s", q[1])
		}
	}
}
