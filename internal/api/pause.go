package api

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
)

// Tasks a user set aside until a day, in the court's annotation database
// (migrations/annotation/0009_task_pause.sql). Only that user sees it.

// SetAside is the heading a paused task is listed under.
const SetAside = "Set aside"

// maxPauseDays bounds how far ahead a task can be set aside.
const maxPauseDays = 90

type pause struct{ until, reason string }

// mark puts a row under Set aside; without a pause it changes nothing.
func (p pause) mark(row map[string]any) {
	if p.until == "" {
		return
	}
	row["paused"], row["pausedUntil"], row["pauseReason"], row["dueGroup"] = true, p.until, p.reason, SetAside
}

func setAsideLast(row any) int {
	if m, ok := row.(map[string]any); ok && m["paused"] == true {
		return 1
	}
	return 0
}

// pausedTasks are the viewer's tasks still set aside today, by filing ID.
func (s *Server) pausedTasks(ctx context.Context, v viewer, ids []uuid.UUID) (map[string]pause, error) {
	out := map[string]pause{}
	if s.cfg.Annotation == nil || !v.staff() || len(ids) == 0 {
		return out, nil
	}
	today, _, _, err := s.courtToday(ctx, s.cfg.Replica.Pool)
	if err != nil {
		return nil, err
	}
	rows, err := s.cfg.Annotation.Pool.Query(ctx, `SELECT row_id::text, until::text, reason FROM user_task_pause
		WHERE user_id = as_id($1) AND row_id = ANY($2) AND until > $3::text::date`, v.ID, ids, today.String())
	if err != nil {
		return nil, err
	}
	err = forRows(rows, func(r pgx.Rows) error {
		var id string
		var p pause
		if err := r.Scan(&id, &p.until, &p.reason); err != nil {
			return err
		}
		out[id] = p
		return nil
	})
	return out, err
}

// PauseInput checks a task.pause command's input on a court day.
func PauseInput(in map[string]any, today calendar.Date) (until calendar.Date, reason, why string) {
	raw, _ := in["until"].(string)
	until, err := calendar.ParseDate(raw)
	reason, _ = in["reason"].(string)
	reason = strings.TrimSpace(reason)
	switch {
	case err != nil:
		why = "Choose the day the task comes back."
	case !today.Before(until):
		why = "Choose a day after today."
	case today.DaysUntil(until) > maxPauseDays:
		why = "A task can be set aside for at most 90 days."
	case utf8.RuneCountInString(reason) > 500:
		why = "The reason is limited to 500 characters."
	}
	return until, reason, why
}

// pauseTask sets a task aside, or takes it up again, for the viewer.
func (s *Server) pauseTask(ctx context.Context, tx pgx.Tx, v viewer, on bool, row uuid.UUID, in map[string]any, request uuid.UUID) (string, error) {
	if !on {
		_, err := tx.Exec(ctx, `DELETE FROM user_task_pause WHERE user_id = as_id($1) AND row_id = $2`, v.ID, row)
		return "", err
	}
	today, _, _, err := s.courtToday(ctx, s.cfg.Replica.Pool)
	if err != nil {
		return "", err
	}
	until, reason, why := PauseInput(in, today)
	if why != "" {
		return why, nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO user_task_pause (user_id, row_id, until, reason, request_id) VALUES ($1, $2, $3::text::date, $4, $5)
		ON CONFLICT (user_id, row_id) DO UPDATE SET until = EXCLUDED.until, reason = EXCLUDED.reason, request_id = EXCLUDED.request_id, paused_at = now()`,
		v.ID, row, until.String(), reason, request)
	return "", err
}
