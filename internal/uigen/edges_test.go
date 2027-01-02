package uigen

import (
	"slices"
	"strings"
	"testing"
)

func TestGenerateRefuses(t *testing.T) {
	bad := loadExample(t)
	bad.App.TimeZone = "Mars/Olympus"
	if out, err := Generate(bad, Options{}); err == nil || out != nil {
		t.Error("made a workspace from a spec with an error")
	}
	for _, href := range []string{"javascript:alert(1)", "JaVaScRiPt:alert(1)", "data:text/html,ñ", " javascript:x"} {
		if out, err := Generate(loadExample(t), Options{HomeHref: href}); err == nil || out != nil {
			t.Errorf("accepted the link %q", href)
		}
	}
	out, err := Generate(loadExample(t), Options{HomeHref: "/try/?a=1&b=2"})
	if err != nil {
		t.Fatal(err)
	}
	if page := string(out["index.html"]); !strings.Contains(page, `<a class="brand-mark" href="/try/?a=1&amp;b=2" aria-label="`) {
		t.Error("the logo is not a link, or its link is not escaped")
	}
}

func TestThemeOfASpec(t *testing.T) {
	s := &Spec{Theme: "dark", Tokens: map[string]string{"accent": "#ñ"}}
	if got := s.TokensResolved("dark")["accent"]; got != "#ñ" {
		t.Error(got)
	}
	if got := s.TokensResolved("sepia"); got["accent"] != DarkTokens["accent"] || len(got) != len(DarkTokens) {
		t.Error("an unknown theme is not the dark one")
	}
	if DarkTokens["accent"] == "#ñ" {
		t.Error("a spec changed the shared theme")
	}
}

func TestViewsOffTheRailComeLast(t *testing.T) {
	r := &renderer{s: &Spec{Views: map[string]View{"b": {}, "a": {}, "é": {}, "z": {}}}}
	r.s.Shell.Rail = []RailItem{{View: "z"}, {}, {View: "z"}}
	if got := r.viewOrder(); !slices.Equal(got, []string{"z", "a", "b", "é"}) {
		t.Error(got)
	}
}

func TestEffectsOfAnUnknownKind(t *testing.T) {
	_, r := exampleSpecAndRoles(t)
	all := Role{Objects: map[string]ObjectRights{"court_case": {View: []string{"*"}, Edit: []string{"*"}, Create: true, Delete: true}}}
	if all.AllowsEffect(r, &Effect{Object: "court_case", Action: "Create"}) || !all.AllowsEffect(r, &Effect{Object: "court_case", Action: "create"}) {
		t.Error("an effect this version does not know must be refused")
	}
}

func TestExpandedRole(t *testing.T) {
	s, r := exampleSpecAndRoles(t)
	for id, role := range r.Roles {
		once := r.Expand(s, role)
		if twice := r.Expand(s, once); !slices.Equal(once.Commands, twice.Commands) || slices.Contains(once.Commands, "*") {
			t.Errorf("%s: %v", id, once.Commands)
		}
	}
}

// A command bar that names no command is reported once, by the check of
// commands, and does not stop the check of records.
func TestCommandNobodyDefined(t *testing.T) {
	c := &checker{s: &Spec{}}
	c.recordCommands("views.x", View{CommandBar: []string{"ghost.ñ"}})
	if len(c.errs) != 0 {
		t.Error(c.errs)
	}
}

func TestRolesFileIsNamedWhenMissing(t *testing.T) {
	if _, err := LoadRoles("no/hay/señal.roles.json"); err == nil || !strings.Contains(err.Error(), "señal.roles.json") {
		t.Errorf("%v", err)
	}
}
