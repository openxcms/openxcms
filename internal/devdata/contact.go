package devdata

import (
	"fmt"
	"hash/fnv"
	"time"
)

// Fictional streets and towns for party addresses. Phone numbers use the
// 555-0100 to 555-0199 range, which is reserved for fiction.
var (
	streets = []string{"Alder", "Birch", "Cedar Hollow", "Dogwood", "Elm Ridge", "Fernbank", "Granite", "Harbor View", "Juniper", "Kestrel", "Larkspur", "Millbrook", "Northgate", "Orchard", "Pinecrest", "Quarry", "Riverbend", "Sycamore", "Thistle", "Willow Run"}
	kinds   = []string{"St", "Ave", "Rd", "Ln", "Way", "Ct"}
	towns   = []string{"Riverbend", "Cold Spring", "Marlow Falls", "East Haddon", "Port Avery", "Linden Grove"}
)

// Hash is a stable number for an ID, for deterministic fixture details.
func Hash(id string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	return h.Sum64()
}

// AddressOf is a party's fictional address. Variant 0 is the current one;
// other variants are earlier addresses.
func AddressOf(partyID string, variant uint64) string {
	n := Hash(partyID) + variant*7919
	return fmt.Sprintf("%d %s %s, %s", 100+n%9800, streets[n/7%uint64(len(streets))], kinds[n/11%uint64(len(kinds))], towns[n/13%uint64(len(towns))])
}

// PhoneOf is a party's fictional phone number; variant as for AddressOf.
func PhoneOf(partyID string, variant uint64) string {
	n := Hash(partyID) + variant*104729
	return fmt.Sprintf("(%03d) 555-01%02d", 200+n%700, n/700%100)
}

// PracticeStates lists a practice area's case states in their usual order.
func PracticeStates(practice string) []string {
	for _, p := range practices {
		if p.key == practice {
			return append([]string(nil), p.states...)
		}
	}
	return nil
}

// Judges lists the fictional judicial officers cases are assigned to.
func Judges() []string { return append([]string(nil), judges...) }

// FormerFamilyName is a plausible earlier family name for a party whose name changed.
func FormerFamilyName(partyID string) string {
	return familyNames[Hash(partyID)/17%uint64(len(familyNames))]
}

// FixtureNow is the generated data's "today": the latest case opens the day before.
var FixtureNow = mustTime("2027-03-16T17:00:00-07:00")

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}
