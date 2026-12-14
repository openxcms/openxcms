package integration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// standIn is a fake development server: a queue with one preview task, a
// preview task detail, a command it applies itself, and an event socket.
func standIn(t *testing.T) (*url.URL, *atomic.Int32) {
	t.Helper()
	var commands atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/queues", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[{"id":"probate_clerk","label":"Probate clerk","count":1},{"id":"examiner","label":"Examiner","count":3}]`)
	})
	mux.HandleFunc("GET /api/v1/queues/{id}/tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "probate_clerk" && r.PathValue("id") != "examiner" {
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"error":"no such queue"}`)
			return
		}
		_, _ = io.WriteString(w, `[{"id":"w-preview","title":"Preview task"}]`)
	})
	mux.HandleFunc("GET /api/v1/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"`+r.PathValue("id")+`","from":"stand-in"}`)
	})
	mux.HandleFunc("POST /api/v1/commands", func(w http.ResponseWriter, r *http.Request) {
		commands.Add(1)
		w.WriteHeader(202)
		_, _ = io.WriteString(w, `{"commandId":"stand-in-1"}`)
	})
	mux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ck, _ := r.Cookie("natcms_dev_user")
		user := ""
		if ck != nil {
			user = ck.Value
		}
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"notice","text":"stand-in hello `+user+`"}`))
		for { // echo subscriptions back as proof they arrived
			_, m, err := c.Read(r.Context())
			if err != nil {
				return
			}
			_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"type":"notice","text":"got `+strings.ReplaceAll(string(m), `"`, `'`)+`"}`))
		}
	})
	hs := httptest.NewServer(mux)
	t.Cleanup(hs.Close)
	u, _ := url.Parse(hs.URL)
	return u, &commands
}

func (c *apiClient) notice(want string) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, data, err := c.events.Read(ctx)
		if err != nil {
			c.t.Fatalf("no notice %q: %v", want, err)
		}
		var ev map[string]any
		_ = json.Unmarshal(data, &ev)
		if ev["type"] == "notice" && strings.Contains(ev["text"].(string), want) {
			return
		}
	}
}

// Roadmap step 4: the workspace talks only to the real API. Filing intake
// (submit, the work queue, the task, its documents, Assign to me, Return)
// runs on the write path; everything else passes to the stand-in server,
// whose events arrive on the same socket.
func TestWorkspaceThroughTheGateway(t *testing.T) {
	wp := newWritePath(t)
	fallback, standInCommands := standIn(t)
	base := startAPIWith(t, wp, fallback)
	filer := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	examiner := wp.client(t, base, "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22")

	// The stand-in's events reach the client, and the client's messages reach it.
	clerk.notice("stand-in hello " + rosaU)
	if err := clerk.events.Write(context.Background(), websocket.MessageText, []byte(`{"type":"subscribe","pane":"detail","rows":[]}`)); err != nil {
		t.Fatal(err)
	}
	clerk.notice("got {'type':'subscribe'")

	// A command not on the write path goes to the stand-in.
	if code, id := clerk.command(map[string]any{"type": "note.add", "requestId": "n1", "target": map[string]string{"list": "c-1"}, "input": map[string]string{"text": "Fictional note."}}); code != 202 || id != "stand-in-1" || standInCommands.Load() != 1 {
		t.Errorf("forwarded command: %d %s", code, id)
	}
	// So does Assign to me on a preview task.
	if code, id := clerk.command(map[string]any{"type": "task.assign", "requestId": "a0", "target": map[string]string{"list": "w-preview"}}); code != 202 || id != "stand-in-1" {
		t.Errorf("preview task: %d %s", code, id)
	}

	// A filing on the write path.
	sub := wp.packet(t, "GC-PETITION-PACKET")
	code, id := filer.command(map[string]any{"type": "filing.submit", "requestId": "gw-1", "input": sub})
	if code != 202 {
		t.Fatalf("submit %d", code)
	}
	ev := filer.outcome(id)
	if ev["outcome"] != "committed" {
		t.Fatalf("%v", ev)
	}
	filingID, lsn := ev["filingId"].(string), ev["lsn"].(string)
	task := "filing-" + filingID

	// The queue lists the filing first, then the stand-in's tasks; counts add up.
	var queues []map[string]any
	clerk.do("GET", "/queues?lsn="+lsn, "", nil, &queues)
	counts := map[string]float64{}
	for _, q := range queues {
		counts[q["id"].(string)] = q["count"].(float64)
	}
	var rows []map[string]any
	if code := clerk.do("GET", "/queues/"+sub.Packet+"/tasks", "", nil, &rows); code != 200 && code != 404 {
		t.Fatalf("queue tasks %d", code)
	}
	queue := ""
	for q, n := range counts {
		var rs []map[string]any
		clerk.do("GET", "/queues/"+q+"/tasks", "", nil, &rs)
		if len(rs) > 0 && rs[0]["id"] == task {
			queue, rows = q, rs
			if q == "probate_clerk" && (n != 2 || len(rs) != 2 || rs[1]["id"] != "w-preview") {
				t.Errorf("merged queue: %v %v", n, rs)
			}
		}
	}
	if queue == "" || rows[0]["status"] != "awaiting_review" || !strings.HasPrefix(rows[0]["summary"].(string), "Court forms page") {
		t.Fatalf("the filing is in no queue: %v %v", counts, rows)
	}

	// The task detail and its documents.
	var detail map[string]any
	if code := clerk.do("GET", "/tasks/"+task, "", nil, &detail); code != 200 || detail["assignee"] != "Unassigned" || detail["receipt"] != ev["receipt"] {
		t.Fatalf("detail %d %v", code, detail)
	}
	items := detail["items"].([]any)
	first := items[0].(map[string]any)
	doc := strings.TrimPrefix(first["document"].(string), "/api/v1")
	req, _ := http.NewRequest("GET", base+"/api/v1"+doc, nil)
	req.AddCookie(&http.Cookie{Name: "natcms_dev_user", Value: rosaU})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	svg, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "svg") || !strings.Contains(string(svg), "<svg") {
		t.Errorf("form document: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if code := clerk.do("GET", doc+"/file", "", nil, nil); code != 200 {
		t.Errorf("download %d", code)
	}
	if code := clerk.do("GET", "/tasks/w-preview", "", nil, &detail); code != 200 || detail["from"] != "stand-in" {
		t.Errorf("preview task detail: %v", detail)
	}

	// Assign to me, then Return with a reason; the filer is told.
	code, id = clerk.command(map[string]any{"type": "task.assign", "requestId": "gw-a", "target": map[string]string{"list": task}})
	if ev := clerk.outcome(id); code != 202 || ev["outcome"] != "committed" {
		t.Fatalf("assign: %d %v", code, ev)
	}
	if code, id := examiner.command(map[string]any{"type": "filing.return", "requestId": "gw-r0", "target": map[string]string{"list": task}, "input": map[string]string{"reason": ""}}); code == 202 {
		if ev := examiner.outcome(id); ev["outcome"] != "rejected" {
			t.Errorf("return without a reason: %v", ev)
		}
	}
	code, id = clerk.command(map[string]any{"type": "filing.return", "requestId": "gw-r", "target": map[string]string{"list": task}, "input": map[string]string{"reason": "Fictional: sign page 2."}})
	ev = clerk.outcome(id)
	if code != 202 || ev["outcome"] != "committed" {
		t.Fatalf("return: %d %v", code, ev)
	}
	clerk.do("GET", "/tasks/"+task+"?lsn="+ev["lsn"].(string), "", nil, &detail)
	if detail["statusLabel"] != "Returned to the filer" || detail["returnReason"] != "Fictional: sign page 2." || !strings.Contains(detail["assignee"].(string), "Rosa") {
		t.Errorf("after return: %v", detail)
	}
	if h := detail["history"].([]any); len(h) != 3 || !strings.Contains(h[0].(map[string]any)["text"].(string), "returned the filing") {
		t.Errorf("history %v", h)
	}
	// It has left the queue; a second return is refused.
	rows = nil
	if code := clerk.do("GET", "/queues/"+queue+"/tasks?lsn="+ev["lsn"].(string), "", nil, &rows); code != 200 && code != 404 {
		t.Errorf("queue after return: %d", code)
	}
	for _, r := range rows {
		if r["id"] == task {
			t.Error("a returned filing is still waiting")
		}
	}
	code, id = clerk.command(map[string]any{"type": "filing.return", "requestId": "gw-r2", "target": map[string]string{"list": task}, "input": map[string]string{"reason": "Again."}})
	if code != 202 {
		t.Fatalf("second return not accepted for processing: %d", code)
	}
	if ev := clerk.outcome(id); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "already returned") {
		t.Errorf("second return: %v", ev)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM outbox WHERE topic = 'user.notice' AND payload->>'user' = $1`, celia); n != 1 {
		t.Errorf("%d notices to the filer", n)
	}
}
