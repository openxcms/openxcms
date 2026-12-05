package devserver

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"openxcms/internal/forms"
)

// packetInput fills every filer field of a packet's forms with valid values.
func packetInput(t *testing.T, code string, optional bool) map[string]any {
	t.Helper()
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	p, _ := lib.Packet(code)
	var list []any
	for _, pf := range p.Forms {
		if pf.Optional && !optional {
			continue
		}
		f := lib.Forms[pf.Form]
		values := map[string]any{}
		for _, fd := range f.AllFields() {
			if fd.CourtUse {
				continue
			}
			key := fd.Shared
			if key == "" {
				key = f.Code + "." + fd.ID
			}
			switch fd.Type {
			case "date":
				values[fd.ID] = "1950-02-03"
			case "number":
				values[fd.ID] = "2"
			case "money":
				values[fd.ID] = "85000"
			case "email":
				values[fd.ID] = "filer@example.test"
			case "tel":
				values[fd.ID] = "555-0100"
			case "choice":
				values[fd.ID] = fd.Options[0].Value
			case "checks":
				values[fd.ID] = []any{fd.Options[0].Value}
			case "check":
				values[fd.ID] = "yes"
			default:
				values[fd.ID] = "Test " + key
			}
		}
		list = append(list, map[string]any{"code": f.Code, "edition": f.Edition, "values": values})
	}
	return map[string]any{"packet": code, "lang": "en", "forms": list}
}

func (ss *session) get(path string) (int, string, http.Header) {
	ss.h.t.Helper()
	res, err := ss.client.Get(ss.h.srv.URL + "/workspace/api/v1" + path)
	if err != nil {
		ss.h.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func intakeCount(ss *session) float64 {
	var queues []map[string]any
	ss.do("GET", "/queues", nil, &queues)
	for _, q := range queues {
		if q["id"] == "intake" {
			return q["count"].(float64)
		}
	}
	return -1
}

func TestFilingSubmitIssueAndDocuments(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	before := intakeCount(daniel)

	input := packetInput(t, "GC-PETITION-PACKET", true)
	cmdSchema, err := jsonschema.Compile("../../schemas/command.v1.3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := cmdSchema.Validate(map[string]any{"type": "filing.submit", "requestId": "fs-1", "input": input}); err != nil {
		t.Fatal(err)
	}
	rosa.command("filing.submit", "fs-1", nil, input)
	ev := rosa.wait("filing outcome", rosa.outcomeOf("fs-1"))
	evSchema, err := jsonschema.Compile("../../schemas/events.v1.7.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := evSchema.Validate(ev); err != nil {
		t.Fatalf("filing outcome breaks the event contract: %v", err)
	}
	if ev["outcome"] != "committed" || !strings.HasPrefix(ev["receipt"].(string), "WEB-20270316-") || ev["filing"] != "Guardianship of Test respondent.name" {
		t.Fatalf("filing: %v", ev)
	}
	daniel.wait("queue changed", changedHas("/api/v1/queues/intake/tasks"))
	if got := intakeCount(daniel); got != before+1 {
		t.Fatalf("intake count %v, want %v", got, before+1)
	}
	var tasks []map[string]any
	daniel.do("GET", "/queues/intake/tasks", nil, &tasks)
	if tasks[0]["id"] != "w-1" || tasks[0]["issueState"] == "ready" || tasks[0]["caseNumber"] != "No case number yet" {
		t.Fatalf("new filing is not first in the queue: %v", tasks[0])
	}

	// The other examiner sees the public forms in the packet only.
	var public struct {
		Items               []filingItem
		Summary, IssueState string
	}
	daniel.do("GET", "/tasks/w-1", nil, &public)
	if len(public.Items) != 2 || strings.Contains(public.Summary, "3 forms") || public.IssueState == "ready" {
		t.Fatalf("mixed packet disclosure: %+v", public)
	}
	if code, _, _ := daniel.get("/filings/f1/items/3"); code != 404 {
		t.Fatalf("restricted form: HTTP %d", code)
	}
	daniel.command("filing.issue", "private-issue", map[string]string{"list": "w-1"}, nil)
	if ev := daniel.wait("restricted issue", daniel.outcomeOf("private-issue")); ev["outcome"] != "rejected" {
		t.Fatal(ev)
	}

	var detail struct {
		Receipt, Filer string
		Items          []filingItem
	}
	rosa.do("GET", "/tasks/w-1", nil, &detail)
	if detail.Filer != "Test filer.name" || len(detail.Items) != 3 {
		t.Fatalf("detail %+v", detail)
	}
	code, svg, hdr := rosa.get(strings.TrimPrefix(detail.Items[0].Document, "/api/v1"))
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "image/svg+xml") || !strings.Contains(hdr.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("document: HTTP %d %v", code, hdr)
	}
	if !strings.Contains(svg, "Petition for Appointment") || !strings.Contains(svg, "Test respondent.name") {
		t.Fatal("filed petition does not show the filer's answers")
	}
	if code, _, _ := rosa.get("/filings/f1/items/9"); code != 404 {
		t.Fatalf("missing item: HTTP %d", code)
	}
	if code, _, _ := rosa.get("/filings/nope/items/1"); code != 404 {
		t.Fatalf("missing filing: HTTP %d", code)
	}

	// The clerk issues the court's documents: the citation, the order, and the
	// fee waiver order (the filer included the fee waiver request).
	daniel.subscribe("queues/reading", "task/w-1")
	rosa.command("filing.issue", "fi-1", map[string]string{"view": "queues", "list": "w-1"}, nil)
	if ev := rosa.wait("issue outcome", rosa.outcomeOf("fi-1")); ev["outcome"] != "committed" {
		t.Fatalf("issue: %v", ev)
	}
	daniel.wait("task changed", recordChangedHas("task/w-1"))
	rosa.do("GET", "/tasks/w-1", nil, &detail)
	if len(detail.Items) != 6 {
		t.Fatalf("want 3 filed and 3 issued items, got %+v", detail.Items)
	}
	titles := []string{detail.Items[3].Title, detail.Items[4].Title, detail.Items[5].Title}
	for i, want := range []string{"GC-CITATION", "GC-ORDER", "FW-ORDER"} {
		if !strings.Contains(titles[i], want) {
			t.Errorf("issued item %d is %q, want %s", i+4, titles[i], want)
		}
	}
	_, citation, _ := rosa.get(strings.TrimPrefix(detail.Items[3].Document, "/api/v1"))
	for _, want := range []string{"GC-2027-900001", "Department 12", "Rosa Okafor", "April 6, 2027"} {
		if !strings.Contains(citation, want) {
			t.Errorf("issued citation is missing %q", want)
		}
	}
	_, order, _ := rosa.get(strings.TrimPrefix(detail.Items[4].Document, "/api/v1"))
	if !strings.Contains(order, "Order Appointing Guardian or Conservator") || !strings.Contains(order, judgeName) {
		t.Error("issued order is missing its title or judge")
	}
	rosa.do("GET", "/queues/intake/tasks", nil, &tasks)
	if tasks[0]["caseNumber"] != "GC-2027-900001" || tasks[0]["issueState"] != "issued" {
		t.Fatalf("queue row after issue: %v", tasks[0])
	}
	daniel.do("GET", "/tasks/w-1", nil, &public)
	if len(public.Items) != 4 {
		t.Fatalf("issued public items: %+v", public.Items)
	}
	if code, _, _ := daniel.get("/filings/f1/items/6"); code != 404 {
		t.Fatalf("restricted issued order: HTTP %d", code)
	}
	// Issuing twice is rejected; issuing for a preview task is rejected.
	rosa.command("filing.issue", "fi-2", map[string]string{"view": "queues", "list": "w-1"}, nil)
	if ev := rosa.wait("reissue", rosa.outcomeOf("fi-2")); ev["outcome"] != "rejected" {
		t.Fatalf("second issue: %v", ev)
	}
	rosa.command("filing.issue", "fi-3", map[string]string{"view": "queues", "list": "t-101"}, nil)
	if ev := rosa.wait("preview issue", rosa.outcomeOf("fi-3")); ev["outcome"] != "rejected" {
		t.Fatalf("issue for preview task: %v", ev)
	}
	// Notes and flags work on filed tasks too.
	rosa.command("note.add", "fn-1", map[string]string{"view": "queues", "list": "w-1"}, map[string]any{"table": "task", "text": "Checked the citation."})
	if ev := rosa.wait("note", rosa.outcomeOf("fn-1")); ev["outcome"] != "committed" {
		t.Fatalf("note on filing: %v", ev)
	}
}

func TestFilingRejectsAndDeduplicates(t *testing.T) {
	h := newHarness(t)
	rosa := h.as(rosaID)
	bad := packetInput(t, "CV-COMPLAINT-PACKET", false)
	delete(bad["forms"].([]any)[1].(map[string]any)["values"].(map[string]any), "plaintiff_name")
	rosa.command("filing.submit", "fr-1", nil, bad)
	if ev := rosa.wait("rejection", rosa.outcomeOf("fr-1")); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "required") {
		t.Fatalf("missing required answer: %v", ev)
	}
	rosa.command("filing.submit", "fr-2", nil, map[string]any{"packet": "CV-COMPLAINT-PACKET", "surprise": true})
	if ev := rosa.wait("format", rosa.outcomeOf("fr-2")); ev["outcome"] != "rejected" {
		t.Fatalf("unknown input key: %v", ev)
	}

	good := packetInput(t, "CV-COMPLAINT-PACKET", false)
	rosa.command("filing.submit", "fr-3", nil, good)
	first := rosa.wait("filing", rosa.outcomeOf("fr-3"))
	// A retry with the same request ID returns the same outcome and files nothing new.
	rosa.command("filing.submit", "fr-3", nil, good)
	var tasks []map[string]any
	rosa.do("GET", "/queues/intake/tasks", nil, &tasks)
	n := 0
	for _, task := range tasks {
		if strings.HasPrefix(task["id"].(string), "w-") {
			n++
		}
	}
	if first["outcome"] != "committed" || n != 1 {
		t.Fatalf("retry filed again: %d filings, first %v", n, first)
	}
	// Reusing the request ID with other content is a conflict.
	rosa.command("filing.submit", "fr-3", nil, bad)
	var res commandResult
	if rosa.do("GET", "/commands/"+rosa.accepted["fr-3"], nil, &res); res.Outcome != "conflict" {
		t.Fatalf("reused request ID with new content: %+v", res)
	}

	// Filings may exceed the usual command size, other commands may not.
	big := strings.Repeat("x", 70<<10)
	if code := rosa.do("POST", "/commands", map[string]any{"type": "note.add", "requestId": "fr-4", "input": map[string]any{"text": big}}, nil); code != 413 {
		t.Fatalf("large note: HTTP %d", code)
	}
	if code := rosa.do("POST", "/commands", map[string]any{"type": "filing.submit", "requestId": "fr-5", "input": map[string]any{"packet": big}}, nil); code != 202 {
		t.Fatalf("large filing: HTTP %d", code)
	}
}

func TestWaiverUsesExistingCaseAndRestrictsDisclosure(t *testing.T) {
	h := newHarness(t)
	rosa, daniel := h.as(rosaID), h.as(danielID)
	before := intakeCount(daniel)
	var number string
	for _, c := range testData.Cases {
		if c.Confidential {
			number = c.Number
			break
		}
	}
	if number == "" {
		t.Fatal("fixture needs a confidential case")
	}
	packet := packetInput(t, "FW-WAIVER-PACKET", false)
	values := packet["forms"].([]any)[0].(map[string]any)["values"].(map[string]any)
	for _, tc := range []struct {
		name, number string
		who          *session
	}{
		{"missing", "", rosa}, {"unknown", "NO-SUCH-CASE", rosa}, {"outside-assignment", number, daniel},
	} {
		values["case_number"] = tc.number
		tc.who.command("filing.submit", tc.name, nil, packet)
		if ev := tc.who.wait(tc.name, tc.who.outcomeOf(tc.name)); ev["outcome"] != "rejected" {
			t.Fatal(ev)
		}
	}
	values["case_number"] = number
	rosa.command("filing.submit", "existing", nil, packet)
	if ev := rosa.wait("submit", rosa.outcomeOf("existing")); ev["outcome"] != "committed" {
		t.Fatal(ev)
	}
	rosa.command("filing.issue", "issue", map[string]string{"list": "w-1"}, nil)
	if ev := rosa.wait("issue", rosa.outcomeOf("issue")); ev["outcome"] != "committed" {
		t.Fatal(ev)
	}
	var task struct {
		CaseNumber   string
		Confidential bool
		Items        []filingItem
	}
	rosa.do("GET", "/tasks/w-1", nil, &task)
	if !task.Confidential || task.CaseNumber != number || len(task.Items) != 2 {
		t.Fatalf("waiver detail %+v", task)
	}
	guest := &session{h: h, client: http.DefaultClient}
	for _, item := range task.Items {
		path := strings.TrimPrefix(item.Document, "/api/v1")
		if code, svg, _ := rosa.get(path); !item.Confidential || code != 200 || !strings.Contains(svg, number) {
			t.Fatalf("incorrect waiver document %s", path)
		}
		for _, other := range []*session{daniel, guest} {
			if code, _, _ := other.get(path); code != 404 {
				t.Fatalf("restricted document returned HTTP %d", code)
			}
		}
	}
	if got := intakeCount(daniel); got != before {
		t.Fatalf("restricted filing changed intake count %v to %v", before, got)
	}
	for _, path := range []string{"/queues/intake/tasks", "/conversations/notes", "/dashboard/flags"} {
		if code, body, _ := daniel.get(path); code != 200 || strings.Contains(body, "w-1\"") || strings.Contains(body, number) {
			t.Fatalf("restricted metadata on %s", path)
		}
	}
	if code, _, _ := daniel.get("/tasks/w-1"); code != 404 {
		t.Fatalf("restricted task: HTTP %d", code)
	}
	daniel.command("note.add", "hidden-note", map[string]string{"list": "w-1"}, map[string]any{"table": "task", "text": "Fictional note"})
	if ev := daniel.wait("hidden note", daniel.outcomeOf("hidden-note")); ev["outcome"] != "rejected" {
		t.Fatal(ev)
	}
}

func TestRejectedIssueLeavesFilingAndNumberSeriesIntact(t *testing.T) {
	h := newHarness(t, func(lib *forms.Library) {
		fd, _ := lib.Forms["FW-ORDER"].Field("decision")
		fd.Required = true
	})
	rosa := h.as(rosaID)
	for _, tc := range []struct {
		id, task, want string
		waiver         bool
	}{
		{"with-waiver", "w-1", "rejected", true}, {"without-waiver", "w-2", "committed", false},
	} {
		rosa.command("filing.submit", tc.id, nil, packetInput(t, "GC-PETITION-PACKET", tc.waiver))
		if ev := rosa.wait("submit", rosa.outcomeOf(tc.id)); ev["outcome"] != "committed" {
			t.Fatal(ev)
		}
		_, before, _ := rosa.get("/tasks/" + tc.task)
		id := "issue-" + tc.id
		rosa.command("filing.issue", id, map[string]string{"list": tc.task}, nil)
		if ev := rosa.wait("issue", rosa.outcomeOf(id)); ev["outcome"] != tc.want {
			t.Fatal(ev)
		}
		_, after, _ := rosa.get("/tasks/" + tc.task)
		if tc.waiver && before != after {
			t.Fatal("rejected issue changed the task")
		}
		if !tc.waiver && !strings.Contains(after, "GC-2027-900001") {
			t.Fatal("failed issue consumed a number")
		}
	}
	// A second filing can refer to the case that was just numbered in this session.
	sub := packetInput(t, "FW-WAIVER-PACKET", false)
	sub["forms"].([]any)[0].(map[string]any)["values"].(map[string]any)["case_number"] = "GC-2027-900001"
	rosa.command("filing.submit", "follow-up", nil, sub)
	if ev := rosa.wait("follow-up", rosa.outcomeOf("follow-up")); ev["outcome"] != "committed" {
		t.Fatal(ev)
	}
}

// Filing a packet is not authority to issue the court's restricted orders on
// it: the filer sees their own filing but cannot issue its fee waiver order.
func TestFilerCannotIssueRestrictedOrders(t *testing.T) {
	h := newHarness(t)
	daniel := h.as(danielID)
	daniel.command("filing.submit", "own-1", nil, packetInput(t, "GC-PETITION-PACKET", true))
	if ev := daniel.wait("filing", daniel.outcomeOf("own-1")); ev["outcome"] != "committed" {
		t.Fatalf("filing: %v", ev)
	}
	var own struct {
		Items      []filingItem
		IssueState string
	}
	daniel.do("GET", "/tasks/w-1", nil, &own)
	if len(own.Items) != 3 || own.IssueState == "ready" {
		t.Fatalf("filer's view of their own filing: %+v", own)
	}
	daniel.command("filing.issue", "own-issue", map[string]string{"list": "w-1"}, nil)
	if ev := daniel.wait("filer issue", daniel.outcomeOf("own-issue")); ev["outcome"] != "rejected" {
		t.Fatalf("the filer issued restricted orders: %v", ev)
	}
	rosa := h.as(rosaID)
	rosa.command("filing.issue", "staff-issue", map[string]string{"list": "w-1"}, nil)
	if ev := rosa.wait("staff issue", rosa.outcomeOf("staff-issue")); ev["outcome"] != "committed" {
		t.Fatalf("assigned staff could not issue: %v", ev)
	}
}
