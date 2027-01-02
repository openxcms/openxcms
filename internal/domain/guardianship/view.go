package guardianship

import (
	"context"
	"slices"
	str "strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
)

// View is what a guardianship or conservatorship shows a reader besides its
// docket: who was appointed, over whom, with which powers, and from when to
// when (docs/requirements/ui.md, UI-01).
func View(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, name func(string) string, today calendar.Date) (map[string]any, error) {
	stored, err := Store{}.Load(ctx, tx, caseID)
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, v := range stored {
		a, ok := v.(Appointment)
		if !ok {
			continue
		}
		who := make([]string, len(a.Fiduciaries))
		for i, f := range a.Fiduciaries {
			who[i] = name(f)
		}
		standing, until := "In effect", ""
		if !a.Until.IsZero() {
			until = a.Until.String()
		}
		switch {
		case today.Before(a.From):
			standing = "Not yet in effect"
		case !a.Active(today):
			standing = "Ended"
		}
		powers := make([]string, len(a.Powers))
		for i, p := range a.Powers {
			powers[i] = str.ReplaceAll(p, "_", " ")
		}
		rows = append(rows, map[string]any{"fiduciaries": str.Join(who, ", "), "person": name(a.ProtectedPerson), "powers": str.Join(powers, ", "),
			"from": a.From.String(), "until": until, "standing": standing})
	}
	slices.SortFunc(rows, func(a, b map[string]any) int { return str.Compare(a["from"].(string), b["from"].(string)) })
	return map[string]any{"appointments": rows}, nil
}
