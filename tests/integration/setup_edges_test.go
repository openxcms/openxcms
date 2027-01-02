package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/accounts"
	"openxcms/internal/api"
	"openxcms/internal/casework"
	"openxcms/internal/configarea"
	"openxcms/internal/dataarea"
	"openxcms/internal/oidc"
	"openxcms/internal/websession"
)

// casePaths are the pages about one case, one of its hearings, and its filing.
func casePaths(caseID, filingID, hearing string) []string {
	return []string{"/cases/" + caseID, "/cases/" + caseID + "/documents", "/cases/" + caseID + "/history", "/cases/" + caseID + "/order-draft?packet=FW-ORDER-PACKET",
		"/hearings/" + hearing, "/hearings/" + hearing + "/history", "/tasks/filing-" + filingID, "/filings/" + filingID, "/filings/" + filingID + "/items/1", "/filings/" + filingID + "/items/2",
		"/filings/" + filingID + "/items/1?download=1", "/tables", "/hearing-week"}
}

// Every page of a sealed case is written down before it is shown, and is not
// shown if it cannot be. The person who filed it, who holds no role at the
// court, sees their own papers and none of the court's.
func TestSealedPagesAndTheFiler(t *testing.T) {
	wp := newWritePath(t)
	addOutsider(t, wp)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	filer, clerk := wp.client(t, base, outsider), wp.client(t, base, rosaU)
	caseID, filingID := accessCase(t, wp, filer, clerk, wp.client(t, base, configManager))
	mustCommit(t, wp, clerk, m{"type": "hearing.set", "requestId": "h", "target": map[string]string{"list": caseID}})
	wp.waitReplica(t, "")
	var hearing string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT hearing_id::text FROM hearing WHERE case_id::text = $1`, caseID).Scan(&hearing); err != nil {
		t.Fatal(err)
	}
	paths := casePaths(caseID, filingID, hearing)
	var mine map[string]any
	if code := filer.do("GET", "/cases/"+caseID, "", nil, &mine); code != 200 {
		t.Errorf("the filer's own case: %d", code)
	}
	for _, what := range []string{"money", "notices", "notes"} {
		if v, _ := mine[what].([]any); len(v) > 0 {
			t.Errorf("the filer is shown the court's %s: %v", what, v)
		}
	}
	for _, path := range paths {
		if code := filer.do("GET", path, "", nil, nil); code >= 500 {
			t.Errorf("the filer at %s: %d", path, code)
		}
	}
	// The court's notes are its own.
	for _, in := range []m{{"type": "note.add", "input": m{"table": "court_case", "text": "ñ"}}, {"type": "bookmark.set", "input": m{"table": "court_case", "row": caseID, "on": true}}} {
		in["requestId"], in["target"] = uuid.NewString(), map[string]string{"list": caseID}
		code, id := filer.command(in)
		if code != 202 {
			continue // refused at the door
		}
		if ev := filer.outcome(id); ev["outcome"] != "rejected" {
			t.Errorf("a filer's %v: %v", in["type"], ev)
		}
	}
	mustCommit(t, wp, clerk, m{"type": "case.seal", "requestId": "s", "target": map[string]string{"list": caseID}, "input": m{"authority": "Orden ficticia ñ"}})
	wp.waitReplica(t, "")
	audited := func() int {
		return wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE body->>'type' = 'audit.read'`)
	}
	for _, path := range paths[:7] {
		before := audited()
		if code := clerk.do("GET", path, "", nil, nil); code != 200 {
			t.Errorf("the clerk at %s: %d", path, code)
		} else if audited() == before {
			t.Errorf("%s of a sealed case was shown and not written down", path)
		}
	}
	for _, path := range paths[7:] {
		if code := clerk.do("GET", path, "", nil, nil); code >= 500 {
			t.Errorf("the clerk at %s: %d", path, code)
		}
	}
}

// Behind a sign-in the stand-in is told who is signed in, and is given none
// of the browser's own cookies.
func TestStandInIsToldWhoSignedIn(t *testing.T) {
	e := newSignInEnv(t)
	var got atomic.Value
	stand := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("Cookie") + "|" + r.Header.Get("Accept-Language"))
		_, _ = w.Write([]byte(`[]`))
	}))
	defer stand.Close()
	u, _ := url.Parse(stand.URL)
	p, err := oidc.Discover(e.wp.ctx, oidc.Config{Issuer: e.iss.Issuer, ClientID: "workspace", ClientSecret: "fictional-secret", RedirectURL: e.iss.Redirects[0], AMR: []string{"hwk"}})
	if err != nil {
		t.Fatal(err)
	}
	e.hs.Config.Handler = api.New(api.Config{Queue: e.wp.queue, Replica: e.wp.replica, Staging: shaky{e.wp.objects}, Objects: shaky{e.wp.objects}, Forms: e.wp.lib, Fallback: u, ReadWait: 300 * time.Millisecond,
		Auth: &websession.Manager{Provider: p, Queue: e.wp.queue, Accounts: api.StaffAccounts{Replica: e.wp.replica}, Client: "workspace", Origin: e.hs.URL, StepUp: 5 * time.Minute}})
	rosa := e.browser()
	if s, _ := e.signIn(rosa, "rosa.okafor", ""); s != 303 {
		t.Fatalf("sign-in: %d", s)
	}
	for _, path := range []string{"/api/v1/case-lists", "/api/v1/nada/que/ver"} {
		got.Store("")
		e.get(rosa, path, nil)
		if s := got.Load().(string); !strings.HasPrefix(s, api.DevCookie+"="+rosaU+"|") || strings.Contains(s, e.sessionToken(rosa)) {
			t.Errorf("%s was passed on as %q", path, s)
		}
	}
	got.Store("")
	e.get(e.browser(), "/api/v1/public/search?q=x", nil)
	if s := got.Load().(string); strings.Contains(s, api.DevCookie) {
		t.Errorf("nobody signed in, and the stand-in was told %q", s)
	}
}

// A service started without one of its parts says so, and shows no page as
// if that part were empty of trouble.
func TestServicesWithPartsMissing(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	caseID, filingID := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	wp.waitReplica(t, "")
	drawn := "/filings/" + filingID + "/items/1"
	if code := clerk.do("GET", drawn, "", nil, nil); code != 200 {
		t.Fatalf("a filed form: %d", code)
	}
	bare := httptestServer(t, api.Config{Queue: wp.queue, Replica: wp.replica, Staging: shaky{wp.objects}, Objects: shaky{wp.objects}, Auth: api.DevSessions{Replica: wp.replica}})
	c := &apiClient{t: t, base: bare, user: rosaU}
	if code := c.do("GET", drawn, "", nil, nil); code != 500 {
		t.Errorf("a form with no library to draw it: %d", code)
	}
	for _, path := range []string{"/cases/" + caseID, "/tasks/filing-" + filingID, "/bookmarks", "/conversations", "/notices", "/dashboard/flags"} {
		if code := c.do("GET", path, "", nil, nil); code != 200 {
			t.Errorf("%s without an annotation database: %d", path, code)
		}
	}
	empty := wp.objects
	empty.Root = t.TempDir()
	lost := &apiClient{t: t, base: httptestServer(t, api.Config{Queue: wp.queue, Replica: wp.replica, Staging: empty, Objects: empty, Forms: wp.lib, Auth: api.DevSessions{Replica: wp.replica}}), user: rosaU}
	if code := lost.do("GET", drawn, "", nil, nil); code != 503 {
		t.Errorf("a form whose bytes are gone: %d", code)
	}

	// The processor: no fee schedule, no fonts, no forms, no calendars.
	full := wp.proc.Handlers
	target := m{"caseId": caseID}
	try := func(what string, cfg casework.Config, who, typ, key string, target, input any, state, want string) {
		t.Helper()
		hs := casework.Handlers(cfg)
		for k, h := range accounts.Handlers() {
			hs[k] = h
		}
		wp.proc.Handlers = hs
		st := wp.settle(t, who, typ, key, target, input)
		if st.State != state || !strings.Contains(st.Reason+st.LastError, want) {
			t.Errorf("%s: %s %q %q, want %s %q", what, st.State, st.Reason, st.LastError, state, want)
		}
		wp.proc.Handlers = full
	}
	cals := casework.CalendarDir("../../definitions/calendars")
	try("no fee schedule", casework.Config{Calendars: cals}, rosaU, "fee.assess", caseID, target, m{"fee": "GC-FIRST-PAPER", "payerName": "x"}, "rejected", "no fee schedule")
	try("no fonts", casework.Config{Calendars: cals, Forms: wp.lib}, celia, "order.sign", caseID, target, m{"packet": "FW-ORDER-PACKET", "lang": "en"}, "rejected", "archival copies")
	try("no forms", casework.Config{Calendars: cals}, celia, "order.sign", caseID, target, m{"packet": "FW-ORDER-PACKET", "lang": "en"}, "dead", "form library")
	try("no calendars", casework.Config{}, rosaU, "hearing.set", caseID, target, m{}, "dead", "calendars")
	try("only a clerk", casework.Config{}, danielU, "case.assignJudge", caseID, target, m{"judgeId": celia}, "rejected", "Only a clerk")
	try("only a judge", casework.Config{Calendars: cals, Forms: wp.lib, Fonts: testFonts}, danielU, "order.sign", caseID, target, m{"packet": "FW-ORDER-PACKET"}, "rejected", "judicial officer")
	try("only the staff", casework.Config{}, uuid.NewString(), "access.breakGlass", caseID, target, m{"reason": "Necesito revisar el expediente"}, "rejected", "Only court staff")
	waiting := mustCommit(t, wp, wp.client(t, base, celia), m{"type": "filing.submit", "requestId": "again", "input": wp.packet(t, "GC-PETITION-PACKET")})["filingId"].(string)
	on := m{"filingId": waiting}
	try("filings without forms", casework.Config{}, rosaU, "filing.accept", waiting, on, m{}, "dead", "form library")
	waiting = mustCommit(t, wp, wp.client(t, base, celia), m{"type": "filing.submit", "requestId": "more", "input": wp.packet(t, "GC-PETITION-PACKET")})["filingId"].(string)
	try("filings for no court", casework.Config{Calendars: cals, Forms: wp.lib, Court: "Ñ"}, rosaU, "filing.issue", waiting, m{"filingId": waiting}, m{}, "rejected", "There is no court Ñ")
}

// The configuration area answers each mistake with what it was, and names the
// setting it was made in.
func TestConfigurationRefusals(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	srv := &configarea.Server{Base: "/config", Store: st, Auth: configarea.DevAdmin{Replica: wp.replica}, BinderStyles: []byte(""), Log: slog.New(slog.DiscardHandler)}
	h := srv.Handler()
	call := func(ctx context.Context, method, path, body string, header ...string) (int, map[string]any) {
		r := httptest.NewRequest(method, "/config/api/"+path, strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	bg := context.Background()
	save := func(key string, value any, revision int) string {
		b, _ := json.Marshal(m{"requestId": uuid.NewString(), "reason": "Motivo ñ", "changes": []m{{"key": key, "value": value, "revision": revision}}})
		return string(b)
	}
	good := save("subscription_tls", "verify-full", 0)
	for name, c := range map[string]struct {
		method, path, body string
		header             []string
		code               int
		key                string
	}{
		"no such item":              {"GET", "items/ñ", "", nil, 404, ""},
		"a save to no such item":    {"POST", "items/%F0%9F%8F%9B", good, nil, 404, ""},
		"a setting nobody knows":    {"POST", "items/public-replica", save("señal", "sí", 0), nil, 400, "señal"},
		"a choice not on the list":  {"POST", "items/public-replica", save("subscription_tls", "verify-FULL", 0), nil, 400, "subscription_tls"},
		"nothing to save":           {"POST", "items/public-replica", `{"requestId":"n","reason":"Motivo","changes":[]}`, nil, 400, ""},
		"from another site":         {"POST", "items/public-replica", good, []string{"Origin", "https://example.com.evil.invalid"}, 403, ""},
		"over plain HTTP elsewhere": {"POST", "items/public-replica", good, []string{"Origin", "http://example.com", "X-Forwarded-Proto", "https"}, 403, ""},
		"not JSON":                  {"POST", "items/public-replica", good, []string{"Content-Type", "text/plain"}, 403, ""},
	} {
		code, out := call(bg, c.method, c.path, c.body, c.header...)
		if key, _ := out["key"].(string); code != c.code || key != c.key {
			t.Errorf("%s: %d %v, want %d %q", name, code, out, c.code, c.key)
		}
	}
	if code, out := call(bg, "POST", "items/public-replica", good, "Origin", "https://example.com", "X-Forwarded-Proto", "https"); code != 200 {
		t.Errorf("a save from the site itself: %d %v", code, out)
	}
	gone, cancel := context.WithCancel(bg)
	cancel()
	for _, method := range []string{"GET", "POST"} {
		if code, _ := call(gone, method, "items/public-replica", good); code < 400 {
			t.Errorf("%s with no database: %d", method, code)
		}
	}
	dir := t.TempDir()
	for name, text := range map[string]string{"a file that is not there": "root: .\nareas:\n  - {id: a, label: A, items: [{id: x, title: X, file: nada-ñ.json}]}\n", "not a catalog": "areas: ñ"} {
		file := filepath.Join(dir, "catalog.yaml")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := configarea.Load(file); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// What the data area will not save, and mail that cannot be sent.
func TestDataAreaRefusals(t *testing.T) {
	wp := newWritePath(t)
	st := configStore(t, wp.ctx)
	mux := http.NewServeMux()
	if err := dataarea.Mount(mux, st.Pool, configarea.DevAdmin{Replica: wp.replica}, "../../ui"); err != nil {
		t.Fatal(err)
	}
	post := func(path, body string) (int, string) {
		r := httptest.NewRequest("POST", "/data/api/v1/data/"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: api.DevCookie, Value: moU})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	layout := func(over m) string {
		b := m{"requestId": uuid.NewString(), "revision": 0, "name": "Recuento ñ", "mode": "dashboard", "columns": []string{"{caseNumber}"}, "figures": []string{"{stats.active|number}"}, "charts": []string{}, "viewRoles": []string{}, "editRoles": []string{}}
		for k, v := range over {
			b[k] = v
		}
		raw, _ := json.Marshal(b)
		return string(raw)
	}
	code, raw := post("caseload/clone", layout(m{"backlinks": []string{}}))
	var saved struct{ ID string }
	if json.Unmarshal([]byte(raw), &saved); code != 200 || saved.ID == "" {
		t.Fatalf("a copy: %d %s", code, raw)
	}
	for name, c := range map[string]struct {
		path, body string
		want       int
	}{
		"no revision":                     {"caseload/clone", layout(m{"revision": nil}), 400},
		"a revision before the first":     {"caseload/clone", layout(m{"revision": -1}), 400},
		"a request ID in words":           {"caseload/clone", layout(m{"requestId": "pedido ñ"}), 400},
		"a new report, but not a copy":    {"caseload", layout(m{"adminCreate": true}), 400},
		"a schedule on the original":      {"caseload", layout(m{"schedule": m{"method": "binder", "frequency": "daily", "at": "08:00"}}), 400},
		"a time that is no time":          {"caseload/clone", layout(m{"schedule": m{"method": "binder", "frequency": "daily", "at": "8:00"}}), 400},
		"no such copy":                    {nowhere, layout(nil), 404},
		"a copy that is a word":           {"ñ", layout(nil), 404},
		"a copy of a copy, the same name": {saved.ID + "/clone", layout(m{"revision": 1, "name": "RECUENTO Ñ"}), 400},
		"an integration nobody has":       {"caseload/clone", layout(m{"integration": "ñ"}), 400},
		"for no court":                    {saved.ID, layout(m{"revision": 1, "integration": "otra"}), 400},
	} {
		if code, raw := post(c.path, c.body); code != c.want {
			t.Errorf("%s: %d %s, want %d", name, code, raw, c.want)
		}
	}
	for _, body := range []string{"", "ñ", "{}", `{"revision":-1,"body":{}}`, `{"revision":0,"body":{}} {}`, `{"revision":0,"otro":1}`, `{"revision":0,"body":"ñ"}`} {
		for _, part := range []string{"definition", "party", "schedule", "ñ"} {
			if code, _ := post("integrations/caseload/outgoing/"+part, body); code < 400 || code >= 500 {
				t.Errorf("the %s %q: %d", part, body, code)
			}
		}
	}

	var status atomic.Int32
	mail := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/otra")
		w.WriteHeader(int(status.Load()))
	}))
	defer mail.Close()
	was := http.DefaultTransport
	http.DefaultTransport = mail.Client().Transport
	defer func() { http.DefaultTransport = was }()
	e := dataarea.Email{Endpoint: mail.URL, Token: "ficticia", From: "tribunal@example.test", Origin: "https://court.example.invalid", Replica: wp.replica}
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE app_user SET email = 'maren@example.test' WHERE user_id::text = $1`, moU); err != nil {
		t.Fatal(err)
	}
	wp.waitReplica(t, "")
	for code, ok := range map[int32]bool{200: true, 202: true, 302: false, 400: false, 503: false} {
		status.Store(code)
		if err := e.Send(wp.ctx, saved.ID, moU, fmt.Sprint("clave-", code)); (err == nil) != ok {
			t.Errorf("a mail answered %d: %v", code, err)
		}
	}
}

// Accounts and groups: names already taken, people who may not join, and a
// change too long to list in full.
func TestAccountsAtTheirEdges(t *testing.T) {
	wp := newWritePath(t)
	base := startAPI(t, wp)
	admin := &userAdmin{t: t, wp: wp, apiClient: wp.client(t, base, systemAdmin)}
	group := func(name string) string {
		return fmt.Sprint(admin.must("group.create", "", m{"name": name, "description": strings.Repeat("ñ", 400)})["groupId"])
	}
	a := group("Turno ñ")
	group("Guardia 王")
	admin.refused("group.update", a, m{"name": "Guardia 王", "description": "", "roles": []string{}, "expectedRevision": 1}, "already a group with that name")
	reader := fmt.Sprint(admin.must("account.create", "", m{"kind": "external", "displayName": "Lectora Ñ", "initials": "LÑ", "roleTitle": "Attorney", "issuer": "https://id.example.invalid", "subject": "lectora"})["userId"])
	admin.refused("group.setMembers", a, m{"members": []string{reader}, "expectedRevision": 1}, "Only staff accounts")
	admin.refused("group.setMembers", a, m{"members": []string{}, "expectedRevision": 9}, "changed this")
	admin.refused("group.setMembers", a, m{"members": []string{}, "expectedRevision": 1}, "Nothing changed.")
	admin.refused("account.update", nowhere, m{"displayName": "Nadie", "initials": "N", "roleTitle": "x", "expectedRevision": 1}, "no such account")
	admin.refused("account.setAccess", rosaU, m{"role": "no_such_ñ", "groups": []string{}, "expectedRevision": 1}, "role")
	admin.refused("account.link", rosaU, m{"issuer": "https://id.example.invalid", "subject": "lectora", "expectedRevision": 1}, "already linked")
	admin.refused("account.create", "", m{"kind": "staff", "displayName": "Ñ", "initials": "Ñ", "roleTitle": "x", "issuer": "id sin esquema", "subject": "ñ"}, "")
	admin.refused("role.create", "", m{"label": "", "base": "clerk"}, "")
	// The administrator's own access is changed without a word to themselves.
	admin.must("group.setMembers", a, m{"members": []string{systemAdmin, rosaU}, "expectedRevision": 1})
}
