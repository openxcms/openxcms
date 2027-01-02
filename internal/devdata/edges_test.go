package devdata

import (
	"testing"
	"time"
)

func panics(f func()) (did bool) {
	defer func() { did = recover() != nil }()
	f()
	return false
}

func TestFixedValuesMustBeRight(t *testing.T) {
	if !panics(func() { mustTime("2027-02-30T00:00:00Z") }) || !panics(func() { mustZone("America/Atlantis") }) {
		t.Error("a wrong constant went unnoticed")
	}
	if mustZone("America/Los_Angeles") == nil {
		t.Error("no zone")
	}
}

func TestPracticeStates(t *testing.T) {
	if PracticeStates("admiralty") != nil || PracticeStates("Probate") != nil {
		t.Error("states for a practice that does not exist")
	}
	s := PracticeStates("probate")
	if len(s) == 0 {
		t.Fatal("no probate states")
	}
	s[0] = "changed"
	if PracticeStates("probate")[0] == "changed" {
		t.Error("a caller can change the shared list")
	}
}

// An advanced search for an unknown kind, or for parties whose cases are all
// outside the dates asked for, finds nothing.
func TestAdvancedSearchFindsNothing(t *testing.T) {
	p := Generate(3, 200).Public(PublicPolicy{Practices: []string{"civil", "probate"}})
	long := time.Date(1850, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, q := range []AdvancedQuery{{Kind: "party", To: long}, {Kind: "casé"}, {Kind: ""}} {
		if hits, n := p.Advanced(q, 10); n != 0 || len(hits) != 0 {
			t.Errorf("%+v: %d hits", q, n)
		}
	}
}

// A party with no case is not in the search index.
func TestIndexLeavesOutPartiesWithoutCases(t *testing.T) {
	d := Generate(3, 50)
	d.Parties = append(d.Parties, Party{ID: "loner", GivenName: "Quillon", Family: "Zyxwvut"})
	if hits := NewIndex(d).Search("zyxwvut", 10); len(hits) != 0 {
		t.Errorf("%+v", hits)
	}
}
