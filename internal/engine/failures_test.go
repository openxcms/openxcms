package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"openxcms/internal/calendar"
)

// Checks the schema makes first, repeated for definitions built in memory.
func TestDefinitionsBuiltInMemory(t *testing.T) {
	for name, c := range map[string]struct {
		change func(d *Definition)
		want   string
	}{
		"a start that never was":   {func(d *Definition) { d.Version.Effective.From = "2027-02-30" }, "version.effective.from: "},
		"a start in other digits":  {func(d *Definition) { d.Version.Effective.From = "٢٠٢٧-٠١-٠١" }, "version.effective.from: "},
		"a variation not resolved": {func(d *Definition) { d.Version.BasedOn = &BasedOn{} }, "resolve the variation before running it"},
		"a unit of time nobody uses": {func(d *Definition) {
			for i := range d.Rules {
				if d.Rules[i].Result.Type == "dueDate" {
					d.Rules[i].Result.Add = map[string]int{"quincenas": 2}
				}
			}
		}, "add.quincenas"},
	} {
		b, err := os.ReadFile(example)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Parse(b)
		if err != nil {
			t.Fatal(err)
		}
		c.change(d)
		if v, err := Validate(d, Options{}); err == nil || v != nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestLoadNamesTheFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tutela ñ.yaml")
	if err := os.WriteFile(p, []byte("versión: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadVersion(p, nil); err == nil || !strings.Contains(err.Error(), "tutela ñ.yaml") {
		t.Errorf("%v", err)
	}
}

// A deadline for a person who is not in the case, and one past the end of
// the court's calendar, stop the order. The second is the court's to fix,
// so it is a fault and not a refusal of the clerk's input.
func TestDeadlinesThatCannotBeSet(t *testing.T) {
	reg, err := NewRegistry(fakeUse{"guardianship.CreateAppointment", 1, func(UseCaseInput) (UseCaseResult, error) {
		return UseCaseResult{Records: []Record{{Kind: "appointment", ID: "a1", Value: 1}}}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	cal := func(to string) *calendar.Calendar {
		v := calendar.Version{Calendar: "c", Version: 1, TimeZone: "America/Los_Angeles", From: calendar.MustDate("2026-01-01")}
		if to != "" {
			v.To = calendar.MustDate(to)
		}
		c, err := calendar.New(v)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	run := func(participant, to string) error {
		v := built(t, func(m obj) {
			for _, ef := range event(m, 1)["effects"].([]any) {
				if ef := ef.(obj); ef["type"] == "deadline" && participant != "" {
					ef["participant"] = participant
				}
			}
		})
		c := &Case{ID: "c1", State: "pending", Revision: 4, Fields: obj{}, Participants: []Participant{{ID: "p2", Role: "proposed_conservator"}}}
		_, err := v.Apply(c, Command{Event: "enter_appointment_order", Actor: Actor{ID: "u", Roles: []string{"clerk"}}, Now: time.Date(2027, 3, 16, 6, 0, 0, 0, time.UTC),
			Input: obj{"order": obj{"signed": true, "entryDate": "2027-03-15", "document": "o"}, "appointees": []any{"p2"}, "powers": []any{"make_gifts"}}}, Env{Calendar: cal(to), UseCases: reg})
		return err
	}
	if err := run("", ""); err != nil {
		t.Fatalf("the plain order: %v", err)
	}
	var rej *Rejection
	if err := run(`"P2"`, ""); !errors.As(err, &rej) || rej.Code != "invalid_input" || !strings.Contains(rej.Message, `"P2" is not a participant`) {
		t.Errorf("an ID in the wrong case: %v", err)
	}
	if err := run("", "2027-04-01"); err == nil || errors.As(err, &rej) || !strings.Contains(err.Error(), "engine: rule ") {
		t.Errorf("past the calendar's end: %v", err)
	}
}
