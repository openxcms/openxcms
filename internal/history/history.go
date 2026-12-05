// Package history writes historized attributes (docs/historization.md,
// ADR 0011): rows with a valid-time and a recorded-time range that are
// never changed in place. A change, a correction, and a retroactive
// change each close the recorded time of the rows they replace and insert
// new rows, all recorded from the command's instant. It runs inside the
// command processor's transaction.
package history

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
)

// Table describes a historized table. Its names come from code, never from
// input.
type Table struct {
	Name     string // such as party_name
	IDColumn string // such as party_name_id
}

var (
	PartyName    = Table{"party_name", "party_name_id"}
	PartyAddress = Table{"party_address", "party_address_id"}
	CaseCaption  = Table{"case_caption", "case_caption_id"}
)

// Source says why a value is the court's record.
type Source struct {
	Kind      string // order, filing, clerk_entry, conversion
	ID        *uuid.UUID
	Authority string
	CommandID uuid.UUID
}

// ErrNoCurrent: no row is current for the selection on the date.
var ErrNoCurrent = errors.New("history: no current value on that date")

func (s Source) apply(row map[string]any) {
	row["source_kind"] = s.Kind
	row["source_id"] = s.ID
	if s.Authority != "" {
		row["authority"] = s.Authority
	} else {
		row["authority"] = nil
	}
	row["command_id"] = s.CommandID
}

func dateRange(from, to calendar.Date) string {
	if to.IsZero() {
		return "[" + from.String() + ",)"
	}
	return "[" + from.String() + "," + to.String() + ")"
}

// Record inserts a first value, valid from a date (open-ended), recorded
// from at.
func Record(ctx context.Context, tx pgx.Tx, t Table, values map[string]any, validFrom calendar.Date, src Source, at time.Time) (uuid.UUID, error) {
	row := map[string]any{}
	for k, v := range values {
		row[k] = v
	}
	id := uuid.New()
	row[t.IDColumn] = id
	row["valid_during"] = dateRange(validFrom, calendar.Date{})
	src.apply(row)
	return id, insert(ctx, tx, t, row, at)
}

func insert(ctx context.Context, tx pgx.Tx, t Table, row map[string]any, at time.Time) error {
	row["recorded_during"] = "[" + at.UTC().Format(time.RFC3339Nano) + ",)"
	b, err := json.Marshal(row)
	if err != nil {
		return err
	}
	tbl := pgx.Identifier{t.Name}.Sanitize()
	_, err = tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %s SELECT * FROM jsonb_populate_record(NULL::%s, $1)`, tbl, tbl), b)
	return err
}

// current locks and returns the current rows matching where (a condition
// on the table's columns, with args) whose valid time contains d.
func current(ctx context.Context, tx pgx.Tx, t Table, where string, args []any, d calendar.Date) ([]map[string]any, error) {
	n := len(args) + 1
	q := fmt.Sprintf(`SELECT to_jsonb(h) FROM %s h WHERE (%s) AND upper_inf(recorded_during) AND valid_during @> $%d::date FOR UPDATE`,
		pgx.Identifier{t.Name}.Sanitize(), where, n)
	rows, err := tx.Query(ctx, q, append(args, d.String())...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var m map[string]any
		err := r.Scan(&m)
		return m, err
	})
}

func closeRecorded(ctx context.Context, tx pgx.Tx, t Table, id any, at time.Time) error {
	_, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s SET recorded_during = tstzrange(lower(recorded_during), $2) WHERE %s = $1`,
		pgx.Identifier{t.Name}.Sanitize(), pgx.Identifier{t.IDColumn}.Sanitize()), id, at)
	return err
}

// validBounds reads a daterange's JSON text, such as "[2027-01-01,)".
func validBounds(v any) (from, to calendar.Date, err error) {
	s, _ := v.(string)
	if len(s) < 4 || s[0] != '[' || s[len(s)-1] != ')' {
		return from, to, fmt.Errorf("history: valid_during %q", s)
	}
	var a, b string
	for i := 1; i < len(s); i++ {
		if s[i] == ',' {
			a, b = s[1:i], s[i+1:len(s)-1]
			break
		}
	}
	if from, err = calendar.ParseDate(a); err != nil {
		return
	}
	if b != "" {
		to, err = calendar.ParseDate(b)
	}
	return
}

// Change records a change effective on d, which may be in the past (a
// retroactive change): the value current on d keeps its history up to d,
// and the new values apply from d until that value's own end.
func Change(ctx context.Context, tx pgx.Tx, t Table, where string, args []any, d calendar.Date, changes map[string]any, src Source, at time.Time) (uuid.UUID, error) {
	rows, err := current(ctx, tx, t, where, args, d)
	if err != nil {
		return uuid.Nil, err
	}
	if len(rows) != 1 {
		return uuid.Nil, fmt.Errorf("%w (%d rows)", ErrNoCurrent, len(rows))
	}
	old := rows[0]
	from, to, err := validBounds(old["valid_during"])
	if err != nil {
		return uuid.Nil, err
	}
	if err := closeRecorded(ctx, tx, t, old[t.IDColumn], at); err != nil {
		return uuid.Nil, err
	}
	if from.Before(d) {
		before := clone(old)
		before[t.IDColumn] = uuid.New()
		before["valid_during"] = dateRange(from, d)
		if err := insert(ctx, tx, t, before, at); err != nil {
			return uuid.Nil, err
		}
	}
	next := clone(old)
	for k, v := range changes {
		next[k] = v
	}
	id := uuid.New()
	next[t.IDColumn] = id
	next["valid_during"] = dateRange(d, to)
	src.apply(next)
	return id, insert(ctx, tx, t, next, at)
}

// Correct fixes a recorded value without changing its valid time: the
// legal history is unchanged, and the record shows what it said before.
func Correct(ctx context.Context, tx pgx.Tx, t Table, where string, args []any, d calendar.Date, changes map[string]any, src Source, at time.Time) (uuid.UUID, error) {
	rows, err := current(ctx, tx, t, where, args, d)
	if err != nil {
		return uuid.Nil, err
	}
	if len(rows) != 1 {
		return uuid.Nil, fmt.Errorf("%w (%d rows)", ErrNoCurrent, len(rows))
	}
	old := rows[0]
	if err := closeRecorded(ctx, tx, t, old[t.IDColumn], at); err != nil {
		return uuid.Nil, err
	}
	fixed := clone(old)
	for k, v := range changes {
		fixed[k] = v
	}
	id := uuid.New()
	fixed[t.IDColumn] = id
	src.apply(fixed)
	return id, insert(ctx, tx, t, fixed, at)
}

func clone(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
