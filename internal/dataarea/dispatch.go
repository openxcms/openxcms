package dataarea

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openxcms/internal/configarea"
	"openxcms/internal/reports"
	"openxcms/ui/roles"
)

type Directory interface {
	Users(context.Context) ([]configarea.Viewer, error)
}

// Scheduler runs inside configsvc. SQL and access grants are always read
// from the latest revision, including after a restart.
type Scheduler struct {
	Pool  *pgxpool.Pool
	Staff Directory
	Zone  *time.Location
	Send  func(context.Context, string, string, string) error
}

func (s Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.Tick(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("data binder schedule check failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s Scheduler) Tick(ctx context.Context, now time.Time) error {
	rows, err := s.Pool.Query(ctx, `SELECT d.copy_id::text FROM data_schedule d
 JOIN report_copy source USING(copy_id,revision)
 LEFT JOIN config_item i ON source.integration_id=i.item_id
 WHERE i.retired_at IS NULL AND next_run <= $1 AND (retry_at IS NULL OR retry_at <= $1)
 AND NOT EXISTS(SELECT FROM report_copy r WHERE r.copy_id=d.copy_id AND r.revision>d.revision)
 ORDER BY next_run LIMIT 100`, now)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(ids) == 0 {
		return err
	}
	staff, err := s.Staff.Users(ctx)
	if err != nil {
		return err
	}
	var failure error
	for _, id := range ids {
		if err := s.dispatch(ctx, id, now, staff); err != nil {
			failure = err
		}
	}
	return failure
}

func (s Scheduler) dispatch(ctx context.Context, id string, now time.Time, staff []configarea.Viewer) error {
	// Serialize with edits and competing schedulers. Bound external I/O and
	// supply a stable key if a successful send loses its database commit.
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	var locked bool
	if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))`, id).Scan(&locked); err != nil || !locked {
		return err
	}
	c, err := scan(tx.QueryRow(ctx, "SELECT * FROM ("+latest+`) current_copies WHERE id=$1 AND next_run <= $2 AND (retry_at IS NULL OR retry_at <= $2)
 AND (integration IN ('','@custom') OR EXISTS(SELECT FROM config_item WHERE item_id=integration AND kind='integration' AND retired_at IS NULL))`, id, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var recipients []string
	admin := false
	for _, v := range staff {
		if !roles.AllowsView(v.Roles, "reports") || !c.authorize(v) {
			continue
		}
		if c.Owner {
			admin = v.CanChange()
		}
		recipients = append(recipients, v.UserID)
	}
	var sendErr error
	if !admin || !reports.Known(c.Template) || !c.Schedule.valid() {
		sendErr = errors.New("inactive data schedule")
	} else if c.Schedule.Method == "binder" {
		_, err = tx.Exec(ctx, `INSERT INTO data_link(copy_id,revision,due,user_id,sent_at)
    SELECT $1,$2,$3,recipient::uuid,$4 FROM unnest($5::text[]) AS recipient ON CONFLICT DO NOTHING`, id, c.Revision, c.NextRun, now, recipients)
		if err != nil {
			return err
		}
	} else {
		sendErr = s.sendEmails(ctx, tx, c, recipients, now)
	}
	if sendErr != nil {
		_, err = tx.Exec(ctx, `UPDATE data_schedule SET retry_at=$3 WHERE copy_id=$1 AND revision=$2`, id, c.Revision, now.Add(5*time.Minute))
	} else {
		var next *time.Time
		if c.Schedule.Frequency != "now" {
			due := c.Schedule.next(now, s.Zone)
			next = &due
		}
		_, err = tx.Exec(ctx, `UPDATE data_schedule SET last_sent=$3,next_run=$4,retry_at=NULL WHERE copy_id=$1 AND revision=$2`, id, c.Revision, now, next)
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	return sendErr
}

// Record partial progress so an unavailable address cannot prevent other
// recipients from getting a link. A retry uses the original occurrence key.
func (s Scheduler) sendEmails(ctx context.Context, tx pgx.Tx, c Copy, recipients []string, now time.Time) error {
	if s.Send == nil {
		return errors.New("delivery unavailable")
	}
	sendCtx, cancel := context.WithTimeout(ctx, 11*time.Second)
	defer cancel()
	var failed error
	for _, user := range recipients {
		var sent bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM data_link WHERE copy_id=$1 AND revision=$2 AND due=$3 AND user_id=$4)`, c.ID, c.Revision, c.NextRun, user).Scan(&sent)
		if err != nil {
			return err
		}
		if sent {
			continue
		}
		if sendCtx.Err() != nil {
			return sendCtx.Err()
		}
		key := fmt.Sprintf("%s-%d-%d-%s", c.ID, c.Revision, c.NextRun.UnixMicro(), user)
		if err = s.Send(sendCtx, c.ID, user, key); err != nil {
			failed = err
			continue
		}
		_, err = tx.Exec(ctx, `INSERT INTO data_link(copy_id,revision,due,user_id,sent_at) VALUES($1,$2,$3,$4,$5)`, c.ID, c.Revision, c.NextRun, user, now)
		if err != nil {
			return err
		}
	}
	return failed
}
