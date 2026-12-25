package api

import "testing"

func TestTableRulesFollowRoles(t *testing.T) {
	for _, c := range []struct {
		role, table string
		want        bool
	}{
		{"system_admin", "court_case", true}, {"system_admin", "payment", true}, {"system_admin", "party_address", true},
		{"system_admin", "audit_entry", false}, {"system_admin", "outbox", false},
		{"examiner", "court_case", true}, {"examiner", "payment", false},
		{"judge", "party_name", true}, {"judge", "party_address", false},
	} {
		if got := tableRules[c.table].allows([]string{c.role}); got != c.want {
			t.Errorf("%s reads %s: %v", c.role, c.table, got)
		}
	}
}
