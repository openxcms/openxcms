package guardianship

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

// Store keeps appointments in gc_appointment (migration 0013) for the
// command processor's case handlers.
type Store struct{}

func (Store) Kind() string { return AppointmentKind }

func (Store) Load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT appointment_key, protected_person, fiduciaries, powers, lower(effective)::text, COALESCE(upper(effective)::text, ''), COALESCE(order_document::text, '')
		FROM gc_appointment WHERE case_id = $1`, caseID)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var a Appointment
		var from, until string
		if err := r.Scan(&a.ID, &a.ProtectedPerson, &a.Fiduciaries, &a.Powers, &from, &until, &a.OrderDocument); err != nil {
			return struct{}{}, err
		}
		if a.From, err = calendar.ParseDate(from); err != nil {
			return struct{}{}, err
		}
		if until != "" {
			if a.Until, err = calendar.ParseDate(until); err != nil {
				return struct{}{}, err
			}
		}
		out[a.ID] = a
		return struct{}{}, nil
	})
	return out, err
}

func (Store) Save(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, caseEventID int64, r engine.Record) error {
	a, ok := r.Value.(Appointment)
	if !ok {
		return fmt.Errorf("guardianship: record %s is %T", r.ID, r.Value)
	}
	effective := "[" + a.From.String() + ","
	if !a.Until.IsZero() {
		effective += a.Until.String()
	}
	effective += ")"
	var doc *uuid.UUID
	if id, err := uuid.Parse(a.OrderDocument); err == nil {
		doc = &id
	}
	powers := a.Powers
	if powers == nil {
		powers = []string{}
	}
	_, err := tx.Exec(ctx, `INSERT INTO gc_appointment (case_id, appointment_key, protected_person, fiduciaries, powers, effective, order_document, case_event_id)
		VALUES ($1, $2, $3, $4, $5, $6::daterange, $7, $8)
		ON CONFLICT (case_id, appointment_key) DO UPDATE SET effective = EXCLUDED.effective, case_event_id = EXCLUDED.case_event_id`,
		caseID, a.ID, a.ProtectedPerson, a.Fiduciaries, powers, effective, doc, caseEventID)
	return err
}
