package engine

import (
	"math"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestDefinitionsThatAreNotOne(t *testing.T) {
	good, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, text, want string }{
		{"a value JSON has no word for", "a: .nan\n", "definition: "},
		{"infinity", "version: {number: .inf}\n", "definition: "},
		{"keys that are not text", "1: a\ntrue: b\n", ""},
		{"nothing", "", "structure: "},
		{"only a comment", "# café\n", "structure: "},
		{"a number too long to hold", regexp.MustCompile(`(?m)^(  number: )\d+`).ReplaceAllString(string(good), "${1}99999999999999999999"), "definition: "},
		{"a bare word", "conservatorship", "structure: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.text)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v", err)
			}
		})
	}
	if _, err := Parse(good); err != nil {
		t.Error(err)
	}
}

func TestInputJSONCannotHold(t *testing.T) {
	for _, v := range []any{math.NaN(), math.Inf(-1), func() {}, make(chan int)} {
		if got, err := normalize(map[string]any{"x": v}); err == nil {
			t.Errorf("%T became %v", v, got)
		}
	}
}

// A person already in the case in the same role is not added again; the
// same person in another role, or an ID that differs by case, is.
func TestParticipantsAlreadyInTheCase(t *testing.T) {
	v := built(t, func(obj) {})
	var roles []string
	for code, r := range v.roles {
		if r.Kind == "participant" || r.Kind == "appearance" {
			roles = append(roles, code)
		}
	}
	if len(roles) < 2 {
		t.Skip("the example has one participant role")
	}
	a, b := roles[0], roles[1]
	c := &Case{Participants: []Participant{{ID: "p1", Role: a, Name: "Zoë"}}}
	out := &Outcome{}
	rej := v.addParticipants(c, obj{"participants": []any{obj{"id": "p1", "role": a, "name": "Zoe"}, obj{"id": "p1", "role": b}, obj{"id": "P1", "role": a}}}, out)
	if rej != nil || len(out.Participants) != 2 || out.Participants[0].Role != b || out.Participants[1].ID != "P1" {
		t.Errorf("%v, %+v", rej, out.Participants)
	}
}

func TestOverlapsOfOtherCaseTypes(t *testing.T) {
	a := built(t, func(obj) {})
	b := *a
	d := *a.Def
	d.CaseType.Code += "-Ñ"
	b.Def = &d
	if err := CheckOverlaps([]*Version{a, &b}); err != nil {
		t.Errorf("two case types cannot overlap: %v", err)
	}
	if err := CheckOverlaps([]*Version{a, a}); err == nil {
		t.Error("one version twice was accepted")
	}
}
