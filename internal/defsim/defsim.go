// Package defsim runs scripted cases through a case type definition with
// no database (docs/case-type-definitions.md, Simulator), so court staff
// can test configuration before publication. Scenario files live beside
// the definitions, as *.scenario.yaml, and run in CI.
package defsim

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"openxcms/internal/calendar"
	"openxcms/internal/domain"
	"openxcms/internal/engine"
)

// Scenario is one scripted case.
type Scenario struct {
	Name       string `yaml:"name"`
	Definition string `yaml:"definition"` // relative to the scenario file
	Court      struct {
		TimeZone string `yaml:"timeZone"`
		Calendar string `yaml:"calendar"` // relative to the scenario file
	} `yaml:"court"`
	Steps  []Step `yaml:"steps"`
	Expect Expect `yaml:"expect"`
}

// Step is one event.
type Step struct {
	Event            string         `yaml:"event"`
	Actor            string         `yaml:"actor"` // a role code; the simulated actor holds that role
	At               time.Time      `yaml:"at"`
	ExpectedRevision int            `yaml:"expectedRevision,omitempty"`
	Input            map[string]any `yaml:"input"`
	// Rejected, if set, expects the step to be refused with this code
	// (guard, wrong_state, not_permitted, ...); the case is unchanged.
	Rejected string  `yaml:"rejected,omitempty"`
	Expect   *Expect `yaml:"expect,omitempty"`
}

// Expect is what the case must look like.
type Expect struct {
	State         string         `yaml:"state,omitempty"`
	Revision      int            `yaml:"revision,omitempty"`
	DocketEntries *int           `yaml:"docketEntries,omitempty"`
	OpenTasks     *int           `yaml:"openTasks,omitempty"`
	Deadlines     []DeadlineWant `yaml:"deadlines,omitempty"`
	OpenDeadlines *int           `yaml:"openDeadlines,omitempty"` // how many deadlines are open in all
	Notices       *int           `yaml:"notices,omitempty"`
	Records       map[string]int `yaml:"records,omitempty"` // kind → count
	Restricted    []string       `yaml:"restricted,omitempty"`
	Overdue       []string       `yaml:"overdue,omitempty"` // rules of deadlines past due on the last step's date
}

type DeadlineWant struct {
	Rule        string `yaml:"rule"`
	Due         string `yaml:"due"`
	Participant string `yaml:"participant,omitempty"` // the participant it binds, when it binds one
}

// Result is a run's report and whether every expectation held.
type Result struct {
	Name     string
	Failures []string
}

func (r Result) OK() bool { return len(r.Failures) == 0 }

// UseCases is the registry the simulator runs with: every practice's use
// cases.
func UseCases() *engine.Registry { return domain.UseCases() }

// state is the simulated case and what it has accumulated.
type state struct {
	c          *engine.Case
	docket     []engine.DocketEntry
	tasks      map[string]int // queue → open tasks
	notices    int
	restricted []string
}

// RunFile runs a scenario file, writing its report to w.
func RunFile(path string, w io.Writer) (Result, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Result{}, err
	}
	var sc Scenario
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&sc); err != nil {
		return Result{}, fmt.Errorf("%s: %w", path, err)
	}
	if sc.Name == "" {
		sc.Name = filepath.Base(path)
	}
	dir := filepath.Dir(path)
	reg := UseCases()
	v, err := engine.LoadVersion(filepath.Join(dir, sc.Definition), reg)
	if err != nil {
		return Result{}, err
	}
	var cal *calendar.Calendar
	if sc.Court.Calendar != "" {
		if cal, err = calendar.Load(filepath.Join(dir, sc.Court.Calendar)); err != nil {
			return Result{}, err
		}
		if loc, err := cal.Location(calendar.MustDate(v.Def.Version.Effective.From)); err == nil && sc.Court.TimeZone != "" && loc.String() != sc.Court.TimeZone {
			return Result{}, fmt.Errorf("%s: the court's time zone %s is not its calendar's %s", path, sc.Court.TimeZone, loc)
		}
	}
	return Run(sc, v, engine.Env{Calendar: cal, UseCases: reg}, w), nil
}

// Run runs a scenario against a validated version.
func Run(sc Scenario, v *engine.Version, env engine.Env, w io.Writer) Result {
	res := Result{Name: sc.Name}
	fail := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		res.Failures = append(res.Failures, msg)
		fmt.Fprintf(w, "  FAIL %s\n", msg)
	}
	fmt.Fprintf(w, "scenario %s (%s, digest %.12s)\n", sc.Name, v.Def.ID(), v.Digest)
	st := &state{tasks: map[string]int{}}
	var last time.Time
	for i, step := range sc.Steps {
		last = step.At
		actor := engine.Actor{ID: "sim-" + step.Actor, Roles: []string{step.Actor}}
		before := "(none)"
		if st.c != nil {
			before = st.c.State
		}
		out, err := v.Apply(st.c, engine.Command{Event: step.Event, Actor: actor, Input: step.Input, Now: step.At, ExpectedRevision: step.ExpectedRevision}, env)
		fmt.Fprintf(w, "%d. %s by %s at %s\n", i+1, step.Event, step.Actor, step.At.Format(time.RFC3339))
		if rej, ok := err.(*engine.Rejection); ok {
			fmt.Fprintf(w, "   rejected (%s): %s\n", rej.Code, rej.Message)
			if rej.Expression != "" {
				fmt.Fprintf(w, "   expression: %s\n   saw: %s\n", rej.Expression, brief(rej.Seen))
			}
			if step.Rejected == "" {
				fail("step %d (%s) was rejected: %s", i+1, step.Event, rej.Message)
			} else if step.Rejected != rej.Code {
				fail("step %d (%s) was rejected as %s, expected %s", i+1, step.Event, rej.Code, step.Rejected)
			}
			continue
		}
		if err != nil {
			fail("step %d (%s): %v", i+1, step.Event, err)
			continue
		}
		if step.Rejected != "" {
			fail("step %d (%s) was accepted, expected a %s rejection", i+1, step.Event, step.Rejected)
		}
		st.apply(out)
		fmt.Fprintf(w, "   %s → %s, revision %d\n", before, out.To, out.Revision)
		for _, d := range out.Docket {
			fmt.Fprintf(w, "   docket: %s", d.Text)
			if len(d.Documents) > 0 {
				fmt.Fprintf(w, " [%s]", strings.Join(d.Documents, ", "))
			}
			fmt.Fprintln(w)
		}
		for _, t := range out.OpenTasks {
			fmt.Fprintf(w, "   task: %s (%s)\n", t.Title, t.Queue)
		}
		for _, q := range out.CompleteIn {
			fmt.Fprintf(w, "   tasks completed in %s\n", q)
		}
		for _, d := range out.Deadlines {
			fmt.Fprintf(w, "   deadline: %s due %s (%s)\n", d.Rule, d.Due, d.Authority)
			for _, s := range d.Trace.Steps {
				fmt.Fprintf(w, "      %s %s\n", s.Date, s.Note)
			}
		}
		for _, n := range out.Notices {
			fmt.Fprintf(w, "   notice: %s to %s\n", n.Purpose, strings.Join(n.Audience, ", "))
		}
		for _, r := range out.Restrictions {
			fmt.Fprintf(w, "   restricted: %s to %s (%s)\n", r.Target, strings.Join(r.Audience, ", "), r.Authority)
		}
		for _, u := range out.UseCases {
			fmt.Fprintf(w, "   use case: %s\n", u)
		}
		for _, r := range out.Records {
			fmt.Fprintf(w, "   record: %s %s\n", r.Kind, r.ID)
		}
		if step.Expect != nil {
			st.check(*step.Expect, step.At, env, fmt.Sprintf("after step %d", i+1), fail)
		}
	}
	st.check(sc.Expect, last, env, "at the end", fail)
	if res.OK() {
		fmt.Fprintln(w, "  ok")
	}
	return res
}

func (st *state) apply(o *engine.Outcome) {
	st.c = engine.Next(st.c, "sim-case", o)
	st.docket = append(st.docket, o.Docket...)
	for _, q := range o.CompleteIn {
		st.tasks[q] = 0
	}
	for _, t := range o.OpenTasks {
		st.tasks[t.Queue]++
	}
	st.notices += len(o.Notices)
	for _, r := range o.Restrictions {
		st.restricted = append(st.restricted, r.Target)
	}
}

func (st *state) check(e Expect, at time.Time, env engine.Env, when string, fail func(string, ...any)) {
	if st.c == nil {
		if e.State != "" {
			fail("%s: no case, expected state %s", when, e.State)
		}
		return
	}
	if e.State != "" && st.c.State != e.State {
		fail("%s: state %s, expected %s", when, st.c.State, e.State)
	}
	if e.Revision != 0 && st.c.Revision != e.Revision {
		fail("%s: revision %d, expected %d", when, st.c.Revision, e.Revision)
	}
	if e.DocketEntries != nil && len(st.docket) != *e.DocketEntries {
		fail("%s: %d docket entries, expected %d", when, len(st.docket), *e.DocketEntries)
	}
	if e.OpenTasks != nil {
		n := 0
		for _, c := range st.tasks {
			n += c
		}
		if n != *e.OpenTasks {
			fail("%s: %d open tasks, expected %d", when, n, *e.OpenTasks)
		}
	}
	if e.Notices != nil && st.notices != *e.Notices {
		fail("%s: %d notices, expected %d", when, st.notices, *e.Notices)
	}
	for _, d := range e.Deadlines {
		if !slices.ContainsFunc(st.c.Deadlines, func(o engine.OpenDeadline) bool {
			return o.Rule == d.Rule && o.Due.String() == d.Due && (d.Participant == "" || o.Participant == d.Participant)
		}) {
			fail("%s: no deadline %s due %s (have %v)", when, d.Rule, d.Due, st.c.Deadlines)
		}
	}
	if e.OpenDeadlines != nil && len(st.c.Deadlines) != *e.OpenDeadlines {
		fail("%s: %d open deadlines, expected %d (have %v)", when, len(st.c.Deadlines), *e.OpenDeadlines, st.c.Deadlines)
	}
	for kind, n := range e.Records {
		if len(st.c.Records[kind]) != n {
			fail("%s: %d %s records, expected %d", when, len(st.c.Records[kind]), kind, n)
		}
	}
	for _, r := range e.Restricted {
		if !slices.Contains(st.restricted, r) {
			fail("%s: %s is not restricted", when, r)
		}
	}
	if len(e.Overdue) > 0 {
		today := calendar.DateOf(at.UTC())
		if env.Calendar != nil {
			today, _ = env.Calendar.Today(at)
		}
		for _, rule := range e.Overdue {
			if !slices.ContainsFunc(st.c.Deadlines, func(o engine.OpenDeadline) bool { return o.Rule == rule && o.Due.Before(today) }) {
				fail("%s: deadline %s is not overdue on %s", when, rule, today)
			}
		}
	}
}

func brief(m map[string]any) string {
	s := fmt.Sprint(m)
	if r := []rune(s); len(r) > 400 {
		s = string(r[:400]) + "…"
	}
	return s
}

// Find lists the scenario files under dir.
func Find(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".scenario.yaml") {
			out = append(out, p)
		}
		return err
	})
	return out, err
}
