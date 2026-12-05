package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/history"
)

// docs/historization.md, Tests: a change, a correction, and a retroactive
// change each produce the expected rows; the three queries answer before
// and after; only closing recorded time is allowed; the exclusion
// constraint refuses two legal names at once.
func TestHistorizedNames(t *testing.T) {
	wp := newWritePath(t)
	ctx := wp.ctx
	party := uuid.New()
	cmd := uuid.New()
	t0 := time.Date(2027, 1, 10, 18, 0, 0, 0, time.UTC)
	inTx := func(fn func(tx pgx.Tx) error) {
		t.Helper()
		if err := pgx.BeginFunc(ctx, wp.primary.Pool, fn); err != nil {
			t.Fatal(err)
		}
	}
	inTx(func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO party (party_id, kind, created_at, command_id) VALUES ($1, 'person', $2, $3)`, party, t0, cmd); err != nil {
			return err
		}
		_, err := history.Record(ctx, tx, history.PartyName, map[string]any{"party_id": party, "name_type": "legal", "full_name": "Fictional Ann Example"},
			calendar.MustDate("2000-01-01"), history.Source{Kind: "conversion", CommandID: cmd}, t0)
		return err
	})
	legal := `party_id = $1 AND name_type = 'legal'`
	nameOn := func(d string, at time.Time) string {
		t.Helper()
		var n string
		q := `SELECT full_name FROM party_name WHERE party_id = $1 AND name_type = 'legal' AND valid_during @> $2::date AND `
		args := []any{party, d}
		if at.IsZero() {
			q += `upper_inf(recorded_during)`
		} else {
			q += `recorded_during @> $3::timestamptz`
			args = append(args, at)
		}
		if err := wp.primary.Pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			return "(none)"
		}
		return n
	}

	// A name change effective 2027-03-01, entered 2027-04-10 (retroactive).
	t1 := time.Date(2027, 4, 10, 17, 42, 0, 0, time.UTC)
	inTx(func(tx pgx.Tx) error {
		_, err := history.Change(ctx, tx, history.PartyName, legal, []any{party}, calendar.MustDate("2027-03-01"),
			map[string]any{"full_name": "Fictional Ann Newname"}, history.Source{Kind: "order", CommandID: uuid.New(), Authority: "Fictional name-change order"}, t1)
		return err
	})
	// A correction of the new name's spelling.
	t2 := time.Date(2027, 4, 11, 16, 0, 0, 0, time.UTC)
	inTx(func(tx pgx.Tx) error {
		_, err := history.Correct(ctx, tx, history.PartyName, legal, []any{party}, calendar.MustDate("2027-03-01"),
			map[string]any{"full_name": "Fictional Anne Newname"}, history.Source{Kind: "clerk_entry", CommandID: uuid.New()}, t2)
		return err
	})
	for _, c := range []struct {
		date string
		at   time.Time
		want string
	}{
		{"2027-05-01", time.Time{}, "Fictional Anne Newname"},       // current
		{"2027-02-01", time.Time{}, "Fictional Ann Example"},        // on a date, as the record stands now
		{"2027-03-15", t0.Add(time.Hour), "Fictional Ann Example"},  // what the record said before the change was entered
		{"2027-03-15", t1.Add(time.Hour), "Fictional Ann Newname"},  // after the change, before the correction
		{"2027-03-15", t2.Add(time.Hour), "Fictional Anne Newname"}, // after the correction
	} {
		if got := nameOn(c.date, c.at); got != c.want {
			t.Errorf("%s as of %v: %s, want %s", c.date, c.at, got, c.want)
		}
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM party_name WHERE party_id = $1`, party); n != 4 {
		t.Errorf("%d rows, want 4 (original, its split, the change, the correction)", n)
	}

	// Only closing recorded time is allowed; nothing is deleted.
	for _, q := range []string{
		`UPDATE party_name SET full_name = 'Rewritten' WHERE party_id = $1`,
		`UPDATE party_name SET recorded_during = tstzrange(lower(recorded_during), NULL) WHERE party_id = $1 AND NOT upper_inf(recorded_during)`,
		`DELETE FROM party_name WHERE party_id = $1`,
	} {
		if _, err := wp.primary.Pool.Exec(context.Background(), q, party); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}
	// Two legal names for the same days, recorded at once.
	_, err := wp.primary.Pool.Exec(ctx, `INSERT INTO party_name (party_name_id, party_id, name_type, full_name, valid_during, recorded_during, source_kind, command_id)
		VALUES ($1, $2, 'legal', 'Fictional Duplicate', '[2027-06-01,)', tstzrange(now(), NULL), 'clerk_entry', $3)`, uuid.New(), party, uuid.New())
	if err == nil || !strings.Contains(err.Error(), "exclusion") {
		t.Errorf("overlapping legal names: %v", err)
	}
}
