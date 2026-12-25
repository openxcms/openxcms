package integration

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"openxcms/internal/engine"
)

// An open-ended version stays in effect until its successor starts, and
// neither the version nor a case opened under it changes (ADR 0054).
func TestSuccessorVersion(t *testing.T) {
	wp := newWritePath(t)
	wp.courtSetup(t)
	target := map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}
	publish := func(version int, from, to, want string) {
		t.Helper()
		d, err := engine.Load("../../definitions/examples/conservatorship-estate.v4.yaml")
		if err != nil {
			t.Fatal(err)
		}
		d.Version.Number, d.Version.Effective.From, d.Version.Effective.To = version, from, to
		def, _ := json.Marshal(d)
		s := wp.run(t, configManager, "caseType.publish", "caseType:EXAMPLE-PROBATE:GC-CONS-ESTATE", target, map[string]any{"definition": json.RawMessage(def)}, pacific("2026-12-01 09:00"))
		if want == "" && s.State != "committed" || want != "" && (s.State != "rejected" || !strings.Contains(s.Reason, want)) {
			t.Fatalf("version %d from %s to %q: %+v, want %q", version, from, to, s, want)
		}
	}
	publish(3, "2027-01-01", "", "")
	publish(4, "2027-01-01", "", "overlaps") // the same start
	publish(2, "2027-04-01", "", "overlaps") // an older number cannot succeed
	publish(4, "2027-04-01", "", "")
	publish(4, "2028-04-01", "", "already published")
	publish(5, "2027-03-01", "", "overlaps")
	publish(5, "2028-01-01", "2029-01-01", "")
	publish(6, "2028-06-01", "", "overlaps") // version 5 has an end date

	open := func(at string) string {
		t.Helper()
		fid := uuid.New()
		filing := map[string]any{"filingId": fid}
		if s := wp.run(t, celia, "filing.submit", fid.String(), filing, wp.packet(t, "GC-PETITION-PACKET"), pacific(at)); s.State != "committed" {
			t.Fatal(s)
		}
		s := wp.run(t, rosaU, "filing.accept", fid.String(), filing, nil, pacific(at))
		if s.State != "committed" {
			t.Fatal(s)
		}
		wp.waitReplica(t, s.CommitLSN)
		var id string
		if err := wp.replica.Pool.QueryRow(wp.ctx, `SELECT case_id::text FROM court_case WHERE filing_id = $1`, fid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	version := func(id string, want int) {
		t.Helper()
		if n := wp.count(t, wp.replica.Pool, `SELECT version FROM court_case JOIN case_type_version USING (case_type_version_id) WHERE case_id::text = $1`, id); n != want {
			t.Errorf("version %d, want %d", n, want)
		}
	}
	march := open("2027-03-31 09:00")
	version(march, 3)
	version(open("2027-04-01 09:00"), 4)
	version(march, 3)
}
