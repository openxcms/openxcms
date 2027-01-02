package engine

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"openxcms/internal/calendar"
)

type obj = map[string]any

// built is the example definition with changes.
func built(t *testing.T, change func(m obj)) *Version {
	t.Helper()
	b, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	var m obj
	if err := yaml.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	out, _ := yaml.Marshal(m)
	d, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	v, err := Validate(d, Options{Dir: "../../definitions/examples"})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func rule(m obj, code string) obj {
	for _, r := range m["rules"].([]any) {
		if r := r.(obj); r["code"] == code {
			return r
		}
	}
	panic(code)
}

func TestEveryProblemInADefinitionIsNamed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(m obj)
		want   string
	}{
		{"an end before the start", func(m obj) { m["version"].(obj)["effective"] = obj{"from": "2027-01-01", "to": "2027-01-01"} }, "effective.to must be a date after from"},
		{"a day that never was", func(m obj) { m["version"].(obj)["effective"] = obj{"from": "2027-02-30"} }, "2027-02-30"},
		{"one code twice in a list", func(m obj) {
			l := m["codeLists"].([]any)[0].(obj)
			l["values"] = append(l["values"].([]any), l["values"].([]any)[0])
		}, "code list estate_powers has manage_bank_accounts twice"},
		{"one state twice", func(m obj) { m["states"] = append(m["states"].([]any), m["states"].([]any)[0]) }, "state pending is defined twice"},
		{"a code from no list", func(m obj) { m["fields"].([]any)[0].(obj)["type"] = "code" }, "field estate_value_estimate needs an existing codeList"},
		{"a list of nothing", func(m obj) { m["fields"].([]any)[0].(obj)["type"] = "list" }, "items is for list fields"},
		{"a start nowhere", func(m obj) { m["version"].(obj)["initialState"] = "limbo" }, "version.initialState limbo is not a state"},
		{"money the public may search", func(m obj) { m["fields"].([]any)[0].(obj)["publicSearch"] = true }, "only a string field may be searched by the public"},
		{"a new case that keeps its state", func(m obj) { event(m, 0)["to"] = "keep" }, "creates a case, so it cannot keep a state"},
		{"an edition nobody printed", func(m obj) { event(m, 0)["form"] = obj{"code": "GC-PETITION", "edition": 9} }, "form GC-PETITION edition 9 is not defined"},
		{"a field bound to nothing", func(m obj) { event(m, 0)["fieldBindings"].([]any)[1].(obj)["field"] = "shoe_size" }, "field shoe_size is not defined"},
		{"a rule about nothing", func(m obj) { rule(m, "care_plan_confidential")["result"].(obj)["target"] = "shoe_size" }, "target field shoe_size is not defined"},
		{"calendar days that roll", func(m obj) { rule(m, "annual_accounting_due")["result"].(obj)["calendar"] = "calendar_days" }, "calendar_days counts no court days and rolls nowhere"},
		{"a deadline by a rule that sets none", func(m obj) {
			e := event(m, 1)
			e["effects"] = append(e["effects"].([]any), obj{"type": "deadline", "rule": "care_plan_confidential", "responsible": "clerk"})
		}, "rule care_plan_confidential gives restrictDisclosure"},
		{"a later environment", func(m obj) { m["celEnvironment"] = 2 }, "elEnvironment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := mutate(t, tc.change); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q, got %v", tc.want, err)
			}
		})
	}
	t.Run("text that is not YAML", func(t *testing.T) {
		for _, in := range []string{"a: [", "? [1]\n: 2"} {
			if d, err := Parse([]byte(in)); err == nil {
				t.Errorf("%q: %v", in, d)
			}
		}
	})
	t.Run("a file that is not there", func(t *testing.T) {
		if _, err := LoadVersion("no/such.yaml", nil); err == nil {
			t.Error("loaded")
		}
	})
}

type fakeUse struct {
	name string
	v    int
	run  func(UseCaseInput) (UseCaseResult, error)
}

func (f fakeUse) Name() string                               { return f.name }
func (f fakeUse) Version() int                               { return f.v }
func (f fakeUse) Run(in UseCaseInput) (UseCaseResult, error) { return f.run(in) }

func TestUseCaseNames(t *testing.T) {
	for name, list := range map[string][]UseCase{
		"no area":      {fakeUse{name: "Create", v: 1}},
		"version zero": {fakeUse{name: "a.Create"}},
		"twice":        {fakeUse{name: "a.Create", v: 1}, fakeUse{name: "a.Create", v: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewRegistry(list...); err == nil {
				t.Error("registered")
			}
		})
	}
}

// An order entered in the example case, and everything that can stop it.
func TestAnEventFromStartToEnd(t *testing.T) {
	cal, err := calendar.New(calendar.Version{Calendar: "c", Version: 1, TimeZone: "America/Los_Angeles", From: calendar.MustDate("2026-01-01"), ClosedWeekdays: []string{"saturday", "sunday"}})
	if err != nil {
		t.Fatal(err)
	}
	reg := func(res UseCaseResult, err error) *Registry {
		r, e := NewRegistry(fakeUse{"guardianship.CreateAppointment", 1, func(in UseCaseInput) (UseCaseResult, error) {
			if in.Today != calendar.MustDate("2027-03-15") {
				t.Errorf("today is %s", in.Today) // 11 p.m. in the court, the next day in UTC
			}
			return res, err
		}})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	good := reg(UseCaseResult{Records: []Record{{Kind: "appointment", ID: "a1", Value: 1}}}, nil)
	now := time.Date(2027, 3, 16, 6, 0, 0, 0, time.UTC)
	clerk := Actor{ID: "u", Roles: []string{"clerk"}}
	pending := func() *Case {
		return &Case{ID: "c1", State: "pending", Revision: 4, Fields: obj{"estate_value_estimate": obj{"minor": int64(5)}}, Records: map[string]map[string]any{"note": {"n": 1}},
			Participants: []Participant{{ID: "p2", Role: "proposed_conservator"}},
			Deadlines:    []OpenDeadline{{Rule: "annual_accounting_due", Due: calendar.MustDate("2027-04-01"), Participant: "p2"}, {Rule: "other_rule", Due: calendar.MustDate("2027-04-01")}}}
	}
	order := func() obj {
		return obj{"order": obj{"signed": true, "entryDate": "2027-03-15", "document": "o"}, "appointees": []any{"p2"}, "powers": []any{"make_gifts"}}
	}
	plain := func(obj) {}
	effect := func(ef obj) func(obj) {
		return func(m obj) { e := event(m, 1); e["effects"] = append(e["effects"].([]any), ef) }
	}
	for _, tc := range []struct {
		name   string
		change func(obj)
		c      func() *Case
		cmd    Command
		env    Env
		code   string // the rejection's code, "error" for a fault, empty when accepted
		want   string
	}{
		{"an event nobody defined", plain, pending, Command{Event: "enter_order"}, Env{}, "unknown_event", "GC-CONS-ESTATE"},
		{"an order in no case", plain, nil, Command{Event: "enter_appointment_order"}, Env{}, "wrong_state", "needs an existing case"},
		{"a case opened twice", plain, pending, Command{Event: "open_on_acceptance"}, Env{}, "wrong_state", "this case already exists"},
		{"an account before any appointment", plain, pending, Command{Event: "file_accounting"}, Env{}, "wrong_state", "while the case is pending"},
		{"an old copy of the case", plain, pending, Command{Event: "enter_appointment_order", ExpectedRevision: 3}, Env{}, "revision_conflict", "revision 3, now 4"},
		{"no input at all", plain, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal}, "guard", "no such key"},
		{"people that are not a list", plain, pending, Command{Event: "enter_appointment_order", Input: obj{"participants": "p9"}}, Env{}, "invalid_input", "participants must be a list"},
		{"a field this event does not set", plain, pending, Command{Event: "enter_appointment_order", Input: obj{"estate_value_estimate": "1.00 USD"}}, Env{}, "not_permitted", "may not set Estimated value"},
		{"a refusal by the use case", plain, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: reg(UseCaseResult{Reject: "One at a time."}, nil)}, "use_case", "One at a time."},
		{"a fault in the use case", plain, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: reg(UseCaseResult{}, errors.New("boom"))}, "error", "guardianship.CreateAppointment: boom"},
		{"a court deadline without its calendar", func(m obj) {
			e := event(m, 1)
			e["effects"] = []any{obj{"type": "deadline", "rule": "annual_accounting_due", "responsible": "clerk"}}
		}, pending, Command{Event: "enter_appointment_order"}, Env{}, "error", "needs the court's calendar"},
		{"a document that is missing", func(m obj) {
			r := rule(m, "care_plan_confidential")
			delete(r, "condition")
			r["result"] = obj{"type": "requireDocument", "document": "oath_of_office"}
			effect(obj{"type": "applyRule", "rule": "care_plan_confidential"})(m)
		}, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: good}, "rule", "A document is required: oath of office"},
		{"a deadline met by a stranger", effect(obj{"type": "satisfyDeadline", "rule": "annual_accounting_due", "participant": "'p9'"}), pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: good}, "invalid_input", `"p9" is not a participant`},
		{"a deadline met by nobody named", effect(obj{"type": "satisfyDeadline", "rule": "annual_accounting_due", "participant": "input.who"}), pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: good}, "invalid_input", "is not a participant"},
		{"a date nobody gave", func(m obj) { rule(m, "annual_accounting_due")["result"].(obj)["from"] = "input.nothing" }, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: good}, "rule", "has no date to count from"},
		{"a condition on nothing", func(m obj) { rule(m, "annual_accounting_due")["condition"] = "input.nothing == 1" }, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: good}, "rule", "could not be evaluated"},
		{"court days counted in a guard", func(m obj) { event(m, 1)["guard"] = "courtDays('2027-03-12', input.order.entryDate) == 1" }, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: good}, "", ""},
		{"court days without a calendar", func(m obj) { event(m, 1)["guard"] = "courtDays('2027-03-12', '2027-03-15') == 1" }, pending, Command{Event: "enter_appointment_order"}, Env{}, "guard", "needs the court's calendar"},
		{"court days from a day that never was", func(m obj) { event(m, 1)["guard"] = "courtDays('2027-02-30', '2027-03-15') == 1" }, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal}, "guard", "2027-02-30"},
		{"court days before the calendar began", func(m obj) { event(m, 1)["guard"] = "courtDays('2020-01-01', '2027-03-15') == 1" }, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal}, "guard", "calendar"},
		{"codes from no list", func(m obj) { event(m, 1)["guard"] = "'a' in codeList(input.order.document)" }, pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal}, "guard", "no code list"},
		{"the order is entered", effect(obj{"type": "satisfyDeadline", "rule": "annual_accounting_due", "participant": "input.appointees[0]"}), pending, Command{Event: "enter_appointment_order"}, Env{Calendar: cal, UseCases: good}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := built(t, tc.change)
			var c *Case
			if tc.c != nil {
				c = tc.c()
			}
			tc.cmd.Actor, tc.cmd.Now = clerk, now
			if tc.cmd.Input == nil && tc.name != "no input at all" {
				tc.cmd.Input = order()
			}
			out, err := v.Apply(c, tc.cmd, tc.env)
			got := ""
			var r *Rejection
			if errors.As(err, &r) {
				got = r.Code
			} else if err != nil {
				got = "error"
			}
			if got != tc.code || (err != nil && !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("%s: %v; want %s %q", got, err, tc.code, tc.want)
			}
			if tc.name != "the order is entered" {
				return
			}
			n := Next(c, "ignored", out)
			if out.From != "pending" || n.State != "under_supervision" || n.ID != "c1" || out.Revision != 5 || n.Records["appointment"]["a1"] != 1 || n.Records["note"]["n"] != 1 {
				t.Errorf("%+v", n)
			}
			// The old deadline is met, the other stays, and a new one is counted.
			if len(out.Satisfied) != 1 || len(n.Deadlines) != 2 || n.Deadlines[0].Rule != "other_rule" || !n.Deadlines[1].Due.After(calendar.MustDate("2028-03-01")) {
				t.Errorf("%+v", n.Deadlines)
			}
			if c.State != "pending" || len(c.Deadlines) != 2 || len(c.Records) != 1 {
				t.Error("the case that was given is changed")
			}
			if len(out.Notices) != 1 || out.Docket[0].Documents[0] != "o" {
				t.Errorf("%+v", out)
			}
		})
	}
	t.Run("a deadline counted from an instant, in the court's day", func(t *testing.T) {
		v := built(t, func(m obj) { rule(m, "annual_accounting_due")["result"].(obj)["from"] = "now" })
		for _, tc := range []struct {
			cal  *calendar.Calendar
			want string
		}{{cal, "2027-03-15"}, {nil, "2027-03-16"}} {
			d, err := v.cel.evalDate("now", evalCtx{calendar: tc.cal, vars: vars(nil, nil, nil, now, calendar.Date{})})
			if err != nil || d.String() != tc.want {
				t.Errorf("%v %v, want %s", d, err, tc.want)
			}
		}
	})
	t.Run("an expression nobody compiled", func(t *testing.T) {
		v := built(t, plain)
		_, a := v.cel.evalBool("1 == 1 ", evalCtx{})
		_, b := v.cel.evalString("'a' ", evalCtx{})
		_, c := v.cel.evalDate("today ", evalCtx{})
		if a == nil || b == nil || c == nil {
			t.Error(a, b, c)
		}
	})
	t.Run("events that need a filing", func(t *testing.T) {
		v := built(t, plain)
		if !v.RequiresFiling("open_on_acceptance") || v.RequiresFiling("enter_appointment_order") || v.RequiresFiling("nothing") {
			t.Error("RequiresFiling")
		}
	})
}

// An expression that gives another kind of value than its place needs is an
// error that shows both.
func TestExpressionsOfTheWrongKind(t *testing.T) {
	v := built(t, func(obj) {})
	c := v.cel
	for _, e := range []string{`"yes"`, `7`, `timestamp("2027-03-14T07:30:00Z")`} {
		ast, iss := c.env.Compile(e)
		if iss.Err() != nil {
			t.Fatal(iss.Err())
		}
		c.progs[e] = ast
	}
	ec := evalCtx{vars: vars(nil, nil, nil, time.Now(), calendar.MustDate("2027-03-14"))}
	for _, tc := range []struct {
		name string
		err  func() error
		want string
	}{
		{"text for yes or no", func() error { _, err := c.evalBool(`"yes"`, ec); return err }, `"yes" gave yes, not true or false`},
		{"a number for text", func() error { _, err := c.evalString(`7`, ec); return err }, "7 gave 7, not text"},
		{"a number for a date", func() error { _, err := c.evalDate(`7`, ec); return err }, "7 gave 7, not a date"},
		{"words for a date", func() error { _, err := c.evalDate(`"yes"`, ec); return err }, "yes"},
		{"an expression never compiled", func() error { _, err := c.evalString(`8`, ec); return err }, "not compiled: 8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.err(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v, want %q", err, tc.want)
			}
		})
	}
	if d, err := c.evalDate(`timestamp("2027-03-14T07:30:00Z")`, ec); err != nil || d.String() != "2027-03-14" {
		t.Error(d, err)
	}
	for name, text := range map[string]string{"a tab for an indent": "a:\n\tb: 1", "a list": "- 1", "a kind that is not one": "definitionSpec: 99"} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(text)); err == nil {
				t.Error("accepted")
			}
		})
	}
}
