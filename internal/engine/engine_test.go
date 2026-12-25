package engine

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"openxcms/internal/calendar"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

const example = "../../definitions/examples/conservatorship-estate.v3.yaml"

// mutate loads the example, changes it, and returns the problems.
func mutate(t *testing.T, change func(m map[string]any)) error {
	t.Helper()
	b, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	out, _ := yaml.Marshal(m)
	d, err := Parse(out)
	if err != nil {
		return err
	}
	_, err = Validate(d, Options{Dir: "../../definitions/examples"})
	return err
}

func events(m map[string]any) []any { return m["events"].([]any) }
func event(m map[string]any, i int) map[string]any {
	return events(m)[i].(map[string]any)
}

func TestExampleIsValid(t *testing.T) {
	if err := mutate(t, func(map[string]any) {}); err != nil {
		t.Fatal(err)
	}
}

// Each validation check finds what it is for.
func TestValidationChecks(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(m map[string]any)
		want   string
	}{
		"1 structure: unknown property": {func(m map[string]any) { m["extra"] = 1 }, "structure"},
		"1 structure: bad date":         {func(m map[string]any) { m["version"].(map[string]any)["effective"] = map[string]any{"from": "someday"} }, "structure"},
		"2 references: unknown state":   {func(m map[string]any) { event(m, 1)["to"] = "nowhere" }, "state nowhere is not defined"},
		"2 references: unknown role":    {func(m map[string]any) { event(m, 1)["actors"] = []any{"bailiff"} }, "role bailiff is not defined"},
		"2 references: unknown rule": {func(m map[string]any) {
			event(m, 1)["effects"] = []any{map[string]any{"type": "deadline", "rule": "nope", "responsible": "clerk"}}
		}, "rule nope is not defined"},
		"2 references: keep as a state": {func(m map[string]any) {
			m["states"] = append(m["states"].([]any), map[string]any{"code": "keep", "name": "Keep", "meaning": "x", "terminal": true})
		}, "keep is reserved"},
		"2 references: unknown use case": {func(m map[string]any) {
			event(m, 1)["effects"] = []any{map[string]any{"type": "invoke", "useCase": "guardianship.Nope", "useCaseVersion": 1}}
		}, ""}, // checked only with a registry; see TestUnknownUseCase
		"3 expressions: syntax":           {func(m map[string]any) { event(m, 1)["guard"] = "input.order.signed &&" }, "expression in event enter_appointment_order guard"},
		"3 expressions: not bool":         {func(m map[string]any) { event(m, 1)["guard"] = "'yes'" }, "gives string"},
		"3 expressions: unknown function": {func(m map[string]any) { event(m, 1)["guard"] = "sendEmail('x')" }, "undeclared reference"},
		"4 reachability: unreachable state": {func(m map[string]any) {
			m["states"] = append(m["states"].([]any), map[string]any{"code": "limbo", "name": "Limbo", "meaning": "x", "terminal": true})
		}, "state limbo cannot be reached"},
		"4 reachability: dead end": {func(m map[string]any) {
			m["events"] = events(m)[:2] // drops every event out of under_supervision
		}, "state under_supervision is not terminal and has no event out of it"},
		"5 bindings: required but unwritable": {func(m map[string]any) {
			event(m, 0)["fieldBindings"].([]any)[0].(map[string]any)["roles"] = []any{"judge"}
		}, "writable by no role that may submit"},
		"7 forms: missing template": {func(m map[string]any) {
			m["forms"].([]any)[0].(map[string]any)["template"] = "forms/missing.svg"
		}, "template forms/missing.svg does not exist"},
		"7 forms: unknown field": {func(m map[string]any) {
			m["forms"].([]any)[0].(map[string]any)["fields"] = []any{"shoe_size"}
		}, "maps field shoe_size"},
	} {
		t.Run(name, func(t *testing.T) {
			err := mutate(t, tc.change)
			if tc.want == "" {
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestUnknownUseCase(t *testing.T) {
	reg, _ := NewRegistry()
	if _, err := LoadVersion(example, reg); err == nil || !strings.Contains(err.Error(), "use case guardianship.CreateAppointment version 1 does not exist") {
		t.Errorf("%v", err)
	}
}

// Check 6: two versions of one case type may not be effective on one day.
func TestOverlappingVersions(t *testing.T) {
	a, err := LoadVersion(example, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := *a
	bd := *a.Def
	bd.Version.Number = 4
	b.Def, b.from = &bd, calendar.MustDate("2028-01-01")
	if err := CheckOverlaps([]*Version{&b, a}); err != nil {
		t.Errorf("v4 succeeds the open-ended v3: %v", err)
	}
	b.from = a.from
	if CheckOverlaps([]*Version{a, &b}) == nil {
		t.Error("v3 and v4 start on the same day")
	}
	b.from = calendar.MustDate("2026-06-01")
	if CheckOverlaps([]*Version{a, &b}) == nil {
		t.Error("v4 starts before v3")
	}
	b.from = calendar.MustDate("2028-01-01")
	a2 := *a
	a2.to = calendar.MustDate("2028-01-02")
	if CheckOverlaps([]*Version{&a2, &b}) == nil {
		t.Error("v3 ends after v4 starts")
	}
	a2.to = calendar.MustDate("2028-01-01")
	if err := CheckOverlaps([]*Version{&a2, &b}); err != nil {
		t.Error(err)
	}
}

func TestDigestIsStable(t *testing.T) {
	a, _ := LoadVersion(example, nil)
	b, _ := LoadVersion(example, nil)
	if a.Digest != b.Digest || len(a.Digest) != 64 {
		t.Errorf("%s %s", a.Digest, b.Digest)
	}
	d := *a.Def
	d.Version.ChangeNote += "."
	if d.Digest() == a.Digest {
		t.Error("a changed definition has the same digest")
	}
}

func TestMoney(t *testing.T) {
	for in, want := range map[string]Money{"125000.00 USD": {12500000, "USD"}, "5 USD": {500, "USD"}, "-0.07 EUR": {-7, "EUR"}} {
		if got, err := ParseMoney(in); err != nil || got != want {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
	for _, bad := range []string{"125000.5 USD", "1e5 USD", "100", "$100.00", "100.00 usd"} {
		if _, err := ParseMoney(bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// Input rules: no floats, fields only by roles that may write them, and
// participants only in participant roles.
func TestApplyInputRules(t *testing.T) {
	v, err := LoadVersion(example, nil)
	if err != nil {
		t.Fatal(err)
	}
	clerk := Actor{ID: "u1", Roles: []string{"clerk"}}
	now := time.Date(2027, 2, 1, 17, 0, 0, 0, time.UTC)
	base := func() map[string]any {
		return map[string]any{"estate_value_estimate": "1.00 USD", "filing": map[string]any{"items": []any{map[string]any{"lead": true, "review": "accepted"}}}}
	}
	code := func(err error) string {
		var r *Rejection
		if errors.As(err, &r) {
			return r.Code
		}
		return "error"
	}
	for name, tc := range map[string]struct {
		edit func(in map[string]any)
		want string
	}{
		"float":             {func(in map[string]any) { in["n"] = 1.5 }, "invalid_input"},
		"money as a number": {func(in map[string]any) { in["estate_value_estimate"] = 100 }, "invalid_input"},
		"missing required":  {func(in map[string]any) { delete(in, "estate_value_estimate") }, "invalid_input"},
		"judge role":        {func(in map[string]any) {}, ""},
		"bad participant":   {func(in map[string]any) { in["participants"] = []any{map[string]any{"id": "p1", "role": "clerk"}} }, "invalid_input"},
		"no accepted lead":  {func(in map[string]any) { in["filing"] = map[string]any{"items": []any{}} }, "guard"},
		"accepted":          {func(in map[string]any) {}, "ok"},
	} {
		t.Run(name, func(t *testing.T) {
			in := base()
			tc.edit(in)
			actor := clerk
			if name == "judge role" {
				actor = Actor{ID: "j", Roles: []string{"judge"}}
				tc.want = "not_permitted"
			}
			_, err := v.Apply(nil, Command{Event: "open_on_acceptance", Actor: actor, Input: in, Now: now}, Env{})
			got := "ok"
			if err != nil {
				got = code(err)
			}
			if got != tc.want {
				t.Errorf("got %s (%v), want %s", got, err, tc.want)
			}
		})
	}
	// Money is stored in minor units.
	out, err := v.Apply(nil, Command{Event: "open_on_acceptance", Actor: clerk, Input: base(), Now: now}, Env{})
	if err != nil {
		t.Fatal(err)
	}
	if m := out.Fields["estate_value_estimate"].(map[string]any); m["minor"] != int64(100) || m["currency"] != "USD" {
		t.Errorf("money %v", m)
	}
	// Before the version is effective, it cannot open a case.
	if _, err := v.Apply(nil, Command{Event: "open_on_acceptance", Actor: clerk, Input: base(), Now: now.AddDate(-1, 0, 0)}, Env{}); code(err) != "wrong_state" {
		t.Errorf("before effective: %v", err)
	}
	// A deadline on the court calendar needs one.
	c := Next(nil, "c1", out)
	_, err = v.Apply(c, Command{Event: "enter_appointment_order", Actor: clerk, Now: now,
		Input: map[string]any{"order": map[string]any{"signed": true, "entryDate": "2027-03-15"}, "appointees": []any{"p2"}, "powers": []any{}}}, Env{})
	if err == nil || code(err) != "error" {
		t.Errorf("no calendar: %v", err)
	}
}

// A deadline can bind one participant, and an event can meet just that one.
func TestParticipantDeadlines(t *testing.T) {
	effect := func(m map[string]any, ef map[string]any) {
		e := event(m, 1)
		e["effects"] = append(e["effects"].([]any), ef)
	}
	for name, tc := range map[string]struct {
		ef   map[string]any
		want string
	}{
		"a rule that does not exist":                 {map[string]any{"type": "satisfyDeadline", "rule": "no_such_rule"}, "rule no_such_rule is not defined"},
		"a participant expression that fails":        {map[string]any{"type": "satisfyDeadline", "rule": "annual_accounting_due", "participant": "input.who +"}, "expression"},
		"a participant expression of the wrong type": {map[string]any{"type": "satisfyDeadline", "rule": "annual_accounting_due", "participant": "1 + 1"}, "not string"},
	} {
		err := mutate(t, func(m map[string]any) { effect(m, tc.ef) })
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := mutate(t, func(m map[string]any) {
		effect(m, map[string]any{"type": "satisfyDeadline", "rule": "annual_accounting_due", "participant": "input.who"})
	}); err != nil {
		t.Errorf("a valid participant effect: %v", err)
	}
}
