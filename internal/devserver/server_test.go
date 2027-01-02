package devserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/santhosh-tekuri/jsonschema/v5"

	"openxcms/internal/devdata"
	"openxcms/internal/forms"
	"openxcms/internal/testenv"
	"openxcms/internal/uigen"
)

func TestMain(m *testing.M) { testenv.Main(m) }

var testData = devdata.Generate(7, 2000)

// Read and worked out once for the package. Each test has its own copy, or,
// of the derived data, its own history.
var (
	formLibrary = testenv.Loaded(func() (*forms.Library, error) { return forms.Load("../../definitions/forms") })
	clerkSpec   = testenv.Loaded(func() (*uigen.Spec, error) { return uigen.Load("../../ui/specs/clerk.ui.yaml") })
	derivedOnce sync.Once
	testDerived *derived
)

// harness runs a server and gives each development user an HTTP client and an events socket.
type harness struct {
	t   *testing.T
	srv *httptest.Server
	s   *Server
}

func newHarness(t *testing.T, configure ...func(*forms.Library)) *harness {
	t.Helper()
	raw, err := os.ReadFile("../../ui/preview/clerk.preview.json")
	if err != nil {
		t.Fatal(err)
	}
	var preview map[string]json.RawMessage
	if err := json.Unmarshal(raw, &preview); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	clock := time.Date(2027, 3, 16, 9, 0, 0, 0, time.UTC)
	lib := formLibrary(t)
	for _, edit := range configure {
		edit(lib)
	}
	derivedOnce.Do(func() { testDerived = derive(testData, previewHearings(preview)) })
	roles, err := uigen.LoadRoles("../../ui/roles/clerk.roles.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{Base: "/workspace", Preview: preview, Data: testData, derived: testDerived, Forms: lib, Spec: clerkSpec(t), Roles: roles, Now: func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		clock = clock.Add(time.Second)
		return clock
	}})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, srv: httptest.NewServer(s.Handler()), s: s}
	t.Cleanup(h.srv.Close)
	return h
}

type session struct {
	h        *harness
	client   *http.Client
	events   chan map[string]any
	accepted map[string]string
	conn     *websocket.Conn
	ctx      context.Context
}

// subscribe says that a pane of this session shows the given records
// ("table/row"), as the workspace does when it draws a list or detail.
func (ss *session) subscribe(pane string, keys ...string) {
	ss.h.t.Helper()
	rows := []map[string]string{}
	for _, k := range keys {
		table, row, _ := strings.Cut(k, "/")
		rows = append(rows, map[string]string{"table": table, "row": row})
	}
	data, _ := json.Marshal(map[string]any{"type": "subscribe", "pane": pane, "rows": rows})
	if err := ss.conn.Write(ss.ctx, websocket.MessageText, data); err != nil {
		ss.h.t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond) // let the server register it
}

// recordChangedHas matches a recordChanged event naming table/row.
func recordChangedHas(key string) func(map[string]any) bool {
	return func(ev map[string]any) bool {
		if ev["type"] != "recordChanged" {
			return false
		}
		for _, r := range ev["rows"].([]any) {
			m := r.(map[string]any)
			if m["table"].(string)+"/"+m["row"].(string) == key {
				return true
			}
		}
		return false
	}
}

// as signs in as a user and opens that user's events socket.
func (h *harness) as(userID string) *session {
	h.t.Helper()
	jar, _ := cookiejar.New(nil)
	ss := &session{h: h, accepted: map[string]string{}, client: &http.Client{Jar: jar}, events: make(chan map[string]any, 100)}
	ss.do("POST", "/dev/session", map[string]string{"userId": userID}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	h.t.Cleanup(cancel)
	hdr := http.Header{}
	for _, c := range jar.Cookies(mustURL(h.srv.URL + "/workspace/")) {
		hdr.Add("Cookie", c.Name+"="+c.Value)
	}
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(h.srv.URL, "http")+"/workspace/api/v1/events", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		h.t.Fatal(err)
	}
	ss.conn, ss.ctx = conn, ctx
	go func() {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var ev map[string]any
			if json.Unmarshal(data, &ev) == nil {
				ss.events <- ev
			}
		}
	}()
	time.Sleep(30 * time.Millisecond) // let the server register the socket
	return ss
}

func (ss *session) do(method, path string, body, out any) int {
	ss.h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, ss.h.srv.URL+"/workspace/api/v1"+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	res, err := ss.client.Do(req)
	if err != nil {
		ss.h.t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func (ss *session) command(typ, requestID string, target map[string]string, input map[string]any) {
	ss.h.t.Helper()
	var accepted struct{ CommandID string }
	if code := ss.do("POST", "/commands", map[string]any{"type": typ, "requestId": requestID, "target": target, "input": input}, &accepted); code != 202 {
		ss.h.t.Fatalf("command %s: HTTP %d", typ, code)
	}
	if accepted.CommandID == "" || accepted.CommandID == requestID {
		ss.h.t.Fatalf("expected a server-issued command ID, got %q", accepted.CommandID)
	}
	ss.accepted[requestID] = accepted.CommandID
}

// wait returns the next event matching f, or fails after a second.
func (ss *session) wait(what string, f func(map[string]any) bool) map[string]any {
	ss.h.t.Helper()
	deadline := time.After(time.Second)
	for {
		select {
		case ev := <-ss.events:
			if f(ev) {
				return ev
			}
		case <-deadline:
			ss.h.t.Fatalf("no %s event", what)
		}
	}
}

func (ss *session) outcomeOf(requestID string) func(map[string]any) bool {
	return func(ev map[string]any) bool {
		return ev["type"] == "commandOutcome" && ev["commandId"] == ss.accepted[requestID]
	}
}

func changedHas(path string) func(map[string]any) bool {
	return func(ev map[string]any) bool {
		if ev["type"] != "changed" {
			return false
		}
		for _, p := range ev["paths"].([]any) {
			if p == path {
				return true
			}
		}
		return false
	}
}

func (ss *session) notices() int {
	var n struct{ Count int }
	ss.do("GET", "/notices", nil, &n)
	return n.Count
}

func TestDirectMessageArrivesInstantly(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	before := daniel.notices()

	rosa.command("message.send", "req-1", map[string]string{"view": "messages", "conversations": "u-" + danielID}, map[string]any{"text": "Byrne inventory is in."})
	if ev := rosa.wait("outcome", rosa.outcomeOf("req-1")); ev["outcome"] != "committed" {
		t.Fatalf("outcome %v", ev)
	}
	daniel.wait("changed thread", changedHas("/api/v1/conversations/u-"+rosaID))
	daniel.wait("notice", func(ev map[string]any) bool {
		return ev["type"] == "notice" && strings.Contains(ev["text"].(string), "Rosa Okafor: Byrne inventory")
	})
	if got := daniel.notices(); got != before+1 {
		t.Fatalf("Daniel's notices = %d, want %d", got, before+1)
	}

	var thread struct {
		Title    string
		Messages []threadMessage
	}
	daniel.do("GET", "/conversations/u-"+rosaID, nil, &thread)
	last := thread.Messages[len(thread.Messages)-1]
	if thread.Title != "Rosa Okafor" || last.Text != "Byrne inventory is in." || last.Mine {
		t.Fatalf("thread %+v", thread)
	}
	if got := daniel.notices(); got != before {
		t.Fatalf("after reading, notices = %d, want %d", got, before)
	}
}

func TestGroupMessagesAndMembership(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	team, intake := "g-3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31", "g-8d2b4e6f-1a3c-4b5d-9e7f-2c4a6e8b0d42"

	daniel.command("message.send", "g-1", map[string]string{"conversations": team}, map[string]any{"text": "Team meeting at 2."})
	rosa.wait("group thread changed", changedHas("/api/v1/conversations/"+team))

	daniel.command("message.send", "g-2", map[string]string{"conversations": intake}, map[string]any{"text": "Let me in"})
	if ev := daniel.wait("outcome", daniel.outcomeOf("g-2")); ev["outcome"] != "rejected" {
		t.Fatalf("non-member sent to a group: %v", ev)
	}
	var convs []convItem
	daniel.do("GET", "/conversations", nil, &convs)
	for _, c := range convs {
		if c.ID == intake {
			t.Fatal("Daniel can see a group he is not in")
		}
	}
	if code := daniel.do("GET", "/conversations/"+intake, nil, nil); code != 404 {
		t.Fatalf("reading another group's thread: HTTP %d", code)
	}
}

func TestDuplicateRequestIDs(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	target := map[string]string{"conversations": "u-" + danielID}
	rosa.command("message.send", "dup", target, map[string]any{"text": "once"})
	rosa.wait("first", rosa.outcomeOf("dup"))
	rosa.command("message.send", "dup", target, map[string]any{"text": "once"})
	if ev := rosa.wait("retry", rosa.outcomeOf("dup")); ev["outcome"] != "committed" {
		t.Fatalf("retry: %v", ev)
	}
	rosa.command("message.send", "dup", target, map[string]any{"text": "different"})
	if ev := rosa.wait("conflict", rosa.outcomeOf("dup")); ev["outcome"] != "conflict" {
		t.Fatalf("reuse with different text: %v", ev)
	}
	var thread struct{ Messages []threadMessage }
	rosa.do("GET", "/conversations/u-"+danielID, nil, &thread)
	n := 0
	for _, m := range thread.Messages {
		if m.Text == "once" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("message stored %d times", n)
	}
}

func TestMessageReferences(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	c := testData.Cases[5]
	p := testData.Parties[0]
	target := map[string]string{"conversations": "u-" + danielID}
	rosa.command("message.send", "r-1", target, map[string]any{"text": "See these", "references": []any{
		map[string]any{"kind": "case", "id": c.ID, "title": "forged title"},
		map[string]any{"kind": "party", "id": p.ID},
	}})
	if ev := rosa.wait("outcome", rosa.outcomeOf("r-1")); ev["outcome"] != "committed" {
		t.Fatalf("outcome %v", ev)
	}
	var thread struct{ Messages []threadMessage }
	rosa.do("GET", "/conversations/u-"+danielID, nil, &thread)
	refs := thread.Messages[len(thread.Messages)-1].References
	if len(refs) != 2 || refs[0].Title != c.Number+" · "+c.Caption || refs[0].CaseID != c.ID || refs[1].Title != p.Name() || refs[1].Kind != "party" {
		t.Fatalf("references %+v", refs)
	}

	rosa.command("message.send", "r-2", target, map[string]any{"text": "x", "references": []any{map[string]any{"kind": "case", "id": "nope"}}})
	if ev := rosa.wait("unknown ref", rosa.outcomeOf("r-2")); ev["outcome"] != "rejected" {
		t.Fatalf("unknown reference accepted: %v", ev)
	}
	many := []any{}
	for i := 0; i <= MaxReferences; i++ {
		many = append(many, map[string]any{"kind": "case", "id": c.ID})
	}
	rosa.command("message.send", "r-3", target, map[string]any{"text": "x", "references": many})
	if ev := rosa.wait("too many refs", rosa.outcomeOf("r-3")); ev["outcome"] != "rejected" {
		t.Fatalf("too many references accepted: %v", ev)
	}
}

func TestNotesCountAsUnreadUntilSeen(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	shared := testData.WithoutConfidential()
	c := shared.Cases[10]
	before, rosaBefore := daniel.notices(), rosa.notices()
	daniel.subscribe("cases/reading", "court_case/"+c.ID)

	rosa.command("note.add", "n-1", map[string]string{"view": "cases", "list": c.ID}, map[string]any{"table": "court_case", "text": "Called the conservator."})
	if ev := rosa.wait("outcome", rosa.outcomeOf("n-1")); ev["outcome"] != "committed" {
		t.Fatalf("outcome %v", ev)
	}
	daniel.wait("case changed", recordChangedHas("court_case/"+c.ID))
	daniel.wait("notice", func(ev map[string]any) bool {
		return ev["type"] == "notice" && strings.Contains(ev["text"].(string), "added a note")
	})
	if got := daniel.notices(); got != before+1 {
		t.Fatalf("notices = %d, want %d", got, before+1)
	}
	if got := rosa.notices(); got != rosaBefore {
		t.Fatalf("the author's own note changed her notices from %d to %d", rosaBefore, got)
	}

	var detail struct{ Notes []threadNote }
	daniel.do("GET", "/cases/"+c.ID, nil, &detail)
	if len(detail.Notes) != 1 || detail.Notes[0].Author != "Rosa Okafor" || detail.Notes[0].Mine {
		t.Fatalf("notes %+v", detail.Notes)
	}
	if got := daniel.notices(); got != before {
		t.Fatalf("after viewing the case, notices = %d, want %d", got, before)
	}

	// Party notes, and notes on unknown rows.
	p := shared.Parties[3]
	daniel.command("note.add", "n-2", map[string]string{"list": p.ID}, map[string]any{"table": "party", "text": "Prefers mail."})
	daniel.wait("party note", daniel.outcomeOf("n-2"))
	var party struct {
		Name  string
		Notes []threadNote
	}
	rosa.do("GET", "/parties/"+p.ID, nil, &party)
	if party.Name != p.Name() || len(party.Notes) != 1 {
		t.Fatalf("party %+v", party)
	}
	daniel.command("note.add", "n-3", map[string]string{"list": "nope"}, map[string]any{"table": "court_case", "text": "x"})
	if ev := daniel.wait("bad row", daniel.outcomeOf("n-3")); ev["outcome"] != "rejected" {
		t.Fatalf("note on unknown row accepted: %v", ev)
	}
}

func TestSearchCasesAndParties(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	c := testData.Cases[0]
	var hits []searchResult
	rosa.do("GET", "/search?q="+c.Number, nil, &hits)
	if len(hits) == 0 || hits[0].CaseID != c.ID || hits[0].Kind != "case" || hits[0].ID != c.ID {
		t.Fatalf("hits %+v", hits)
	}
	rosa.do("GET", "/search?q=a", nil, &hits)
	if len(hits) != searchLimit {
		t.Fatalf("got %d hits, want %d", len(hits), searchLimit)
	}
}

// A case's parties carry their party ID, and a party's cases their case ID,
// so the details can link to each other.
func TestDetailsCarryRelatedIDs(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	c := testData.Cases[0]
	var cd struct{ Parties []struct{ PartyID string } }
	rosa.do("GET", "/cases/"+c.ID, nil, &cd)
	if len(cd.Parties) == 0 || cd.Parties[0].PartyID != c.Parties[0].PartyID {
		t.Fatalf("case parties %+v", cd.Parties)
	}
	var pd struct{ Cases []struct{ CaseID string } }
	rosa.do("GET", "/parties/"+c.Parties[0].PartyID, nil, &pd)
	found := false
	for _, pc := range pd.Cases {
		found = found || pc.CaseID == c.ID
	}
	if !found {
		t.Fatalf("party cases %+v lack %s", pd.Cases, c.ID)
	}
}

// Record changes go only to connections showing the record (ADR 0019): a
// session that subscribed gets recordChanged, one that did not gets nothing
// for that record, and a pane's subscription is replaced when it redraws.
func TestRecordChangesGoToSubscribers(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	target := map[string]string{"view": "queues", "list": "t-103"}
	note := func(id string) {
		t.Helper()
		rosa.command("note.add", id, target, map[string]any{"table": "task", "text": "Checked (" + id + ")."})
		if ev := rosa.wait("note "+id, rosa.outcomeOf(id)); ev["outcome"] != "committed" {
			t.Fatalf("note: %v", ev)
		}
	}
	// Not subscribed: no recordChanged and no task path for Daniel.
	note("n-1")
	quiet := func(what string) {
		t.Helper()
		deadline := time.After(300 * time.Millisecond)
		for {
			select {
			case ev := <-daniel.events:
				if recordChangedHas("task/t-103")(ev) || changedHas("/api/v1/tasks/t-103")(ev) {
					t.Fatalf("%s: got %v", what, ev)
				}
			case <-deadline:
				return
			}
		}
	}
	quiet("unsubscribed")

	// Subscribed: recordChanged names the task.
	daniel.subscribe("queues/reading", "task/t-103")
	note("n-2")
	ev := daniel.wait("task changed", recordChangedHas("task/t-103"))
	eventSchema, err := jsonschema.Compile("../../schemas/events.v1.8.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := eventSchema.Validate(ev); err != nil {
		t.Fatalf("recordChanged does not match the events contract: %v", err)
	}

	// The pane moves to another task: t-103 is no longer reported.
	daniel.subscribe("queues/reading", "task/t-101")
	note("n-3")
	quiet("after the pane moved on")

	// Unknown records, tables, and malformed messages are ignored.
	daniel.subscribe("queues/reading", "task/no-such-task", "secret/x", "task/t-103")
	h.s.mu.Lock()
	var keys []string
	for c := range h.s.conns[danielID] {
		keys = append(keys, c.subs["queues/reading"]...)
	}
	h.s.mu.Unlock()
	if strings.Join(keys, ",") != "task/t-103" {
		t.Fatalf("subscriptions %v", keys)
	}
	if err := daniel.conn.Write(daniel.ctx, websocket.MessageText, []byte(`{"type":"subscribe","pane":"","rows":[]}`)); err != nil {
		t.Fatal(err)
	}
	note("n-4")
	daniel.wait("still subscribed", recordChangedHas("task/t-103"))
}

// A connection keeps at most MaxSubscriptions records across its panes.
func TestSubscriptionsAreLimited(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	var keys []string
	for i := 0; len(keys) < MaxSubscriptions+50 && i < len(testData.Cases); i++ {
		if !testData.Cases[i].Confidential {
			keys = append(keys, "court_case/"+testData.Cases[i].ID)
		}
	}
	rosa.subscribe("cases/list", keys[:300]...)
	rosa.subscribe("parties/list", keys[300:]...)
	h.s.mu.Lock()
	defer h.s.mu.Unlock()
	for c := range h.s.conns[rosaID] {
		if n := len(c.subs["cases/list"]) + len(c.subs["parties/list"]); n != MaxSubscriptions {
			t.Fatalf("%d subscriptions, want %d", n, MaxSubscriptions)
		}
	}
}

// A view's search box asks for one kind of record and gets only that kind.
func TestSearchOneKind(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	firstWord := func(s string) string { return strings.Fields(s)[0] }
	var hearing, account string
	for id := range h.s.hearings {
		hearing = id
		break
	}
	for id := range h.s.accounts {
		account = id
		break
	}
	var task string
	for id := range h.s.tasks.m {
		task = id
		break
	}
	for _, tc := range []struct{ kind, q, want string }{
		{"case", "a", ""},
		{"party", "a", ""},
		{"hearing", firstWord(h.s.hearings[hearing].Title), hearing},
		{"task", firstWord(h.s.tasks.m[task].Title), task},
		{"account", firstWord(h.s.accounts[account]), account},
	} {
		var hits []searchResult
		if code := rosa.do("GET", "/search?kind="+tc.kind+"&q="+url.QueryEscape(tc.q), nil, &hits); code != 200 || len(hits) == 0 {
			t.Fatalf("%s %q: HTTP %d, %d hits", tc.kind, tc.q, code, len(hits))
		}
		found := tc.want == ""
		for _, hit := range hits {
			if hit.Kind != tc.kind {
				t.Fatalf("%s search returned a %s: %+v", tc.kind, hit.Kind, hit)
			}
			found = found || hit.ID == tc.want
		}
		if !found {
			t.Errorf("%s %q: %s not among %+v", tc.kind, tc.q, tc.want, hits)
		}
	}
	if code := rosa.do("GET", "/search?kind=message&q=a", nil, nil); code != 400 {
		t.Fatalf("unknown kind: HTTP %d", code)
	}
}

func TestSessionsAndPreviewFallback(t *testing.T) {
	h := newHarness(t)
	daniel := h.as(danielID)
	var u user
	daniel.do("GET", "/me", nil, &u)
	if u.DisplayName != "Daniel Whitfield" {
		t.Fatalf("me = %+v", u)
	}
	if code := daniel.do("POST", "/dev/session", map[string]string{"userId": "nobody"}, nil); code != 404 {
		t.Fatalf("unknown user: HTTP %d", code)
	}
	var queues []map[string]any
	if code := daniel.do("GET", "/queues", nil, &queues); code != 200 || len(queues) == 0 {
		t.Fatalf("preview fallback: HTTP %d", code)
	}
	if code := daniel.do("GET", "/no-such-thing", nil, nil); code != 404 {
		t.Fatalf("unknown path: HTTP %d", code)
	}
	// Signing out ends the development session; the demo then signs the
	// browser into its default user.
	if code := daniel.do("POST", "/auth/signout", nil, nil); code != 200 {
		t.Fatalf("sign out: HTTP %d", code)
	}
	daniel.do("GET", "/me", nil, &u)
	if u.DisplayName == "Daniel Whitfield" {
		t.Fatal("still signed in after signing out")
	}
}

// TestDevSeedGroupsMatchServer keeps the SQL seed and the server's groups in step.
func TestDevSeedGroupsMatchServer(t *testing.T) {
	var sql []byte
	for _, f := range []string{"0002_groups_and_messages.sql", "0005_group_roles.sql"} {
		b, err := os.ReadFile("../../migrations/dev-seed/" + f)
		if err != nil {
			t.Fatal(err)
		}
		sql = append(sql, b...)
	}
	for _, g := range seedGroups() {
		if !regexp.MustCompile(`'` + g.ID + `', '` + regexp.QuoteMeta(g.Name) + `'`).Match(sql) {
			t.Errorf("group %s (%s) missing from the SQL seed", g.Name, g.ID)
		}
		for _, role := range g.Roles {
			if !strings.Contains(string(sql), "('"+g.ID+"', '"+role+"')") {
				t.Errorf("role %s of %s missing from the SQL seed", role, g.Name)
			}
		}
		for _, m := range g.Members {
			if !strings.Contains(string(sql), "('"+g.ID+"', '"+m+"')") {
				t.Errorf("membership %s in %s missing from the SQL seed", m, g.Name)
			}
		}
	}
	for _, m := range seedMessages() {
		if !strings.Contains(string(sql), m.ID) || !strings.Contains(string(sql), m.Body) {
			t.Errorf("message %s missing from the SQL seed", m.ID)
		}
	}
}

func mustURL(s string) *url.URL { u, _ := url.Parse(s); return u }

func TestCommandRecoveryAndContentConflicts(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	target := map[string]string{"conversations": "u-" + danielID}
	input := map[string]any{"text": "Review requested"}
	rosa.command("message.send", "same-request", target, input)
	id := rosa.accepted["same-request"]
	var result commandResult
	path := "/commands/" + id
	if status := rosa.do("GET", path, nil, &result); status != 200 || result.Outcome != "committed" || result.CommandID != id {
		t.Fatalf("recovered result: %d %+v", status, result)
	}
	if status := daniel.do("GET", path, nil, nil); status != 404 {
		t.Fatalf("other user's command status: %d", status)
	}
	for _, variation := range []struct {
		typ    string
		target map[string]string
		input  map[string]any
	}{
		{"message.send", map[string]string{"conversations": "g-" + seedGroups()[0].ID}, input},
		{"message.send", target, map[string]any{"text": "Review requested", "references": []any{map[string]string{"kind": "case", "id": testData.Cases[0].ID}}}},
		{"note.add", map[string]string{"list": testData.Cases[0].ID}, map[string]any{"text": "Review requested", "table": "court_case"}},
	} {
		rosa.command(variation.typ, "same-request", variation.target, variation.input)
		conflictID := rosa.accepted["same-request"]
		if status := rosa.do("GET", "/commands/"+conflictID, nil, &result); status != 200 || result.CommandID != conflictID || result.Outcome != "conflict" {
			t.Fatalf("changed command: %d %+v", status, result)
		}
	}
	rosa.command("message.send", "same-request", target, input)
	if rosa.accepted["same-request"] != id {
		t.Fatal("identical retry replaced the original receipt")
	}
	daniel.command("note.add", "same-request", map[string]string{"list": "missing"}, map[string]any{"text": "test", "table": "court_case"})
	if ev := daniel.wait("independent rejected command", daniel.outcomeOf("same-request")); ev["outcome"] != "rejected" {
		t.Fatal(ev)
	}
}

func TestRestrictedNotesInheritRecordVisibility(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	before := daniel.notices()
	shared := testData.WithoutConfidential()
	var restricted devdata.Case
	var partyID string
	for _, c := range testData.Cases {
		if !c.Confidential {
			continue
		}
		for _, p := range c.Parties {
			if len(shared.CasesOf(p.PartyID)) == 0 {
				restricted, partyID = c, p.PartyID
				break
			}
		}
		if partyID != "" {
			break
		}
	}
	if partyID == "" {
		t.Fatal("fixture needs a restricted party")
	}
	for _, item := range []struct{ table, id, path string }{
		{"court_case", restricted.ID, "/cases/"},
		{"party", partyID, "/parties/"},
	} {
		target := map[string]string{"list": item.id}
		input := map[string]any{"text": "restricted fixture note", "table": item.table}
		rosa.command("note.add", item.table, target, input)
		if ev := rosa.wait("authorized write", rosa.outcomeOf(item.table)); ev["outcome"] != "committed" {
			t.Fatal(ev)
		}
		if code := daniel.do("GET", item.path+item.id, nil, nil); code != 404 {
			t.Fatalf("restricted detail returned %d", code)
		}
		daniel.command("note.add", item.table, target, input)
		// Daniel's rejection arrives after all notifications from Rosa's command.
		ev := daniel.wait("own result", func(ev map[string]any) bool {
			if ev["type"] == "notice" || ev["type"] == "changed" {
				t.Fatalf("restricted push: %v", ev)
			}
			return daniel.outcomeOf(item.table)(ev)
		})
		if ev["outcome"] != "rejected" {
			t.Fatal(ev)
		}

	}
	if n := daniel.notices(); n != before {
		t.Fatalf("restricted notes changed count from %d to %d", before, n)
	}
	var list []convItem
	daniel.do("GET", "/conversations", nil, &list)
	for _, c := range list {
		if c.ID == notesConv && c.Unread != 0 {
			t.Fatal(c)
		}
	}
	var feed struct{ Messages []threadMessage }
	daniel.do("GET", "/conversations/"+notesConv, nil, &feed)
	if len(feed.Messages) != 0 {
		t.Fatal("restricted recent notes", feed)
	}
	rosa.do("GET", "/conversations/"+notesConv, nil, &feed)
	if len(feed.Messages) != 2 {
		t.Fatalf("authorized recent notes = %d", len(feed.Messages))
	}
	var hits []searchResult
	daniel.do("GET", "/search?q="+restricted.Number, nil, &hits)
	if len(hits) != 0 {
		t.Fatal("restricted search hits", hits)
	}
	var rows []map[string]any
	daniel.do("GET", "/case-lists/confidential/cases", nil, &rows)
	if len(rows) != 0 {
		t.Fatal("restricted case list", rows)
	}
	daniel.do("GET", "/party-lists/noted/parties", nil, &rows)
	if len(rows) != 0 {
		t.Fatal("restricted noted parties", rows)
	}
}

func TestCommandContractWithConcurrentRetries(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	submission := map[string]any{
		"type": "note.add", "requestId": "concurrent",
		"target": map[string]any{"list": testData.Cases[0].ID},
		"input":  map[string]any{"table": "court_case", "text": "One note"},
	}
	schema, err := jsonschema.Compile("../../schemas/command.v1.5.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(submission); err != nil {
		t.Fatal(err)
	}
	eventSchema, err := jsonschema.Compile("../../schemas/events.v1.8.schema.json")
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	ids := make([]string, 6)
	for i := range ids {
		wg.Go(func() {
			var ack struct{ CommandID string }
			if status := rosa.do("POST", "/commands", submission, &ack); status != 202 {
				t.Errorf("HTTP %d", status)
			}
			ids[i] = ack.CommandID
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("inconsistent acceptance IDs: %v", ids)
		}
	}
	ev := rosa.wait("outcome", func(ev map[string]any) bool { return ev["type"] == "commandOutcome" })
	if err := eventSchema.Validate(ev); err != nil {
		t.Fatal(err)
	}
	var recovered map[string]any
	if status := rosa.do("GET", "/commands/"+ids[0], nil, &recovered); status != 200 {
		t.Fatalf("recovery HTTP %d", status)
	}
	if err := eventSchema.Validate(recovered); err != nil {
		t.Fatal(err)
	}
	if recovered["commandId"] != ev["commandId"] || recovered["outcome"] != ev["outcome"] {
		t.Fatalf("recovery: %v, websocket: %v", recovered, ev)
	}
	var detail struct{ Notes []threadNote }
	rosa.do("GET", "/cases/"+testData.Cases[0].ID, nil, &detail)
	if len(detail.Notes) != 1 {
		t.Fatalf("note stored %d times", len(detail.Notes))
	}
}

func TestSlowEventClientReconnects(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	slow := &client{send: make(chan []byte, 1), cancel: cancel}
	fast := &client{send: make(chan []byte, 2)}
	s := &Server{conns: map[string]map[*client]struct{}{rosaID: {slow: {}, fast: {}}}}
	s.push(rosaID, "one")
	s.push(rosaID, "two")
	if ctx.Err() == nil || len(s.conns[rosaID]) != 1 || len(fast.send) != 2 {
		t.Fatal("slow socket should disconnect while healthy socket receives both events")
	}
}

func TestFlagToEveryoneAndToChosenRecipients(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	team := "3f1a9c2e-5b7d-4e8f-a6c1-0d2e4f6a8b31"
	intake := "8d2b4e6f-1a3c-4b5d-9e7f-2c4a6e8b0d42" // Rosa only
	c := testData.Cases[30]
	for _, x := range testData.Cases {
		if !x.Confidential {
			c = x // both users can see it
			break
		}
	}
	target := map[string]string{"view": "cases", "list": c.ID}
	dBefore, rBefore := daniel.notices(), rosa.notices()

	// No recipients: flagged to everyone, so Daniel is notified.
	rosa.command("note.flag", "f-1", target, map[string]any{"table": "court_case", "text": "Hearing date looks wrong."})
	if ev := rosa.wait("outcome", rosa.outcomeOf("f-1")); ev["outcome"] != "committed" {
		t.Fatalf("outcome %v", ev)
	}
	daniel.wait("notice", func(ev map[string]any) bool {
		return ev["type"] == "notice" && strings.Contains(ev["text"].(string), "Rosa Okafor flagged") && strings.Contains(ev["text"].(string), "Hearing date looks wrong.")
	})
	if got := daniel.notices(); got != dBefore+1 {
		t.Fatalf("Daniel's notices = %d, want %d", got, dBefore+1)
	}

	// Flagged to a group Daniel is not in: he can see it on the case but is not notified.
	rosa.command("note.flag", "f-2", target, map[string]any{"table": "court_case", "text": "Intake only.", "recipients": []any{map[string]any{"kind": "group", "id": intake}}})
	rosa.wait("outcome", rosa.outcomeOf("f-2"))
	if got := daniel.notices(); got != dBefore+1 {
		t.Fatalf("a flag to another group notified Daniel: %d", got)
	}

	// Daniel flags to Rosa directly and to the team: Rosa is notified once per flag.
	daniel.command("note.flag", "f-3", target, map[string]any{"table": "court_case", "text": "Please check.", "recipients": []any{
		map[string]any{"kind": "user", "id": rosaID}, map[string]any{"kind": "group", "id": team}, map[string]any{"kind": "user", "id": rosaID},
	}})
	daniel.wait("outcome", daniel.outcomeOf("f-3"))
	if got := rosa.notices(); got != rBefore+1 {
		t.Fatalf("Rosa's notices = %d, want %d", got, rBefore+1)
	}

	var detail struct{ Notes []threadNote }
	daniel.do("GET", "/cases/"+c.ID, nil, &detail)
	tags := []string{}
	for _, n := range detail.Notes {
		tags = append(tags, n.Tag)
	}
	want := []string{"Flagged to everyone", "Flagged to Intake desk", "Flagged to Rosa Okafor, Probate team"}
	if strings.Join(tags, "|") != strings.Join(want, "|") {
		t.Fatalf("tags %q, want %q", tags, want)
	}
	if got := daniel.notices(); got != dBefore {
		t.Fatalf("after viewing the case, Daniel's notices = %d, want %d", got, dBefore)
	}
}

func TestFlagValidationAndTasks(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	before := daniel.notices()
	task := map[string]string{"view": "queues", "list": "t-103"}

	rosa.command("note.flag", "v-1", task, map[string]any{"table": "task", "text": "x", "recipients": []any{map[string]any{"kind": "user", "id": "nobody"}}})
	if ev := rosa.wait("unknown recipient", rosa.outcomeOf("v-1")); ev["outcome"] != "rejected" {
		t.Fatalf("unknown recipient accepted: %v", ev)
	}
	rosa.command("note.add", "v-2", task, map[string]any{"table": "task", "text": "x", "recipients": []any{map[string]any{"kind": "user", "id": danielID}}})
	if ev := rosa.wait("note with recipients", rosa.outcomeOf("v-2")); ev["outcome"] != "rejected" {
		t.Fatalf("plain note with recipients accepted: %v", ev)
	}
	rosa.command("note.flag", "v-3", task, map[string]any{"table": "task", "text": "   "})
	if ev := rosa.wait("empty flag", rosa.outcomeOf("v-3")); ev["outcome"] != "rejected" {
		t.Fatalf("empty flag accepted: %v", ev)
	}

	// A flag on a task, to Daniel, who has the task open.
	daniel.subscribe("queues/reading", "task/t-103")
	rosa.command("note.flag", "v-4", task, map[string]any{"table": "task", "text": "Fee waiver missing.", "recipients": []any{map[string]any{"kind": "user", "id": danielID}}})
	if ev := rosa.wait("task flag", rosa.outcomeOf("v-4")); ev["outcome"] != "committed" {
		t.Fatalf("task flag: %v", ev)
	}
	daniel.wait("task changed", recordChangedHas("task/t-103"))
	if got := daniel.notices(); got != before+1 {
		t.Fatalf("notices = %d, want %d", got, before+1)
	}
	var detail struct {
		CaseCaption string
		UserNotes   []threadNote
	}
	daniel.do("GET", "/tasks/t-103", nil, &detail)
	if detail.CaseCaption != "Conservatorship of Harold Byrne" || len(detail.UserNotes) != 1 || detail.UserNotes[0].Tag != "Flagged to Daniel Whitfield" {
		t.Fatalf("task detail %+v", detail)
	}
	// A task with only a queue row still has a detail.
	var listed map[string]any
	if code := daniel.do("GET", "/tasks/t-104", nil, &listed); code != 200 || listed["caseCaption"] == nil {
		t.Fatalf("task from queue row: HTTP %d %v", code, listed)
	}
	if code := daniel.do("GET", "/tasks/nope", nil, nil); code != 404 {
		t.Fatalf("unknown task: HTTP %d", code)
	}
	// Recent notes shows the flag with a reference to the task.
	var recent struct{ Messages []threadMessage }
	daniel.do("GET", "/conversations/notes", nil, &recent)
	last := recent.Messages[len(recent.Messages)-1]
	if last.Tag != "Flagged to Daniel Whitfield" || len(last.References) != 1 || last.References[0].Kind != "task" {
		t.Fatalf("recent notes %+v", last)
	}
}

func TestRecipientLookup(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	var hits []recipientResult
	rosa.do("GET", "/recipients?q=dan", nil, &hits)
	if len(hits) != 1 || hits[0].Kind != "user" || hits[0].ID != danielID {
		t.Fatalf("hits %+v", hits)
	}
	rosa.do("GET", "/recipients?q=pro", nil, &hits)
	if len(hits) != 1 || hits[0].Kind != "group" || hits[0].Title != "Probate team" {
		t.Fatalf("hits %+v", hits)
	}
	rosa.do("GET", "/recipients?q=rosa", nil, &hits)
	if len(hits) != 0 {
		t.Fatalf("the viewer can flag to herself: %+v", hits)
	}
}
