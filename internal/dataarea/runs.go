package dataarea

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RunSchedule says when an integration runs, in the court's zone, and how
// it repeats a run that fails. Attempts counts the first run too.
type RunSchedule struct {
	Frequency string `json:"frequency"` // off, hourly, daily, weekly, monthly
	At        string `json:"at"`        // hourly uses only the minutes, as 00:15
	Weekday   int    `json:"weekday"`
	Ordinal   int    `json:"ordinal"`
	Retry     bool   `json:"retry"`
	Attempts  int    `json:"attempts"`
	Wait      int    `json:"wait"` // minutes before the first repeat
	Backoff   bool   `json:"backoff"`
}

// maxWait is the longest all repeats of one run may take together.
const maxWait = 7 * 24 * time.Hour

func (s RunSchedule) problem() string {
	switch s.Frequency {
	case "off":
	case "hourly":
		if clock, err := time.Parse("15:04", s.At); err != nil || clock.Hour() != 0 || len(s.At) != 5 || s.Weekday != 0 || s.Ordinal != 0 {
			return "at"
		}
	case "daily", "weekly", "monthly":
		if !(Schedule{Frequency: s.Frequency, At: s.At, Weekday: s.Weekday, Ordinal: s.Ordinal}).valid() {
			return "at"
		}
	default:
		return "frequency"
	}
	if !s.Retry {
		if s.Attempts != 1 || s.Wait != 0 || s.Backoff {
			return "retry"
		}
		return ""
	}
	if s.Attempts < 2 || s.Attempts > 10 {
		return "attempts"
	}
	if s.Wait < 1 || s.Wait > 1440 {
		return "wait"
	}
	total := time.Duration(0)
	for i := 1; i < s.Attempts; i++ {
		total += s.pause(i)
	}
	if total > maxWait {
		return "wait"
	}
	return ""
}

// pause is the wait after the given failed attempt. With back-off it
// doubles each time.
func (s RunSchedule) pause(attempt int) time.Duration {
	wait := time.Duration(s.Wait) * time.Minute
	if s.Backoff {
		wait <<= attempt - 1
	}
	return wait
}

func (s RunSchedule) next(after time.Time, zone *time.Location) time.Time {
	if s.Frequency == "hourly" {
		clock, _ := time.Parse("15:04", s.At)
		// Whole hours of absolute time, so a clock change neither skips nor
		// repeats a run. Every US zone is a whole number of hours from UTC.
		t := after.Truncate(time.Hour).Add(time.Duration(clock.Minute()) * time.Minute)
		if !t.After(after) {
			t = t.Add(time.Hour)
		}
		return t
	}
	return Schedule{Frequency: s.Frequency, At: s.At, Weekday: s.Weekday, Ordinal: s.Ordinal}.next(after, zone)
}

func setNext(ctx context.Context, tx pgx.Tx, id, direction string, plan RunSchedule, now time.Time, zone *time.Location) error {
	due, at := now, (*time.Time)(nil)
	if plan.Frequency != "off" {
		due = plan.next(now, zone)
		at = &due
	}
	_, err := tx.Exec(ctx, `INSERT INTO integration_next VALUES ($1,$2,$3,1,$4)
 ON CONFLICT (integration_id,direction) DO UPDATE SET due=excluded.due, attempt=1, run_at=excluded.run_at`, id, direction, due, at)
	return err
}

// Result is what one attempt did: counts and a reason code, never content.
type Result struct {
	Took    time.Duration
	Records int
	Problem string // "" when it succeeded, else unreachable, timeout, or refused
}

// Runner makes one attempt. The only runner so far is Simulate, for
// development: no integration exchanges data with a partner yet.
type Runner func(id, direction string, due time.Time, attempt int) Result

// Runs starts each integration at its time and repeats failures as its
// schedule says.
type Runs struct {
	Pool      *pgxpool.Pool
	Zone      *time.Location
	Run       Runner
	Simulated bool
}

// Tick makes every attempt that is due.
func (s Runs) Tick(ctx context.Context, now time.Time) error {
	for range 100 {
		more, err := s.one(ctx, now)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

func (s Runs) one(ctx context.Context, now time.Time) (more bool, err error) {
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id, direction string
		var due time.Time
		var attempt int
		var raw []byte
		// A retired integration, a direction the catalog dropped, or an extract
		// whose service was retired, waits.
		err := tx.QueryRow(ctx, `SELECT n.integration_id, n.direction, n.due, n.attempt,
  (SELECT body FROM integration_revision r WHERE r.integration_id=n.integration_id AND r.direction=n.direction AND part='schedule' ORDER BY revision DESC LIMIT 1)
 FROM integration_next n WHERE run_at <= $1
 AND NOT EXISTS (SELECT FROM config_item i WHERE i.retired_at IS NOT NULL AND (i.item_id=n.integration_id
   OR i.item_id IN (SELECT c.integration_id FROM report_copy c WHERE c.copy_id::text=n.integration_id)))
 AND NOT EXISTS (SELECT FROM config_item i WHERE i.item_id=n.integration_id AND n.direction<>ALL(i.directions))
 ORDER BY run_at LIMIT 1 FOR UPDATE OF n SKIP LOCKED`, now).Scan(&id, &direction, &due, &attempt, &raw)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var plan RunSchedule
		if err := json.Unmarshal(raw, &plan); err != nil {
			return err
		}
		more = true
		got := s.Run(id, direction, due, attempt)
		if _, err := tx.Exec(ctx, `INSERT INTO integration_run VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			id, direction, due, attempt, now, now.Add(got.Took), got.Problem == "", got.Records, got.Problem, s.Simulated); err != nil {
			return err
		}
		if got.Problem != "" && plan.Retry && attempt < plan.Attempts {
			_, err = tx.Exec(ctx, `UPDATE integration_next SET attempt=attempt+1, run_at=$3 WHERE integration_id=$1 AND direction=$2`,
				id, direction, now.Add(got.Took+plan.pause(attempt)))
			return err
		}
		return setNext(ctx, tx, id, direction, plan, now, s.Zone)
	})
	return more, err
}
