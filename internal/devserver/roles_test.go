package devserver

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const celiaID = "5e8a1c3d-7b2f-4d9e-b4a6-3c1e9f7d2b33"

func TestRolesShapeWhoSeesAndDoesWhat(t *testing.T) {
	h := newHarness(t)
	rosa, daniel, celia := h.as(rosaID), h.as(danielID), h.as(celiaID)

	// /me carries the resolved role and the permissions it grants.
	var me user
	celia.do("GET", "/me", nil, &me)
	if me.Role != "judge" || me.RoleLabel != "Judge" || len(me.Permissions) != 0 {
		t.Fatalf("judge /me: %+v", me)
	}
	rosa.do("GET", "/me", nil, &me)
	if me.Role != "clerk" || !strings.Contains(strings.Join(me.Permissions, ","), "annotate") {
		t.Fatalf("clerk /me: %+v", me)
	}

	// The clerk has the work queues; the judge does not, on any read path.
	for _, path := range []string{"/queues", "/queues/intake/tasks", "/tasks/t-101", "/ledgers"} {
		if code := rosa.do("GET", path, nil, nil); code != 200 {
			t.Errorf("clerk GET %s: HTTP %d", path, code)
		}
		if code := celia.do("GET", path, nil, nil); code != 403 {
			t.Errorf("judge GET %s: HTTP %d, want 403", path, code)
		}
	}
	// The examiner has the queues but not payments.
	if code := daniel.do("GET", "/queues", nil, nil); code != 200 {
		t.Errorf("examiner GET /queues: HTTP %d", code)
	}
	if code := daniel.do("GET", "/ledgers", nil, nil); code != 403 {
		t.Errorf("examiner GET /ledgers: HTTP %d, want 403", code)
	}
	// What every role's views share stays readable.
	for _, path := range []string{"/calendars", "/me", "/notices", "/search?q=byrne", "/dashboard/messages"} {
		if code := celia.do("GET", path, nil, nil); code != 200 {
			t.Errorf("judge GET %s: HTTP %d", path, code)
		}
	}

	// Commands outside the role are rejected at commit time.
	task := map[string]string{"view": "queues", "list": "t-101"}
	celia.command("filing.accept", "j-1", task, nil)
	if ev := celia.wait("judge accept", celia.outcomeOf("j-1")); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "Judge role") {
		t.Fatalf("judge accepted a filing: %v", ev)
	}
	daniel.command("filing.accept", "e-1", task, nil)
	if ev := daniel.wait("examiner accept", daniel.outcomeOf("e-1")); ev["outcome"] != "rejected" {
		t.Fatalf("examiner accepted a filing: %v", ev)
	}
	rosa.command("filing.accept", "c-1", task, nil)
	if ev := rosa.wait("clerk accept", rosa.outcomeOf("c-1")); ev["outcome"] != "committed" {
		t.Fatalf("clerk could not accept: %v", ev)
	}
	// The judge's own commands work, and annotating needs a role that grants it.
	celia.command("note.add", "j-2", map[string]string{"list": testData.Cases[0].ID}, map[string]any{"table": "court_case", "text": "Set for review."})
	if ev := celia.wait("judge note", celia.outcomeOf("j-2")); ev["outcome"] != "committed" {
		t.Fatalf("judge note: %v", ev)
	}
	celia.command("annotation.set", "j-3", map[string]string{"list": testData.Cases[0].ID}, map[string]any{"table": "court_case", "changes": []any{map[string]any{"column": "judge", "value": "x"}}})
	if ev := celia.wait("judge annotate", celia.outcomeOf("j-3")); ev["outcome"] != "rejected" {
		t.Fatalf("judge annotated: %v", ev)
	}
	// Filing on the public forms page is not a workspace command: any role may file.
	celia.command("filing.submit", "j-4", nil, packetInput(t, "CV-COMPLAINT-PACKET", false))
	if ev := celia.wait("judge filing", celia.outcomeOf("j-4")); ev["outcome"] != "committed" {
		t.Fatalf("filing as a judge: %v", ev)
	}
}

func TestUnknownSessionGetsTheDefaultRole(t *testing.T) {
	h := newHarness(t)
	res, err := h.srv.Client().Get(h.srv.URL + "/workspace/api/v1/queues")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("anonymous GET /queues: HTTP %d, want 403", res.StatusCode)
	}
}

func TestRolesLimitFieldsAndRecords(t *testing.T) {
	h := newHarness(t)
	rosa, daniel, celia := h.as(rosaID), h.as(danielID), h.as(celiaID)
	c := testData.Cases[0]
	party := "/parties/" + c.Parties[0].PartyID

	// Fields: the judge reads a party without address or phone; the clerk with.
	var p map[string]any
	if code := celia.do("GET", party, nil, &p); code != 200 || p["name"] == nil || p["id"] == nil {
		t.Fatalf("judge GET %s: %d %v", party, code, p)
	}
	if _, ok := p["address"]; ok {
		t.Errorf("judge sees the address: %v", p)
	}
	if _, ok := p["phone"]; ok {
		t.Errorf("judge sees the phone: %v", p)
	}
	rosa.do("GET", party, nil, &p)
	if p["address"] == nil || p["phone"] == nil {
		t.Errorf("clerk does not see the address and phone: %v", p)
	}
	// The same holds for the party's history and for annotations.
	rosa.command("annotation.set", "c-a", map[string]string{"list": c.Parties[0].PartyID}, map[string]any{"table": "party",
		"changes": []any{map[string]any{"column": "phone", "value": "555-0199"}}})
	if ev := rosa.wait("clerk annotates phone", rosa.outcomeOf("c-a")); ev["outcome"] != "committed" {
		t.Fatalf("clerk annotate: %v", ev)
	}
	var hist []historyItem
	celia.do("GET", party+"/history", nil, &hist)
	for _, it := range hist {
		if it.Column == "phone" || it.Column == "address" {
			t.Errorf("judge sees a %s change: %+v", it.Column, it)
		}
	}
	rosa.do("GET", party+"/history", nil, &hist)
	if len(hist) == 0 || hist[0].Column != "phone" {
		t.Errorf("clerk's party history should start with the phone annotation: %+v", hist)
	}
	celia.do("GET", party, nil, &p)
	if ann, _ := p["annotations"].(map[string]any); ann["phone"] != nil {
		t.Errorf("judge sees the phone annotation: %v", ann)
	}
	var feed []map[string]any
	celia.do("GET", "/dashboard/changes", nil, &feed)
	for _, it := range feed {
		if strings.Contains(fmt.Sprint(it["what"]), "555-0199") {
			t.Errorf("judge's change feed shows the phone: %v", it)
		}
	}

	// Edits: the examiner may correct a case's judge, but not its type.
	daniel.command("annotation.set", "e-a", map[string]string{"list": c.ID}, map[string]any{"table": "court_case",
		"changes": []any{map[string]any{"column": "caseType", "value": "Something else"}}})
	if ev := daniel.wait("examiner edits case type", daniel.outcomeOf("e-a")); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), `"caseType"`) {
		t.Fatalf("examiner edited the case type: %v", ev)
	}
	daniel.command("annotation.set", "e-b", map[string]string{"list": c.ID}, map[string]any{"table": "court_case",
		"changes": []any{map[string]any{"column": "judge", "value": "Hon. E. Example"}}})
	if ev := daniel.wait("examiner edits judge", daniel.outcomeOf("e-b")); ev["outcome"] != "committed" {
		t.Fatalf("examiner could not correct the judge: %v", ev)
	}

	// Records: only roles with delete on hearings may vacate one; the judge
	// may continue (edit start and status) but not vacate or set.
	hearing := map[string]string{"view": "hearings", "list": "h-7"}
	for _, step := range []struct {
		who  *session
		typ  string
		want string
	}{
		{celia, "hearing.vacate", "rejected"},
		{celia, "hearing.set", "rejected"},
		{celia, "hearing.continue", "committed"},
		{rosa, "hearing.vacate", "committed"},
		// Daniel is an examiner, but holds hearing_coordinator through a group.
		{daniel, "hearing.vacate", "committed"},
		{daniel, "hearing.set", "committed"},
	} {
		req := step.typ + "-" + step.want + "-" + fmt.Sprint(step.who == daniel)
		step.who.command(step.typ, req, hearing, nil)
		if ev := step.who.wait(req, step.who.outcomeOf(req)); ev["outcome"] != step.want {
			t.Errorf("%s: %v, want %s", req, ev, step.want)
		}
	}
}

func TestGroupsGiveRoles(t *testing.T) {
	h := newHarness(t)
	daniel, celia := h.as(danielID), h.as(celiaID)
	var me user
	daniel.do("GET", "/me", nil, &me)
	if me.Role != "examiner" || strings.Join(me.Roles, ",") != "examiner,hearing_coordinator" || me.RoleLabel != "Probate examiner + Hearing coordinator" {
		t.Fatalf("examiner in the coordinators group: %+v", me)
	}
	// Adding the judge to the group gives her its role on her next command.
	celia.command("hearing.vacate", "before", map[string]string{"list": "h-7"}, nil)
	if ev := celia.wait("before", celia.outcomeOf("before")); ev["outcome"] != "rejected" {
		t.Fatalf("judge vacated before joining: %v", ev)
	}
	h.s.mu.Lock()
	for _, g := range h.s.groups {
		if slices.Contains(g.Roles, "hearing_coordinator") {
			g.Members = append(g.Members, celiaID)
		}
	}
	h.s.mu.Unlock()
	celia.command("hearing.vacate", "after", map[string]string{"list": "h-7"}, nil)
	if ev := celia.wait("after", celia.outcomeOf("after")); ev["outcome"] != "committed" {
		t.Fatalf("judge could not vacate after joining the group: %v", ev)
	}
	// Her own role still decides where she starts and what she cannot do.
	celia.command("filing.accept", "accept", map[string]string{"view": "queues", "list": "t-101"}, nil)
	if ev := celia.wait("accept", celia.outcomeOf("accept")); ev["outcome"] != "rejected" {
		t.Fatalf("group role gave the judge filing rights: %v", ev)
	}
}

// TestStaffRolesThroughTheAPI signs in as the court investigator, the
// courtroom clerk, and the fiscal clerk, and checks what the API lets each
// read and do.
func TestStaffRolesThroughTheAPI(t *testing.T) {
	const (
		graceID = "9a4c7e21-3b5d-4f68-8c1a-2e7f4b9d0c44" // court investigator
		amirID  = "e2b8d4f6-6c1a-4d3e-9f5b-7a0c3e8d1b55" // courtroom clerk
		luciaID = "4d7f1a3c-8e2b-4b9d-a6c5-0f3e7d2a9c66" // fiscal clerk
	)
	h := newHarness(t)
	grace, amir, lucia := h.as(graceID), h.as(amirID), h.as(luciaID)
	for _, tc := range []struct {
		who         *session
		role, label string
		annotate    bool
	}{
		{grace, "court_investigator", "Court investigator", true},
		{amir, "courtroom_clerk", "Courtroom clerk", false},
		{lucia, "fiscal_clerk", "Fiscal clerk", false},
	} {
		var me user
		tc.who.do("GET", "/me", nil, &me)
		if me.Role != tc.role || me.RoleLabel != tc.label || slices.Contains(me.Permissions, "annotate") != tc.annotate {
			t.Errorf("%s /me: %+v", tc.role, me)
		}
	}

	// Reads: only the fiscal clerk has the ledgers; none has the queues.
	for path, want := range map[string][3]int{
		"/queues":    {403, 403, 403},
		"/ledgers":   {403, 403, 200},
		"/calendars": {200, 200, 403},
	} {
		for i, who := range []*session{grace, amir, lucia} {
			if code := who.do("GET", path, nil, nil); code != want[i] {
				t.Errorf("user %d GET %s: HTTP %d, want %d", i, path, code, want[i])
			}
		}
	}

	// The investigator may correct a party's phone, but not the case's judge.
	c := testData.Cases[0]
	grace.command("annotation.set", "g-1", map[string]string{"list": c.Parties[0].PartyID}, map[string]any{"table": "party",
		"changes": []any{map[string]any{"column": "phone", "value": "555-0142"}}})
	if ev := grace.wait("investigator edits phone", grace.outcomeOf("g-1")); ev["outcome"] != "committed" {
		t.Errorf("investigator could not correct a phone: %v", ev)
	}
	grace.command("annotation.set", "g-2", map[string]string{"list": c.ID}, map[string]any{"table": "court_case",
		"changes": []any{map[string]any{"column": "judge", "value": "Hon. E. Example"}}})
	if ev := grace.wait("investigator edits judge", grace.outcomeOf("g-2")); ev["outcome"] != "rejected" {
		t.Errorf("investigator corrected the judge: %v", ev)
	}

	// The courtroom clerk continues hearings but neither sets nor vacates them.
	hearing := map[string]string{"view": "hearings", "list": "h-7"}
	for _, step := range []struct {
		who       *session
		typ, want string
	}{
		{amir, "hearing.continue", "committed"},
		{amir, "hearing.vacate", "rejected"},
		{amir, "hearing.set", "rejected"},
		{grace, "hearing.continue", "rejected"},
		{lucia, "hearing.continue", "rejected"},
	} {
		req := step.typ + "-" + step.want + "-" + fmt.Sprintf("%p", step.who)
		step.who.command(step.typ, req, hearing, nil)
		if ev := step.who.wait(req, step.who.outcomeOf(req)); ev["outcome"] != step.want {
			t.Errorf("%s: %v, want %s", req, ev, step.want)
		}
	}
	// No one of them accepts filings.
	for i, who := range []*session{grace, amir, lucia} {
		req := fmt.Sprint("accept-", i)
		who.command("filing.accept", req, map[string]string{"view": "queues", "list": "t-101"}, nil)
		if ev := who.wait(req, who.outcomeOf(req)); ev["outcome"] != "rejected" {
			t.Errorf("user %d accepted a filing: %v", i, ev)
		}
	}
}
