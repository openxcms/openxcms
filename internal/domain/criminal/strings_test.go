package criminal

import "testing"

// A sentence as the case page reads it out.
func TestSentenceText(t *testing.T) {
	counts := map[string]int{"count-p1-2": 2}
	for _, tc := range []struct {
		name string
		s    Sentence
		want string
	}{
		{"all of it, in order", Sentence{JailDays: 90, SuspendedDays: 30, CreditDays: 5, ProbationMonths: 12, FineMinor: 50005, RestitutionMinor: 7, Currency: "USD", ConsecutiveTo: "count-p1-2"},
			"90 days in jail, 30 suspended, 5 days of credit; 12 months of probation; fine $500.05; restitution $0.07; after the sentence on count 2"},
		{"credit without jail says nothing", Sentence{CreditDays: 5, SuspendedDays: 3}, ""},
		{"after a count that is not there", Sentence{ProbationMonths: 1, ConsecutiveTo: "count-p1-9"}, "1 months of probation"},
		{"another currency", Sentence{FineMinor: 100, Currency: "EUR"}, "fine 1.00 EUR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.s.terms(counts); got != tc.want {
				t.Errorf("%q", got)
			}
		})
	}
	t.Run("a count's ID is not shared by two people", func(t *testing.T) {
		if countID("p1", 12) != "count-p1-12" || countID("p-1", 1) == countID("p", 11) {
			t.Error(countID("p1", 12))
		}
	})
}
