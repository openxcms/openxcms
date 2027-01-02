package criminal

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/domain/standing"
)

var labels = map[string]string{
	"felony": "Felony", "misdemeanor": "Misdemeanor", "infraction": "Infraction",
	"not_guilty": "Not guilty", "guilty": "Guilty", "no_contest": "No contest",
	"convicted_plea": "Convicted by plea", "convicted_trial": "Convicted at trial", "acquitted": "Acquitted", "dismissed": "Dismissed",
	"nolle_prosequi": "Not prosecuted", "deferred_judgment": "Judgment deferred", "paid_without_appearance": "Paid without appearance",
}

// View is what a criminal case shows a reader besides its docket: each
// count with its present charge, plea, result and sentence, and the time
// excluded from the speedy trial deadline (docs/requirements/ui.md, UI-01).
func View(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, name func(string) string, today calendar.Date) (map[string]any, error) {
	stored, err := Store{}.Load(ctx, tx, caseID)
	if err != nil {
		return nil, err
	}
	var counts []Count
	for _, v := range stored {
		if c, ok := v.(Count); ok {
			counts = append(counts, c)
		}
	}
	slices.SortFunc(counts, func(a, b Count) int {
		if n := strings.Compare(name(a.Defendant), name(b.Defendant)); n != 0 {
			return n
		}
		return a.Number - b.Number
	})
	numbers := map[string]int{}
	for _, c := range counts {
		numbers[c.ID] = c.Number
	}
	charges, sentences := []map[string]any{}, []map[string]any{}
	for _, c := range counts {
		row := map[string]any{"count": c.Number, "defendant": name(c.Defendant), "statute": c.Current.Statute, "level": labels[c.Current.Level],
			"offenseDate": c.OffenseDate.String(), "plea": "", "result": "Open", "amendedFrom": "", "open": c.Open()}
		if c.Original != c.Current {
			row["amendedFrom"] = c.Original.Statute + " · " + labels[c.Original.Level]
		}
		if n := len(c.Pleas); n > 0 {
			row["plea"] = labels[c.Pleas[n-1].Plea]
		}
		if d := c.Disposition; d != nil {
			row["result"], row["resultOn"] = labels[d.Kind], d.On.String()
		}
		charges = append(charges, row)
		if s := c.Sentence; s != nil {
			sentences = append(sentences, map[string]any{"count": c.Number, "defendant": name(c.Defendant), "imposed": s.On.String(), "terms": s.terms(numbers)})
		}
	}
	excluded, err := ExcludedStore{}.Load(ctx, tx, caseID)
	if err != nil {
		return nil, err
	}
	periods := []map[string]any{}
	for _, v := range excluded {
		p, ok := v.(Excluded)
		if !ok || !p.VoidedOn.IsZero() {
			continue
		}
		through, last := "Still running", today
		if !p.LastDay.IsZero() {
			through, last = p.LastDay.String(), p.LastDay
		}
		periods = append(periods, map[string]any{"from": p.FirstDay.String(), "through": through, "running": p.LastDay.IsZero(),
			"days": max(0, p.FirstDay.DaysUntil(last)+1), "defendant": name(p.Defendant), "reason": p.Reason})
	}
	slices.SortFunc(periods, func(a, b map[string]any) int { return strings.Compare(a["from"].(string), b["from"].(string)) })
	orders, err := standing.View(ctx, tx, caseID, name, today)
	return map[string]any{"charges": charges, "sentences": sentences, "excludedTime": periods, "standingOrders": orders}, err
}

// terms says a sentence in words, such as "180 days in jail, 150 suspended;
// 12 months of probation; fine $500.00".
func (s Sentence) terms(numbers map[string]int) string {
	var out []string
	if s.JailDays > 0 {
		t := fmt.Sprintf("%d days in jail", s.JailDays)
		if s.SuspendedDays > 0 {
			t += fmt.Sprintf(", %d suspended", s.SuspendedDays)
		}
		if s.CreditDays > 0 {
			t += fmt.Sprintf(", %d days of credit", s.CreditDays)
		}
		out = append(out, t)
	}
	if s.ProbationMonths > 0 {
		out = append(out, fmt.Sprintf("%d months of probation", s.ProbationMonths))
	}
	if s.FineMinor > 0 {
		out = append(out, "fine "+amount(s.FineMinor, s.Currency))
	}
	if s.RestitutionMinor > 0 {
		out = append(out, "restitution "+amount(s.RestitutionMinor, s.Currency))
	}
	if n := numbers[s.ConsecutiveTo]; s.ConsecutiveTo != "" && n > 0 {
		out = append(out, fmt.Sprintf("after the sentence on count %d", n))
	}
	return strings.Join(out, "; ")
}

func amount(minor int64, currency string) string {
	if currency == "USD" {
		return fmt.Sprintf("$%d.%02d", minor/100, minor%100)
	}
	return fmt.Sprintf("%d.%02d %s", minor/100, minor%100, currency)
}
