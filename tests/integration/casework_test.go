package integration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"openxcms/internal/access"
	"openxcms/internal/accounts"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"openxcms/internal/casework"
	"openxcms/internal/domain"
	"openxcms/internal/domain/civil"
	"openxcms/internal/domain/criminal"
	"openxcms/internal/domain/guardianship"
	"openxcms/internal/domain/standing"
	"openxcms/internal/engine"
	"openxcms/internal/forms"
	"openxcms/internal/intake"
	"openxcms/internal/ledger"
	"openxcms/internal/pdfa"
	"openxcms/internal/processor"
	"openxcms/internal/queue"
)

// handlers are every command the processor runs in production.
func handlers(lib *forms.Library) map[string]processor.Handler {
	hs := intake.Handlers(lib)
	for k, h := range casework.Handlers(casework.Config{UseCases: domain.UseCases(), Stores: []casework.RecordStore{guardianship.Store{}, civil.ServiceStore{}, civil.JudgmentStore{}, civil.WritStore{}, criminal.Store{}, criminal.ExcludedStore{}, standing.Store{}},
		Calendars: casework.CalendarDir("../../definitions/calendars"), Forms: lib, Court: "EXAMPLE-PROBATE", Fees: testFees, Fonts: testFonts}) {
		hs[k] = h
	}
	hs = access.Enforce(hs) // as cmd/processor
	for k, h := range accounts.Handlers() {
		hs[k] = h
	}
	return sweepCommands(hs)
}

// The fictional fee schedule, and the fonts of archival copies when the
// host has them (fonts-dejavu-core; tests that need them skip otherwise).
var (
	testFees     = mustFees()
	testFonts, _ = pdfa.LoadFonts(os.Getenv("OPENXCMS_FONT_DIR"))
)

func mustFees() *ledger.Schedule {
	s, err := ledger.LoadSchedule("../../definitions/fee-schedule.yaml")
	if err != nil {
		panic(err)
	}
	return s
}

const configManager = "c4e9d1f2-8a3b-4e6c-a1d5-6f2b9c0e7a22" // Daniel Whitfield, fictional

// courtSetup checks the fictional court and the configuration managers
// group the development seed adds (migrations/dev-seed/0006_court.sql).
func (wp *writePath) courtSetup(t *testing.T) {
	t.Helper()
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM court WHERE code = 'EXAMPLE-PROBATE' AND $1::text IS NOT NULL`, ""); n != 1 {
		t.Fatalf("the development seed has no EXAMPLE-PROBATE court")
	}
}

// document puts a fictional document on file, as filing intake would.
func (wp *writePath) document(t *testing.T, name string) string {
	t.Helper()
	b := []byte("%PDF-1.7\n% fictional " + name + "\n%%EOF\n")
	sum := sha256.Sum256(b)
	id := uuid.New()
	if _, err := wp.primary.Pool.Exec(wp.ctx, `INSERT INTO document_version (document_version_id, storage_ref, sha256, media_type, byte_size, file_name, command_id)
		VALUES ($1, $2, $3, 'application/pdf', $4, $5, $6)`, id, "sha256:"+hex.EncodeToString(sum[:]), sum[:], len(b), name+".pdf", uuid.New()); err != nil {
		t.Fatal(err)
	}
	return id.String()
}

// run enqueues a command, processes it at the given instant, and returns its status.
func (wp *writePath) run(t *testing.T, authority, typ, key string, target, input any, at time.Time) queue.Status {
	t.Helper()
	tb, _ := json.Marshal(target)
	ib, _ := json.Marshal(input)
	cmd, err := queue.Enqueue(wp.ctx, wp.queue, queue.Submission{Authority: authority, RequestID: uuid.NewString(), PartitionKey: key,
		Body: queue.Body{Type: typ, Target: tb, Input: ib}})
	if err != nil {
		t.Fatal(err)
	}
	wp.proc.Now = func() time.Time { return at }
	if _, err := wp.proc.RunOnce(wp.ctx); err != nil {
		t.Fatal(err)
	}
	return wp.status(t, cmd.ID)
}

func pacific(s string) time.Time {
	loc, _ := time.LoadLocation("America/Los_Angeles")
	t, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		panic(err)
	}
	return t
}

// The engine's decisions become the court record through the real write
// path: publish a case type version, open a case on a petition, appoint a
// conservator, substitute one while the accounting is overdue, and read it
// all back from the replica.
func TestCaseThroughTheWritePath(t *testing.T) {
	wp := newWritePath(t)
	ctx := wp.ctx
	wp.courtSetup(t)

	// Publish GC-CONS-ESTATE v4, here in effect from January. Only a
	// configuration manager may.
	d, err := engine.Load("../../definitions/examples/conservatorship-estate.v4.yaml")
	if err != nil {
		t.Fatal(err)
	}
	d.Version.Effective.From = "2027-01-01"
	def, _ := json.Marshal(d)
	pubTarget := map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}
	pub := map[string]any{"definition": json.RawMessage(def)}
	if s := wp.run(t, rosaU, "caseType.publish", "caseType:EXAMPLE-PROBATE:GC-CONS-ESTATE", pubTarget, pub, pacific("2026-12-01 09:00")); s.State != "rejected" {
		t.Fatalf("a clerk published: %+v", s)
	}
	if s := wp.run(t, configManager, "caseType.publish", "caseType:EXAMPLE-PROBATE:GC-CONS-ESTATE", pubTarget, pub, pacific("2026-12-01 09:00")); s.State != "committed" {
		t.Fatalf("publish: %+v", s)
	}
	// The same version again overlaps itself (validation check 6).
	if s := wp.run(t, configManager, "caseType.publish", "caseType:EXAMPLE-PROBATE:GC-CONS-ESTATE", pubTarget, pub, pacific("2026-12-01 09:05")); s.State != "rejected" || !strings.Contains(s.Reason, "already published") {
		t.Fatalf("republish: %+v", s)
	}

	// A generic command cannot attest to review, even for a document on file.
	fake := uuid.New()
	target := map[string]any{"caseId": fake, "court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}
	in := map[string]any{"event": "open_on_acceptance", "caption": "Test petition", "input": map[string]any{"filing": map[string]any{"items": []any{map[string]any{"lead": true, "review": "accepted", "document": wp.document(t, "petition")}}}}}
	if st := wp.run(t, rosaU, "case.open", fake.String(), target, in, pacific("2027-02-01 07:00")); st.State != "rejected" || !strings.Contains(st.Reason, "filing acceptance") {
		t.Fatal(st)
	}
	// Give this test petition a care plan reference to exercise disclosure.
	p, _ := wp.lib.Packet("GC-PETITION-PACKET")
	p.Opens.Fields = append(p.Opens.Fields, forms.OpensField{Field: "care_plan_document", Shared: "care.plan"})
	form := wp.lib.Forms["GC-PETITION"]
	form.Sections = append(form.Sections, forms.Section{Fields: []forms.Field{{ID: "care_plan", Label: "Care plan", Type: "text", Shared: "care.plan"}}})
	packet := wp.packet(t, p.Code)
	packet.Forms[0].Values["care_plan"] = forms.Value{Text: wp.document(t, "care-plan")}
	fid := uuid.New()
	caseID := casework.CaseIDFor(fid)
	filing := map[string]any{"filingId": fid}
	if st := wp.run(t, celia, "filing.submit", fid.String(), filing, packet, pacific("2027-02-01 08:00")); st.State != "committed" {
		t.Fatal(st)
	}
	if st := wp.run(t, rosaU, "filing.accept", caseID.String(), filing, nil, pacific("2027-02-01 08:30")); st.State != "rejected" || !strings.Contains(st.Reason, "command order") {
		t.Fatalf("misrouted acceptance: %+v", st)
	}
	open := wp.run(t, rosaU, "filing.accept", fid.String(), filing, nil, pacific("2027-02-01 09:00"))
	if open.State != "committed" {
		t.Fatalf("open: %+v", open)
	}
	var res casework.Result
	_ = json.Unmarshal(open.Result, &res)
	if res.CaseNumber != "GC-CONS-ESTATE-2027-000001" || res.State != "pending" || res.Revision != 1 || len(res.Docket) != 1 {
		t.Errorf("open result %+v", res)
	}

	event := func(who, ev string, rev int, input map[string]any, at string) queue.Status {
		return wp.run(t, who, "case.event", caseID.String(), map[string]any{"caseId": caseID},
			map[string]any{"event": ev, "expectedRevision": rev, "input": input}, pacific(at))
	}
	// The judge's workspace role does not reach the clerk's event; an
	// unsigned order fails the guard; a stale revision conflicts.
	order := wp.document(t, "appointment-order")
	appoint := map[string]any{"order": map[string]any{"signed": true, "entryDate": "2027-03-15", "document": order}, "appointees": []any{"appointee"}, "powers": []any{"manage_bank_accounts"}}
	if s := event(celia, "enter_appointment_order", 1, appoint, "2027-03-15 14:00"); s.State != "rejected" || !strings.Contains(s.Reason, "may not use") {
		t.Errorf("judge: %+v", s)
	}
	if s := event(rosaU, "enter_appointment_order", 1, map[string]any{"order": map[string]any{"signed": false, "entryDate": "2027-03-15"}, "appointees": []any{"appointee"}, "powers": []any{}}, "2027-03-15 14:10"); s.State != "rejected" || !strings.Contains(s.Reason, "conditions") {
		t.Errorf("unsigned: %+v", s)
	}
	if s := event(rosaU, "enter_appointment_order", 1, appoint, "2027-03-15 14:30"); s.State != "committed" {
		t.Fatalf("appoint: %+v", s)
	}
	if s := event(rosaU, "discharge", 1, map[string]any{"order": map[string]any{"signed": true}}, "2027-03-16 09:00"); s.State != "rejected" || !strings.Contains(s.Reason, "changed since") {
		t.Errorf("stale: %+v", s)
	}
	// A year and a month on, the accounting is overdue; substitute.
	sub := event(rosaU, "substitute_conservator", 2, map[string]any{
		"participants": []any{map[string]any{"id": "p4", "role": "proposed_conservator", "name": "Fictional Successor"}},
		"order":        map[string]any{"signed": true, "entryDate": "2028-04-20", "document": wp.document(t, "substitution-order")},
		"appointees":   []any{"p4"},
	}, "2028-04-20 10:00")
	if sub.State != "committed" {
		t.Fatalf("substitute: %+v", sub)
	}

	// Read it back from the replica, after the last commit.
	if err := wp.replica.WaitFor(ctx, sub.CommitLSN, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	r := wp.replica.Pool
	var state string
	var rev int
	if err := r.QueryRow(ctx, `SELECT state, revision FROM court_case WHERE case_id = $1`, caseID).Scan(&state, &rev); err != nil || state != "under_supervision" || rev != 3 {
		t.Errorf("case %s %d %v", state, rev, err)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM case_event WHERE case_id = $1`:                                                                              3,
		`SELECT count(*) FROM docket_entry WHERE case_id = $1`:                                                                            3,
		`SELECT count(*) FROM docket_entry_document WHERE case_id = $1`:                                                                   3,
		`SELECT count(*) FROM case_participation WHERE case_id = $1`:                                                                      4,
		`SELECT count(*) FROM task WHERE case_id = $1 AND status = 'open'`:                                                                1,
		`SELECT count(*) FROM disclosure_restriction WHERE case_id = $1 AND target = 'care_plan_document'`:                                1,
		`SELECT count(*) FROM deadline WHERE case_id = $1 AND due = '2028-03-15' AND status = 'open'`:                                     1,
		`SELECT count(*) FROM gc_appointment WHERE case_id = $1`:                                                                          2,
		`SELECT count(*) FROM gc_appointment WHERE case_id = $1 AND effective = '[2027-03-15,2028-04-20)'`:                                1,
		`SELECT count(*) FROM gc_appointment WHERE case_id = $1 AND effective @> '2028-05-01'::date AND fiduciaries = '{p4}'`:             1,
		`SELECT count(*) FROM case_caption_current WHERE case_id = $1`:                                                                    1,
		`SELECT count(*) FROM party_name pn JOIN case_participation cp USING (party_id) WHERE cp.case_id = $1 AND pn.name_type = 'legal'`: 4,
		`SELECT count(*) FROM outbox WHERE topic = 'case.notice' AND payload->>'caseId' = $1::text`:                                       2,
		`SELECT count(*) FROM audit_entry WHERE table_name = 'court_case' AND row_id = $1::text`:                                          3,
	} {
		if n := wp.count(t, r, q, caseID); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}
	// The deadline keeps how it was computed.
	var trace string
	if err := r.QueryRow(ctx, `SELECT trace::text FROM deadline WHERE case_id = $1`, caseID).Scan(&trace); err != nil || !strings.Contains(trace, "+12 months") {
		t.Errorf("trace %s %v", trace, err)
	}
	done := event(rosaU, "discharge", 3, map[string]any{"order": map[string]any{"signed": true, "entryDate": "2028-05-03", "document": wp.document(t, "discharge-order")}}, "2028-05-03 10:00")
	if done.State != "committed" {
		t.Fatal(done)
	}
	wp.waitReplica(t, done.CommitLSN)
	if n := wp.count(t, r, "SELECT count(*) FROM gc_appointment JOIN court_case USING(case_id) WHERE case_id=$1 AND state='closed' AND effective @> '2028-06-01'::date", caseID); n != 0 {
		t.Errorf("closed case, active appointments %d", n)
	}
	later := wp.run(t, rosaU, "docket.addEntry", caseID.String(), map[string]any{"caseId": caseID}, map[string]string{"text": "Fictional note"}, pacific("2028-06-02 10:00"))
	if later.State != "committed" {
		t.Fatal(later)
	}
	wp.waitReplica(t, later.CommitLSN)
	wp.apiNow = func() time.Time { return pacific("2028-06-03 10:00") }
	clerk := wp.client(t, startAPI(t, wp), rosaU)
	var report struct{ Rows []map[string]any }
	if s := clerk.do("GET", "/reports/timeToDisposition", "", nil, &report); s != 200 || len(report.Rows) != 1 {
		t.Fatalf("report status %d rows %d", s, len(report.Rows))
	}
	if date := report.Rows[0]["disposed"]; date != "2028-05-03" {
		t.Errorf("disposition changed to %v", date)
	}
}
