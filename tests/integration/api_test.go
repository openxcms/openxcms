package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v5"

	"openxcms/internal/api"
	"openxcms/internal/forms"
)

// apiClient is a signed-in browser: its cookie, and its events socket.
type apiClient struct {
	t      *testing.T
	base   string
	user   string
	events *websocket.Conn
	wp     *writePath
}

func startAPI(t *testing.T, wp *writePath) string {
	t.Helper()
	return startAPIWith(t, wp, nil)
}

// startAPIWith starts the API, in front of a stand-in server if fallback is set.
func startAPIWith(t *testing.T, wp *writePath, fallback *url.URL) string {
	t.Helper()
	srv := api.New(api.Config{Now: wp.apiNow, Queue: wp.queue, Replica: wp.replica, Staging: shaky{wp.objects}, Objects: shaky{wp.objects}, Forms: wp.lib,
		Auth: api.DevSessions{Replica: wp.replica}, ReadWait: 300 * time.Millisecond, Fallback: fallback, Annotation: wp.annot, Judges: wp.judges, Public: wp.public, EnforceRoles: wp.enforceRoles})
	ctx, cancel := context.WithCancel(wp.ctx)
	t.Cleanup(cancel)
	go func() { _ = srv.Run(ctx) }()
	go func() { _ = wp.proc.Run(ctx) }()
	hs := httptest.NewServer(sweepAll(t, srv))
	t.Cleanup(hs.Close)
	wp.apiBase = hs.URL
	return hs.URL
}

func (wp *writePath) client(t *testing.T, base, user string) *apiClient {
	t.Helper()
	c := &apiClient{t: t, base: base, user: user, wp: wp}
	if user != "" {
		hdr := http.Header{"Cookie": {api.DevCookie + "=" + user}}
		conn, _, err := websocket.Dial(wp.ctx, "ws"+strings.TrimPrefix(base, "http")+"/api/v1/events", &websocket.DialOptions{HTTPHeader: hdr})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		c.events = conn
	}
	return c
}

// traceparent is a fictional incoming W3C trace context.
const traceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

func (c *apiClient) do(method, path, contentType string, body []byte, out any) int {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.base+"/api/v1"+path, bytes.NewReader(body))
	req.Header.Set("traceparent", traceparent)
	if c.user != "" {
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: c.user})
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil {
		_ = json.Unmarshal(b, out)
	}
	return res.StatusCode
}

// raw reads a path's bytes.
func (c *apiClient) raw(method, path string, out *[]byte) int {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.base+"/api/v1"+path, nil)
	if c.user != "" {
		req.AddCookie(&http.Cookie{Name: api.DevCookie, Value: c.user})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	*out, _ = io.ReadAll(res.Body)
	return res.StatusCode
}

func (c *apiClient) command(v map[string]any) (int, string) {
	c.t.Helper()
	b, _ := json.Marshal(v)
	var out struct{ CommandID string }
	code := c.do("POST", "/commands", "application/json", b, &out)
	return code, out.CommandID
}

// outcome waits on the socket for the command's outcome, and for the
// replica to have it.
func (c *apiClient) outcome(id string) map[string]any {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second) // the command's queries are first made to fail in turn
	defer cancel()
	for {
		_, data, err := c.events.Read(ctx)
		if err != nil {
			c.t.Fatalf("no outcome for %s: %v", id, err)
		}
		var ev map[string]any
		_ = json.Unmarshal(data, &ev)
		if ev["type"] == "commandOutcome" && ev["commandId"] == id {
			// The next step may be another person's, and reads the replica.
			if lsn, _ := ev["lsn"].(string); lsn != "" && c.wp != nil {
				c.wp.waitReplica(c.t, lsn)
			}
			return ev
		}
	}
}

// The whole path through the API: a filer uploads an attachment and files
// a packet; the API enqueues it and answers with the command ID; the
// processor commits it on the primary; the outcome arrives on the filer's
// socket with the commit LSN; and the filer, then the clerk, read the
// filing from the replica, waiting for that LSN.
func TestFilingThroughTheAPI(t *testing.T) {
	wp := newWritePath(t)
	base := startAPI(t, wp)
	filer := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	nobody := wp.client(t, base, "")
	evSchema, err := jsonschema.Compile("../../schemas/events.v1.8.schema.json")
	if err != nil {
		t.Fatal(err)
	}

	pdf := []byte("%PDF-1.7\n% fictional physician's declaration\n%%EOF\n")
	var up map[string]any
	if code := filer.do("POST", "/uploads?name="+url.QueryEscape("declaration.pdf"), "application/pdf", pdf, &up); code != 201 || up["owner"] != nil {
		t.Fatalf("upload: %d %v", code, up)
	}
	if code := filer.do("GET", "/uploads/"+up["uploadId"].(string), "", nil, nil); code != 200 {
		t.Errorf("own upload: %d", code)
	}
	if code := clerk.do("GET", "/uploads/"+up["uploadId"].(string), "", nil, nil); code != 404 {
		t.Errorf("another user's upload: %d", code)
	}
	if code := filer.do("POST", "/uploads", "application/pdf", []byte("<html>"), nil); code != 415 {
		t.Errorf("not a PDF: %d", code)
	}

	sub := wp.packet(t, "GC-PETITION-PACKET")
	sub.Attachments = []forms.Attachment{{Upload: up["uploadId"].(string), SHA256: up["sha256"].(string), Title: "Physician's declaration"}}
	cmd := map[string]any{"type": "filing.submit", "requestId": "api-1", "input": sub}
	if code, _ := nobody.command(cmd); code != 401 {
		t.Errorf("anonymous command: %d", code)
	}
	code, id := filer.command(cmd)
	if code != 202 || id == "" {
		t.Fatalf("submit: %d", code)
	}
	ev := filer.outcome(id)
	if err := evSchema.Validate(ev); err != nil {
		t.Errorf("outcome does not match the events schema: %v", err)
	}
	if ev["outcome"] != "committed" || ev["lsn"] == nil || !strings.HasPrefix(ev["receipt"].(string), "WEB-") || ev["filing"] == "" || ev["filingId"] == nil {
		t.Fatalf("outcome %v", ev)
	}
	filingID, lsn := ev["filingId"].(string), ev["lsn"].(string)

	// Read your own write, then the clerk reads it too.
	var f api.Filing
	if code := filer.do("GET", "/filings/"+filingID+"?lsn="+lsn, "", nil, &f); code != 200 {
		t.Fatalf("read: %d", code)
	}
	if f.Receipt != ev["receipt"] || len(f.Documents) != len(sub.Forms)+1 || f.Documents[len(f.Documents)-1].FileName != "declaration.pdf" || f.Status != "received" {
		t.Fatalf("filing %+v", f)
	}
	if code := clerk.do("GET", "/filings/"+filingID, "", nil, nil); code != 200 {
		t.Errorf("clerk read: %d", code)
	}
	if code := nobody.do("GET", "/filings/"+filingID, "", nil, nil); code != 401 {
		t.Errorf("anonymous read: %d", code)
	}
	if code := filer.do("GET", "/filings/"+filingID+"?lsn=FFFFFFFF/0", "", nil, nil); code != 503 {
		t.Errorf("a read ahead of the replica: %d", code)
	}
	if code := filer.do("GET", "/filings/"+filingID+"?lsn=zz/1", "", nil, nil); code != 400 {
		t.Errorf("a bad lsn: %d", code)
	}

	// The result is there for a client that missed the event; only its owner sees it.
	var got map[string]any
	if code := filer.do("GET", "/commands/"+id, "", nil, &got); code != 200 || got["receipt"] != ev["receipt"] {
		t.Errorf("result: %d %v", code, got)
	}
	if code := clerk.do("GET", "/commands/"+id, "", nil, nil); code != 404 {
		t.Errorf("another user's result: %d", code)
	}

	// A retry is the same command, and its outcome is sent again.
	code, again := filer.command(cmd)
	if code != 202 || again != id {
		t.Fatalf("retry: %d %s, want %s", code, again, id)
	}
	if ev := filer.outcome(id); ev["receipt"] != f.Receipt {
		t.Errorf("retry outcome %v", ev)
	}
	// The same request ID with other content is a conflict; the filing stays.
	sub.Lang = "es"
	code, other := filer.command(map[string]any{"type": "filing.submit", "requestId": "api-1", "input": sub})
	if code != 202 || other == id {
		t.Fatalf("conflict: %d", code)
	}
	if ev := filer.outcome(other); ev["outcome"] != "conflict" {
		t.Errorf("conflict outcome %v", ev)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM filing`); n != 1 {
		t.Errorf("%d filings", n)
	}
	// A lost acceptance reply and its retries leave one command, in its
	// original place in the partition.
	var seq int64
	if err := wp.queue.Pool.QueryRow(wp.ctx, `SELECT seq FROM command WHERE command_id = $1`, id).Scan(&seq); err != nil || seq != 1 {
		t.Errorf("original command: seq %d %v", seq, err)
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE authority = $1 AND request_id = 'api-1'`, celia); n != 1 {
		t.Errorf("%d commands for one request", n)
	}

	// One trace runs from the request through the command, the outbox,
	// and the delivery, with the correlation ID beside it.
	traceID := strings.Split(traceparent, "-")[1]
	var tp, corr string
	if err := wp.queue.Pool.QueryRow(wp.ctx, `SELECT traceparent, correlation_id FROM command WHERE command_id = $1`, id).Scan(&tp, &corr); err != nil || !strings.Contains(tp, traceID) || corr == "" {
		t.Errorf("command trace %q %q %v", tp, corr, err)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM outbox WHERE command_id = $1 AND traceparent LIKE '%' || $2 || '%' AND correlation_id = $3`, id, traceID, corr); n != 2 {
		t.Errorf("%d outbox rows in the trace", n)
	}
	if n := wp.count(t, wp.queue.Pool, `SELECT count(*) FROM delivery WHERE command_id = $1 AND traceparent LIKE '%' || $2 || '%'`, id, traceID); n != 2 {
		t.Errorf("%d deliveries in the trace", n)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM audit_entry WHERE command_id = $1 AND correlation_id = $2`, id, corr); n == 0 {
		t.Error("audit entries lack the correlation ID")
	}

	// The API accepts only commands the write path handles, in the shape of
	// the command schema.
	for name, c := range map[string]map[string]any{
		"unknown type":         {"type": "docket.addEntry", "requestId": "x1"},
		"no request ID":        {"type": "filing.submit"},
		"unknown field":        {"type": "filing.submit", "requestId": "x2", "extra": 1},
		"input not an object":  {"type": "filing.submit", "requestId": "x3", "input": []int{1}},
		"filing with a target": {"type": "filing.submit", "requestId": "x4", "target": map[string]string{"filingId": "mine"}},
	} {
		if code, _ := filer.command(c); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	// A rejection reaches the filer as an outcome, not a transport error.
	code, bad := filer.command(map[string]any{"type": "filing.submit", "requestId": "api-2", "input": map[string]any{"packet": "GC-PETITION-PACKET"}})
	if code != 202 {
		t.Fatalf("submit: %d", code)
	}
	if ev := filer.outcome(bad); ev["outcome"] != "rejected" || ev["reason"] == "" || ev["filingId"] != nil {
		t.Errorf("rejection %v", ev)
	}
}

// The metrics in operations.md, as an internal endpoint shows them.
func TestWritePathMetrics(t *testing.T) {
	wp := newWritePath(t)
	srv := api.New(api.Config{Queue: wp.queue, Replica: wp.replica, Staging: shaky{wp.objects}, Auth: api.DevSessions{Replica: wp.replica}})
	_, _ = wp.submit(t, celia, "req-m1", uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
	if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
		t.Fatal(err)
	}
	pending, _ := wp.submit(t, celia, "req-m2", uuid.New(), wp.packet(t, "GC-PETITION-PACKET"))
	rec := httptest.NewRecorder()
	srv.Metrics().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()
	for _, want := range []string{
		fmt.Sprintf(`openxcms_command_oldest_pending_seconds{partition="%d"}`, pending.Partition),
		"openxcms_commands_dead 0",
		"openxcms_delivery_oldest_undelivered_seconds ",
		"openxcms_replica_lag_seconds ",
		`openxcms_command_outcomes{type="filing.submit",outcome="committed"} 1`,
		"openxcms_read_wait_seconds_count ",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics lack %q:\n%s", want, body)
		}
	}
}
