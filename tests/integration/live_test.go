package integration

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v5"

	"openxcms/internal/engine"
	"openxcms/internal/intake"
)

// outsider is a fictional active user with no workspace role, added by
// TestLiveUpdates.
const outsider = "9a8b7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d"

// next reads the socket until an event matches, or fails after wait.
func (c *apiClient) next(what string, wait time.Duration, match func(map[string]any) bool) map[string]any {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	for {
		_, data, err := c.events.Read(ctx)
		if err != nil {
			c.t.Fatalf("no %s: %v", what, err)
		}
		var ev map[string]any
		_ = json.Unmarshal(data, &ev)
		if match(ev) {
			return ev
		}
	}
}

// quiet checks that no event matching arrives within wait.
func (c *apiClient) quiet(what string, wait time.Duration, match func(map[string]any) bool) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	for {
		_, data, err := c.events.Read(ctx)
		if err != nil {
			return
		}
		var ev map[string]any
		_ = json.Unmarshal(data, &ev)
		if match(ev) {
			c.t.Errorf("unexpected %s: %v", what, ev)
			return
		}
	}
}

func hasPath(ev map[string]any, path string) bool {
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

func recordChangedFor(ev map[string]any, table, row string) bool {
	if ev["type"] != "recordChanged" {
		return false
	}
	return slices.ContainsFunc(ev["rows"].([]any), func(r any) bool {
		m := r.(map[string]any)
		return m["table"] == table && m["row"] == row
	})
}

// Live updates on the write path (ADR 0019, ADR 0026): a change the
// processor publishes reaches the sockets of users who may read the record,
// as the list paths that changed and, for a socket that shows the record,
// recordChanged with the commit LSN; a notice reaches its user; a user who
// may not read the record hears nothing.
func TestLiveUpdates(t *testing.T) {
	wp := newWritePath(t)
	addOutsider(t, wp)
	var clock atomic.Value
	clock.Store(pacific("2027-02-01 09:00")) // the example calendar's world
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	base := startAPI(t, wp)
	filer := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	watch := wp.client(t, base, rosaU) // the clerk's second window
	other := wp.client(t, base, outsider)

	code, id := filer.command(map[string]any{"type": "filing.submit", "requestId": "live-1", "input": wp.packet(t, "GC-PETITION-PACKET")})
	if code != 202 {
		t.Fatalf("submit %d", code)
	}
	ev := filer.outcome(id)
	task := "filing-" + ev["filingId"].(string)
	watch.next("queue change", 5*time.Second, func(ev map[string]any) bool {
		return hasPath(ev, "/api/v1/queues") && hasPath(ev, "/api/v1/tasks/"+task)
	})

	// Before the court calendar begins, issuing is refused, not failed.
	clock.Store(pacific("2026-06-01 09:00"))
	_, id = clerk.command(map[string]any{"type": "filing.issue", "requestId": "live-early", "target": map[string]string{"list": task}})
	if ev := clerk.outcome(id); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "court calendar does not cover") {
		t.Errorf("issue before the calendar: %v", ev)
	}
	clock.Store(pacific("2027-02-01 09:00"))

	// The clerk's second window shows the task; the clerk returns it.
	if err := watch.events.Write(wp.ctx, websocket.MessageText, []byte(`{"type":"subscribe","pane":"tasks/detail","rows":[{"table":"task","row":"`+task+`"}]}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // the subscription reaches the API before the change
	code, id = clerk.command(map[string]any{"type": "filing.return", "requestId": "live-2", "target": map[string]string{"list": task}, "input": map[string]string{"reason": "Fictional: sign page 2."}})
	if code != 202 {
		t.Fatalf("return %d", code)
	}
	ret := clerk.outcome(id)
	rc := watch.next("recordChanged", 5*time.Second, func(ev map[string]any) bool { return recordChangedFor(ev, "task", task) })
	if rc["lsn"] != ret["lsn"] || rc["lsn"] == "" {
		t.Errorf("recordChanged lsn %v, the command's %v", rc["lsn"], ret["lsn"])
	}
	evSchema, err := jsonschema.Compile("../../schemas/events.v1.8.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := evSchema.Validate(rc); err != nil {
		t.Errorf("recordChanged against events.v1.8: %v", err)
	}
	filer.notice("The court returned your filing")
	if !strings.HasPrefix(ret["outcome"].(string), "committed") {
		t.Errorf("return %v", ret)
	}

	// Accepting a second petition opens its case: the window that shows the
	// case (its ID is known from the filing) hears of it, and of the lists.
	manager := wp.client(t, base, configManager)
	d, _ := engine.Load("../../definitions/examples/conservatorship-estate.v3.yaml")
	def, _ := json.Marshal(d)
	_, id = manager.command(map[string]any{"type": "caseType.publish", "requestId": "live-pub", "target": map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"},
		"input": map[string]any{"definition": json.RawMessage(def)}})
	if ev := manager.outcome(id); ev["outcome"] != "committed" {
		t.Fatalf("publish %v", ev)
	}
	_, id = filer.command(map[string]any{"type": "filing.submit", "requestId": "live-3", "input": wp.packet(t, "GC-PETITION-PACKET")})
	ev = filer.outcome(id)
	caseID := intake.CaseIDFor(uuid.MustParse(ev["filingId"].(string))).String()
	if err := watch.events.Write(wp.ctx, websocket.MessageText, []byte(`{"type":"subscribe","pane":"cases/detail","rows":[{"table":"court_case","row":"`+caseID+`"}]}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	_, id = clerk.command(map[string]any{"type": "filing.accept", "requestId": "live-4", "target": map[string]string{"list": "filing-" + ev["filingId"].(string)}})
	if ev := clerk.outcome(id); ev["outcome"] != "committed" || ev["caseId"] != caseID {
		t.Fatalf("accept %v", ev)
	}
	watch.next("case lists", 5*time.Second, func(ev map[string]any) bool { return hasPath(ev, "/api/v1/case-lists/recent/cases") })
	watch.next("case recordChanged", 5*time.Second, func(ev map[string]any) bool { return recordChangedFor(ev, "court_case", caseID) })

	// A user with no workspace role, who did not file, hears nothing of it.
	other.quiet("event about another's filing", time.Second, func(ev map[string]any) bool {
		b, _ := json.Marshal(ev)
		return strings.Contains(string(b), task) || strings.Contains(string(b), caseID) || ev["type"] == "notice"
	})
}

// addOutsider adds the outsider user to the write path's primary.
func addOutsider(t *testing.T, wp *writePath) {
	t.Helper()
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email)
		VALUES ($1, 'https://login.dev.natcms.invalid', 'outside.filer', 'Outside Filer', 'OF', 'Filer', 'outside.filer@dev.natcms.invalid')`, outsider); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { // signing in reads the replica
		return wp.count(t, wp.replica.Pool, `SELECT count(*) FROM app_user WHERE user_id = $1`, outsider) == 1
	})
}
