package devdata

import (
	"strings"
	"testing"
	"time"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestGenerateIsDeterministicAndSized(t *testing.T) {
	a, b := Generate(7, 5000), Generate(7, 5000)
	if len(a.Cases) != 5000 {
		t.Fatalf("cases = %d", len(a.Cases))
	}
	if len(a.Parties) < 9000 {
		t.Fatalf("parties = %d, want several thousand", len(a.Parties))
	}
	if a.Cases[123].Number != b.Cases[123].Number || a.Parties[999].Name() != b.Parties[999].Name() {
		t.Fatal("same seed gave different data")
	}
	seen := map[string]bool{}
	for i, c := range a.Cases {
		if seen[c.Number] {
			t.Fatalf("duplicate case number %s", c.Number)
		}
		seen[c.Number] = true
		if i > 0 && c.Opened.After(a.Cases[i-1].Opened) {
			t.Fatal("cases are not newest first")
		}
		if len(c.Parties) == 0 || len(c.Docket) < 2 || c.Caption == "" {
			t.Fatalf("incomplete case %+v", c)
		}
	}
	shared := 0
	for _, p := range a.Parties {
		if len(a.CasesOf(p.ID)) > 1 {
			shared++
		}
	}
	if shared == 0 {
		t.Fatal("no party appears in more than one case")
	}
}

func TestCaseNumbersFollowOpeningOrder(t *testing.T) {
	d := Generate(3, 800)
	last := map[string]time.Time{}
	for i := len(d.Cases) - 1; i >= 0; i-- { // oldest first
		c := d.Cases[i]
		key := c.Number[:7]
		if c.Opened.Before(last[key]) {
			t.Fatalf("%s opened before an earlier-numbered case", c.Number)
		}
		last[key] = c.Opened
	}
}

func TestSearch(t *testing.T) {
	d := Generate(7, 5000)
	ix := NewIndex(d)
	c := d.Cases[42]
	var party Party
	for _, x := range d.Parties {
		if x.ID == c.Parties[0].PartyID {
			party = x
		}
	}
	cases := []struct {
		q       string
		wantID  string
		anyKind string
	}{
		{c.Number, c.ID, "case"},                                    // full case number
		{strings.ReplaceAll(c.Number, "-", ""), c.ID, "case"},       // without dashes
		{strings.ToLower(c.Number[:10]), "", "case"},                // prefix
		{party.GivenName[:3] + " " + party.Family[:3], "", "party"}, // partial first and last name
	}
	for _, tc := range cases {
		hits := ix.Search(tc.q, 12)
		if len(hits) == 0 {
			t.Fatalf("%q: no hits", tc.q)
		}
		if tc.wantID != "" && hits[0].CaseID != tc.wantID {
			t.Errorf("%q: first hit %+v, want case %s", tc.q, hits[0], tc.wantID)
		}
		found := false
		for _, h := range hits {
			found = found || h.Kind == tc.anyKind
		}
		if !found {
			t.Errorf("%q: no %s hit in %+v", tc.q, tc.anyKind, hits)
		}
	}
	if len(ix.Search("zzzzqq", 12)) != 0 || len(ix.Search("   ", 12)) != 0 {
		t.Error("nonsense or blank query matched")
	}
	if got := len(ix.Search("a", 12)); got != 12 {
		t.Errorf("limit: got %d hits, want 12", got)
	}
}

func BenchmarkSearchPerKeypress(b *testing.B) {
	ix := NewIndex(Generate(7, 5000))
	for i := 0; i < b.N; i++ {
		ix.Search("mar", 12)
	}
}
