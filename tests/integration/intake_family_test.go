package integration

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openxcms/internal/engine"
	"openxcms/internal/forms"
)

// The whole filing intake family on the write path (roadmap step 4, ADR
// 0025): the clerk issues a petition's documents, which name the case
// number its case will have; accepting it opens that case; after the
// appointment, the conservator files an account into the open case; an
// examiner questions it, then recommends approval; only then may the clerk
// accept it, which records it in the case through the case type's event.
func TestFilingIntakeFamily(t *testing.T) {
	wp := newWritePath(t)
	wp.courtSetup(t)
	var clock atomic.Value
	setClock := func(s string) { clock.Store(pacific(s)) }
	setClock("2027-02-01 09:00")
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	wp.apiNow = wp.proc.Now
	base := startAPI(t, wp)
	filer := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	examiner := wp.client(t, base, configManager) // Daniel Whitfield: examiner, and configuration manager here

	run := func(c *apiClient, cmd map[string]any) map[string]any {
		t.Helper()
		code, id := c.command(cmd)
		if code != 202 {
			t.Fatalf("%v: %d", cmd["type"], code)
		}
		return c.outcome(id)
	}
	on := func(typ, req, task string, input map[string]any) map[string]any {
		cmd := map[string]any{"type": typ, "requestId": req, "target": map[string]string{"list": task}}
		if input != nil {
			cmd["input"] = input
		}
		return cmd
	}
	d, _ := engine.Load("../../definitions/examples/conservatorship-estate.v3.yaml")
	def, _ := json.Marshal(d)
	if ev := run(examiner, map[string]any{"type": "caseType.publish", "requestId": "pub", "target": map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"},
		"input": map[string]any{"definition": json.RawMessage(def)}}); ev["outcome"] != "committed" {
		t.Fatalf("publish %v", ev)
	}

	// The petition: issue its documents, then accept it.
	ev := run(filer, map[string]any{"type": "filing.submit", "requestId": "pet", "input": wp.packet(t, "GC-PETITION-PACKET")})
	petition := "filing-" + ev["filingId"].(string)
	if ev := run(clerk, on("filing.issue", "iss", petition, nil)); ev["outcome"] != "committed" {
		t.Fatalf("issue %v", ev)
	}
	ev = run(clerk, on("filing.issue", "iss2", petition, nil))
	if ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "already issued") {
		t.Errorf("second issue: %v", ev)
	}
	var detail map[string]any
	lsnOf := func(ev map[string]any) string { s, _ := ev["lsn"].(string); return s }
	clerk.do("GET", "/tasks/"+petition+"?lsn="+wp.lastLSN(t), "", nil, &detail)
	if detail["caseNumber"] != "GC-CONS-ESTATE-2027-000001" || detail["issueState"] != "issued" || detail["statusLabel"] != "Awaiting review · documents issued" {
		t.Errorf("after issue: %v %v %v", detail["caseNumber"], detail["issueState"], detail["statusLabel"])
	}
	issued := 0
	for _, it := range detail["items"].([]any) {
		m := it.(map[string]any)
		if m["kind"] == "issued" {
			issued++
		}
	}
	if issued < 2 {
		t.Errorf("%d issued documents", issued)
	}
	// The citation names the case number and a hearing three weeks out on a court day.
	var citation []byte
	for _, it := range detail["items"].([]any) {
		m := it.(map[string]any)
		if strings.Contains(m["title"].(string), "itation") {
			citation = wp.get(t, rosaU, m["file"].(string))
		}
	}
	if doc, err := forms.ReadCompleted(citation); err != nil || doc.Values["case_number"].Text != "GC-CONS-ESTATE-2027-000001" {
		t.Errorf("citation: %v %v", err, doc.Values["case_number"])
	} else if !strings.Contains(string(citation), "2027-02-22") {
		t.Errorf("citation hearing date: %s", citation)
	}
	ev = run(clerk, on("filing.accept", "acc", petition, nil))
	if ev["outcome"] != "committed" || ev["caseNumber"] != "GC-CONS-ESTATE-2027-000001" {
		t.Fatalf("accept %v", ev)
	}
	caseID := ev["caseId"].(string)

	// Docketing and the first hearing, on the case or from the filing's task.
	if ev := run(clerk, on("docket.addEntry", "dk0", caseID, map[string]any{"text": "  "})); ev["outcome"] != "rejected" {
		t.Errorf("empty entry: %v", ev)
	}
	if ev := run(filer, on("docket.addEntry", "dk-filer", caseID, map[string]any{"text": "Fictional."})); ev["outcome"] != "rejected" {
		t.Errorf("a filer docketed: %v", ev)
	}
	if ev := run(clerk, on("docket.addEntry", "dk", caseID, map[string]any{"text": "Fictional: proof of service filed."})); ev["outcome"] != "committed" || ev["revision"] != float64(2) {
		t.Errorf("docket: %v", ev)
	}
	ev = run(clerk, on("hearing.set", "hs", petition, nil))
	if ev["outcome"] != "committed" {
		t.Fatalf("hearing: %v", ev)
	}
	if again := run(clerk, on("hearing.set", "hs2", caseID, nil)); again["outcome"] != "rejected" || !strings.Contains(again["reason"].(string), "February 22, 2027") {
		t.Errorf("second hearing: %v", again)
	}
	var cs map[string]any
	if code := clerk.do("GET", "/cases/"+caseID+"?lsn="+lsnOf(ev), "", nil, &cs); code != 200 {
		t.Fatalf("case read %d", code)
	}
	hs := cs["hearings"].([]any)
	if cs["caseNumber"] != "GC-CONS-ESTATE-2027-000001" || cs["stateLabel"] != "Pending" || len(cs["parties"].([]any)) != 3 || len(hs) != 1 ||
		len(cs["docket"].([]any)) != 2 || cs["caseType"] != "Conservatorship of the estate" {
		t.Errorf("case %v", cs)
	}
	h := hs[0].(map[string]any)
	start, _ := time.Parse(time.RFC3339, h["start"].(string))
	if !start.Equal(pacific("2027-02-22 09:00")) || h["hearingType"] != "Hearing on the petition" || h["statusLabel"] != "Scheduled" || h["officer"] != "Celia Moreno" {
		t.Errorf("hearing %v", h)
	}
	var hd map[string]any
	if code := clerk.do("GET", "/hearings/"+h["id"].(string), "", nil, &hd); code != 200 || hd["caseNumber"] != "GC-CONS-ESTATE-2027-000001" {
		t.Errorf("hearing detail %d %v", code, hd)
	}
	var recent []map[string]any
	clerk.do("GET", "/case-lists/recent/cases", "", nil, &recent)
	if len(recent) == 0 || recent[0]["id"] != caseID {
		t.Errorf("recent cases %v", recent)
	}
	if code := clerk.do("GET", "/cases/"+caseID, "", nil, nil); code != 200 {
		t.Errorf("clerk read: %d", code)
	}

	// The appointment.
	setClock("2027-03-15 14:30")
	ev = run(clerk, map[string]any{"type": "case.event", "requestId": "appoint", "target": map[string]string{"caseId": caseID},
		"input": map[string]any{"event": "enter_appointment_order", "expectedRevision": 3, "input": map[string]any{
			"order": map[string]any{"signed": true, "entryDate": "2027-03-15"}, "appointees": []any{"appointee"}, "powers": []any{"manage_bank_accounts"}}}})
	if ev["outcome"] != "committed" || ev["revision"] != float64(4) {
		t.Fatalf("appoint %v", ev)
	}

	// The account, filed into the open case by its number.
	setClock("2027-11-01 10:00")
	account := wp.packet(t, "GC-ACCOUNT-PACKET")
	for i := range account.Forms {
		account.Forms[i].Values["case_number"] = forms.Value{Text: "gc-cons-estate-2027-000001"}
		account.Forms[i].Values["period_start"] = forms.Value{Text: "2027-03-15"}
		account.Forms[i].Values["period_end"] = forms.Value{Text: "2027-10-31"}
		for k, v := range map[string]string{"beginning_balance": "10000", "receipts": "100", "disbursements": "300", "ending_balance": "9800", "assets": "Savings"} {
			account.Forms[i].Values[k] = forms.Value{Text: v}
		}
	}
	bad := wp.packet(t, "GC-ACCOUNT-PACKET")
	for i := range bad.Forms {
		bad.Forms[i].Values["case_number"] = forms.Value{Text: "GC-CONS-ESTATE-2027-999999"}
	}
	if ev := run(filer, map[string]any{"type": "filing.submit", "requestId": "acct-bad", "input": bad}); ev["outcome"] != "rejected" {
		t.Errorf("account for no case: %v", ev)
	}
	ev = run(filer, map[string]any{"type": "filing.submit", "requestId": "acct", "input": account})
	stage := func(want string) {
		t.Helper()
		wp.waitReplica(t, "")
		r := readReport(t, clerk, "filingReviews")
		if r.Total != 1 || r.Rows[0]["stage"] != want || r.Rows[0]["received"] != "2027-11-01" || r.Rows[0]["findings"] != nil {
			t.Fatalf("review %s %+v", want, r)
		}
	}
	stage("pending")
	checkMonitoring := func(filed bool) {
		t.Helper()
		r := readReport(t, clerk, "nodsCases")
		if r.Total != 1 {
			t.Fatalf("case register %+v", r)
		}
		facts := map[string]any{}
		for _, observation := range r.Rows[0]["monitoring"].([]any) {
			for k, v := range observation.(map[string]any) {
				facts[k] = v
			}
		}
		if facts["15.9"] != "2028-03-15" || (facts["15.11"] == "2027-11-01") != filed || !filed && facts["15.11"] != nil {
			t.Fatalf("filed %t, observations %+v", filed, facts)
		}
	}
	checkMonitoring(false)
	if ev["outcome"] != "committed" {
		t.Fatalf("account %v", ev)
	}
	acct := "filing-" + ev["filingId"].(string)
	// The figures show the examiner a concern, cleared with a reason that
	// everyone who may see the filing can read.
	concerns := func(c *apiClient, key string) map[string]string {
		t.Helper()
		var d map[string]any
		c.do("GET", "/tasks/"+acct, "", nil, &d)
		out := map[string]string{}
		list, _ := d[key].([]any)
		for _, x := range list {
			m := x.(map[string]any)
			out[m["code"].(string)], _ = m["reason"].(string)
		}
		return out
	}
	if got := concerns(examiner, "concerns"); len(got) != 1 {
		t.Fatalf("concerns %v", got)
	} else if _, ok := got["paid_over_received"]; !ok {
		t.Fatalf("concerns %v", got)
	}
	if ev := run(examiner, on("concern.clear", "cc0", acct, map[string]any{"concern": "paid_over_received"})); ev["outcome"] != "rejected" {
		t.Errorf("cleared without a reason: %v", ev)
	}
	if ev := run(filer, on("concern.clear", "cc-filer", acct, map[string]any{"concern": "paid_over_received", "reason": "Fictional."})); ev["outcome"] != "rejected" {
		t.Errorf("the filer cleared a concern: %v", ev)
	}
	if ev := run(examiner, on("concern.clear", "cc1", acct, map[string]any{"concern": "paid_over_received", "reason": "Fictional: planned roof repair."})); ev["outcome"] != "committed" {
		t.Fatalf("clear: %v", ev)
	}
	if got := concerns(clerk, "clearedConcerns"); got["paid_over_received"] != "Fictional: planned roof repair." || len(concerns(clerk, "concerns")) != 0 {
		t.Errorf("cleared %v", got)
	}
	if ev := run(clerk, on("filing.accept", "acct-a0", acct, nil)); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "examiner") {
		t.Errorf("accept before review: %v", ev)
	}
	if ev := run(clerk, on("review.recommend", "rv-clerk", acct, map[string]any{"text": "Fine."})); ev["outcome"] != "rejected" {
		t.Errorf("clerk review: %v", ev)
	}
	if ev := run(examiner, on("review.question", "rv-q", acct, map[string]any{"text": "Fictional: attach the bank statements."})); ev["outcome"] != "committed" {
		t.Errorf("question: %v", ev)
	}
	stage("questioned")
	ev = run(examiner, on("review.recommend", "rv-r", acct, map[string]any{"text": "Fictional: balances agree with the statements."}))
	stage("recommended")
	if ev["outcome"] != "committed" {
		t.Fatalf("recommend: %v", ev)
	}
	clerk.do("GET", "/tasks/"+acct+"?lsn="+lsnOf(ev), "", nil, &detail)
	if !strings.HasPrefix(detail["reviewLabel"].(string), "Approval recommended by Daniel") || detail["caseNumber"] != "GC-CONS-ESTATE-2027-000001" {
		t.Errorf("review label %v, case %v", detail["reviewLabel"], detail["caseNumber"])
	}
	ev = run(clerk, on("filing.accept", "acct-a", acct, nil))
	if ev["outcome"] != "committed" || ev["caseId"] != caseID || ev["revision"] != float64(5) {
		t.Fatalf("accept account: %v", ev)
	}
	if err := wp.replica.WaitFor(wp.ctx, lsnOf(ev), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if r := readReport(t, clerk, "filingReviews"); r.Total != 0 {
		t.Fatalf("accepted account still in review %+v", r)
	}
	checkMonitoring(true)
	for q, want := range map[string]int{
		`SELECT count(*) FROM docket_entry WHERE case_id = $1 AND text = 'Accounting filed.'`:                                            1,
		`SELECT count(*) FROM task WHERE case_id = $1 AND queue = 'probate_examiner' AND status = 'open'`:                                1,
		`SELECT count(*) FROM filing WHERE case_id = $1 AND status = 'accepted'`:                                                         2,
		`SELECT count(*) FROM outbox WHERE topic = 'user.notice' AND payload->>'text' LIKE '%bank statements%' AND $1::text IS NOT NULL`: 1,
	} {
		if n := wp.count(t, wp.replica.Pool, q, caseID); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
}

// get downloads an API path as a user.
func (wp *writePath) get(t *testing.T, user, path string) []byte {
	t.Helper()
	var out []byte
	c := &apiClient{t: t, base: wp.apiBase, user: user}
	code := c.raw("GET", strings.TrimPrefix(path, "/api/v1"), &out)
	if code != 200 {
		t.Fatalf("GET %s: %d", path, code)
	}
	return out
}

// lastLSN is the primary's current WAL position, for reading after it.
func (wp *writePath) lastLSN(t *testing.T) string {
	t.Helper()
	var lsn string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT pg_current_wal_lsn()::text`).Scan(&lsn); err != nil {
		t.Fatal(err)
	}
	return lsn
}
