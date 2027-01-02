package civil

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/ledger"
)

var labels = map[string]string{
	"default": "Default", "summary": "Summary", "trial": "After trial", "stipulated": "Stipulated", "arbitration": "Arbitration award",
	"execution": "Execution", "garnishment": "Garnishment",
}

// View is what a civil case shows a reader besides its docket: each
// defendant's service and response, the judgments with what is still owed,
// and the writs issued on them (docs/requirements/ui.md, UI-01).
func View(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, name func(string) string, _ calendar.Date) (map[string]any, error) {
	stored, err := ServiceStore{}.Load(ctx, tx, caseID)
	if err != nil {
		return nil, err
	}
	service := []map[string]any{}
	for _, v := range stored {
		s, ok := v.(Service)
		if !ok {
			continue
		}
		row := map[string]any{"defendant": name(s.Defendant), "method": strings.ReplaceAll(s.Method, "_", " "), "served": "", "answered": "", "standing": "Not served"}
		if s.Served() {
			row["served"], row["standing"] = s.ServedOn.String(), "Response awaited"
		}
		switch {
		case s.Answered():
			row["answered"], row["standing"] = s.AnsweredOn.String(), "Answered"
		case s.Defaulted():
			row["standing"] = "In default"
		case s.DefaultRequested:
			row["standing"] = "Default requested"
		}
		service = append(service, row)
	}
	byText(service, "defendant")
	stored, err = JudgmentStore{}.Load(ctx, tx, caseID)
	if err != nil {
		return nil, err
	}
	judgments := []map[string]any{}
	creditors := map[string]string{}
	for _, v := range stored {
		j, ok := v.(Judgment)
		if !ok {
			continue
		}
		var debtors []string
		for _, d := range j.Debtors {
			debtors = append(debtors, name(d.Participant))
		}
		standing := "Unsatisfied"
		if j.Satisfied() {
			standing = "Satisfied"
		}
		creditors[j.ID] = name(j.Creditor)
		judgments = append(judgments, map[string]any{"kind": labels[j.Kind], "creditor": name(j.Creditor), "debtors": strings.Join(debtors, ", "),
			"entered": j.EnteredOn.String(), "standing": standing, "open": !j.Satisfied(),
			"total": ledger.Money{Amount: j.Total(), Currency: j.Currency}, "balance": ledger.Money{Amount: j.Balance(), Currency: j.Currency}})
	}
	byText(judgments, "entered")
	stored, err = WritStore{}.Load(ctx, tx, caseID)
	if err != nil {
		return nil, err
	}
	writs := []map[string]any{}
	for _, v := range stored {
		w, ok := v.(Writ)
		if !ok {
			continue
		}
		returned := "Outstanding"
		if !w.ReturnedOn.IsZero() {
			returned = "Returned " + w.ReturnedOn.String()
		}
		writs = append(writs, map[string]any{"kind": labels[w.Kind], "against": name(w.Against), "creditor": creditors[w.Judgment], "issued": w.IssuedOn.String(), "standing": returned})
	}
	byText(writs, "issued")
	return map[string]any{"service": service, "judgments": judgments, "writs": writs}, nil
}

func byText(rows []map[string]any, key string) {
	slices.SortStableFunc(rows, func(a, b map[string]any) int { return strings.Compare(a[key].(string), b[key].(string)) })
}
