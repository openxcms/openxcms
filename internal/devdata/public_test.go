package devdata

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var fixture = Generate(7, 3000)

func TestCalendarIsDeterministicAndLeavesCasesUnchanged(t *testing.T) {
	a := Generate(7, 3000)
	if len(a.Hearings) < 3000 || len(a.ProtectiveOrders) == 0 {
		t.Fatalf("%d hearings, %d protective orders", len(a.Hearings), len(a.ProtectiveOrders))
	}
	if a.Hearings[77] != fixture.Hearings[77] || a.ProtectiveOrders[3] != fixture.ProtectiveOrders[3] || a.Cases[5].County != fixture.Cases[5].County {
		t.Fatal("same seed gave a different calendar")
	}
	future, weekend := 0, 0
	for _, h := range a.Hearings {
		if h.Start.After(FixtureNow) {
			future++
		}
		if d := h.Start.Weekday(); d == time.Saturday || d == time.Sunday {
			weekend++
		}
	}
	if future == 0 || weekend != 0 {
		t.Fatalf("%d upcoming hearings, %d on weekends", future, weekend)
	}
	seen := map[string]bool{}
	for _, o := range a.ProtectiveOrders {
		if seen[o.Number] || !strings.HasPrefix(o.Number, "PO-") {
			t.Fatalf("protective order number %q", o.Number)
		}
		seen[o.Number] = true
	}
}

// Confidential records, and every record of an unpublished practice area,
// are absent from the public projection: from records, search, and the
// party histories, so search does not reveal that they exist.
func TestPublicProjectionLeavesOutRestrictedRecords(t *testing.T) {
	pub := fixture.Public(DefaultPublicPolicy)
	restricted := map[string]bool{}
	for _, c := range fixture.Cases {
		allowed := !c.Confidential && (c.Practice == "criminal" || c.Practice == "civil" || c.Practice == "probate")
		_, ok := pub.Case(c.ID)
		if ok != allowed {
			t.Fatalf("case %s (%s, confidential %t): public %t", c.Number, c.Practice, c.Confidential, ok)
		}
		if !allowed {
			restricted[c.ID] = true
			restricted[c.Number] = true
			if hits, _ := pub.Search(c.Number, 50); len(hits) > 0 {
				for _, h := range hits {
					if h.CaseNumber == c.Number {
						t.Fatalf("search for restricted case %s found %+v", c.Number, h)
					}
				}
			}
		}
	}
	for _, p := range pub.Parties {
		for _, pc := range p.Cases {
			if restricted[pc.CaseID] {
				t.Fatalf("party %s lists restricted case %s", p.Name, pc.Number)
			}
		}
	}
	for _, h := range pub.Hearings {
		if restricted[h.CaseID] {
			t.Fatalf("hearing %s of restricted case %s is public", h.ID, h.CaseNumber)
		}
	}
	// A party only in family cases is not public at all.
	for _, p := range fixture.Parties {
		cases := fixture.CasesOf(p.ID)
		if len(cases) == 1 && fixture.Cases[cases[0]].Practice == "family" {
			if _, ok := pub.Parties[p.ID]; ok {
				t.Fatalf("family-only party %s is public", p.Name())
			}
			break
		}
	}
}

// A protective order shows its status and dates, never its parties, case, or case number.
func TestPublicProtectiveOrdersHaveNoNamesOrCase(t *testing.T) {
	pub := fixture.Public(DefaultPublicPolicy)
	if len(pub.Orders) != len(fixture.ProtectiveOrders) {
		t.Fatalf("%d public orders of %d", len(pub.Orders), len(fixture.ProtectiveOrders))
	}
	byCase := map[string]Case{}
	for _, c := range fixture.Cases {
		byCase[c.ID] = c
	}
	names := map[string]string{}
	for _, p := range fixture.Parties {
		names[p.ID] = p.Name()
	}
	for _, o := range fixture.ProtectiveOrders {
		c := byCase[o.CaseID]
		po := pub.Orders[o.Number]
		hits, _ := pub.Search(o.Number, 5)
		raw, _ := json.Marshal(struct {
			O *PublicOrder
			H []PublicHit
		}{po, hits})
		js := string(raw)
		for _, leak := range []string{c.ID, c.Number, c.Caption} {
			if strings.Contains(js, leak) {
				t.Fatalf("order %s discloses %q", o.Number, leak)
			}
		}
		for _, pt := range c.Parties {
			if strings.Contains(js, names[pt.PartyID]) {
				t.Fatalf("order %s discloses party %q", o.Number, names[pt.PartyID])
			}
		}
		if len(hits) == 0 || hits[0].Kind != "po" || hits[0].ID != o.Number {
			t.Fatalf("search for %s: %+v", o.Number, hits)
		}
	}
	if none := fixture.Public(PublicPolicy{Practices: []string{"civil"}}); len(none.Orders) != 0 {
		t.Fatal("orders published without the policy")
	}
}

func TestPublicSearchRanksAndCounts(t *testing.T) {
	pub := fixture.Public(DefaultPublicPolicy)
	c := pub.Cases[10]
	hits, total := pub.Search(strings.ReplaceAll(c.Number, "-", ""), 10)
	if total == 0 || hits[0].Kind != "case" || hits[0].ID != c.ID {
		t.Fatalf("case number search: %+v", hits)
	}
	// The case's hearings follow it.
	if len(c.Hearings) > 0 && (len(hits) < 2 || hits[1].Kind != "hearing" || hits[1].CaseNumber != c.Number) {
		t.Fatalf("hearings of %s: %+v", c.Number, hits)
	}
	party := c.Parties[0]
	hits, _ = pub.Search(strings.ToLower(party.Name), 50)
	found := false
	for _, h := range hits {
		found = found || h.Kind == "party" && h.ID == party.PartyID
	}
	if !found {
		t.Fatalf("party %s not found", party.Name)
	}
	if hits, total := pub.Search("   ", 10); len(hits) != 0 || total != 0 {
		t.Fatal("blank search found records")
	}
	if hits, total := pub.Search("smith", 3); len(hits) > 3 || total < len(hits) {
		t.Fatalf("limit: %d hits of %d", len(hits), total)
	}
}

func TestPublicAdvancedSearch(t *testing.T) {
	pub := fixture.Public(DefaultPublicPolicy)
	from, to := time.Date(2025, 1, 1, 0, 0, 0, 0, CourtZone), time.Date(2025, 3, 31, 0, 0, 0, 0, CourtZone)
	hits, total := pub.Advanced(AdvancedQuery{Kind: "case", From: from, To: to, County: "Harrow"}, 1000)
	if total == 0 || total != len(hits) {
		t.Fatalf("cases filed in Harrow in early 2025: %d of %d", len(hits), total)
	}
	for _, h := range hits {
		if h.Kind != "case" || h.County != "Harrow" || h.Date < "2025-01-01" || h.Date > "2025-03-31" {
			t.Fatalf("hit outside the filters: %+v", h)
		}
	}
	for i := 1; i < len(hits); i++ {
		if hits[i].Date > hits[i-1].Date {
			t.Fatal("not newest first")
		}
	}
	// Text narrows; kinds stay separate.
	name := pub.Cases[0].Parties[0].Name
	hits, _ = pub.Advanced(AdvancedQuery{Kind: "party", Text: name}, 100)
	if len(hits) == 0 {
		t.Fatalf("party %s not found", name)
	}
	for _, h := range hits {
		if h.Kind != "party" {
			t.Fatalf("party search returned %+v", h)
		}
	}
	hits, _ = pub.Advanced(AdvancedQuery{Kind: "hearing", County: "Alder"}, 50)
	for _, h := range hits {
		if h.Kind != "hearing" || h.County != "Alder" {
			t.Fatalf("hearing search returned %+v", h)
		}
	}
	hits, _ = pub.Advanced(AdvancedQuery{Kind: "po", From: from, To: to}, 100)
	for _, h := range hits {
		if h.Kind != "po" || h.Date < "2025-01-01" || h.Date > "2025-03-31" {
			t.Fatalf("order search returned %+v", h)
		}
	}
}
