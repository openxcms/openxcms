package casework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/processor"
)

// Practice-neutral court commands on hearings and deadlines (roadmap step 4,
// ADR 0027): a hearing is vacated, continued to a new setting, or recorded
// as held or decided; a deadline is marked satisfied or extended. Like
// docket.addEntry and hearing.set, each is a case_event under the case's
// pinned version by a staff role of its case type. A hearing outcome and
// a continuance or extension also go on the docket, in the court's words.

// MaxReasonRunes limits a reason or note given with these commands.
const MaxReasonRunes = 1000

type proceedingInput struct {
	Outcome  string `json:"outcome"`
	Note     string `json:"note"`
	Docket   string `json:"docket"`
	Reason   string `json:"reason"`
	Date     string `json:"date"`
	Due      string `json:"due"`
	Deadline string `json:"deadline"`
}

func readProceeding(env *processor.Env) (proceedingInput, string) {
	var in proceedingInput
	if len(env.Command.Body.Input) > 0 && json.Unmarshal(env.Command.Body.Input, &in) != nil {
		return in, "The request is not in the expected format."
	}
	in.Note, in.Reason, in.Docket = strings.TrimSpace(in.Note), strings.TrimSpace(in.Reason), strings.TrimSpace(in.Docket)
	if utf8.RuneCountInString(in.Note) > MaxReasonRunes || utf8.RuneCountInString(in.Docket) > MaxReasonRunes || utf8.RuneCountInString(in.Reason) > MaxReasonRunes {
		return in, fmt.Sprintf("Notes, reasons, and docket text are limited to %d characters.", MaxReasonRunes)
	}
	return in, ""
}

// longDate writes a court date as the docket reads it: March 3, 2027.
func longDate(d calendar.Date) string {
	t, _ := time.Parse(time.DateOnly, d.String())
	return t.Format("January 2, 2006")
}

// docket adds an entry in the court's words to the case's docket.
func docket(ctx context.Context, env *processor.Env, sc *staffCase, eventID int64, text string) (int, error) {
	var n int
	err := env.Tx.QueryRow(ctx, `INSERT INTO docket_entry (case_id, entry_number, text, entered_at, case_event_id, command_id)
		SELECT $1, COALESCE(max(entry_number), 0) + 1, $2, $3, $4, $5 FROM docket_entry WHERE case_id = $1 RETURNING entry_number`,
		sc.id, text, env.Now, eventID, env.Command.ID).Scan(&n)
	return n, err
}

type scheduled struct {
	id    uuid.UUID
	start time.Time
	day   calendar.Date
}

// scheduledHearing finds the hearing a command is about: the one the target
// names, or else the case's scheduled hearing. It must have no outcome yet.
func scheduledHearing(ctx context.Context, env *processor.Env, sc *staffCase) (*scheduled, string, error) {
	var t struct {
		HearingID string `json:"hearingId"`
	}
	_ = json.Unmarshal(env.Command.Body.Target, &t)
	h := &scheduled{}
	var done bool
	err := env.Tx.QueryRow(ctx, `SELECT h.hearing_id, s.starts_at, EXISTS (SELECT 1 FROM hearing_outcome o WHERE o.hearing_id = h.hearing_id)
		FROM hearing h JOIN calendar_session s USING (session_id)
		WHERE h.case_id = $1 AND ($2 = '' OR h.hearing_id = as_id($2))
		ORDER BY EXISTS (SELECT 1 FROM hearing_outcome o WHERE o.hearing_id = h.hearing_id), s.starts_at LIMIT 1 FOR UPDATE OF h`,
		sc.id, t.HearingID).Scan(&h.id, &h.start, &done)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, "This case has no hearing set.", nil
	case err != nil:
		return nil, "", err
	case done:
		return nil, "This hearing already has an outcome.", nil
	}
	loc, err := sc.court.Calendar.Location(calendar.DateOf(h.start))
	if err != nil {
		why, err := uncovered(err)
		return nil, why, err
	}
	h.start = h.start.In(loc)
	h.day = calendar.DateOf(h.start)
	return h, "", nil
}

// outcome records a hearing's outcome with its case event and docket entry.
func (w *worker) outcome(ctx context.Context, env *processor.Env, sc *staffCase, h *scheduled, outcome, note, text string, extra map[string]any) (int64, int, error) {
	ev := map[string]any{"hearing": h.id, "outcome": outcome}
	for k, v := range extra {
		ev[k] = v
	}
	eventID, err := courtEvent(ctx, env, sc, "hearing."+outcome, ev)
	if err != nil {
		return 0, 0, err
	}
	if _, err := env.Tx.Exec(ctx, `INSERT INTO hearing_outcome (hearing_id, outcome, note, case_event_id, recorded_at, command_id) VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6)`,
		h.id, outcome, note, eventID, env.Now, env.Command.ID); err != nil {
		return 0, 0, err
	}
	n, err := docket(ctx, env, sc, eventID, text)
	if err != nil {
		return 0, 0, err
	}
	return eventID, n, env.RecordChanged(ctx, "hearing", h.id.String())
}

// vacateHearing takes a scheduled hearing off the calendar (hearing.vacate,
// input { reason } optional).
func (w *worker) vacateHearing(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readProceeding(env)
	if why != "" {
		return reject("%s", why)
	}
	sc, why, err := w.staffOnCase(ctx, env, "vacate a hearing in")
	if sc == nil {
		return nil, why, err
	}
	h, why, err := scheduledHearing(ctx, env, sc)
	if h == nil {
		return nil, why, err
	}
	if !h.start.After(env.Now) {
		return reject("This hearing has begun; record its outcome instead.")
	}
	text := fmt.Sprintf("Hearing of %s vacated.", longDate(h.day))
	if _, n, err := w.outcome(ctx, env, sc, h, "vacated", in.Reason, text, nil); err != nil {
		return nil, "", err
	} else {
		return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1, Docket: []int{n}}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
	}
}

// continueHearing moves a scheduled hearing to a new setting
// (hearing.continue, input { reason, date? }): the date given, which must be
// a later court day, or HearingAfterDays after the hearing, rolled to the
// next court day. The new hearing names the one it continues.
func (w *worker) continueHearing(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readProceeding(env)
	if why != "" {
		return reject("%s", why)
	}
	if in.Reason == "" {
		return reject("Give the reason for the continuance.")
	}
	sc, why, err := w.staffOnCase(ctx, env, "continue a hearing in")
	if sc == nil {
		return nil, why, err
	}
	h, why, err := scheduledHearing(ctx, env, sc)
	if h == nil {
		return nil, why, err
	}
	today, err := sc.court.Calendar.Today(env.Now)
	if err != nil {
		why, err := uncovered(err)
		return nil, why, err
	}
	var day calendar.Date
	if in.Date != "" {
		if day, err = calendar.ParseDate(in.Date); err != nil {
			return reject("Give the new date as a date.")
		}
		if !day.After(today) || !day.After(h.day) {
			return reject("The new date must be after %s and after today.", longDate(h.day))
		}
		open, err := sc.court.Calendar.IsCourtDay(day)
		if err != nil {
			why, err := uncovered(err)
			return nil, why, err
		}
		if !open {
			return reject("%s is not a court day.", longDate(day))
		}
	} else {
		from := h.day
		if today.After(from) {
			from = today
		}
		r, err := calendar.Compute(sc.court.Calendar, calendar.Request{From: from, Add: calendar.Offset{Days: w.cfg.HearingAfterDays}, Roll: calendar.RollNext, Rule: "hearing continuance"})
		if err != nil {
			why, err := uncovered(err)
			return nil, why, err
		}
		day = r.Due
	}
	var purpose string
	if err := env.Tx.QueryRow(ctx, `SELECT purpose FROM hearing WHERE hearing_id = $1`, h.id).Scan(&purpose); err != nil {
		return nil, "", err
	}
	next, start, err := w.placeHearing(ctx, env, sc, day, purpose, &h.id)
	if err != nil {
		return nil, "", err
	}
	text := fmt.Sprintf("Hearing of %s continued to %s. Reason: %s", longDate(h.day), longDate(day), in.Reason)
	_, n, err := w.outcome(ctx, env, sc, h, "continued", in.Reason, text, map[string]any{"to": next, "start": start})
	if err != nil {
		return nil, "", err
	}
	return map[string]any{"caseId": sc.id.String(), "state": sc.state, "revision": sc.revision + 1, "hearingId": next.String(),
		"start": start.Format(time.RFC3339), "docket": []int{n}}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// recordHearing records that a hearing was held, or that the matter was
// decided at it (hearing.outcome, input { outcome: held | decided, note, docket }).
func (w *worker) recordHearing(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readProceeding(env)
	if why != "" {
		return reject("%s", why)
	}
	if in.Outcome != "held" && in.Outcome != "decided" {
		return reject("Choose what happened at the hearing.")
	}
	sc, why, err := w.staffOnCase(ctx, env, "record a hearing in")
	if sc == nil {
		return nil, why, err
	}
	h, why, err := scheduledHearing(ctx, env, sc)
	if h == nil {
		return nil, why, err
	}
	if h.start.After(env.Now) {
		return reject("This hearing has not begun; vacate or continue it instead.")
	}
	text := fmt.Sprintf("Hearing of %s held.", longDate(h.day))
	if in.Outcome == "decided" {
		text = fmt.Sprintf("Hearing of %s held; matter decided.", longDate(h.day))
	}
	if in.Docket != "" { // what the clerk adds, in the same entry
		text += " " + in.Docket
	}
	_, n, err := w.outcome(ctx, env, sc, h, in.Outcome, in.Note, text, nil)
	if err != nil {
		return nil, "", err
	}
	return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1, Docket: []int{n}}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

type openDeadline struct {
	id          uuid.UUID
	rule        string
	authority   string
	responsible *string
	participant *string
	due         calendar.Date
}

// lockDeadline finds an open deadline of the case, by the input's ID.
func lockDeadline(ctx context.Context, env *processor.Env, sc *staffCase, id string) (*openDeadline, string, error) {
	d := &openDeadline{}
	var due string
	err := env.Tx.QueryRow(ctx, `SELECT deadline_id, rule, authority, responsible_role, responsible_participant, due::text FROM deadline
		WHERE case_id = $1 AND deadline_id = as_id($2) AND status = 'open' FOR UPDATE`, sc.id, id).Scan(&d.id, &d.rule, &d.authority, &d.responsible, &d.participant, &due)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "Choose an open deadline of this case.", nil
	} else if err != nil {
		return nil, "", err
	}
	d.due, err = calendar.ParseDate(due)
	return d, "", err
}

// satisfyDeadline marks an open deadline met (deadline.satisfy, input
// { deadline, note }).
func (w *worker) satisfyDeadline(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readProceeding(env)
	if why != "" {
		return reject("%s", why)
	}
	sc, why, err := w.staffOnCase(ctx, env, "close a deadline in")
	if sc == nil {
		return nil, why, err
	}
	d, why, err := lockDeadline(ctx, env, sc, in.Deadline)
	if d == nil {
		return nil, why, err
	}
	eventID, err := courtEvent(ctx, env, sc, "deadline.satisfy", map[string]any{"deadline": d.id, "rule": d.rule, "note": in.Note})
	if err != nil {
		return nil, "", err
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE deadline SET status = 'satisfied', closed_event_id = $2 WHERE deadline_id = $1`, d.id, eventID); err != nil {
		return nil, "", err
	}
	return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// extendDeadline gives an open deadline a later due date (deadline.extend,
// input { deadline, due, reason }). The extension supersedes the deadline
// with a new one; it never rewrites the old due date.
func (w *worker) extendDeadline(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readProceeding(env)
	if why != "" {
		return reject("%s", why)
	}
	if in.Reason == "" {
		return reject("Give the reason for the extension.")
	}
	due, err := calendar.ParseDate(in.Due)
	if err != nil {
		return reject("Give the new due date as a date.")
	}
	sc, why, err := w.staffOnCase(ctx, env, "extend a deadline in")
	if sc == nil {
		return nil, why, err
	}
	d, why, err := lockDeadline(ctx, env, sc, in.Deadline)
	if d == nil {
		return nil, why, err
	}
	if !due.After(d.due) {
		return reject("The new due date must be after %s.", longDate(d.due))
	}
	open, err := sc.court.Calendar.IsCourtDay(due)
	if err != nil {
		why, err := uncovered(err)
		return nil, why, err
	}
	if !open {
		return reject("%s is not a court day.", longDate(due))
	}
	next := uuid.New()
	eventID, err := courtEvent(ctx, env, sc, "deadline.extend", map[string]any{"deadline": d.id, "to": next, "due": due.String(), "reason": in.Reason})
	if err != nil {
		return nil, "", err
	}
	trace, _ := json.Marshal(map[string]any{"extends": d.id, "from": d.due.String(), "reason": in.Reason})
	if _, err := env.Tx.Exec(ctx, `INSERT INTO deadline (deadline_id, case_id, rule, authority, responsible_role, responsible_participant, due, trace, created_event_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8, $9)`, next, sc.id, d.rule, d.authority, d.responsible, d.participant, due.String(), trace, eventID); err != nil {
		return nil, "", err
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE deadline SET status = 'superseded', superseded_by = $2, closed_event_id = $3 WHERE deadline_id = $1`, d.id, next, eventID); err != nil {
		return nil, "", err
	}
	n, err := docket(ctx, env, sc, eventID, fmt.Sprintf("Deadline (%s) extended from %s to %s. Reason: %s", strings.ReplaceAll(d.rule, "_", " "), longDate(d.due), longDate(due), in.Reason))
	if err != nil {
		return nil, "", err
	}
	return map[string]any{"caseId": sc.id.String(), "state": sc.state, "revision": sc.revision + 1, "deadlineId": next.String(), "docket": []int{n}},
		"", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// RemindEvery is how many days pass before the same overdue deadline may be
// reminded of again, so that two clerks do not both write to a guardian.
const RemindEvery = 7

// remindDeadlines sends a reminder of each overdue deadline of the case to
// whoever is responsible for it (deadline.remind, input { note? }): through
// counsel, or by mail. Each is an event and a docket entry. It changes no
// due date and is not an order.
func (w *worker) remindDeadlines(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readProceeding(env)
	if why != "" {
		return reject("%s", why)
	}
	sc, why, err := w.staffOnCase(ctx, env, "send a reminder in")
	if sc == nil {
		return nil, why, err
	}
	today, err := sc.court.Calendar.Today(env.Now)
	if err != nil {
		why, err := uncovered(err)
		return nil, why, err
	}
	type late struct {
		openDeadline
		someone bool
		last    *time.Time
	}
	rows, err := env.Tx.Query(ctx, `SELECT d.deadline_id, d.rule, d.responsible_role, d.responsible_participant, d.due::text,
			EXISTS (SELECT 1 FROM case_participation p WHERE p.case_id = d.case_id AND p.until_at IS NULL AND p.role = d.responsible_role
				AND (d.responsible_participant IS NULL OR p.participant_key = d.responsible_participant)),
			(SELECT max(e.occurred_at) FROM case_event e WHERE e.case_id = d.case_id AND e.event_code = 'deadline.remind' AND e.outcome->>'deadline' = d.deadline_id::text)
		FROM deadline d WHERE d.case_id = $1 AND d.status = 'open' AND d.due < $2::date ORDER BY d.due, d.rule, d.deadline_id`, sc.id, today.String())
	if err != nil {
		return nil, "", err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (late, error) {
		var d late
		var due string
		err := r.Scan(&d.id, &d.rule, &d.responsible, &d.participant, &due, &d.someone, &d.last)
		if err == nil {
			d.due, err = calendar.ParseDate(due)
		}
		return d, err
	})
	if err != nil {
		return nil, "", err
	}
	if len(list) == 0 {
		return reject("Nothing in this case is overdue.")
	}
	entries := []int{}
	for _, d := range list {
		rule := strings.ReplaceAll(d.rule, "_", " ")
		if !d.someone {
			why = fmt.Sprintf("The case has no one responsible for the overdue deadline (%s).", rule)
			continue
		}
		if d.last != nil {
			loc, err := sc.court.Calendar.Location(today)
			if err != nil {
				why, err := uncovered(err)
				return nil, why, err
			}
			if on := calendar.DateOf(d.last.In(loc)); on.AddDays(RemindEvery).After(today) {
				why = fmt.Sprintf("A reminder was already sent on %s. Wait %d days before another.", longDate(on), RemindEvery)
				continue
			}
		}
		eventID, err := courtEvent(ctx, env, sc, "deadline.remind", map[string]any{"deadline": d.id, "rule": d.rule, "due": d.due.String(), "note": in.Note})
		if err != nil {
			return nil, "", err
		}
		sc.revision++
		text := fmt.Sprintf("Reminder: a deadline in this case (%s) passed on %s, and the court's record does not show it as met.", rule, longDate(d.due))
		if in.Note != "" {
			text += " " + in.Note
		}
		if err := sendNotices(ctx, env, sc.id, eventID, "overdue_reminder", []string{*d.responsible}, d.participant, nil, text, today); err != nil {
			return nil, "", err
		}
		n, err := docket(ctx, env, sc, eventID, fmt.Sprintf("Reminder issued: deadline (%s) passed on %s.", rule, longDate(d.due)))
		if err != nil {
			return nil, "", err
		}
		entries = append(entries, n)
	}
	if len(entries) == 0 {
		return reject("%s", why)
	}
	return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision, Docket: entries}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}
