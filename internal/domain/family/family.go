// Package family holds the use cases particular to family cases. So far they
// are protection orders (docs/requirements/family.md). Custody and support
// orders are not modeled yet.
package family

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/domain/standing"
	"openxcms/internal/engine"
)

// UseCases are this package's use cases. The order is for the restrained
// person, and its last day is on the order.
func UseCases() []engine.UseCase {
	return []engine.UseCase{
		standing.Begin{UseCase: "family.IssueProtectionOrder", Kind: standing.ProtectionOrder, Roles: []string{"respondent", "parent"}, Until: true},
		standing.Serve{UseCase: "family.ServeProtectionOrder", Kind: standing.ProtectionOrder},
		standing.End{UseCase: "family.EndProtectionOrder", Kind: standing.ProtectionOrder, Reasons: []string{"dismissed", "replaced", "terminated"}},
	}
}

// View is what a family case shows a reader besides its docket.
func View(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, name func(string) string, today calendar.Date) (map[string]any, error) {
	list, err := standing.View(ctx, tx, caseID, name, today)
	return map[string]any{"standingOrders": list}, err
}
