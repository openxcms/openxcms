// Package domain gathers the practice-specific packages for the processes
// that run every practice: the command processor and the simulator.
package domain

import (
	"context"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/domain/civil"
	"openxcms/internal/domain/criminal"
	"openxcms/internal/domain/family"
	"openxcms/internal/domain/guardianship"
	"openxcms/internal/domain/probate"
	"openxcms/internal/engine"
)

// UseCases is the registry of every practice's named, versioned use cases.
func UseCases() *engine.Registry {
	r, err := engine.NewRegistry(slices.Concat(guardianship.UseCases(), civil.UseCases(), criminal.UseCases(), family.UseCases(), probate.UseCases())...)
	if err != nil {
		panic(err)
	}
	return r
}

// views are what each practice shows of a case besides its docket. A
// practice without one, or a case with nothing recorded yet, shows none.
var views = map[string]func(context.Context, pgx.Tx, uuid.UUID, func(string) string, calendar.Date) (map[string]any, error){
	"criminal": criminal.View, "civil": civil.View, "guardianship_conservatorship": guardianship.View, "family": family.View, "probate": probate.View,
}

// View reads the practice's own facts about a case as rows for a screen,
// such as charges or judgments. name gives a participant's name by key, and
// today is the court's date.
func View(ctx context.Context, tx pgx.Tx, practice string, caseID uuid.UUID, name func(string) string, today calendar.Date) (map[string]any, error) {
	view := views[practice]
	if view == nil {
		return map[string]any{}, nil
	}
	return view(ctx, tx, caseID, name, today)
}

// Concern is something in a filed form its reviewer should look at.
type Concern = guardianship.Concern

// concerns are the filed forms whose figures are compared for a reviewer.
var concerns = map[string]func(form, prior map[string]string) []Concern{guardianship.AccountForm: guardianship.AccountConcerns}

// ConcernForms are the codes of the forms Concerns reads.
func ConcernForms() []string { return slices.Sorted(maps.Keys(concerns)) }

// Concerns are what a reviewer should look at in a filed form, given its
// answers and those of the last accepted one in the same case, or nil.
func Concerns(form string, values, prior map[string]string) []Concern {
	f := concerns[form]
	if f == nil {
		return nil
	}
	return f(values, prior)
}
