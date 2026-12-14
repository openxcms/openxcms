package civil

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

// dateArg is a date as a query argument: nil when unset.
func dateArg(d calendar.Date) *string {
	if d.IsZero() {
		return nil
	}
	s := d.String()
	return &s
}

func dateOrZero(s *string) (calendar.Date, error) {
	if s == nil {
		return calendar.Date{}, nil
	}
	return calendar.ParseDate(*s)
}

func docArg(s string) *uuid.UUID {
	if id, err := uuid.Parse(s); err == nil {
		return &id
	}
	return nil
}

// ServiceStore keeps service records in civil_service (migration 0022).
type ServiceStore struct{}

func (ServiceStore) Kind() string { return ServiceKind }

func (ServiceStore) Load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT defendant, served_on::text, COALESCE(method, ''), answered_on::text, default_requested, default_entered_on::text
		FROM civil_service WHERE case_id = $1`, caseID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var s Service
		var served, answered, defaulted *string
		if err := r.Scan(&s.Defendant, &served, &s.Method, &answered, &s.DefaultRequested, &defaulted); err != nil {
			return struct{}{}, err
		}
		var e1, e2, e3 error
		s.ServedOn, e1 = dateOrZero(served)
		s.AnsweredOn, e2 = dateOrZero(answered)
		s.DefaultEnteredOn, e3 = dateOrZero(defaulted)
		if err := firstErr(e1, e2, e3); err != nil {
			return struct{}{}, err
		}
		s.ID = serviceID(s.Defendant)
		out[s.ID] = s
		return struct{}{}, nil
	})
	return out, err
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func (ServiceStore) Save(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, eventID int64, r engine.Record) error {
	s, ok := r.Value.(Service)
	if !ok {
		return fmt.Errorf("civil: record %s is %T", r.ID, r.Value)
	}
	_, err := tx.Exec(ctx, `INSERT INTO civil_service (case_id, defendant, served_on, method, answered_on, default_requested, default_entered_on, case_event_id)
		VALUES ($1, $2, $3::date, NULLIF($4, ''), $5::date, $6, $7::date, $8)
		ON CONFLICT (case_id, defendant) DO UPDATE SET served_on = EXCLUDED.served_on, method = EXCLUDED.method, answered_on = EXCLUDED.answered_on,
			default_requested = EXCLUDED.default_requested, default_entered_on = EXCLUDED.default_entered_on, case_event_id = EXCLUDED.case_event_id`,
		caseID, s.Defendant, dateArg(s.ServedOn), s.Method, dateArg(s.AnsweredOn), s.DefaultRequested, dateArg(s.DefaultEnteredOn), eventID)
	return err
}

// JudgmentStore keeps judgments, their debtors and payments (migration 0022).
type JudgmentStore struct{}

func (JudgmentStore) Kind() string { return JudgmentKind }

func (JudgmentStore) Load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT judgment_key, kind, creditor, entered_on::text, COALESCE(document::text, ''), currency, principal, costs, interest
		FROM civil_judgment WHERE case_id = $1`, caseID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Judgment, error) {
		var j Judgment
		var entered string
		if err := r.Scan(&j.ID, &j.Kind, &j.Creditor, &entered, &j.Document, &j.Currency, &j.Principal, &j.Costs, &j.Interest); err != nil {
			return j, err
		}
		j.EnteredOn, err = calendar.ParseDate(entered)
		return j, err
	})
	if err != nil {
		return nil, err
	}
	for _, j := range list {
		drows, err := tx.Query(ctx, `SELECT participant, liability, share, discharged_on::text, written_off FROM civil_judgment_debtor
			WHERE case_id = $1 AND judgment_key = $2 ORDER BY participant`, caseID, j.ID)
		if err != nil {
			return nil, err
		}
		if j.Debtors, err = pgx.CollectRows(drows, func(r pgx.CollectableRow) (Debtor, error) {
			var d Debtor
			var discharged *string
			if err := r.Scan(&d.Participant, &d.Liability, &d.Share, &discharged, &d.WrittenOff); err != nil {
				return d, err
			}
			d.DischargedOn, err = dateOrZero(discharged)
			return d, err
		}); err != nil {
			return nil, err
		}
		prows, err := tx.Query(ctx, `SELECT payment_key, paid_on::text, minor, COALESCE(paid_by, '') FROM civil_judgment_payment
			WHERE case_id = $1 AND judgment_key = $2 ORDER BY paid_on, payment_key`, caseID, j.ID)
		if err != nil {
			return nil, err
		}
		if j.Payments, err = pgx.CollectRows(prows, func(r pgx.CollectableRow) (Payment, error) {
			var p Payment
			var on string
			if err := r.Scan(&p.ID, &on, &p.Minor, &p.By); err != nil {
				return p, err
			}
			p.On, err = calendar.ParseDate(on)
			return p, err
		}); err != nil {
			return nil, err
		}
		out[j.ID] = j
	}
	return out, nil
}

func (JudgmentStore) Save(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, eventID int64, r engine.Record) error {
	j, ok := r.Value.(Judgment)
	if !ok {
		return fmt.Errorf("civil: record %s is %T", r.ID, r.Value)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO civil_judgment (case_id, judgment_key, kind, creditor, entered_on, document, currency, principal, costs, interest, case_event_id)
		VALUES ($1, $2, $3, $4, $5::date, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (case_id, judgment_key) DO UPDATE SET case_event_id = EXCLUDED.case_event_id`,
		caseID, j.ID, j.Kind, j.Creditor, j.EnteredOn.String(), docArg(j.Document), j.Currency, j.Principal, j.Costs, j.Interest, eventID); err != nil {
		return err
	}
	for _, d := range j.Debtors {
		if _, err := tx.Exec(ctx, `INSERT INTO civil_judgment_debtor (case_id, judgment_key, participant, liability, share, discharged_on, written_off)
			VALUES ($1, $2, $3, $4, $5, $6::date, $7)
			ON CONFLICT (case_id, judgment_key, participant) DO UPDATE SET discharged_on = EXCLUDED.discharged_on, written_off = EXCLUDED.written_off`,
			caseID, j.ID, d.Participant, d.Liability, d.Share, dateArg(d.DischargedOn), d.WrittenOff); err != nil {
			return err
		}
	}
	for _, p := range j.Payments {
		if _, err := tx.Exec(ctx, `INSERT INTO civil_judgment_payment (case_id, judgment_key, payment_key, paid_on, minor, paid_by, case_event_id)
			VALUES ($1, $2, $3, $4::date, $5, NULLIF($6, ''), $7) ON CONFLICT DO NOTHING`,
			caseID, j.ID, p.ID, p.On.String(), p.Minor, p.By, eventID); err != nil {
			return err
		}
	}
	return nil
}

// WritStore keeps writs in civil_writ (migration 0022).
type WritStore struct{}

func (WritStore) Kind() string { return WritKind }

func (WritStore) Load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT writ_key, judgment_key, kind, against, issued_on::text, returned_on::text, collected FROM civil_writ WHERE case_id = $1`, caseID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var w Writ
		var issued string
		var returned *string
		if err := r.Scan(&w.ID, &w.Judgment, &w.Kind, &w.Against, &issued, &returned, &w.Collected); err != nil {
			return struct{}{}, err
		}
		var e1, e2 error
		w.IssuedOn, e1 = calendar.ParseDate(issued)
		w.ReturnedOn, e2 = dateOrZero(returned)
		out[w.ID] = w
		return struct{}{}, firstErr(e1, e2)
	})
	return out, err
}

func (WritStore) Save(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, eventID int64, r engine.Record) error {
	w, ok := r.Value.(Writ)
	if !ok {
		return fmt.Errorf("civil: record %s is %T", r.ID, r.Value)
	}
	_, err := tx.Exec(ctx, `INSERT INTO civil_writ (case_id, writ_key, judgment_key, kind, against, issued_on, returned_on, collected, case_event_id)
		VALUES ($1, $2, $3, $4, $5, $6::date, $7::date, $8, $9)
		ON CONFLICT (case_id, writ_key) DO UPDATE SET returned_on = EXCLUDED.returned_on, collected = EXCLUDED.collected, case_event_id = EXCLUDED.case_event_id`,
		caseID, w.ID, w.Judgment, w.Kind, w.Against, w.IssuedOn.String(), dateArg(w.ReturnedOn), w.Collected, eventID)
	return err
}
