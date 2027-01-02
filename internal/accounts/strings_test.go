package accounts

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/ui/roles"
)

// A role's ID is made from its label: plain, short, and never starting with
// a digit.
func TestRoleIDText(t *testing.T) {
	for _, tc := range []struct{ name, label, want string }{
		{"words and marks", "Night Clerk (Dept. 9)", "night_clerk_dept_9"},
		{"a digit first", "2nd shift", "role_2nd_shift"},
		{"letters with accents part the words", "Año fiscal", "a_o_fiscal"},
		{"no plain letters at all", "日本", "role"},
		{"only marks", "!!!", "role"},
		{"cut at 50 letters", strings.Repeat("a", 60), strings.Repeat("a", 50)},
		{"a cut that falls on a space", strings.Repeat("a", 49) + " bcd", strings.Repeat("a", 49)},
		{"SQL in a label", "x'); DROP TABLE--", "x_drop_table"},
		{"underscores are gathered", "a___b", "a_b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := RoleID(tc.label); got != tc.want {
				t.Errorf("%q: %q, want %q", tc.label, got, tc.want)
			}
		})
	}
}

func TestPersonText(t *testing.T) {
	good := input{DisplayName: "José Núñez", Initials: "jn", RoleTitle: "Probate clerk", Email: "jose@example.test"}
	for _, tc := range []struct {
		name string
		edit func(*input)
		want string
	}{
		{"all is well", func(*input) {}, ""},
		{"no address is allowed", func(in *input) { in.Email = "  " }, ""},
		{"a name of spaces that no keyboard types", func(in *input) { in.DisplayName = "\u2003\u00a0" }, "Give the person's name"},
		{"200 letters of two bytes", func(in *input) { in.DisplayName = strings.Repeat("ñ", 200) }, ""},
		{"201 letters", func(in *input) { in.DisplayName = strings.Repeat("ñ", 201) }, "up to 200"},
		{"four initials", func(in *input) { in.Initials = "abcd" }, "one to three initials"},
		{"three initials of three bytes", func(in *input) { in.Initials = "山田太" }, ""},
		{"a title too long", func(in *input) { in.RoleTitle = strings.Repeat("é", 101) }, "Give a title"},
		{"an address with a space", func(in *input) { in.Email = "a b@example.test" }, "not an email address"},
		{"an address with two signs", func(in *input) { in.Email = "a@b@example.test" }, "not an email address"},
		{"an address of 255 bytes", func(in *input) { in.Email = strings.Repeat("a", 242) + "@example.test" }, "too long"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := good
			tc.edit(&in)
			if got := in.checkPerson(); (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
	t.Run("what is kept is trimmed and in capitals", func(t *testing.T) {
		in := input{DisplayName: " Ann Lee\n", Initials: " éa ", RoleTitle: "\tClerk ", Email: " a@example.test "}
		if why := in.checkPerson(); why != "" || in.DisplayName != "Ann Lee" || in.Initials != "ÉA" || in.RoleTitle != "Clerk" || in.Email != "a@example.test" {
			t.Errorf("%q %+v", why, in)
		}
	})
}

func TestAccountListsAsText(t *testing.T) {
	a := &admin{config: roles.Workspace()}
	for _, tc := range []struct{ name, got, want string }{
		{"no names", list(nil), "none"},
		{"two names", list([]string{"a", "b"}), "a, b"},
		{"a role outside the workspace", a.label("account_manager"), "Account manager"},
		{"a role nobody knows is its own name", a.label("night_owl"), "night_owl"},
		{"roles in the order given", a.labels([]string{"night_owl", "account_manager"}), "night_owl, Account manager"},
		{"no role", a.labelOrNone(""), "none"},
		{"a role or none", a.labelOrNone("account_manager"), "Account manager"},
		{"the first of each", strings.Join(distinct([]string{"b", "a", "b", "A"}), " "), "b a A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	t.Run("no list is an empty list, not a missing one", func(t *testing.T) {
		if distinct[string](nil) == nil {
			t.Error("nil reaches SQL as NULL")
		}
	})
	t.Run("empty text is left out", func(t *testing.T) {
		if some("") != nil || len(some("a")) != 1 || optional("") != nil || *optional(" ") != " " {
			t.Error("some or optional")
		}
	})
}

func TestDuplicateNames(t *testing.T) {
	for code, want := range map[string]bool{"23505": true, "23503": false, "": false} {
		if got := uniqueViolation(fmt.Errorf("insert: %w", &pgconn.PgError{Code: code})); got != want {
			t.Errorf("%s: %v", code, got)
		}
	}
	if uniqueViolation(errors.New("23505")) || uniqueViolation(nil) {
		t.Error("text taken for a code")
	}
	if violated(fmt.Errorf("insert: %w", &pgconn.PgError{ConstraintName: "app_user_pkey"})) != "app_user_pkey" || violated(errors.New("app_user_pkey")) != "" {
		t.Error("violated")
	}
}
