package reports

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"openxcms/definitions/reporting"
	"openxcms/internal/engine"
)

func TestReportingConfiguration(t *testing.T) {
	paths, err := filepath.Glob("../../definitions/examples/*.yaml")
	if err != nil || len(paths) == 0 {
		t.Fatal("no definitions")
	}
	for _, path := range paths {
		if strings.HasSuffix(path, ".scenario.yaml") {
			continue
		}
		def, err := engine.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range def.States {
			c := Case{Court: "EXAMPLE-PROBATE", Practice: def.CaseType.PracticeArea, TypeCode: def.CaseType.Code, Version: def.Version.Number, StateCode: s.Code}
			mapped, status := example.classify(c)
			if status == "" || (status == "closed") != s.Terminal {
				t.Errorf("%s: missing or wrong status for %s", path, s.Code)
			}
			if mapped.Decision != "" && !slices.ContainsFunc(def.Events, func(e engine.Event) bool { return e.Code == mapped.Decision }) {
				t.Errorf("%s has no decision event %s", path, mapped.Decision)
			}
		}
	}
	for _, invalid := range []string{
		"{}", string(reporting.Example) + "{}",
		strings.Replace(string(reporting.Example), `"pending":"pending"`, `"pending":"bogus"`, 1),
		strings.Replace(string(reporting.Example), "GC-GUARD-PERSON", "GC-PERSON-ESTATE", 1),
		strings.Replace(string(reporting.Example), "annual_report_due", "annual_accounting_due", 1),
		strings.Replace(string(reporting.Example), "1.7", "1.1", 1),
		strings.Replace(string(reporting.Example), "15.11", "15.17", 1),
		strings.Replace(string(reporting.Example), `"version"`, `"typo"`, 1),
	} {
		if _, err := ParseMapping([]byte(invalid)); err == nil {
			t.Errorf("accepted invalid report mapping")
		}
	}
}

func TestNationalCaseClassifications(t *testing.T) {
	var cases []Case
	for _, sample := range []struct{ practice, code, state, category string }{
		{"civil", "CV-MULTI", "judgment", "civil"},
		{"criminal", "CR-FELONY", "pending", "criminal"},
		{"criminal", "TR-CITATION", "issued", "traffic"},
		{"family", "FL-DISSOLUTION", "pending", "domestic"},
		{"probate", "PR-ESTATE", "petition_filed", "probate"},
		{"guardianship_conservatorship", "GC-PERSON-ESTATE", "under_supervision", "probate"},
	} {
		c := Case{ID: sample.code, TypeCode: sample.code, Practice: sample.practice, Version: 1, StateCode: sample.state, Court: "EXAMPLE-PROBATE", Filed: now}
		cases = append(cases, c)
		r, _ := Run("nodsCases", Facts{Cases: []Case{c}}, Options{Now: now})
		eq(t, sample.code, r.Rows[0]["category"], any(sample.category))
	}
	both := cases[len(cases)-1]
	both.Transitions = []Transition{
		{"open_on_acceptance", "pending", "2027-03-01"},
		{"enter_appointment_order", "under_supervision", "2027-03-02"},
		{"substitute_conservator", "under_supervision", "2027-03-05"},
	}
	f := Facts{Cases: []Case{both, both}}
	n, _ := Run("nodsCases", f, Options{Now: now})
	eq(t, "one combined case", n.Total, 1)
	eq(t, "set for review", n.Stats["review"], any(1))
	row := n.Rows[0]
	items := row["elements"].(map[string]string)
	eq(t, "both", items["1.7"], "Both (G&C)-Adult")
	eq(t, "decision date", items["1.21"], "2027-03-02")
	eq(t, "closure date", items["1.22"], "")
	eq(t, "status date", row["statusDate"], any("2027-03-02"))
	eq(t, "only statistical transitions", len(row["statusHistory"].([]map[string]string)), 2)
	csp, _ := Run("cspCaseload", f, Options{Now: now})
	eq(t, "one CSP case", csp.Total, 1)
	eq(t, "CSP type", csp.Rows[0]["caseType"], any("Guardianship–Adult"))
	eq(t, "CSP only", csp.Rows[0]["elements"], nil)
	both.StateCode = "closed"
	both.Transitions = append(both.Transitions, Transition{"discharge", "closed", "2027-03-15"})
	n, _ = Run("nodsCases", Facts{Cases: []Case{both}}, Options{Now: now})
	eq(t, "distinct final closure", n.Rows[0]["closedDate"], any("2027-03-15"))
	both.Type = "Guardianship of the person"
	both.Version = 99
	unmapped := both
	unmapped.ID, unmapped.Version, unmapped.Court = "elsewhere", 1, "OTHER"
	n, _ = Run("nodsCases", Facts{Cases: append(cases, both, unmapped)}, Options{Now: now, Limit: 1})
	eq(t, "unknown version and court", n.Stats["unmapped"], any(2))
	eq(t, "total before limit", n.Total, 7)
	eq(t, "cases before limit", n.Stats["cases"], any(7))
	eq(t, "page", n.Shown, 1)
}

func TestOversightAndReviewAges(t *testing.T) {
	c := Case{ID: "one", Court: "EXAMPLE-PROBATE", TypeCode: "GC-PERSON-ESTATE", Version: 1, Practice: "guardianship_conservatorship", StateCode: "under_supervision", Today: "2027-03-15", Filed: now}
	c.Duties = []Deadline{
		{ID: "met", Rule: "annual_accounting_due", Due: "2027-02-10", Met: true},
		{ID: "today", Rule: "annual_report_due", Due: c.Today},
		{ID: "late", Rule: "annual_accounting_due", Due: "2027-03-13"},
		{ID: "unrelated", Rule: "response_due", Due: "2027-03-01"},
	}
	c.Reviews = []Review{
		{ID: "f2", Packet: "GC-ACCOUNT-PACKET", Stage: "recommended", Received: c.Today},
		{ID: "f1", Packet: "GC-ACCOUNT-PACKET", Stage: "questioned", Received: "2027-03-13", Owner: "Examiner"},
		{ID: "f3", Packet: "GC-ACCOUNT-PACKET", Stage: "recommended", Received: "2027-03-04", Filed: "2027-03-04"},
	}
	f := Facts{Cases: []Case{c}}
	o := Options{Now: now}
	r, _ := Run("oversight", f, o)
	eqIDs(t, r, "late", "today")
	eq(t, "spring DST", r.Rows[0]["daysLate"], any(2))
	eq(t, "overdue", r.Stats["overdue"], any(1))
	eq(t, "due today", r.Stats["today"], any(1))
	r, _ = Run("filingReviews", f, o)
	eqIDs(t, r, "f1", "f2")
	eq(t, "review age", r.Stats["oldest"], any(2))
	f.Hearings = []Hearing{{CaseID: c.ID, Status: "scheduled", LocalDate: "2027-04-10"}, {CaseID: "hidden", Status: "held"}}
	r, _ = Run("nodsCases", f, o)
	hs := r.Rows[0]["hearings"].([]map[string]string)
	eq(t, "visible setting", len(hs), 1)
	eq(t, "scheduled date", hs[0]["7.1"], "2027-04-10")
	eq(t, "outcome unknown", len(hs[0]), 1)
	eq(t, "repeat dates kept", len(r.Rows[0]["monitoring"].([]map[string]string)), 4)
}

func TestReportContractCatalog(t *testing.T) {
	b, err := os.ReadFile("../../schemas/reports.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Paths map[string]struct {
			Get struct {
				Parameters []struct {
					Name   string
					Schema struct{ Enum []string }
				}
			}
		}
	}
	if err := yaml.Unmarshal(b, &contract); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, p := range contract.Paths["/api/v1/reports/{id}"].Get.Parameters {
		if p.Name == "id" {
			ids = p.Schema.Enum
		}
	}
	if !slices.Equal(IDs, ids) {
		t.Errorf("report contract has %v, want %v", ids, IDs)
	}
	spec, err := os.ReadFile("../../ui/specs/clerk.ui.yaml")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := os.ReadFile("../../ui/preview/clerk.preview.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err := json.Unmarshal(preview, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, id := range IDs {
		var sample Result
		if err := json.Unmarshal(fixtures["/api/v1/reports/"+id], &sample); err != nil || sample.ID != id {
			t.Errorf("preview for %s: %v", id, err)
		}
		if !strings.Contains(string(spec), "id: "+id+", label:") {
			t.Errorf("missing report %s", id)
		}
	}
}
