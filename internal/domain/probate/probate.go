// Package probate holds the use cases particular to a decedent's estate. So
// far they are the letters that give a personal representative authority
// (docs/requirements/probate.md). Inventories, claims, and accounts of an
// estate are not modeled yet.
package probate

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/domain/standing"
	"openxcms/internal/engine"
)

// UseCases are this package's use cases.
func UseCases() []engine.UseCase {
	return []engine.UseCase{
		standing.Begin{UseCase: "probate.IssueLetters", Kind: standing.Letters, Roles: []string{"personal_representative"}},
		standing.End{UseCase: "probate.EndLetters", Kind: standing.Letters, Reasons: []string{"discharged", "removed", "resigned"}},
	}
}

// View is what a probate case shows a reader besides its docket.
func View(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, name func(string) string, today calendar.Date) (map[string]any, error) {
	list, err := standing.View(ctx, tx, caseID, name, today)
	return map[string]any{"standingOrders": list}, err
}
