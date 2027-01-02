package access

import (
	"testing"

	"openxcms/internal/testenv"
	"openxcms/internal/uigen"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestRoleNames(t *testing.T) {
	c := &uigen.Roles{Roles: map[string]uigen.Role{"judge": {Label: "Juez"}, "account_manager": {Label: "The court's own"}, "blank": {}}}
	for _, tc := range []struct{ name, id, want string }{
		{"the court's label", "judge", "Juez"},
		{"the court's label wins over ours", "account_manager", "The court's own"},
		{"a role of the service", "configuration_manager", "Configuration manager"},
		{"a role that was removed keeps its ID", "night_owl", "night_owl"},
		{"capitals matter", "Judge", "Judge"},
		{"a label left empty stays empty", "blank", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Label(c, tc.id); got != tc.want {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
}

func held(t *testing.T, id string, custom map[string]uigen.Role) Held {
	t.Helper()
	c := Config(custom)
	r, ok := c.Roles[id]
	if !ok {
		t.Fatal(id)
	}
	return Held{Role: r, Names: []string{id}, config: c}
}

func TestWhatARoleMayDo(t *testing.T) {
	custom := map[string]uigen.Role{
		"night_clerk": {Label: "Night clerk", Commands: []string{"message.*"}, Views: []string{"messages"}},
		"deputy":      {Label: "Deputy", Commands: []string{"user.*", "group.*", "role.*"}, Views: []string{"users", "userGroups", "userRoles"}},
	}
	for _, tc := range []struct {
		name, role, typ, want string
	}{
		{"a clerk seals no case", "examiner", "case.seal", "The Probate examiner role cannot do this (case.seal)."},
		{"a judge may", "judge", "case.seal", ""},
		{"a command the workspace does not send is judged elsewhere", "observer", "audit.record", ""},
		{"a role the court made", "night_clerk", "case.seal", "The Night clerk role cannot do this (case.seal)."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := held(t, tc.role, custom).Denies(tc.typ); got != tc.want {
				t.Errorf("%q", got)
			}
		})
	}
	for id, want := range map[string]bool{"system_admin": true, "account_manager": true, "deputy": true, "night_clerk": false, "clerk": false, "nobody": false} {
		t.Run(id+" administers", func(t *testing.T) {
			if got := Administers(Config(custom), id); got != want {
				t.Errorf("%v", got)
			}
		})
	}
	t.Run("the file's roles are not changed by the court's", func(t *testing.T) {
		n := len(Config(nil).Roles)
		if len(Config(custom).Roles) != n+2 || len(Config(nil).Roles) != n {
			t.Error("shared")
		}
	})
	t.Run("a judge reads no payments", func(t *testing.T) {
		if held(t, "judge", nil).Reads("/api/v1/ledgers") || !held(t, "judge", nil).Reads("/api/v1/calendars") {
			t.Error("reads")
		}
	})
	t.Run("a judge does not see an address", func(t *testing.T) {
		got := held(t, "judge", nil).Redact("party", map[string]any{"id": "p", "name": "Ana Ruiz", "address": "1 Main St", "phone": "555-0100"})
		if got["name"] != "Ana Ruiz" || got["address"] != nil || got["phone"] != nil {
			t.Errorf("%v", got)
		}
	})
}
