package devserver

import (
	"openxcms/internal/api"
	"openxcms/internal/devdata"
)

// searchAddresses finds example parties by address, for whom the API would
// (internal/api/addresssearch.go): never one who is, or shares a name with
// someone who is, in a confidential case or one with a protection order.
func (s *Server) searchAddresses(u user, q string) []searchResult {
	out := []searchResult{}
	a := s.accessOf(u)
	if a == nil || !api.AddressQuery(q) || !u.has(api.SearchAddresses) && !a.role.HasPermission(api.SearchAddresses) || !a.role.CanViewField(s.cfg.Roles, "party", "address") {
		return out
	}
	all := s.allRecords
	hidden := map[string]bool{}
	for _, c := range all.Cases {
		risk := c.Confidential
		for _, o := range exampleOrders(c, "-") {
			risk = risk || o["kind"] == "Protection order"
		}
		for _, p := range c.Parties {
			if risk {
				hidden[all.parties[p.PartyID].Name()] = true
			}
		}
	}
	for _, p := range all.Parties {
		cases := all.CasesOf(p.ID)
		if len(out) == searchLimit || len(cases) == 0 || hidden[p.Name()] || !matches(q, devdata.AddressOf(p.ID, 0)) {
			continue
		}
		c := all.Cases[cases[0]]
		out = append(out, searchResult{Kind: "party", ID: p.ID, KindLabel: "Party", Title: p.Name(), Subtitle: c.Number, Icon: "person", CaseID: c.ID})
	}
	return out
}
