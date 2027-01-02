package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openxcms/internal/api"
	"openxcms/internal/store"
)

// An address that names nothing is told so, whatever it is made of, and
// never with a failure or with someone else's record.
func TestAddressesThatNameNothing(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	clerk, admin := wp.client(t, base, rosaU), wp.client(t, base, moU)
	caseID, filingID := openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	wp.waitReplica(t, "")
	ids := []string{"00000000-0000-4000-8000-000000000000", "ñandú", "' OR '1'='1", "%", "..%2f", "0", strings.Repeat("9", 400), "\u202Efdp", "🧑‍⚖️"}
	for _, path := range []string{"/cases/%s", "/cases/%s/documents", "/cases/%s/history", "/cases/%s/order-draft?packet=FW-ORDER-PACKET", "/hearings/%s", "/hearings/%s/history", "/case-lists/%s/cases",
		"/tasks/%s", "/tasks/filing-%s", "/filings/%s", "/filings/%s/items/1", "/filings/" + filingID + "/items/%s", "/filings/" + filingID + "/items/%s/file",
		"/ledgers/%s/accounts", "/accounts/%s", "/cases/" + caseID + "/documents/%s", "/cases/" + caseID + "/order-draft?packet=%s", "/deadline-lists/%s/cases", "/parties/%s", "/party-lists/%s/parties",
		"/calendars/%s/settings", "/reports/%s", "/commands/%s", "/uploads/%s",
		"/public/cases/%s", "/public/parties/%s", "/public/hearings/%s"} {
		for _, id := range ids {
			var out map[string]any
			code := clerk.do("GET", fmt.Sprintf(path, url.PathEscape(id)), "", nil, &out)
			if code != 404 && !(code == 400 && strings.Contains(path, "?")) {
				t.Errorf("%s with %.20q: %d %.200v", path, id, code, out)
			}
		}
	}
	for _, path := range []string{"/admin/user-lists/%s/users", "/admin/users/%s", "/admin/group-lists/%s/groups", "/admin/groups/%s", "/admin/role-lists/%s/roles", "/admin/roles/%s"} {
		for _, id := range ids {
			if code := admin.do("GET", fmt.Sprintf(path, url.PathEscape(id)), "", nil, nil); code != 404 {
				t.Errorf("%s with %.20q: %d", path, id, code)
			}
		}
	}
	// Someone without a role sees that the lists are empty, not why.
	for path, want := range map[string]int{"/case-lists/open/cases?filedFrom=2027-02-30": 400, "/case-lists/open/cases?filedTo=ayer": 400,
		"/public/search/advanced?type=juez": 400, "/public/search/advanced?filedFrom=1.2.2027": 400, "/public/search/advanced?q=%20": 400,
		"/public/search/advanced?type=po&q=x": 200, "/public/search?q=%C2%A0": 200, "/search?q=": 200} {
		if code := clerk.do("GET", path, "", nil, nil); code != want {
			t.Errorf("%s: %d, want %d", path, code, want)
		}
	}
}

// What is not a command is refused before the queue, and says why.
func TestCommandsThatAreNot(t *testing.T) {
	wp := newWritePath(t)
	base := startAPI(t, wp)
	clerk := wp.client(t, base, rosaU)
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"nothing":                 {``, 400},
		"two commands":            {`{"type":"task.assign","requestId":"a"}{"type":"task.assign","requestId":"b"}`, 400},
		"a list":                  {`[]`, 400},
		"a field nobody knows":    {`{"type":"task.assign","requestId":"a","actor":"ñ"}`, 400},
		"a type in capitals":      {`{"type":"Task.Assign","requestId":"a"}`, 400},
		"no request ID":           {`{"type":"task.assign"}`, 400},
		"a request ID of 65":      {`{"type":"task.assign","requestId":"` + strings.Repeat("x", 65) + `"}`, 400},
		"an input that is a list": {`{"type":"task.assign","requestId":"a","input":[]}`, 400},
		"the API's own audit":     {`{"type":"audit.read","requestId":"a","input":{}}`, 400},
		"a case with no number":   {`{"type":"access.breakGlass","requestId":"a","input":{"reason":"x"}}`, 400},
		"a case number of 65":     {`{"type":"access.breakGlass","requestId":"a","input":{"caseNumber":"` + strings.Repeat("9", 65) + `"}}`, 400},
		"no case":                 {`{"type":"case.seal","requestId":"a","target":{"list":"ñ"},"input":{}}`, 404},
		"too long":                {`{"type":"task.assign","requestId":"a","input":{"x":"` + strings.Repeat("ñ", 200<<10) + `"}}`, 413},
	} {
		if code := clerk.do("POST", "/commands", "application/json", []byte(c.body), nil); code != c.want && !(c.want == 404 && code == 400) {
			t.Errorf("%s: %d, want %d", name, code, c.want)
		}
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE $1 <> ''`, "x"); n != 0 {
		t.Errorf("%d reached the queue", n)
	}
	for name, c := range map[string]struct {
		body []byte
		want int
	}{"empty": {nil, 400}, "not a PDF": {[]byte("hola"), 415}, "a PDF": {[]byte("%PDF-1.7\n%%EOF\n"), 201}, "too large": {append([]byte("%PDF-1.7\n"), make([]byte, 60<<20)...), 413}} {
		if code := clerk.do("POST", "/uploads?name="+url.QueryEscape("Petición \u202Efdp.pdf"), "application/pdf", c.body, nil); code != c.want {
			t.Errorf("an upload that is %s: %d, want %d", name, code, c.want)
		}
	}
	// Signed out, nothing is taken and nothing is told.
	for path, method := range map[string]string{"/commands": "POST", "/uploads": "POST", "/filings/x": "GET", "/events": "GET", "/uploads/x": "GET"} {
		req, _ := http.NewRequest(method, base+"/api/v1"+path, bytes.NewReader([]byte(`{}`)))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 && !(path == "/uploads/x" && res.StatusCode == 404) {
			t.Errorf("%s signed out: %d", path, res.StatusCode)
		}
	}
}

// The development stand-in's lists join the court's own: counts add up and
// nothing is listed twice. One that answers nonsense changes nothing.
func TestStandInListsJoin(t *testing.T) {
	wp := newWritePath(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	wp.apiNow = wp.proc.Now
	nonsense := false
	answers := map[string]string{
		"/ledgers":                      `[{"id":"fees","label":"Fees","count":7},{"id":"ñ","count":1}]`,
		"/ledgers/fees/accounts":        `[{"id":"s-1"}]`,
		"/party-lists":                  `[{"id":"frequent","count":4},{"id":"otros","count":2}]`,
		"/party-lists/frequent/parties": `[{"id":"s-2","name":"Ñ"}]`,
		"/deadline-lists":               `[{"id":"overdue","count":5}]`,
		"/public/search":                `{"total":3,"results":[{"kind":"case","id":"s-3"},{"kind":"case","id":"s-4"},{"kind":"case","id":"s-5"}]}`,
	}
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, ok := answers[strings.TrimPrefix(r.URL.Path, "/api/v1")]
		switch {
		case nonsense:
			_, _ = io.WriteString(w, `<html>ñ`)
		case !ok:
			http.Error(w, `{"error":"no"}`, 404)
		case r.URL.Query().Get("county") == "Nada":
			http.Error(w, `{"error":"no such county"}`, 400)
		default:
			_, _ = io.WriteString(w, a)
		}
	}))
	defer hs.Close()
	u, _ := url.Parse(hs.URL)
	base := startAPIWith(t, wp, u)
	clerk := wp.client(t, base, rosaU)
	openCase(t, wp, wp.client(t, base, celia), clerk, wp.client(t, base, configManager))
	wp.waitReplica(t, "")
	list := func(path string) (out []map[string]any) {
		t.Helper()
		var raw json.RawMessage
		if code := clerk.do("GET", path, "", nil, &raw); code != 200 {
			t.Errorf("%s: %d %s", path, code, raw)
		}
		_ = json.Unmarshal(raw, &out)
		return out
	}
	count := func(rows []map[string]any, id string) (n float64) {
		for _, r := range rows {
			if r["id"] == id {
				n += r["count"].(float64)
			}
		}
		return n
	}
	if l := list("/ledgers"); len(l) != 2 || count(l, "fees") != 8 {
		t.Errorf("ledgers %v", l)
	}
	if l := list("/ledgers/fees/accounts"); len(l) != 2 || l[1]["id"] != "s-1" {
		t.Errorf("accounts %v", l)
	}
	if l := list("/party-lists"); len(l) != 2 || count(l, "frequent") != 4 {
		t.Errorf("party lists %v", l)
	}
	if l := list("/party-lists/frequent/parties"); len(l) != 1 {
		t.Errorf("parties %v", l)
	}
	if l := list("/deadline-lists"); count(l, "overdue") != 5 {
		t.Errorf("deadline lists %v", l)
	}
	var found struct {
		Total   int
		Results []any
	}
	if code := clerk.do("GET", "/public/search?q=nada+ñ", "", nil, &found); code != 200 || found.Total != 3 || len(found.Results) != 3 {
		t.Errorf("public search: %d %+v", code, found)
	}
	if code := clerk.do("GET", "/public/search?q=x&county=Nada", "", nil, nil); code != 400 {
		t.Errorf("a query the stand-in refuses: %d", code)
	}
	nonsense = true
	if l := list("/ledgers"); len(l) != 1 || count(l, "fees") != 1 {
		t.Errorf("ledgers beside nonsense: %v", l)
	}
	if l := list("/party-lists"); len(l) != 1 {
		t.Errorf("party lists beside nonsense: %v", l)
	}
}

// Metrics count what happened, and say so when they cannot.
func TestMetricsWithoutTheQueue(t *testing.T) {
	wp := newWritePath(t)
	get := func(q *store.Queue) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		api.New(api.Config{Queue: q, Replica: wp.replica, Auth: api.DevSessions{Replica: wp.replica}}).Metrics().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		return w
	}
	if w := get(wp.queue); w.Code != 200 || !strings.Contains(w.Body.String(), "openxcms_commands_dead 0\n") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	down, err := pgxpool.New(wp.ctx, "postgres://nadie@127.0.0.1:1/nada?connect_timeout=1&sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer down.Close()
	if w := get(&store.Queue{Pool: down}); w.Code != 503 || strings.Contains(w.Body.String(), "nadie") {
		t.Errorf("with the queue down: %d %s", w.Code, w.Body)
	}
}
