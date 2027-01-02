package accounts

import (
	"slices"
	"strings"
	"testing"

	"openxcms/internal/access"
	"openxcms/internal/uigen"
	"openxcms/ui/roles"
)

func ptr[T any](v T) *T { return &v }

// The parts of a role as the form sends them.
func TestRoleParts(t *testing.T) {
	config := roles.Workspace()
	for _, tc := range []struct {
		name string
		in   roleInput
		want string
	}{
		{"a name of spaces", roleInput{Label: ptr("\u2003 ")}, "Give the role a name"},
		{"60 letters of two bytes", roleInput{Label: ptr(strings.Repeat("ñ", 60))}, ""},
		{"61 letters", roleInput{Label: ptr(strings.Repeat("ñ", 61))}, "up to 60"},
		{"501 letters about it", roleInput{Description: ptr(strings.Repeat("é", 501))}, "limited to 500"},
		{"a permission nobody has", roleInput{Permissions: ptr([]string{"annotate", "Annotate"})}, "no such permission: Annotate."},
		{"a command with a pattern", roleInput{Commands: ptr([]string{"case.*"})}, "no such command: case.*."},
		{"a right with a part too many", roleInput{Rights: ptr([]string{"party:view:name:x"})}, "no such record right: party:view:name:x."},
		{"a right to edit what is only read", roleInput{Rights: ptr([]string{"party:edit:caseCount"})}, "no such record right"},
		{"a right to delete a person", roleInput{Rights: ptr([]string{"party:delete"})}, "no such record right"},
		{"a right on nothing", roleInput{Rights: ptr([]string{""})}, "no such record right: ."},
		{"rights that are there", roleInput{Rights: ptr([]string{"party:edit:phone", "party:create", "hearing:delete", "party:view:name"})}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := uigen.Role{Label: "Night clerk"}
			got := tc.in.apply(config, &r)
			if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
				t.Errorf("%q", got)
			}
		})
	}
	t.Run("whoever edits a field sees it", func(t *testing.T) {
		r := uigen.Role{Label: "Night clerk"}
		in := roleInput{Rights: ptr([]string{"party:edit:phone", "hearing:delete", "hearing:create"}), Views: ptr([]string{"parties", "parties"}), Tiles: ptr([]string{"flags"}), StartView: ptr("parties"), Permissions: ptr([]string{"annotate"}), Commands: ptr([]string{"case.seal"})}
		if why := in.apply(config, &r); why != "" {
			t.Fatal(why)
		}
		if got := Rights(config, r); !slices.Equal(got, []string{"hearing:create", "hearing:delete", "party:view:phone", "party:edit:phone"}) {
			t.Errorf("%q", got)
		}
		if len(r.Views) != 1 || !slices.Contains(r.Commands, "go.cases") || slices.Contains(r.Commands, "case.unseal") {
			t.Errorf("%q %q", r.Views, r.Commands)
		}
	})
	t.Run("what changed, in words", func(t *testing.T) {
		old := uigen.Role{Label: "Night clerk", StartView: "cases", Views: []string{"cases", "week"}, Commands: []string{"case.seal"}}
		now := uigen.Role{Label: "Día → noche", Views: []string{"cases", "parties"}, Commands: []string{"case.unseal"}, StartView: "cases", Permissions: []string{"annotate"}}
		want := []string{"Name: Night clerk → Día → noche", "Views added: parties", "Views removed: week", "Commands added: case.unseal", "Commands removed: case.seal", "Permissions added: annotate"}
		if got := describe(config, old, now); !slices.Equal(got, want) {
			t.Errorf("%q", got)
		}
		if got := describe(config, old, old); got != nil {
			t.Errorf("%q", got)
		}
	})
}

func TestSavingARole(t *testing.T) {
	config := access.Config(nil)
	good := config.Roles["observer"]
	good.Label = "Visitor"
	for _, tc := range []struct {
		name, id string
		super    bool
		edit     func(*uigen.Role)
		want     string
	}{
		{"a copy under its own name", "visitor", false, func(*uigen.Role) {}, ""},
		{"a name taken, in capitals", "visitor", false, func(r *uigen.Role) { r.Label = "OBSERVER" }, "already a role with that name"},
		{"the role itself, under its name", "observer", false, func(r *uigen.Role) { r.Label = "Observer" }, "already a role with that name"}, // it is new
		{"a role that administers", "visitor", false, func(r *uigen.Role) {
			r.Views, r.Commands = append(slices.Clone(r.Views), "users"), append(slices.Clone(r.Commands), "user.*")
		}, "Only a System Admin"},
		{"no view", "visitor", true, func(r *uigen.Role) { r.Views = nil }, "at least one view"},
		{"a start outside its views", "visitor", true, func(r *uigen.Role) { r.StartView = "cases" }, "start view must be one"},
		{"a view with nothing to see", "visitor", true, func(r *uigen.Role) { r.Views = append(slices.Clone(r.Views), "parties") }, "sees no field of a party"},
		{"a tile nobody drew", "visitor", true, func(r *uigen.Role) { r.Tiles = []string{"weather"} }, "The role is not valid: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := good
			tc.edit(&r)
			got := (&admin{config: config, super: tc.super}).saveRole(tc.id, r, true)
			if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) || strings.Contains(got, "\n") {
				t.Errorf("%q", got)
			}
		})
	}
	a := &admin{config: config}
	if a.guardRoles("clerk") != "" || a.guardRoles("clerk", "account_manager") == "" || (&admin{config: config, super: true}).guardRoles("system_admin") != "" {
		t.Error("guardRoles")
	}
	if a.checkRoles([]string{"clerk", "account_manager"}) != "" || a.checkRoles([]string{"clerk", "Clerk"}) != "There is no such role: Clerk." {
		t.Error("checkRoles")
	}
	if p := Permissions(); !slices.IsSorted(p) || !slices.Contains(p, "annotate") {
		t.Errorf("%q", p)
	}
	for name, in := range map[string]groupInput{"Give the group a name": {Name: strings.Repeat("ñ", 101)}, "limited to 500": {Name: "Día", Description: strings.Repeat("ñ", 501)}, "": {Name: strings.Repeat("ñ", 100)}} {
		if got := in.check(); !strings.Contains(got, name) || (name == "") != (got == "") {
			t.Errorf("%q", got)
		}
	}
}
