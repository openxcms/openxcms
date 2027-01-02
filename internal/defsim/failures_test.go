package defsim

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

const examples = "../../definitions/examples"

func TestScenarioFilesThatCannotRun(t *testing.T) {
	abs, err := filepath.Abs(examples)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	def, err := filepath.Rel(dir, filepath.Join(abs, "conservatorship-estate.v3.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cal, _ := filepath.Rel(dir, filepath.Join(abs, "../calendars/example.calendar.yaml"))
	if _, err := RunFile(filepath.Join(dir, "nada.yaml"), &strings.Builder{}); !os.IsNotExist(err) {
		t.Errorf("a missing scenario: %v", err)
	}
	for body, want := range map[string]string{
		"nombre: x\n":          "nombre",
		"definition: ñ.yaml\n": "ñ.yaml",
		"definition: " + def + "\ncourt: {calendar: ñ.calendar.yaml}\n":                        "ñ.calendar.yaml",
		"definition: " + def + "\ncourt: {calendar: " + cal + ", timeZone: Pacific/Chatham}\n": "Pacific/Chatham is not its calendar's",
	} {
		p := filepath.Join(dir, "s.scenario.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := RunFile(p, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
	// A scenario without a name goes by its file.
	p := filepath.Join(dir, "sin nombre.scenario.yaml")
	if err := os.WriteFile(p, []byte("definition: "+def+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := &strings.Builder{}
	if res, err := RunFile(p, out); err != nil || res.Name != "sin nombre.scenario.yaml" || len(res.Failures) > 0 {
		t.Errorf("%+v %v", res, err)
	}
}

// Every kind of expectation can fail, and says what was found.
func TestEveryExpectationCanFail(t *testing.T) {
	n := func(i int) *int { return &i }
	st := &state{c: &engine.Case{State: "open", Revision: 2, Deadlines: []engine.OpenDeadline{{Rule: "r1", Due: calendar.MustDate("2027-03-01"), Participant: "p1"}}},
		tasks: map[string]int{"a": 1, "b": 2}, notices: 1, restricted: []string{"ssn"}}
	at := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		e    Expect
		want string
	}{
		"state":            {Expect{State: "cerrado"}, "state open, expected cerrado"},
		"revision":         {Expect{Revision: 3}, "revision 2, expected 3"},
		"docket":           {Expect{DocketEntries: n(1)}, "0 docket entries, expected 1"},
		"tasks":            {Expect{OpenTasks: n(0)}, "3 open tasks, expected 0"},
		"notices":          {Expect{Notices: n(0)}, "1 notices, expected 0"},
		"deadline day":     {Expect{Deadlines: []DeadlineWant{{Rule: "r1", Due: "2027-03-02"}}}, "no deadline r1 due 2027-03-02"},
		"deadline person":  {Expect{Deadlines: []DeadlineWant{{Rule: "r1", Due: "2027-03-01", Participant: "p2"}}}, "no deadline r1"},
		"deadline count":   {Expect{OpenDeadlines: n(0)}, "1 open deadlines, expected 0"},
		"records":          {Expect{Records: map[string]int{"fianza": 1}}, "0 fianza records, expected 1"},
		"restricted":       {Expect{Restricted: []string{"ssn", "dirección"}}, "dirección is not restricted"},
		"due today is not": {Expect{Overdue: []string{"r1"}}, "r1 is not overdue on 2027-03-01"},
		"all hold": {Expect{State: "open", Revision: 2, DocketEntries: n(0), OpenTasks: n(3), Notices: n(1), OpenDeadlines: n(1), Restricted: []string{"ssn"},
			Records: map[string]int{"fianza": 0}, Deadlines: []DeadlineWant{{Rule: "r1", Due: "2027-03-01"}}}, ""},
	} {
		var got []string
		st.check(c.e, at, engine.Env{}, "at the end", func(f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) })
		if c.want == "" && len(got) != 0 || c.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], "at the end: ") || !strings.Contains(got[0], c.want)) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	var got []string
	(&state{}).check(Expect{State: "open"}, at, engine.Env{}, "step 1", func(f string, a ...any) { got = append(got, fmt.Sprintf(f, a...)) })
	if len(got) != 1 || got[0] != "step 1: no case, expected state open" {
		t.Errorf("%q", got)
	}
}

// What a refused rule saw is shortened between characters, not inside one.
func TestBriefKeepsWholeCharacters(t *testing.T) {
	for _, s := range []string{strings.Repeat("ñ", 500), "a" + strings.Repeat("字", 500), strings.Repeat("👩", 401)} {
		got := brief(map[string]any{"x": s})
		if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 401 || !strings.HasSuffix(got, "…") {
			t.Errorf("%d characters: %q", utf8.RuneCountInString(got), got[:20])
		}
	}
	if got := brief(map[string]any{"x": strings.Repeat("ñ", 393)}); utf8.RuneCountInString(got) != 400 || strings.HasSuffix(got, "…") {
		t.Errorf("a text of exactly 400 was shortened: %d", utf8.RuneCountInString(got))
	}
}

func TestStepRefusedForAnotherReason(t *testing.T) {
	raw, err := os.ReadFile(examples + "/conservatorship-estate.v3.scenario.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var sc Scenario
	if err := yaml.Unmarshal(raw, &sc); err != nil {
		t.Fatal(err)
	}
	reg := UseCases()
	v, err := engine.LoadVersion(examples+"/conservatorship-estate.v3.yaml", reg)
	if err != nil {
		t.Fatal(err)
	}
	step := sc.Steps[0]
	step.Actor = "vecino"
	other := step
	other.Rejected = "conflicto"
	for want, s := range map[string]Step{"was rejected: ": step, "expected conflicto": other} {
		res := Run(Scenario{Name: "ñ", Steps: []Step{s}}, v, engine.Env{UseCases: reg}, &strings.Builder{})
		if len(res.Failures) == 0 || !strings.Contains(res.Failures[0], want) {
			t.Errorf("%q, want %q", res.Failures, want)
		}
	}
}
