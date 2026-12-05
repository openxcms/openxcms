package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/casework"
	"openxcms/internal/engine"
)

// Filing intake and acceptance on the write path (roadmap step 4): the
// clerk accepts a filed guardianship packet; the packet's opens mapping
// runs the published case type's opening event; the case, its participants
// and docket, and the filing's acceptance commit together.
func TestAcceptOpensTheCase(t *testing.T) {
	wp := newWritePath(t)
	wp.courtSetup(t)
	wp.proc.Now = func() time.Time { return pacific("2027-02-01 09:00") }
	base := startAPI(t, wp)
	filer := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	manager := wp.client(t, base, configManager)

	submit := func(req string) (string, string) {
		code, id := filer.command(map[string]any{"type": "filing.submit", "requestId": req, "input": wp.packet(t, "GC-PETITION-PACKET")})
		ev := filer.outcome(id)
		if code != 202 || ev["outcome"] != "committed" {
			t.Fatalf("submit: %d %v", code, ev)
		}
		return ev["filingId"].(string), ev["receipt"].(string)
	}
	accept := func(c *apiClient, req, filingID string) map[string]any {
		_, id := c.command(map[string]any{"type": "filing.accept", "requestId": req, "target": map[string]string{"list": "filing-" + filingID}})
		return c.outcome(id)
	}
	filingID, _ := submit("acc-1")

	// Before the court publishes the case type, acceptance is refused and changes nothing.
	if ev := accept(clerk, "acc-a0", filingID); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "no version of GC-CONS-ESTATE") {
		t.Fatalf("unpublished: %v", ev)
	}
	d, _ := engine.Load("../../definitions/examples/conservatorship-estate.v3.yaml")
	def, _ := json.Marshal(d)
	_, id := manager.command(map[string]any{"type": "caseType.publish", "requestId": "pub-1",
		"target": map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}, "input": map[string]any{"definition": json.RawMessage(def)}})
	if ev := manager.outcome(id); ev["outcome"] != "committed" {
		t.Fatalf("publish: %v", ev)
	}
	// The examiner's workspace role is not the case type's clerk.
	if ev := accept(manager, "acc-e", filingID); ev["outcome"] != "rejected" {
		t.Errorf("examiner accepted: %v", ev)
	}
	ev := accept(clerk, "acc-a1", filingID)
	if ev["outcome"] != "committed" || ev["caseNumber"] != "GC-CONS-ESTATE-2027-000001" || ev["caseId"] != casework.CaseIDFor(uuid.MustParse(filingID)).String() {
		t.Fatalf("accept: %v", ev)
	}
	if again := accept(clerk, "acc-a2", filingID); again["outcome"] != "rejected" || !strings.Contains(again["reason"].(string), "already accepted") {
		t.Errorf("second accept: %v", again)
	}

	if err := wp.replica.WaitFor(wp.ctx, ev["lsn"].(string), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	caseID := ev["caseId"].(string)
	r := wp.replica.Pool
	for q, want := range map[string]int{
		`SELECT count(*) FROM court_case WHERE case_id = $1 AND state = 'pending' AND filing_id IS NOT NULL`:                                          1,
		`SELECT count(*) FROM case_participation WHERE case_id = $1`:                                                                                  3,
		`SELECT count(*) FROM docket_entry_document de JOIN filing_document fd USING (document_version_id) WHERE de.case_id = $1 AND fd.position = 1`: 1,
		`SELECT count(*) FROM task WHERE case_id = $1 AND status = 'open'`:                                                                            1,
		`SELECT count(*) FROM court_case WHERE case_id = $1 AND fields->'estate_value_estimate'->>'minor' = '8500000'`:                                1,
		`SELECT count(*) FROM case_caption_current WHERE case_id = $1 AND caption LIKE 'Guardianship of %'`:                                           1,
		`SELECT count(*) FROM party_name pn JOIN case_participation cp USING (party_id) WHERE cp.case_id = $1 AND pn.full_name LIKE 'Test %'`:         3,
	} {
		if n := wp.count(t, r, q, caseID); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
	var detail map[string]any
	clerk.do("GET", "/tasks/filing-"+filingID+"?lsn="+ev["lsn"].(string), "", nil, &detail)
	if detail["statusLabel"] != "Accepted" {
		t.Errorf("task after accept: %v", detail["statusLabel"])
	}

	// A filing whose packet has no opens mapping is refused, not guessed at.
	code, id := filer.command(map[string]any{"type": "filing.submit", "requestId": "acc-civ", "input": wp.packet(t, "CV-COMPLAINT-PACKET")})
	if code == 202 {
		if ev := filer.outcome(id); ev["outcome"] == "committed" {
			if ev := accept(clerk, "acc-civ-a", ev["filingId"].(string)); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "not accepted on the write path yet") {
				t.Errorf("civil accept: %v", ev)
			}
		}
	}
}
