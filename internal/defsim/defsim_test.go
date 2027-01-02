package defsim

import (
	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"strings"
	"testing"
	"time"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

// Every scenario beside the definitions passes (CI runs this for every
// definition change).
func TestScenarios(t *testing.T) {
	files, err := Find("../../definitions")
	if err != nil || len(files) == 0 {
		t.Fatalf("no scenarios: %v", err)
	}
	for _, f := range files {
		t.Run(f, func(t *testing.T) {
			out := &strings.Builder{}
			res, err := RunFile(f, out)
			if err != nil {
				t.Fatal(err)
			}
			if !res.OK() {
				t.Errorf("%s", out)
			}
		})
	}
}

// A scenario that expects the wrong thing fails, and says how.
func TestScenarioFailuresAreReported(t *testing.T) {
	reg := UseCases()
	v, err := engine.LoadVersion("../../definitions/examples/conservatorship-estate.v3.yaml", reg)
	if err != nil {
		t.Fatal(err)
	}
	cal, err := calendar.New(calendar.Version{Calendar: "c", Version: 1, TimeZone: "America/Los_Angeles", From: calendar.MustDate("2027-01-01")})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2027, 2, 1, 17, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		step Step
		want string
	}{
		{"a rejection nobody expected", Step{Event: "noSuchEvent", Actor: "clerk", At: at}, "step 1 (noSuchEvent) was rejected: "},
		{"another rejection than expected", Step{Event: "noSuchEvent", Actor: "clerk", At: at, Rejected: "somethingElse"}, "expected somethingElse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := &strings.Builder{}
			res := Run(Scenario{Name: "Fictional", Steps: []Step{tc.step}}, v, engine.Env{Calendar: cal, UseCases: reg}, out)
			if res.OK() || !strings.Contains(res.Failures[0], tc.want) || !strings.Contains(out.String(), "  FAIL "+res.Failures[0]) {
				t.Errorf("%v\n%s", res.Failures, out)
			}
		})
	}
}
