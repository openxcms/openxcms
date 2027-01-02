package office

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/objstore"
	"openxcms/internal/store"
)

// Create makes an office with its first administrator, who adds the rest.
// The operator runs it, once per office (cmd/counsel -create-office).
func Create(ctx context.Context, db *store.Annotation, name, kind string, admin uuid.UUID, adminName string) (string, error) {
	id := ""
	if officeRoles[kind] == "" {
		return "", errors.New("office: an office is law or supervision")
	}
	err := pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) (err error) {
		id, err = create(ctx, tx, name, kind, admin, adminName)
		return err
	})
	return id, err
}

// create leaves the transaction in the new office's scope.
func create(ctx context.Context, tx pgx.Tx, name, kind string, admin uuid.UUID, adminName string) (string, error) {
	id := uuid.NewString()
	if err := scope(ctx, tx, id, admin.String()); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO office (office_id, name, kind) VALUES ($1, $2, $3)`, id, name, kind); err != nil {
		return "", err
	}
	_, err := tx.Exec(ctx, `INSERT INTO office_member (record_id, created_by, updated_by, user_id, display_name, role) VALUES (gen_random_uuid(), $1, $1, $1, $2, 'admin')`, admin, adminName)
	return id, err
}

// tables are an office's tables, each after the ones it refers to.
var tables = []string{"office", "office_member", "office_contact", "office_matter", "office_assignment", "office_screen", "office_participant", "office_related",
	"office_charge", "office_event", "office_deadline", "office_task", "office_motion", "office_document", "office_evidence", "office_production", "office_production_item",
	"office_paper", "office_victim_service", "office_restitution", "office_condition", "office_expense", "office_time", "office_statistic", "office_template", "office_offense",
	"office_step", "office_statistic_field", "office_instrument", "office_standard", "office_guide", "office_phase_rule", "office_term", "office_adjustment", "office_requirement",
	"office_assessment", "office_goal", "office_visit", "office_drug_test", "office_consent", "office_referral", "office_service_hours", "office_violation", "office_response",
	"office_phase", "office_staffing", "office_monitor", "office_alert", "office_obligation", "office_payment", "office_investigation", "office_transfer", "office_warrant",
	"office_place", "office_client_access", "office_conflict", "office_document_version", "office_custody", "office_note", "office_note_seen", "office_activity"}

// lockOffice keeps requests and a move apart: requests share the lock.
const (
	lockOffice  = `SELECT pg_advisory_xact_lock(hashtextextended('office ' || $1, 0))`
	shareOffice = `SELECT pg_advisory_xact_lock_shared(hashtextextended('office ' || $1, 0))`
)

// Move copies an office to another database, such as one of its own, and
// closes it where it was. It checks that every row and every file arrived
// before it closes anything. The old copy stays, closed, until the operator
// deletes it.
func Move(ctx context.Context, from, to *store.Annotation, files, toFiles objstore.Store, office uuid.UUID) (map[string]int, error) {
	moved := map[string]int{}
	err := pgx.BeginFunc(ctx, from.Pool, func(src pgx.Tx) error {
		if err := scope(ctx, src, office.String(), ""); err != nil {
			return err
		}
		if _, err := src.Exec(ctx, lockOffice, office.String()); err != nil {
			return err
		}
		var open bool
		if err := src.QueryRow(ctx, `SELECT moved_at IS NULL FROM office`).Scan(&open); errors.Is(err, pgx.ErrNoRows) {
			return errors.New("office: no such office in this database")
		} else if err != nil {
			return err
		} else if !open {
			return errors.New("office: it has already moved")
		}
		err := pgx.BeginFunc(ctx, to.Pool, func(dst pgx.Tx) error {
			if err := scope(ctx, dst, office.String(), ""); err != nil {
				return err
			}
			for _, t := range tables {
				n, err := copyTable(ctx, src, dst, t, files, toFiles)
				if err != nil {
					return fmt.Errorf("%s: %w", t, err)
				}
				var there int
				if err := dst.QueryRow(ctx, `SELECT count(*) FROM `+t).Scan(&there); err != nil {
					return err
				}
				if there != n {
					return fmt.Errorf("%s: %d rows sent, %d arrived", t, n, there)
				}
				moved[t] = n
			}
			// New rows are numbered after the ones that came.
			for t, col := range map[string]string{"office_custody": "custody_id", "office_activity": "activity_id"} {
				if _, err := dst.Exec(ctx, `SELECT setval(pg_get_serial_sequence($1, $2), GREATEST(nextval(pg_get_serial_sequence($1, $2)), (SELECT COALESCE(max(`+col+`), 0) + 1 FROM `+t+`)))`, t, col); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		_, err = src.Exec(ctx, `UPDATE office SET moved_at = now()`)
		return err
	})
	return moved, err
}

// Delete removes an office's closed copy after a move, rows only. It
// refuses an office that has not moved, so work is never deleted where it is
// the only copy.
func Delete(ctx context.Context, db *store.Annotation, office uuid.UUID) error {
	return pgx.BeginFunc(ctx, db.Pool, func(tx pgx.Tx) error {
		if err := scope(ctx, tx, office.String(), ""); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, lockOffice, office.String()); err != nil {
			return err
		}
		var moved bool
		if err := tx.QueryRow(ctx, `SELECT moved_at IS NOT NULL FROM office`).Scan(&moved); errors.Is(err, pgx.ErrNoRows) {
			return errors.New("office: no such office in this database")
		} else if err != nil {
			return err
		} else if !moved {
			return errors.New("office: it has not moved, so this is its only copy")
		}
		for _, t := range slices.Backward(tables) {
			if _, err := tx.Exec(ctx, `DELETE FROM `+t); err != nil {
				return fmt.Errorf("%s: %w", t, err)
			}
		}
		return nil
	})
}

func copyTable(ctx context.Context, src, dst pgx.Tx, t string, files, toFiles objstore.Store) (int, error) {
	rows, err := src.Query(ctx, `SELECT to_jsonb(t) FROM `+t+` t`)
	if err != nil {
		return 0, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (json.RawMessage, error) {
		var raw json.RawMessage
		return raw, row.Scan(&raw)
	})
	if err != nil {
		return 0, err
	}
	for _, raw := range list {
		if t == "office_document_version" {
			var v struct {
				Ref objstore.Ref `json:"storage_ref"`
			}
			if err := json.Unmarshal(raw, &v); err != nil {
				return 0, err
			}
			data, err := files.Get(ctx, v.Ref)
			if err != nil {
				return 0, err
			}
			if got, err := toFiles.Put(ctx, data); err != nil {
				return 0, err
			} else if got != v.Ref {
				return 0, errors.New("a file changed on the way")
			}
		}
		if _, err := dst.Exec(ctx, `INSERT INTO `+t+` OVERRIDING SYSTEM VALUE SELECT * FROM jsonb_populate_record(NULL::`+t+`, $1)`, raw); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}
