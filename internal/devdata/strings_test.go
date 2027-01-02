package devdata

import (
	"slices"
	"strings"
	"testing"
)

func TestSearchText(t *testing.T) {
	d := Generate(7, 300)
	ix := NewIndex(d)
	t.Run("words keep their dashes and accents", func(t *testing.T) {
		if got := words("In re: Ruiz-Soto, JOSÉ (2027)"); !slices.Equal(got, []string{"in", "re", "ruiz-soto", "josé", "2027"}) {
			t.Errorf("%q", got)
		}
	})
	for _, tc := range []struct {
		name          string
		terms, tokens []string
		rank          int
		ok            bool
	}{
		{"a case number comes first", []string{"gc-20"}, []string{"estate", "gc-2027-1"}, 0, true},
		{"then the first word", []string{"est"}, []string{"estate", "gc-1"}, 1, true},
		{"then any other word", []string{"ru"}, []string{"estate", "ruiz"}, 2, true},
		{"one word that is missing", []string{"est", "zz"}, []string{"estate"}, 0, false},
		{"the middle of a word is not its start", []string{"state"}, []string{"estate"}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rank, ok := match(tc.terms, tc.tokens); rank != tc.rank || ok != tc.ok {
				t.Errorf("%d %v", rank, ok)
			}
		})
	}
	t.Run("a number is found in small letters without its dashes", func(t *testing.T) {
		c := d.Cases[3]
		hits := ix.Search(strings.ToLower(strings.ReplaceAll(c.Number, "-", "")), 5)
		if len(hits) == 0 || hits[0].ID != c.ID {
			t.Errorf("%+v", hits)
		}
	})
	t.Run("no room for results", func(t *testing.T) {
		if ix.Search("a", 0) != nil || ix.Search("!?", 5) != nil {
			t.Error("found something")
		}
	})
	t.Run("the published test values of the hash", func(t *testing.T) {
		if Hash("") != 0xcbf29ce484222325 || Hash("a") != 0xaf63dc4c8601ec8c || Hash("foobar") != 0x85944171f73967e8 {
			t.Error("FNV-1a")
		}
	})
	t.Run("a person has the same former name every time", func(t *testing.T) {
		if a, b := FormerFamilyName("p1"), FormerFamilyName("p1"); a != b || !slices.Contains(familyNames, a) {
			t.Error(a, b)
		}
	})
	t.Run("numbers as text", func(t *testing.T) {
		if itoa(0)+itoa(9)+itoa(10)+itoa(2027) != "09102027" {
			t.Error(itoa(2027))
		}
	})
}
