package integration

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/engine"
	"openxcms/internal/forms"
)

// Run the fictional examples using their actual packet mappings. The simulator
// alone cannot catch an answer lost between .form storage and acceptance.
func TestCivilAndCriminalExamples(t *testing.T) {
	wp := newWritePath(t)
	var clock atomic.Value
	setClock := func(s string) { clock.Store(pacific(s)) }
	setClock("2027-05-25 09:00")
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	base := startAPI(t, wp)
	manager := wp.client(t, base, configManager)
	filer := wp.client(t, base, celia)
	civil := wp.client(t, base, "b1e5c9a7-2d4f-4e8b-b3a6-5c9f1d7e3a77")    // Kenji
	criminal := wp.client(t, base, "6f2a8d4c-9b3e-4c7a-8d1f-3b6e0a5c2d88") // Valentina
	for _, file := range []string{"civil-general.v1", "criminal-felony.v1"} {
		d, err := engine.Load("../../definitions/examples/" + file + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		mustCommit(t, wp, manager, map[string]any{"type": "caseType.publish", "requestId": "pub-" + file,
			"target": map[string]string{"court": "EXAMPLE-PROBATE", "caseType": d.CaseType.Code}, "input": map[string]any{"definition": d}})
	}

	// A follow-up filing carries the case number assigned at opening.
	file := func(packet, number string, values map[string]forms.Value) map[string]string {
		t.Helper()
		sub := wp.packet(t, packet)
		if number != "" {
			sub.Forms[0].Values["case_number"] = forms.Value{Text: number}
		}
		for k, v := range values {
			sub.Forms[0].Values[k] = v
		}
		ev := mustCommit(t, wp, filer, map[string]any{"type": "filing.submit", "requestId": uuid.NewString(), "input": sub})
		return map[string]string{"list": "filing-" + ev["filingId"].(string)}
	}
	accept := func(clerk *apiClient, task map[string]string) map[string]any {
		t.Helper()
		return mustCommit(t, wp, clerk, map[string]any{"type": "filing.accept", "requestId": uuid.NewString(), "target": task})
	}
	refuse := func(c *apiClient, task map[string]string, why string) {
		t.Helper()
		ev := mustCommitRawOutcome(c, map[string]any{"type": "filing.accept", "requestId": uuid.NewString(), "target": task})
		if ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), why) {
			t.Fatalf("expected rejection containing %q, got %v", why, ev)
		}
	}
	checkCase := func(c *apiClient, id, state string, revision int, due string) string {
		t.Helper()
		var detail struct {
			State         string
			Revision      int
			Docket        []struct{ Text string }
			Parties       []struct{ Role string }
			OpenDeadlines []struct{ ID, Due string }
		}
		if status := c.do("GET", "/cases/"+id, "", nil, &detail); status != 200 || detail.State != state ||
			detail.Revision != revision || len(detail.Docket) != revision || len(detail.Parties) != 2 {
			t.Fatalf("want %s revision %d, got %d %+v", state, revision, status, detail)
		}
		if due == "" {
			if len(detail.OpenDeadlines) != 0 {
				t.Fatalf("unexpected open deadlines %+v", detail.OpenDeadlines)
			}
			return ""
		}
		if len(detail.OpenDeadlines) != 1 || detail.OpenDeadlines[0].Due != due {
			t.Fatalf("want deadline %s, got %+v", due, detail.OpenDeadlines)
		}
		return detail.OpenDeadlines[0].ID
	}

	task := file("CV-COMPLAINT-PACKET", "", nil)
	issued := mustCommit(t, wp, civil, map[string]any{"type": "filing.issue", "requestId": "issue-cv", "target": task})
	setClock("2027-05-27 09:00")
	cv := accept(civil, task)
	cvID, cvNumber := cv["caseId"].(string), cv["caseNumber"].(string)
	if cvNumber != "CV-GENERAL-2027-000001" || issued["caseNumber"] != cvNumber {
		t.Fatal("summons and case numbers differ", issued, cv)
	}
	if n := wp.count(t, wp.replica.Pool, `SELECT count(*) FROM docket_entry_document WHERE case_id = $1`, cvID); n != 4 {
		t.Fatalf("cover, complaint, summons and issued copy: got %d documents", n)
	}
	pi := accept(civil, file("CA-CV-PI-PACKET", "", nil))
	checkCase(civil, pi["caseId"].(string), "pending", 1, "")
	setClock("2027-06-08 09:00")
	service := map[string]forms.Value{
		"service_date":     {Text: "2027-06-04"},
		"documents_served": {List: []string{"complaint", "summons"}},
		"service_method":   {List: []string{"personal_service"}},
		"plaintiff":        {Text: "Test plaintiff_name"},
		"defendant":        {Text: "Test defendant_name"},
	}
	for _, in := range []map[string]any{
		{"event": "file_answer_before_proof", "expectedRevision": 1, "input": map[string]any{"filing": map[string]any{"items": []any{map[string]any{"lead": true, "review": "accepted"}}}}},
		{"event": "file_answer_before_proof", "expectedRevision": 1, "filingId": uuid.NewString()},
		{"event": "file_answer_before_proof", "expectedRevision": 1},
	} {
		ev := mustCommitRawOutcome(civil, map[string]any{"type": "case.event", "requestId": uuid.NewString(), "target": map[string]string{"caseId": cvID}, "input": in})
		if ev["outcome"] != "rejected" {
			t.Fatal(ev)
		}
	}
	service["service_date"] = forms.Value{Text: "2027-05-24"}
	refuse(civil, file("CA-CV-SERVICE-PACKET", cvNumber, service), "Date served")
	service["service_date"] = forms.Value{Text: "2027-06-04"}
	refuse(civil, file("CA-CV-SERVICE-PACKET", cvNumber, map[string]forms.Value{"service_date": {Text: "2027-06-04"}}), "personal service")
	accept(civil, file("CA-CV-SERVICE-PACKET", cvNumber, service))
	if wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command WHERE partition_key=$1 AND command_type='filing.accept'`, cvID) < 1 {
		t.Fatal("follow-up outside case partition")
	}
	checkCase(civil, cvID, "served", 2, "2027-07-06")
	setClock("2027-07-06 23:59")
	request := file("CA-CV-DEFAULT-PACKET", cvNumber, nil)
	refuse(civil, request, "response deadline")
	checkCase(civil, cvID, "served", 2, "2027-07-06")
	setClock("2027-07-07 08:00")
	accept(civil, request)
	checkCase(civil, cvID, "default_review", 3, "2027-07-06")
	accept(civil, file("CV-ANSWER-PACKET", cvNumber, nil))
	refuse(civil, file("CA-CV-DEFAULT-PACKET", cvNumber, nil), "not allowed")
	accept(civil, file("CA-CV-DISMISSAL-PACKET", cvNumber, nil))
	deadline := checkCase(civil, cvID, "answered", 5, "2027-07-06")
	mustCommit(t, wp, civil, map[string]any{"type": "deadline.satisfy", "requestId": "response-met",
		"target": map[string]string{"list": cvID}, "input": map[string]string{"deadline": deadline, "note": "Answer reviewed."}})
	if n := wp.count(t, wp.replica.Pool, `SELECT count(*) FROM deadline WHERE case_id = $1 AND status = 'satisfied'`, cvID); n != 1 {
		t.Fatal("the clerk could not close the response deadline")
	}

	task = file("CR-COMPLAINT-PACKET", "", nil)
	refuse(manager, task, "role")
	cr := accept(criminal, task)
	crID, crNumber := cr["caseId"].(string), cr["caseNumber"].(string)
	if crNumber != "CR-FELONY-2027-000001" {
		t.Fatal(cr)
	}
	plea := map[string]forms.Value{"count_number": {Text: "1"}, "plea": {List: []string{"no_contest"}}}
	refuse(criminal, file("CA-CR-PLEA-PACKET", cvNumber, plea), "does not match")
	for _, key := range []string{"defendant", "charge"} {
		plea[key] = forms.Value{Text: "Another value"}
		refuse(criminal, file("CA-CR-PLEA-PACKET", crNumber, plea), "does not match")
		delete(plea, key)
	}
	refuse(criminal, file("CA-CR-PLEA-PACKET", crNumber, nil), "count 1")
	checkCase(criminal, crID, "pending", 1, "")
	accept(criminal, file("CA-CR-PLEA-PACKET", crNumber, plea))
	checkCase(criminal, crID, "plea_review", 2, "")
	plea["plea"] = forms.Value{List: []string{"guilty"}}
	accept(criminal, file("CA-CR-PLEA-PACKET", crNumber, plea))
	checkCase(criminal, crID, "plea_review", 3, "")
	if n := wp.count(t, wp.replica.Pool, `SELECT count(DISTINCT document_version_id) FROM docket_entry_document WHERE case_id = $1 AND entry_number > 1`, crID); n != 2 {
		t.Fatalf("expected both plea forms to remain on the docket, got %d", n)
	}
	if n := wp.count(t, wp.replica.Pool, `SELECT count(*) FROM task WHERE case_id = $1 AND queue = 'plea_review' AND status = 'open'`, crID); n != 1 {
		t.Fatalf("want one plea review task, got %d", n)
	}

	// The practice lists must keep these two series separate.
	for list, want := range map[string]string{"cv": cvID, "cr": crID} {
		status, rows := body(civil, "/case-lists/"+list+"/cases")
		if status != 200 || strings.Contains(rows, cvID) != (want == cvID) || strings.Contains(rows, crID) != (want == crID) {
			t.Errorf("%s list %d %s", list, status, rows)
		}
	}

	// The summons needs no hearing or report date, even near the calendar boundary.
	setClock("2028-11-06 09:00")
	opening := file("CV-COMPLAINT-PACKET", "", nil)
	mustCommit(t, wp, civil, map[string]any{"type": "filing.issue", "requestId": "issue-early", "target": opening})
	setClock("2028-11-08 09:00")
	early := accept(civil, opening)
	id, num := early["caseId"].(string), early["caseNumber"].(string)
	if wp.count(t, wp.replica.Pool, `SELECT count(*) FROM filing WHERE case_id=$1 AND issued_at IS NOT NULL AND hearing_on IS NULL`, id) != 1 {
		t.Fatal("summons must not schedule a hearing")
	}
	accept(civil, file("CV-ANSWER-PACKET", num, nil))
	checkCase(civil, id, "answered_before_proof", 2, "")
	service["service_date"] = forms.Value{Text: "2028-11-06"}
	accept(civil, file("CA-CV-SERVICE-PACKET", num, service))
	checkCase(civil, id, "answered", 3, "")
	refuse(civil, file("CA-CV-SERVICE-PACKET", num, service), "not allowed")
	refuse(civil, file("CA-CV-DEFAULT-PACKET", num, nil), "not allowed")
	// An actual deadline beyond the published calendar still fails cleanly.
	setClock("2028-12-15 09:00")
	service["service_date"] = forms.Value{Text: "2028-12-15"}
	refuse(civil, file("CA-CV-SERVICE-PACKET", pi["caseNumber"].(string), service), "calendar")
	checkCase(civil, pi["caseId"].(string), "pending", 1, "")
}
