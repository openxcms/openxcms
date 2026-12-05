package devserver

import (
	"strings"
	"testing"
)

// do sends a command and returns its outcome event.
func (ss *session) run(typ, requestID string, target map[string]string, input map[string]any) map[string]any {
	ss.h.t.Helper()
	ss.command(typ, requestID, target, input)
	return ss.wait(typ+" outcome", ss.outcomeOf(requestID))
}

func expect(t *testing.T, what string, ev map[string]any, outcome string, reason ...string) {
	t.Helper()
	got, _ := ev["reason"].(string)
	if ev["outcome"] != outcome {
		t.Fatalf("%s: %v, want %s", what, ev, outcome)
	}
	for _, r := range reason {
		if !strings.Contains(got, r) {
			t.Fatalf("%s: reason %q lacks %q", what, got, r)
		}
	}
}

type caseDetail struct {
	Caption, CaseNumber, CaseType, StateLabel, Judge string
	Parties                                          []struct{ Name, Role string }
	Docket                                           []struct {
		Number int
		Text   string
	}
	Hearings []struct{ Start, HearingType, Courtroom, StatusLabel string }
}

func listHas(ss *session, list, id string) bool {
	var rows []map[string]any
	ss.do("GET", "/case-lists/"+list+"/cases", nil, &rows)
	return len(rows) > 0 && rows[0]["id"] == id
}

// The guardianship use case after intake: an examiner takes the filing, the
// clerk accepts it and the case opens with its participants and docket, the
// clerk dockets, a coordinator (a role held through a group) sets the
// hearing, and the judge reads the case.
func TestAcceptOpensTheCaseAndItsWorkFollows(t *testing.T) {
	h := newHarness(t)
	rosa, daniel, celia := h.as(rosaID), h.as(danielID), h.as(celiaID)
	task := map[string]string{"view": "queues", "list": "w-1"}
	expect(t, "filing", celia.run("filing.submit", "file", nil, packetInput(t, "GC-PETITION-PACKET", false)), "committed")
	before := intakeCount(rosa)

	// The examiner may take the filing but not accept it.
	expect(t, "examiner accept", daniel.run("filing.accept", "d-accept", task, nil), "rejected", "Probate examiner")
	rosa.subscribe("queues/reading", "task/w-1")
	expect(t, "examiner assign", daniel.run("task.assign", "d-assign", task, nil), "committed")
	rosa.wait("assignment shown", recordChangedHas("task/w-1"))
	var detail map[string]any
	rosa.do("GET", "/tasks/w-1", nil, &detail)
	if detail["assignee"] != "Daniel Whitfield" || !strings.Contains(detail["history"].([]any)[0].(map[string]any)["text"].(string), "Assigned to Daniel") {
		t.Fatalf("assignment: %v", detail)
	}

	// The clerk accepts: the court's documents are issued in the same step,
	// and the filing leaves the queue.
	expect(t, "accept", rosa.run("filing.accept", "accept", task, nil), "committed")
	daniel.wait("queue changed", changedHas("/api/v1/queues/intake/tasks"))
	daniel.wait("case lists changed", changedHas("/api/v1/case-lists/gc/cases"))
	if got := intakeCount(rosa); got != before-1 {
		t.Fatalf("intake count %v after accepting, want %v", got, before-1)
	}
	var tasks []map[string]any
	rosa.do("GET", "/queues/intake/tasks", nil, &tasks)
	for _, row := range tasks {
		if row["id"] == "w-1" {
			t.Fatal("the accepted filing is still in intake")
		}
	}
	rosa.do("GET", "/tasks/w-1", nil, &detail)
	if detail["status"] != "accepted" || detail["statusLabel"] != "Accepted" || len(detail["items"].([]any)) != 4 {
		t.Fatalf("accepted filing: %v", detail)
	}
	expect(t, "accept twice", rosa.run("filing.accept", "again", task, nil), "rejected", "already accepted")
	expect(t, "issue after accept", rosa.run("filing.issue", "issue", task, nil), "rejected", "already issued")
	expect(t, "return after accept", rosa.run("filing.return", "ret", task, map[string]any{"reason": "Fictional"}), "rejected", "already accepted")

	// The case: newest in its lists, found by search, with its participants
	// from the packet and a docket entry for each filed and issued document.
	for _, list := range []string{"recent", "gc"} {
		if !listHas(daniel, list, "case-f1") {
			t.Errorf("the new case is not first in %s", list)
		}
	}
	if listHas(daniel, "cv", "case-f1") || listHas(daniel, "confidential", "case-f1") {
		t.Error("the new case is in the wrong lists")
	}
	var hits []searchResult
	daniel.do("GET", "/search?q=test+respondent", nil, &hits)
	if len(hits) == 0 || hits[0].ID != "case-f1" || !strings.HasPrefix(hits[0].Title, "GC-2027-900001") {
		t.Fatalf("search for the respondent: %+v", hits)
	}
	daniel.do("GET", "/search?q=GC2027900001", nil, &hits)
	if len(hits) != 1 || hits[0].ID != "case-f1" {
		t.Fatalf("search by number without dashes: %+v", hits)
	}
	var c caseDetail
	if code := celia.do("GET", "/cases/case-f1", nil, &c); code != 200 {
		t.Fatalf("judge reads the case: HTTP %d", code)
	}
	if c.CaseNumber != "GC-2027-900001" || c.Caption != "Guardianship of Test respondent.name" || c.CaseType != "Guardianship of the person" || c.StateLabel != "Open" {
		t.Fatalf("case: %+v", c)
	}
	roles := []string{}
	for _, p := range c.Parties {
		roles = append(roles, p.Role+"="+p.Name)
	}
	if strings.Join(roles, ";") != "Respondent (protected person)=Test respondent.name;Petitioner=Test filer.name;Proposed guardian=Test appointee.name" {
		t.Fatalf("parties %v", roles)
	}
	if len(c.Docket) != 5 || !strings.Contains(c.Docket[0].Text, "Rosa Okafor accepted filing WEB-") ||
		!strings.Contains(c.Docket[1].Text, "GC-PETITION") || !strings.Contains(c.Docket[4].Text, "Generated for signature: Order Appointing") {
		t.Fatalf("docket %+v", c.Docket)
	}

	// Docket entries: the clerk adds one; the examiner and judge cannot.
	target := map[string]string{"view": "cases", "list": "case-f1"}
	expect(t, "empty entry", rosa.run("docket.addEntry", "empty", target, map[string]any{"text": "  "}), "rejected", "empty")
	celia.subscribe("cases/reading", "court_case/case-f1")
	expect(t, "entry", rosa.run("docket.addEntry", "entry", target, map[string]any{"text": "Court investigator appointed (fictional)."}), "committed")
	celia.wait("case changed", recordChangedHas("court_case/case-f1"))
	expect(t, "examiner entry", daniel.run("docket.addEntry", "d-entry", target, map[string]any{"text": "x"}), "rejected")
	expect(t, "judge entry", celia.run("docket.addEntry", "c-entry", target, map[string]any{"text": "x"}), "rejected")
	expect(t, "unknown case", rosa.run("docket.addEntry", "nowhere", map[string]string{"list": "case-none"}, map[string]any{"text": "x"}), "rejected")

	// The hearing: the judge may not set one; the examiner may, through the
	// hearing coordinators group, at the setting named in the citation.
	expect(t, "judge sets", celia.run("hearing.set", "c-hearing", target, nil), "rejected", "Judge")
	expect(t, "coordinator sets", daniel.run("hearing.set", "d-hearing", target, nil), "committed")
	expect(t, "second hearing", rosa.run("hearing.set", "r-hearing", target, nil), "rejected", "April 6, 2027")
	celia.do("GET", "/cases/case-f1", nil, &c)
	if len(c.Docket) != 6 || c.Docket[5].Number != 6 || c.Docket[5].Text != "Court investigator appointed (fictional)." {
		t.Fatalf("docket after entry %+v", c.Docket)
	}
	if len(c.Hearings) != 1 || !strings.HasPrefix(c.Hearings[0].Start, "2027-04-06T09:00:00") || c.Hearings[0].HearingType != "Hearing on the petition" ||
		c.Hearings[0].Courtroom != hearingRoom || c.Hearings[0].StatusLabel != "Scheduled" {
		t.Fatalf("hearings %+v", c.Hearings)
	}
	// The hearing opens in the Hearings view, links back to its case, and
	// may be bookmarked.
	var raw struct{ Hearings []struct{ ID string } }
	celia.do("GET", "/cases/case-f1", nil, &raw)
	var hd map[string]any
	if code := celia.do("GET", "/hearings/"+raw.Hearings[0].ID, nil, &hd); code != 200 || hd["caseId"] != "case-f1" ||
		hd["caseCaption"] != "Guardianship of Test respondent.name" || hd["hearingType"] != "Hearing on the petition" {
		t.Fatalf("session hearing: HTTP %d %v", code, hd)
	}
	expect(t, "bookmark the hearing", rosa.run("bookmark.set", "bm-hearing", target, map[string]any{"table": "hearing", "row": raw.Hearings[0].ID, "on": true}), "committed")
	if code := celia.do("GET", "/hearings/no-such-hearing", nil, nil); code != 404 {
		t.Fatalf("unknown hearing: HTTP %d", code)
	}

	// Notes, history, and annotations work on the new case as on any other.
	expect(t, "judge note", celia.run("note.add", "note", target, map[string]any{"table": "court_case", "text": "Read the petition."}), "committed")
	expect(t, "annotate", rosa.run("annotation.set", "annotate", target, map[string]any{"table": "court_case",
		"changes": []any{map[string]any{"column": "judge", "value": "Hon. Fictional Successor"}}}), "committed")
	var hist []historyItem
	if code := daniel.do("GET", "/cases/case-f1/history", nil, &hist); code != 200 || len(hist) != 1 || hist[0].From != judgeName {
		t.Fatalf("history: %d %+v", code, hist)
	}
}

// A filing with a confidential form opens a public case whose docket hides
// the confidential documents from staff without access to them (GC-25).
func TestAcceptedDocketKeepsRestrictedDocumentsRestricted(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	expect(t, "filing", rosa.run("filing.submit", "file", nil, packetInput(t, "GC-PETITION-PACKET", true)), "committed")
	expect(t, "accept", rosa.run("filing.accept", "accept", map[string]string{"list": "w-1"}, nil), "committed")
	var full, public caseDetail
	rosa.do("GET", "/cases/case-f1", nil, &full)
	daniel.do("GET", "/cases/case-f1", nil, &public)
	if len(full.Docket) != 7 || len(public.Docket) != 5 {
		t.Fatalf("docket entries: %d with access, %d without", len(full.Docket), len(public.Docket))
	}
	for _, e := range public.Docket {
		if strings.Contains(e.Text, "FW-") || strings.Contains(e.Text, "Waive") {
			t.Fatalf("restricted entry disclosed: %q", e.Text)
		}
	}
	if len(public.Parties) != 3 {
		t.Fatalf("parties from the public forms: %+v", public.Parties)
	}
}

// The clerk returns a filing with a reason; the filer is told, the filing
// leaves the queue, and no case number is used.
func TestReturnTellsTheFilerAndUsesNoNumber(t *testing.T) {
	h := newHarness(t)
	rosa, daniel, celia := h.as(rosaID), h.as(danielID), h.as(celiaID)
	task := map[string]string{"list": "w-1"}
	expect(t, "filing", celia.run("filing.submit", "file", nil, packetInput(t, "CV-COMPLAINT-PACKET", false)), "committed")
	expect(t, "no reason", rosa.run("filing.return", "blank", task, map[string]any{"reason": " "}), "rejected", "reason")
	expect(t, "long reason", rosa.run("filing.return", "long", task, map[string]any{"reason": strings.Repeat("x", maxReasonRunes+1)}), "rejected", "limited")
	expect(t, "examiner return", daniel.run("filing.return", "d-return", task, map[string]any{"reason": "x"}), "rejected")
	expect(t, "return", rosa.run("filing.return", "return", task, map[string]any{"reason": "The complaint is not signed (fictional)."}), "committed")
	ev := celia.wait("notice to the filer", func(ev map[string]any) bool { return ev["type"] == "notice" })
	if text := ev["text"].(string); !strings.Contains(text, "WEB-20270316-0001") || !strings.Contains(text, "not signed") {
		t.Fatalf("notice %q", text)
	}
	var detail map[string]any
	rosa.do("GET", "/tasks/w-1", nil, &detail)
	if detail["status"] != "returned" || detail["returnReason"] != "The complaint is not signed (fictional)." || detail["caseNumber"] != "No case number yet" {
		t.Fatalf("returned filing %v", detail)
	}
	expect(t, "accept returned", rosa.run("filing.accept", "accept", task, nil), "rejected", "already returned")
	expect(t, "hearing on returned", rosa.run("hearing.set", "hearing", task, nil), "rejected", "Accept the filing")
	// The filer files again; the corrected filing gets the first number.
	expect(t, "refile", celia.run("filing.submit", "refile", nil, packetInput(t, "CV-COMPLAINT-PACKET", false)), "committed")
	expect(t, "accept refiled", rosa.run("filing.accept", "accept-2", map[string]string{"list": "w-2"}, nil), "committed")
	var c caseDetail
	rosa.do("GET", "/cases/case-f2", nil, &c)
	if c.CaseNumber != "CV-2027-900001" || c.CaseType != "Civil, general" || len(c.Parties) != 2 || c.Parties[1].Role != "Defendant" {
		t.Fatalf("civil case %+v", c)
	}
	if !listHas(rosa, "cv", "case-f2") {
		t.Fatal("the civil case is not first in the civil list")
	}
}

// A fee waiver request names an existing case: accepting it dockets the
// request and the order in that case, whether opened in this session or
// generated, and only once the case is open.
func TestAcceptDocketsIntoTheExistingCase(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	waiver := func(number string) map[string]any {
		sub := packetInput(t, "FW-WAIVER-PACKET", false)
		sub["forms"].([]any)[0].(map[string]any)["values"].(map[string]any)["case_number"] = number
		return sub
	}
	expect(t, "petition", rosa.run("filing.submit", "petition", nil, packetInput(t, "GC-PETITION-PACKET", false)), "committed")
	expect(t, "issue", rosa.run("filing.issue", "issue", map[string]string{"list": "w-1"}, nil), "committed")
	expect(t, "waiver", rosa.run("filing.submit", "waiver", nil, waiver("GC-2027-900001")), "committed")
	expect(t, "accept before open", rosa.run("filing.accept", "early", map[string]string{"list": "w-2"}, nil), "rejected", "not open yet")
	expect(t, "accept petition", rosa.run("filing.accept", "open", map[string]string{"list": "w-1"}, nil), "committed")
	expect(t, "accept waiver", rosa.run("filing.accept", "docket", map[string]string{"list": "w-2"}, nil), "committed")
	var full, public caseDetail
	rosa.do("GET", "/cases/case-f1", nil, &full)
	daniel.do("GET", "/cases/case-f1", nil, &public)
	if len(full.Docket) != 7 || !strings.Contains(full.Docket[5].Text, "FW-WAIVER") || !strings.Contains(full.Docket[6].Text, "FW-ORDER") || len(public.Docket) != 5 {
		t.Fatalf("waiver docket: %+v / examiner sees %d", full.Docket, len(public.Docket))
	}
	var detail map[string]any
	rosa.do("GET", "/tasks/w-2", nil, &detail)
	if !strings.Contains(detail["history"].([]any)[0].(map[string]any)["text"].(string), "docketed it in case GC-2027-900001") {
		t.Fatalf("waiver history %v", detail["history"])
	}

	// A generated case: the entries follow its generated docket.
	var c = testData.Cases[0]
	for _, x := range testData.Cases {
		if !x.Confidential {
			c = x
			break
		}
	}
	expect(t, "waiver on generated case", rosa.run("filing.submit", "gen", nil, waiver(c.Number)), "committed")
	expect(t, "accept", rosa.run("filing.accept", "gen-accept", map[string]string{"list": "w-3"}, nil), "committed")
	expect(t, "entry", rosa.run("docket.addEntry", "gen-entry", map[string]string{"list": c.ID}, map[string]any{"text": "Fictional minute order."}), "committed")
	var gen caseDetail
	rosa.do("GET", "/cases/"+c.ID, nil, &gen)
	n := len(gen.Docket)
	if n != len(c.Docket)+3 || gen.Docket[n-1].Number != len(c.Docket)+3 || gen.Docket[n-1].Text != "Fictional minute order." {
		t.Fatalf("generated case docket after %d entries: %+v", len(c.Docket), gen.Docket[len(c.Docket):])
	}
	daniel.do("GET", "/cases/"+c.ID, nil, &gen)
	if len(gen.Docket) != len(c.Docket)+1 {
		t.Fatalf("examiner sees %d entries, want the generated ones and the minute order", len(gen.Docket))
	}
}

// A conservator's account is filed in an open case, refused if it does not
// balance, reviewed by an examiner (who may send the filer questions), and
// accepted by the clerk only after the examiner recommends approval.
func TestAccountNeedsAnExaminersRecommendation(t *testing.T) {
	h := newHarness(t)
	rosa, daniel, celia := h.as(rosaID), h.as(danielID), h.as(celiaID)
	expect(t, "petition", rosa.run("filing.submit", "petition", nil, packetInput(t, "GC-PETITION-PACKET", false)), "committed")
	expect(t, "open case", rosa.run("filing.accept", "open", map[string]string{"list": "w-1"}, nil), "committed")

	account := packetInput(t, "GC-ACCOUNT-PACKET", false)
	values := account["forms"].([]any)[0].(map[string]any)["values"].(map[string]any)
	values["case_number"] = "GC-2027-900001"
	values["beginning_balance"], values["receipts"], values["disbursements"], values["ending_balance"] = "10000", "2500.50", "1200.25", "11300.00"
	expect(t, "unbalanced", celia.run("filing.submit", "unbalanced", nil, account), "rejected", "must equal the beginning balance")
	values["ending_balance"] = "11300.25"
	expect(t, "balanced", celia.run("filing.submit", "account", nil, account), "committed")

	// It goes to the examiners' accountings queue, waiting for review.
	var tasks []map[string]any
	daniel.do("GET", "/queues/accountings/tasks", nil, &tasks)
	if len(tasks) == 0 || tasks[0]["id"] != "w-2" || tasks[0]["reviewState"] != "pending" || tasks[0]["caseNumber"] != "GC-2027-900001" {
		t.Fatalf("accountings queue: %v", tasks)
	}
	task := map[string]string{"view": "queues", "list": "w-2"}
	expect(t, "accept unreviewed", rosa.run("filing.accept", "early", task, nil), "rejected", "examiner must recommend")
	expect(t, "judge reviews", celia.run("review.recommend", "judge", task, map[string]any{"text": "x"}), "rejected", "Judge")
	expect(t, "empty questions", daniel.run("review.question", "blank", task, map[string]any{"text": ""}), "rejected", "questions")

	// Questions go to the filer; the review stays open.
	expect(t, "questions", daniel.run("review.question", "ask", task, map[string]any{"text": "Attach the bank statement for March (fictional)."}), "committed")
	if ev := celia.wait("questions to the filer", func(ev map[string]any) bool { return ev["type"] == "notice" }); !strings.Contains(ev["text"].(string), "bank statement") {
		t.Fatalf("notice %v", ev)
	}
	expect(t, "accept while questioned", rosa.run("filing.accept", "questioned", task, nil), "rejected", "examiner must recommend")
	expect(t, "recommend", daniel.run("review.recommend", "recommend", task, map[string]any{"text": "Balances; statements match (fictional)."}), "committed")
	expect(t, "recommend twice", daniel.run("review.recommend", "again", task, map[string]any{"text": "x"}), "rejected", "does not need a review")
	var detail map[string]any
	rosa.do("GET", "/tasks/w-2", nil, &detail)
	if detail["reviewLabel"] != "Approval recommended by Daniel Whitfield: Balances; statements match (fictional)." {
		t.Fatalf("review label %v", detail["reviewLabel"])
	}

	// The examiner still cannot accept; the clerk can, which dockets the
	// account, the review, and the draft order with the account's figures.
	expect(t, "examiner accepts", daniel.run("filing.accept", "d-accept", task, nil), "rejected")
	expect(t, "accept", rosa.run("filing.accept", "accept", task, nil), "committed")
	var c caseDetail
	celia.do("GET", "/cases/case-f1", nil, &c)
	n := len(c.Docket)
	if n != 8 || !strings.Contains(c.Docket[5].Text, "GC-ACCOUNT,") || !strings.Contains(c.Docket[6].Text, "Examiner's review: Daniel Whitfield recommended approval.") ||
		!strings.Contains(c.Docket[7].Text, "Order Settling Conservator's Account") {
		t.Fatalf("account docket %+v", c.Docket)
	}
	rosa.do("GET", "/tasks/w-2", nil, &detail)
	items := detail["items"].([]any)
	_, order, _ := rosa.get(strings.TrimPrefix(items[len(items)-1].(map[string]any)["document"].(string), "/api/v1"))
	for _, want := range []string{"GC-2027-900001", "$11,300.25", "Test respondent.name", judgeName} {
		if !strings.Contains(order, want) {
			t.Errorf("draft order lacks %q", want)
		}
	}
	// Filings without a required review have nothing to review.
	expect(t, "review a petition", daniel.run("review.recommend", "petition-review", map[string]string{"list": "w-1"}, map[string]any{"text": "x"}), "rejected")
}
