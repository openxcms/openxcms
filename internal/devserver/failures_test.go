package devserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"openxcms/internal/forms"
)

// call asks the server's handler as a user the API names, without a socket.
func (h *harness) call(u user, method, path string, body io.Reader) (int, string) {
	h.t.Helper()
	r := httptest.NewRequest(method, "/workspace/api/v1"+path, body)
	if u.UserID != "" {
		b, err := json.Marshal(u)
		if err != nil {
			h.t.Fatal(err)
		}
		r.Header.Set(devUserHeader, string(b))
	}
	w := httptest.NewRecorder()
	h.s.Handler().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestServerNeedsDataAndUsers(t *testing.T) {
	if _, err := New(Config{}); err == nil || !strings.Contains(err.Error(), "no generated data") {
		t.Errorf("without data: %v", err)
	}
	for _, users := range []string{"", "[]", `{"userId":"ñ"}`, `[{"userId":5}]`} {
		if _, err := New(Config{Data: testData, Preview: map[string]json.RawMessage{"/api/v1/dev/users": json.RawMessage(users)}}); err == nil || !strings.Contains(err.Error(), "dev/users") {
			t.Errorf("users %q: %v", users, err)
		}
	}
}

func TestWebFilesAreServedUnderTheBase(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "año.txt"), []byte("ñ"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.s.cfg.Web = dir
	for path, want := range map[string]int{"/workspace/a%C3%B1o.txt": 200, "/workspace/ano.txt": 404, "/a%C3%B1o.txt": 404} {
		w := httptest.NewRecorder()
		h.s.Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

// Requests that are not well formed, or ask for what is not there.
func TestRequestsRefusedByTheStandIn(t *testing.T) {
	h := newHarness(t)
	rosa, nobody := h.user(rosaID), user{}
	party := testData.Parties[0].ID
	hearing := ""
	for id := range h.s.hearings {
		hearing = id
		break
	}
	long := `{"type":"note.add","requestId":"r","input":{"text":"` + strings.Repeat("ñ", maxBody) + `"}}`
	for _, c := range []struct {
		who                user
		method, path, body string
		want               int
	}{
		{nobody, "POST", "/commands", `{}`, 401},
		{rosa, "POST", "/commands", `{`, 400},
		{rosa, "POST", "/commands", `{"tipo":"x"}`, 400},
		{rosa, "POST", "/commands", `{"type":"note.add"}`, 400},
		{rosa, "POST", "/commands", `{"type":"note.add","requestId":"` + strings.Repeat("x", 65) + `"}`, 400},
		{rosa, "POST", "/commands", long, 413},
		{nobody, "POST", "/dev/session", `{"userId":`, 400},
		{nobody, "POST", "/dev/session", `{"userId":"ñ"}`, 404},
		{nobody, "POST", "/uploads?name=x.pdf", "%PDF-1.4", 401},
		{rosa, "GET", "/dev/users", "", 200},
		{rosa, "GET", "/auth/session", "", 204},
		{rosa, "GET", "/queues/ñ/tasks", "", 404},
		{rosa, "GET", "/party-lists/raras/parties", "", 404},
		{rosa, "GET", "/parties/" + party + "?asOf=ayer", "", 400},
		{rosa, "GET", "/parties/" + party + "?asOf=1900-01-01T00:00:00Z", "", 200},
		{rosa, "GET", "/hearings/" + hearing + "?asOf=2027-02-30T00:00:00Z", "", 400},
		{rosa, "GET", "/hearing-week?month=2027-13", "", 400},
		{rosa, "GET", "/hearing-week?month=now", "", 200},
		{rosa, "GET", "/cases/ñ/history", "", 404},
		{rosa, "GET", "/cases/ñ/documents", "", 404},
		{rosa, "GET", "/calendars/ñ/settings", "", 404},
		{rosa, "GET", "/filings/f-ñ/items/1", "", 404},
		{rosa, "GET", "/filings/f-ñ/items/1/file", "", 404},
		{rosa, "GET", "/reports/caseload?rows=0", "", 400},
		{rosa, "GET", "/search?kind=juez&q=x", "", 400},
		{nobody, "GET", "/public/search/advanced?type=juez", "", 400},
		{nobody, "GET", "/public/search/advanced?q=garcia", "", 200},
		{nobody, "GET", "/public/search?q=" + strings.Repeat("%C3%B1", 300), "", 200},
		{rosa, "GET", "/events", "", 426},
	} {
		if code, body := h.call(c.who, c.method, c.path, strings.NewReader(c.body)); code != c.want {
			t.Errorf("%s %.80s %.40s: %d %.200s, want %d", c.method, c.path, c.body, code, body, c.want)
		}
	}
	if code, _ := h.call(rosa, "POST", "/commands", io.MultiReader(strings.NewReader(`{"type":"`), io.LimitReader(zeros{}, maxFilingBytes+1))); code != 413 {
		t.Errorf("a command larger than any filing: %d", code)
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { return len(b), nil }

func TestLongSearchesKeepWholeCharacters(t *testing.T) {
	for _, q := range []string{strings.Repeat("字", 300), "a" + strings.Repeat("%C3%B1", 250), "%20%20" + strings.Repeat("e", 200) + "%20"} {
		got := query(httptest.NewRequest("GET", "/?q="+strings.ReplaceAll(q, "字", "%E5%AD%97"), nil), "q")
		if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 200 {
			t.Errorf("%d characters, valid %t", utf8.RuneCountInString(got), utf8.ValidString(got))
		}
	}
}

func TestCalendarSettingsWithNothingSet(t *testing.T) {
	h := newHarness(t)
	h.s.cfg.Preview["/api/v1/calendars/vacío/settings"] = json.RawMessage(`[]`)
	if code, body := h.call(h.user(rosaID), "GET", "/calendars/vac%C3%ADo/settings", nil); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Errorf("%d %s", code, body)
	}
	n := 0
	for path := range h.s.cfg.Preview {
		if id, ok := strings.CutPrefix(path, "/api/v1/calendars/"); ok && strings.HasSuffix(id, "/settings") && !strings.HasPrefix(id, "vac") {
			code, body := h.call(h.user(rosaID), "GET", "/calendars/"+id, nil)
			var rows []map[string]any
			if err := json.Unmarshal([]byte(body), &rows); code != 200 || err != nil {
				t.Errorf("%s: %d %v", id, code, err)
			}
			n += len(rows)
		}
	}
	if n == 0 {
		t.Error("no calendar has a hearing")
	}
}

// Tables for a query hold no confidential case, nor a hearing on one, and an
// unknown table is an empty one.
func TestTableRowsLeaveOutConfidentialCases(t *testing.T) {
	h := newHarness(t)
	h.addCase("c-abierto", false)
	h.addCase("c-secreto", true)
	at := h.s.cfg.Now()
	h.s.cases.hearings["c-abierto"] = []sessionHearing{{ID: "h-abierta", Type: "Audiencia", Status: "Set", Start: at}}
	h.s.cases.hearings["c-secreto"] = []sessionHearing{{ID: "h-secreta", Type: "Audiencia", Status: "Set", Start: at}}
	code, body := h.call(h.user(rosaID), "GET", "/table-rows?table=court_case&table=hearing&table=ñ", nil)
	var out struct {
		Tables map[string]struct {
			Rows    []map[string]any
			Allowed bool
		}
	}
	if err := json.Unmarshal([]byte(body), &out); code != 200 || err != nil {
		t.Fatal(code, err)
	}
	if strings.Contains(body, "secret") {
		t.Error("a confidential case is among the rows")
	}
	if len(out.Tables["court_case"].Rows) == 0 || len(out.Tables["hearing"].Rows) == 0 || !out.Tables["ñ"].Allowed || out.Tables["ñ"].Rows == nil || len(out.Tables["ñ"].Rows) != 0 {
		t.Errorf("%d cases, %d hearings, unknown %+v", len(out.Tables["court_case"].Rows), len(out.Tables["hearing"].Rows), out.Tables["ñ"])
	}
}

func TestReportsNeedARoleThatMayRunThem(t *testing.T) {
	h := newHarness(t)
	who := h.user(rosaID)
	who.Role, who.Roles = "nadie", []string{"nadie"}
	for _, path := range []string{"/reports/caseload", "/dev/report-facts", "/table-rows?table=court_case"} {
		if code, _ := h.call(who, "GET", path, nil); code != http.StatusForbidden {
			t.Errorf("%s: %d", path, code)
		}
	}
	// Without a roles file nothing is held back.
	h.s.access = nil
	if code, _ := h.call(who, "GET", "/parties/"+testData.Parties[0].ID, nil); code != 200 {
		t.Errorf("without roles: %d", code)
	}
}

func TestDamagedPreviewAnswersAsAnError(t *testing.T) {
	h := newHarness(t)
	rosa := h.user(rosaID)
	h.s.cfg.Preview["/api/v1/cases/dañado"] = json.RawMessage(`{"docket":"ñ"}`)
	h.s.cfg.Preview["/api/v1/cases/entero"] = json.RawMessage(`{"caseNumber":"GC-Ñ","caption":"Tutela","docket":[{"number":2,"entered":"2027-02-02"},{"number":1,"entered":"2027-01-01"}]}`)
	if code, _ := h.call(rosa, "GET", "/cases/da%C3%B1ado/documents", nil); code != 500 {
		t.Errorf("a damaged case: %d", code)
	}
	if code, body := h.call(rosa, "GET", "/cases/entero/documents", nil); code != 200 || !strings.Contains(body, `"lastEntry":2`) || !strings.Contains(body, `"lastEntered":"2027-02-02"`) {
		t.Errorf("a preview case: %d %s", code, body)
	}
	task := ""
	for id := range h.s.tasks.m {
		if _, ok := h.s.cfg.Preview["/api/v1/tasks/"+id]; ok {
			task = id
			break
		}
	}
	h.s.cfg.Preview["/api/v1/tasks/"+task] = json.RawMessage(`["ñ"]`)
	if code, _ := h.call(rosa, "GET", "/tasks/"+task, nil); code != 500 {
		t.Errorf("a damaged task: %d", code)
	}
	h.s.cfg.Preview["/api/v1/queues"] = json.RawMessage(`{`)
	if code, _ := h.call(rosa, "GET", "/queues", nil); code != 500 {
		t.Errorf("damaged queues: %d", code)
	}
}

func TestQueueRowsSetAsideAndDamaged(t *testing.T) {
	h := newHarness(t)
	rosa := h.user(rosaID)
	p := opening(t, h.s)
	h.addFiling("w-pausa", p, filingAccess{})
	h.addFiling("w-ahora", p, filingAccess{})
	h.s.pauses[rosaID+"/w-pausa"] = taskPause{until: "2099-12-31", reason: "Espera la firma de Zoë"}
	h.s.tasks.byQueue[p.Queue] = append(h.s.tasks.byQueue[p.Queue], task{ID: "t-roto", Item: json.RawMessage(`"ñ"`)})
	h.s.opened[rosaID] = map[string]bool{"t-roto": true, "w-ahora": true}
	code, body := h.call(rosa, "GET", "/queues/"+p.Queue+"/tasks", nil)
	var rows []any
	if err := json.Unmarshal([]byte(body), &rows); code != 200 || err != nil {
		t.Fatal(code, err, body)
	}
	last, _ := rows[len(rows)-1].(map[string]any)
	if last["pauseReason"] != "Espera la firma de Zoë" || last["dueGroup"] != "Set aside" {
		t.Errorf("the task set aside is not last: %v", last)
	}
	if !strings.Contains(body, `"ñ"`) {
		t.Error("a row that cannot be read was dropped")
	}
}

// Filings the stand-in refuses, each for its own reason.
func TestFilingsRefusedByTheStandIn(t *testing.T) {
	h := newHarness(t)
	s, rosa, daniel := h.s, h.user(rosaID), h.user(danielID)
	input := packetInput(t, "GC-PETITION-PACKET", false)
	good := command{Type: "filing.submit", RequestID: "r", Input: input, txID: "tx-1"}
	submit := func(cmd command) string {
		fl, why := s.submitFiling(rosa, cmd)
		if (fl == nil) == (why == "") {
			t.Errorf("filing %v with reason %q", fl, why)
		}
		return why
	}
	bad := good
	bad.txID = ""
	if why := submit(bad); why != "The filing has no transaction ID." {
		t.Error(why)
	}
	empty := map[string]any{"packet": "GC-PETITION-PACKET", "lang": "en", "forms": []any{}}
	raw, _ := json.Marshal(input)
	var sub forms.Submission
	if err := json.Unmarshal(raw, &sub); err != nil {
		t.Fatal(err)
	}
	for i := range sub.Forms {
		sub.Forms[i].Values = map[string]forms.Value{}
	}
	raw, _ = json.Marshal(sub)
	_ = json.Unmarshal(raw, &empty)
	bad = good
	bad.Input = empty
	if why := submit(bad); !strings.Contains(why, " more") || strings.Count(why, "required") > 4 {
		t.Errorf("a blank petition: %q", why)
	}
	kept := s.filings
	s.filings = make([]*filing, MaxFilings)
	if why := submit(good); !strings.Contains(why, "limit of filings") {
		t.Error(why)
	}
	s.filings = kept
	if why := submit(good); why != "" {
		t.Fatal(why)
	}
	fl := s.filings[len(s.filings)-1]
	issue := func(who user) string {
		return s.issueDocuments(who, command{Target: map[string]string{"list": fl.TaskID}, txID: "tx-2"})
	}
	fl.restrictedWork = true
	if why := issue(daniel); !strings.Contains(why, "access to all documents") {
		t.Error(why)
	}
	fl.restrictedWork, fl.State = false, "returned"
	if why := issue(rosa); why != "This filing was already returned." {
		t.Error(why)
	}
	fl.State = ""
	p := *fl.Packet
	p.RequireAssignedJudge = true
	fl.Packet = &p
	want := "Assign a judicial officer before issuing this packet’s documents."
	if why := issue(rosa); why != want {
		t.Error(why)
	}
	if id, why := s.acceptFiling(rosa, command{Target: map[string]string{"list": fl.TaskID}, txID: "tx-3"}); id != "" || why != want {
		t.Errorf("accepted as %q: %q", id, why)
	}
	if len(s.cases.byID) != 0 || fl.Issued || fl.State != "" {
		t.Error("a refused filing changed something")
	}
	// A stored form that cannot be drawn is an error, not a blank page.
	fl.Items[0].data = []byte("no es un formulario")
	if code, _ := h.call(rosa, "GET", "/filings/"+fl.ID+"/items/1", nil); code != 500 {
		t.Errorf("a damaged form: %d", code)
	}
	s.cfg.Forms = nil
	if why := submit(good); why != "Court forms are not available on this server." {
		t.Error(why)
	}
}

// A filing into an open case must match what opened it.
func TestFilingMustMatchItsOpening(t *testing.T) {
	h := newHarness(t)
	s := h.s
	var shared string
	lib := s.cfg.Forms
	for _, f := range lib.Forms["GC-PETITION"].AllFields() {
		if f.Shared != "" && f.Type == "text" {
			shared = f.Shared
			break
		}
	}
	h.addCase("c-1", false)
	values := func(name string) forms.Submission {
		sub := forms.Submission{Packet: "GC-PETITION-PACKET", Forms: []forms.FormValues{{Code: "GC-PETITION", Values: map[string]forms.Value{}}}}
		for _, f := range lib.Forms["GC-PETITION"].AllFields() {
			if f.Shared == shared {
				sub.Forms[0].Values[f.ID] = forms.Value{Text: name}
			}
		}
		return sub
	}
	first := h.addFiling("w-1", opening(t, s), filingAccess{})
	first.CaseID, first.State, first.Sub = "c-1", "accepted", values("Zoë Fictional")
	next := h.addFiling("w-2", &forms.Packet{Code: "X", ExistingCase: true, Files: &forms.Files{MatchOpening: []string{shared}}}, filingAccess{})
	next.CaseID, next.Issued, next.Sub = "c-1", true, values("Zoe Fictional")
	accept := func() string {
		_, why := s.acceptFiling(h.user(rosaID), command{Target: map[string]string{"list": "w-2"}, txID: "tx"})
		return why
	}
	if why := accept(); !strings.Contains(why, "does not match the opening documents") {
		t.Errorf("another name: %q", why)
	}
	next.Sub = values("Zoë Fictional")
	if why := accept(); why != "" {
		t.Errorf("the same name: %q", why)
	}
}

func TestListsLeaveOutWhatTheViewerLost(t *testing.T) {
	h := newHarness(t)
	s, rosa, daniel := h.s, h.user(rosaID), h.user(danielID)
	h.addCase("c-secreto", true)
	at := s.cfg.Now()
	secret := note{ID: "n-s", Table: "court_case", Row: "c-secreto", UserID: rosaID, Body: "Dirección protegida", At: at, Flag: true}
	open := note{ID: "n-p", Table: "party", Row: testData.Parties[0].ID, UserID: rosaID, Body: "Prefiere español", At: at, Flag: true}
	s.notes = append(s.notes, secret, open)
	s.bookmarks = append(s.bookmarks, note{ID: "b-1", Table: "court_case", Row: "c-secreto", UserID: danielID, Bookmark: true, At: at})
	s.hist.all = append(s.hist.all, change{Table: "court_case", Row: "c-secreto", Column: "caption", What: "Dirección protegida", At: at})
	for _, i := range []int{3, 1, 2} {
		s.bookmarks = append(s.bookmarks, note{ID: "b", Table: "court_case", Row: s.recordsFor(danielID).Cases[i].ID, UserID: danielID, Bookmark: true, At: at})
	}
	for _, path := range []string{"/dashboard/flags", "/dashboard/changes", "/bookmarks", "/conversations/recent-notes", "/party-lists"} {
		if code, body := h.call(daniel, "GET", path, nil); strings.Contains(body, "protegida") || strings.Contains(body, "c-secreto") || code >= 500 {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	var marks []struct{ Title string }
	_, body := h.call(daniel, "GET", "/bookmarks", nil)
	if err := json.Unmarshal([]byte(body), &marks); err != nil || len(marks) != 3 {
		t.Fatalf("%d bookmarks, %v", len(marks), err)
	}
	for i := 1; i < len(marks); i++ {
		if strings.ToLower(marks[i-1].Title) > strings.ToLower(marks[i].Title) {
			t.Errorf("%q before %q", marks[i-1].Title, marks[i].Title)
		}
	}
	w := httptest.NewRecorder()
	s.handleRecentNotes(w, daniel)
	if !strings.Contains(w.Body.String(), "Prefiere español") || strings.Contains(w.Body.String(), "protegida") || !s.noteSeen[danielID+"/n-p"] || s.noteSeen[danielID+"/n-s"] {
		t.Errorf("recent notes: %s", w.Body)
	}
	if code, body := h.call(rosa, "GET", "/party-lists/noted/parties", nil); code != 200 || !strings.Contains(body, testData.Parties[0].ID) {
		t.Errorf("parties with notes: %d %.200s", code, body)
	}
	for _, id := range []string{"recent", "several", "frequent"} {
		var rows []any
		if _, body := h.call(rosa, "GET", "/party-lists/"+id+"/parties", nil); json.Unmarshal([]byte(body), &rows) != nil || len(rows) > listLimit {
			t.Errorf("%s: %d parties", id, len(rows))
		}
	}
	// Names of people and groups come back in one order.
	var found []struct{ Title string }
	_, body = h.call(rosa, "GET", "/recipients?q=p", nil)
	_ = json.Unmarshal([]byte(body), &found)
	for i := 1; i < len(found); i++ {
		if found[i-1].Title > found[i].Title {
			t.Errorf("%q before %q", found[i-1].Title, found[i].Title)
		}
	}
}

func TestSessionHearingsInTheWeek(t *testing.T) {
	h := newHarness(t)
	h.addCase("c-1", false)
	h.addCase("c-2", true)
	now := h.s.cfg.Now()
	h.s.cases.hearings["c-1"] = []sessionHearing{{ID: "h-1", Type: "Audiencia ñ", Start: now}, {ID: "h-lejos", Start: now.AddDate(1, 0, 0)}}
	h.s.cases.hearings["c-2"] = []sessionHearing{{ID: "h-secreta", Start: now}}
	code, body := h.call(h.user(danielID), "GET", "/hearing-week", nil)
	if code != 200 || !strings.Contains(body, `"h-1"`) || strings.Contains(body, "h-lejos") || strings.Contains(body, "h-secreta") {
		t.Errorf("%d %s", code, body)
	}
}

func TestCommandsOnlyTheCourtRecordTakes(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	for typ, want := range map[string]string{"case.seal": "cannot be sealed", "payment.record": "do not keep a ledger", "hearing.outcome": "do not keep hearing outcomes"} {
		expect(t, typ, rosa.run(typ, "r-"+typ, map[string]string{"list": testData.Cases[0].ID}, nil), "rejected", want)
	}
	h.addCase("c-1", false)
	expect(t, "assign a judge", rosa.run("case.assignJudge", "r-judge", map[string]string{"list": "c-1"}, map[string]any{"judgeId": h.judge().UserID}), "committed")
	if c, _ := h.s.cases.get("c-1", rosaID); c == nil || c.Judge != h.judge().DisplayName {
		t.Errorf("the judge: %+v", c)
	}
}

func TestDocumentsOfASessionCase(t *testing.T) {
	h := newHarness(t)
	h.addCase("c-1", false)
	fl := h.addFiling("w-1", opening(t, h.s), filingAccess{filer: celiaID})
	fl.CaseID, fl.State, fl.restrictedWork = "c-1", "accepted", true
	fl.Items = []filingItem{{Position: 1, Title: "Petición", mediaType: forms.FormMediaType, Document: "/1"}, {Position: 2, Title: "Informe médico", mediaType: "application/pdf", Confidential: true, Document: "/2"}}
	for _, c := range []struct {
		who  user
		want []string
	}{{h.user(rosaID), []string{"Petición", "Informe médico", `"kind":"form"`, `"kind":"filing"`}}, {h.user(danielID), []string{"Petición"}}} {
		code, body := h.call(c.who, "GET", "/cases/c-1/documents", nil)
		for _, want := range c.want {
			if code != 200 || !strings.Contains(body, want) {
				t.Errorf("%s: %d lacks %s: %s", c.who.DisplayName, code, want, body)
			}
		}
		if len(c.want) == 1 && strings.Contains(body, "Informe") {
			t.Errorf("%s sees a confidential document", c.who.DisplayName)
		}
	}
}

func TestUploadsUpToTheLimit(t *testing.T) {
	h := newHarness(t)
	h.s.uploads.staged = MaxStagedBytes
	if code, _ := h.call(h.user(rosaID), "POST", "/uploads?name=a%C3%B1o.pdf", strings.NewReader("%PDF-1.7\n")); code != http.StatusInsufficientStorage {
		t.Errorf("%d", code)
	}
	if n := len(h.s.uploads.byID); n != 0 {
		t.Errorf("%d uploads kept", n)
	}
}

type send func(*http.Request) (*http.Response, error)

func (f send) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The form finder's provider is slow, unreachable, or talkative.
func TestFormFinderAtItsLimits(t *testing.T) {
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	ask := func(f http.Handler) (int, string) {
		r := httptest.NewRequest("POST", "/form-finder", strings.NewReader(`{"prompt":"Necesito una tutela ficticia"}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	codes := make([]string, 0, 5)
	for _, p := range lib.Packets {
		if p.Order == nil && len(codes) < 5 {
			codes = append(codes, p.Code)
		}
	}
	content, _ := json.Marshal(map[string]any{"packets": codes})
	reply, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": string(content)}}}})
	client := func(f send) *http.Client { return &http.Client{Transport: f} }
	many := newFormFinder(lib, "clave-ficticia", "https://provider.example.invalid", client(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(reply))}, nil
	})).(*formFinder)
	var got packetMatches
	if code, body := ask(many); code != 200 || json.Unmarshal([]byte(body), &got) != nil || len(got.Packets) != 3 || got.Packets[0] != codes[0] {
		t.Errorf("five matches: %d %s", code, body)
	}
	if code, _ := ask(many); code != http.StatusTooManyRequests {
		t.Errorf("a second request at once: %d", code)
	}
	many.next = time.Time{}
	many.mu.Lock()
	if code, _ := ask(many); code != http.StatusTooManyRequests {
		t.Errorf("a request during another: %d", code)
	}
	many.mu.Unlock()
	for name, f := range map[string]http.Handler{
		"unreachable": newFormFinder(lib, "clave-ficticia", "https://provider.example.invalid", client(func(*http.Request) (*http.Response, error) { return nil, errors.New("clave-ficticia rejected") })),
		"bad address": newFormFinder(lib, "clave-ficticia", "https://%zz", http.DefaultClient),
	} {
		if code, body := ask(f); code != http.StatusBadGateway || strings.Contains(body, "clave") {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if f := NewFormFinder(lib, " \t").(*formFinder); f.key != "" || f.client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Error("a blank key is a key, or a redirect is followed with it")
	}
}

func TestEventsThatCannotBeSent(t *testing.T) {
	h := newHarness(t)
	c := &client{send: make(chan []byte, 1), cancel: func() {}}
	h.s.conns[rosaID] = map[*client]struct{}{c: {}}
	h.s.push(rosaID, map[string]any{"type": "ñ", "f": func() {}})
	if len(c.send) != 0 {
		t.Error("something was sent")
	}
}

func TestSearchesWithManyAnswers(t *testing.T) {
	h := newHarness(t)
	rosa := h.user(rosaID)
	for i := range searchLimit + 3 {
		h.addCase("Ñandú-"+strings.Repeat("x", i+1), false)
	}
	var found []map[string]any
	if code, body := h.call(rosa, "GET", "/search?kind=case&q=%C3%B1and%C3%BA", nil); code != 200 || json.Unmarshal([]byte(body), &found) != nil || len(found) != searchLimit {
		t.Errorf("%d: %d results", code, len(found))
	}
	if code, _ := h.call(rosa, "GET", "/case-lists/ñ/cases", nil); code != 404 {
		t.Errorf("an unknown list: %d", code)
	}
	letters := map[string]int{}
	for _, u := range h.s.users {
		for _, w := range strings.Fields(strings.ToLower(u.DisplayName)) {
			letters[w[:1]]++
		}
	}
	for l, n := range letters {
		_, body := h.call(rosa, "GET", "/recipients?q="+l, nil)
		var people []struct{ Title string }
		if err := json.Unmarshal([]byte(body), &people); err != nil {
			t.Fatal(err)
		}
		if n > 2 && len(people) < 2 {
			t.Errorf("%q: %d people", l, len(people))
		}
		for i := 1; i < len(people); i++ {
			if people[i-1].Title > people[i].Title {
				t.Errorf("%q before %q", people[i-1].Title, people[i].Title)
			}
		}
	}
}

// Forms removed from the library after a packet was read cannot be drawn,
// and the filing is refused whole.
func TestFilingWithAFormThatCannotBeDrawn(t *testing.T) {
	h := newHarness(t)
	fl := &filing{ID: "f-1", Packet: opening(t, h.s)}
	if item, err := h.s.formItem(fl, "form", &forms.Form{Code: "Ñ-1", Title: "Nada"}, nil, "tx"); err == nil || item.Document != "" {
		t.Errorf("%+v %v", item, err)
	}
	h.addFiling("w-1", opening(t, h.s), filingAccess{})
	rosa := h.as(rosaID)
	expect(t, "assign", rosa.run("filing.assignJudge", "r-j", map[string]string{"list": "w-1"}, map[string]any{"judgeId": h.judge().UserID}), "committed")
}
