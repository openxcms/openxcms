package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Post writes a checked transaction and its entries in the processor's
// transaction. The database checks the balance again at commit.
func Post(ctx context.Context, tx pgx.Tx, t Transaction, actor, commandID string, at time.Time) error {
	if err := t.Check(); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ledger_transaction (transaction_id, kind, case_id, obligation_id, payment_id, authority, order_document, reverses, memo, posted_on, posted_at, actor, command_id)
		VALUES ($1, $2, $3, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid, $6, NULLIF($7, '')::uuid, NULLIF($8, '')::uuid, NULLIF($9, ''), $10::date, $11, $12, $13)`,
		t.ID, t.Kind, t.CaseID, t.Obligation, t.Payment, t.Authority, t.OrderDocument, t.Reverses, t.Memo, t.PostedOn.String(), at, actor, commandID); err != nil {
		return err
	}
	for i, l := range t.Lines {
		if _, err := tx.Exec(ctx, `INSERT INTO ledger_entry (transaction_id, line, account_code, obligation_id, payment_id, amount, currency)
			VALUES ($1, $2, $3, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid, $6, $7)`,
			t.ID, i+1, l.Account, l.Obligation, l.Payment, l.Amount, l.Currency); err != nil {
			return err
		}
	}
	return nil
}

// Balance is what is still owed on an obligation, from its entries.
func Balance(ctx context.Context, tx pgx.Tx, obligation string) (Money, error) {
	var m Money
	err := tx.QueryRow(ctx, `SELECT balance_due, currency FROM obligation_balance WHERE obligation_id = $1`, obligation).Scan(&m.Amount, &m.Currency)
	return m, err
}

// UnappliedOf is what is left of a payment to apply.
func UnappliedOf(ctx context.Context, tx pgx.Tx, payment string) (Money, error) {
	var m Money
	err := tx.QueryRow(ctx, `SELECT unapplied, currency FROM payment_unapplied WHERE payment_id = $1`, payment).Scan(&m.Amount, &m.Currency)
	return m, err
}

// Lines reads a posted transaction's entries.
func Lines(ctx context.Context, tx pgx.Tx, id string) ([]Line, error) {
	rows, err := tx.Query(ctx, `SELECT account_code, COALESCE(obligation_id::text, ''), COALESCE(payment_id::text, ''), amount, currency
		FROM ledger_entry WHERE transaction_id = $1 ORDER BY line`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Line, error) {
		var l Line
		return l, r.Scan(&l.Account, &l.Obligation, &l.Payment, &l.Amount, &l.Currency)
	})
}

// NextReceipt takes the court's next receipt number for a year, such as
// R-2027-000001, from the same never-reused series table as case numbers.
func NextReceipt(ctx context.Context, tx pgx.Tx, courtID string, year int) (string, error) {
	var n int
	if err := tx.QueryRow(ctx, `INSERT INTO case_number_series (court_id, series, year, next) VALUES ($1, 'RECEIPT', $2, 2)
		ON CONFLICT (court_id, series, year) DO UPDATE SET next = case_number_series.next + 1 RETURNING next - 1`, courtID, year).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("R-%d-%06d", year, n), nil
}
