package defsim

import (
	"os"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

// The first step of an example scenario, wrong in two ways that a refusal
// does not cover: accepted when a refusal was expected, and not workable.
func TestScenarioStepsThatEndAnotherWay(t *testing.T) {
	reg := UseCases()
	v, err := engine.LoadVersion("../../definitions/examples/conservatorship-estate.v3.yaml", reg)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../definitions/examples/conservatorship-estate.v3.scenario.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var sc Scenario
	if err := yaml.Unmarshal(raw, &sc); err != nil {
		t.Fatal(err)
	}
	cal, err := calendar.New(calendar.Version{Calendar: "c", Version: 1, TimeZone: "America/Los_Angeles", From: calendar.MustDate("2027-01-01")})
	if err != nil {
		t.Fatal(err)
	}
	accepted := sc.Steps[0]
	accepted.Rejected = "guard_failed"
	early := sc.Steps[0]
	early.At = time.Date(1901, 1, 1, 0, 0, 0, 0, time.UTC) // before the court's calendar begins
	for want, step := range map[string]Step{"was accepted, expected a guard_failed rejection": accepted, "calendar": early} {
		out := &strings.Builder{}
		res := Run(Scenario{Name: "Fictional ñ", Steps: []Step{step}}, v, engine.Env{Calendar: cal, UseCases: reg}, out)
		if !strings.Contains(strings.Join(res.Failures, "\n"), want) {
			t.Errorf("want %q: %v\n%s", want, res.Failures, out)
		}
	}
}
