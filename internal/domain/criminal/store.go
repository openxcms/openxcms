package criminal

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
)

// Store keeps counts, their changes, pleas and sentences (migration
// 0022) and the arrest behind each count (migration 0025).
type Store struct{}

func (Store) Kind() string { return CountKind }

func date(s string) (calendar.Date, error) { return calendar.ParseDate(s) }

func (Store) Load(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (map[string]any, error) {
	rows, err := tx.Query(ctx, `SELECT count_key, defendant, number, offense_date::text, original_statute, original_level, statute, level,
			COALESCE(disposition, ''), COALESCE(disposed_on::text, ''), COALESCE(disposition_reason, '')
		FROM criminal_count WHERE case_id = $1`, caseID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Count, error) {
		var n Count
		var off, kind, on string
		var reason string
		if err := r.Scan(&n.ID, &n.Defendant, &n.Number, &off, &n.Original.Statute, &n.Original.Level, &n.Current.Statute, &n.Current.Level, &kind, &on, &reason); err != nil {
			return n, err
		}
		if n.OffenseDate, err = date(off); err != nil {
			return n, err
		}
		if kind != "" {
			d, err := date(on)
			if err != nil {
				return n, err
			}
			n.Disposition = &Disposition{On: d, Kind: kind, Reason: reason}
		}
		return n, nil
	})
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, n := range list {
		crows, err := tx.Query(ctx, `SELECT changed_on::text, kind, from_statute, from_level, to_statute, to_level, reason FROM criminal_count_change
			WHERE case_id = $1 AND count_key = $2 ORDER BY seq`, caseID, n.ID)
		if err != nil {
			return nil, err
		}
		if n.History, err = pgx.CollectRows(crows, func(r pgx.CollectableRow) (Change, error) {
			var c Change
			var on string
			if err := r.Scan(&on, &c.Kind, &c.From.Statute, &c.From.Level, &c.To.Statute, &c.To.Level, &c.Reason); err != nil {
				return c, err
			}
			c.On, err = date(on)
			return c, err
		}); err != nil {
			return nil, err
		}
		prows, err := tx.Query(ctx, `SELECT pleaded_on::text, plea FROM criminal_plea WHERE case_id = $1 AND count_key = $2 ORDER BY seq`, caseID, n.ID)
		if err != nil {
			return nil, err
		}
		if n.Pleas, err = pgx.CollectRows(prows, func(r pgx.CollectableRow) (Plea, error) {
			var p Plea
			var on string
			if err := r.Scan(&on, &p.Plea); err != nil {
				return p, err
			}
			p.On, err = date(on)
			return p, err
		}); err != nil {
			return nil, err
		}
		arows, err := tx.Query(ctx, `SELECT recorded_on::text, kind, COALESCE(arrest_number, ''), COALESCE(agency, ''), COALESCE(incident_number, ''),
				COALESCE(no_arrest_reason, ''), COALESCE(reason, '')
			FROM criminal_arrest WHERE case_id = $1 AND count_key = $2 ORDER BY seq`, caseID, n.ID)
		if err != nil {
			return nil, err
		}
		if n.Arrests, err = pgx.CollectRows(arows, func(r pgx.CollectableRow) (Arrest, error) {
			var a Arrest
			var on string
			if err := r.Scan(&on, &a.Kind, &a.Number, &a.Agency, &a.Incident, &a.NoArrestReason, &a.Reason); err != nil {
				return a, err
			}
			a.On, err = date(on)
			return a, err
		}); err != nil {
			return nil, err
		}
		var s Sentence
		var on string
		err = tx.QueryRow(ctx, `SELECT imposed_on::text, jail_days, jail_stayed, probation_months, fine_minor, restitution_minor, COALESCE(currency, ''), credit_days, COALESCE(consecutive_to, ''), suspended_days
			FROM criminal_sentence WHERE case_id = $1 AND count_key = $2`, caseID, n.ID).
			Scan(&on, &s.JailDays, &s.JailStayed, &s.ProbationMonths, &s.FineMinor, &s.RestitutionMinor, &s.Currency, &s.CreditDays, &s.ConsecutiveTo, &s.SuspendedDays)
		switch err {
		case nil:
			if s.On, err = date(on); err != nil {
				return nil, err
			}
			n.Sentence = &s
		case pgx.ErrNoRows:
		default:
			return nil, err
		}
		out[n.ID] = n
	}
	return out, nil
}

func (Store) Save(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, eventID int64, r engine.Record) error {
	n, ok := r.Value.(Count)
	if !ok {
		return fmt.Errorf("criminal: record %s is %T", r.ID, r.Value)
	}
	var kind, on, reason *string
	if d := n.Disposition; d != nil {
		s := d.On.String()
		kind, on = &d.Kind, &s
		if d.Reason != "" {
			reason = &d.Reason
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO criminal_count (case_id, count_key, defendant, number, offense_date, original_statute, original_level, statute, level,
			disposition, disposed_on, disposition_reason, case_event_id)
		VALUES ($1, $2, $3, $4, $5::date, $6, $7, $8, $9, $10, $11::date, $12, $13)
		ON CONFLICT (case_id, count_key) DO UPDATE SET statute = EXCLUDED.statute, level = EXCLUDED.level, disposition = EXCLUDED.disposition,
			disposed_on = EXCLUDED.disposed_on, disposition_reason = EXCLUDED.disposition_reason, case_event_id = EXCLUDED.case_event_id`,
		caseID, n.ID, n.Defendant, n.Number, n.OffenseDate.String(), n.Original.Statute, n.Original.Level, n.Current.Statute, n.Current.Level, kind, on, reason, eventID); err != nil {
		return err
	}
	for i, c := range n.History {
		if _, err := tx.Exec(ctx, `INSERT INTO criminal_count_change (case_id, count_key, seq, changed_on, kind, from_statute, from_level, to_statute, to_level, reason, case_event_id)
			VALUES ($1, $2, $3, $4::date, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT DO NOTHING`,
			caseID, n.ID, i+1, c.On.String(), c.Kind, c.From.Statute, c.From.Level, c.To.Statute, c.To.Level, c.Reason, eventID); err != nil {
			return err
		}
	}
	for i, p := range n.Pleas {
		if _, err := tx.Exec(ctx, `INSERT INTO criminal_plea (case_id, count_key, seq, pleaded_on, plea, case_event_id)
			VALUES ($1, $2, $3, $4::date, $5, $6) ON CONFLICT DO NOTHING`, caseID, n.ID, i+1, p.On.String(), p.Plea, eventID); err != nil {
			return err
		}
	}
	for i, a := range n.Arrests {
		if _, err := tx.Exec(ctx, `INSERT INTO criminal_arrest (case_id, count_key, seq, recorded_on, kind, arrest_number, agency, incident_number, no_arrest_reason, reason, case_event_id)
			VALUES ($1, $2, $3, $4::date, $5, NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''), $11) ON CONFLICT DO NOTHING`,
			caseID, n.ID, i+1, a.On.String(), a.Kind, a.Number, a.Agency, a.Incident, a.NoArrestReason, a.Reason, eventID); err != nil {
			return err
		}
	}
	if s := n.Sentence; s != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO criminal_sentence (case_id, count_key, imposed_on, jail_days, jail_stayed, probation_months, fine_minor, restitution_minor, currency, credit_days, consecutive_to, case_event_id, suspended_days)
			VALUES ($1, $2, $3::date, $4, $5, $6, $7, $8, NULLIF($9, ''), $10, NULLIF($11, ''), $12, $13) ON CONFLICT DO NOTHING`,
			caseID, n.ID, s.On.String(), s.JailDays, s.JailStayed, s.ProbationMonths, s.FineMinor, s.RestitutionMinor, s.Currency, s.CreditDays, s.ConsecutiveTo, eventID, s.SuspendedDays); err != nil {
			return err
		}
	}
	return nil
}
