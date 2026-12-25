package casework

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/processor"
)

// Appearances of counsel (roadmap step 6, ADR 0030). The court enters an
// attorney's appearance for a participant in a case, and later their
// withdrawal, as court events with docket entries. An active appearance is
// what lets the attorney read the case through the external reader
// service; the withdrawal ends it at once, on every read path.
//
// The dates of representation are kept apart from that access (SH-87): they
// may be earlier than the day the court entered or ended the appearance, and
// they answer whether a person had a lawyer at a hearing.

type appearanceInput struct {
	UserID         string `json:"userId"`
	ParticipantKey string `json:"participantKey"`
	EffectiveOn    string `json:"effectiveOn"` // the first day of representation; today when empty
	LimitedTo      string `json:"limitedTo"`   // what a limited appearance covers; empty when full
	EndedOn        string `json:"endedOn"`     // on withdrawal, the last day of representation; today when empty
}

// localDay is the command's day in the court's time zone. Unlike courtDay it
// needs no published calendar, because it computes no deadline.
func localDay(ctx context.Context, env *processor.Env, sc *staffCase) (calendar.Date, error) {
	var zone string
	if err := env.Tx.QueryRow(ctx, `SELECT time_zone FROM court WHERE court_id = $1`, sc.court.ID).Scan(&zone); err != nil {
		return calendar.Date{}, err
	}
	return calendar.In(env.Now, zoneOf(zone)), nil
}

// pastDay reads a day that is today when empty and never in the future.
func pastDay(s string, today calendar.Date) (calendar.Date, bool) {
	if s = strings.TrimSpace(s); s == "" {
		return today, true
	}
	d, err := calendar.ParseDate(s)
	return d, err == nil && !d.After(today)
}

// enterAppearance (appearance.enter, input { userId, participantKey,
// effectiveOn?, limitedTo? }).
func (w *worker) enterAppearance(ctx context.Context, env *processor.Env) (any, string, error) {
	var in appearanceInput
	if err := json.Unmarshal(env.Command.Body.Input, &in); err != nil {
		return reject("The request could not be read.")
	}
	attorney, err := uuid.Parse(in.UserID)
	if err != nil {
		return reject("Choose the attorney.")
	}
	in.ParticipantKey = strings.TrimSpace(in.ParticipantKey)
	sc, why, err := w.caseFor(ctx, env, "enter an appearance", "staff", "judicial_officer")
	if sc == nil {
		return nil, why, err
	}
	today, err := localDay(ctx, env, sc)
	if err != nil {
		return nil, "", err
	}
	from, ok := pastDay(in.EffectiveOn, today)
	if !ok {
		return reject("Representation must start on a date no later than today.")
	}
	scope, note := "full", ""
	if in.LimitedTo = strings.TrimSpace(in.LimitedTo); in.LimitedTo != "" {
		scope, note = "limited", ", limited to "+in.LimitedTo
	}
	var name, kind, status string
	err = env.Tx.QueryRow(ctx, `SELECT display_name, kind, status FROM app_user WHERE user_id = $1`, attorney).Scan(&name, &kind, &status)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return reject("There is no such attorney.")
	case err != nil:
		return nil, "", err
	case kind != "external" || status != "active":
		return reject("Only an active external account can appear in a case.")
	}
	var role string
	err = env.Tx.QueryRow(ctx, `SELECT role FROM case_participation WHERE case_id = $1 AND participant_key = $2 AND until_at IS NULL LIMIT 1`,
		sc.id, in.ParticipantKey).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("Choose a participant in this case.")
	} else if err != nil {
		return nil, "", err
	}
	var already bool
	if err := env.Tx.QueryRow(ctx, `SELECT appears($1, $2)`, sc.id, attorney.String()).Scan(&already); err != nil {
		return nil, "", err
	}
	if already {
		return reject("This attorney already appears in the case.")
	}
	eventID, err := courtEvent(ctx, env, sc, "appearance.enter", map[string]any{"userId": attorney, "participantKey": in.ParticipantKey,
		"effectiveOn": from, "scope": scope, "limitedTo": in.LimitedTo})
	if err != nil {
		return nil, "", err
	}
	if _, err := env.Tx.Exec(ctx, `INSERT INTO appearance (appearance_id, case_id, user_id, participant_key, from_at, entered_event_id, command_id, effective_on, scope, limited_to)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::date, $9, NULLIF($10, ''))`, uuid.NewSHA1(env.Command.ID, []byte("appearance")), sc.id, attorney, in.ParticipantKey, env.Now, eventID, env.Command.ID,
		from.String(), scope, in.LimitedTo); err != nil {
		return nil, "", err
	}
	n, err := docket(ctx, env, sc, eventID, "Appearance of counsel for "+in.ParticipantKey+" ("+role+")"+note+": "+name+".")
	if err != nil {
		return nil, "", err
	}
	if err := env.Notice(ctx, attorney.String(), "Your appearance has been entered. You may read the case through the court's reader service."); err != nil {
		return nil, "", err
	}
	return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1, Docket: []int{n}}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// withdrawAppearance (appearance.withdraw, input { userId, endedOn? }) ends the
// attorney's appearance in the case.
func (w *worker) withdrawAppearance(ctx context.Context, env *processor.Env) (any, string, error) {
	var in appearanceInput
	if err := json.Unmarshal(env.Command.Body.Input, &in); err != nil {
		return reject("The request could not be read.")
	}
	attorney, err := uuid.Parse(in.UserID)
	if err != nil {
		return reject("Choose the attorney.")
	}
	sc, why, err := w.caseFor(ctx, env, "withdraw an appearance", "staff", "judicial_officer")
	if sc == nil {
		return nil, why, err
	}
	var id uuid.UUID
	var key, name, effective string
	err = env.Tx.QueryRow(ctx, `SELECT a.appearance_id, a.participant_key, u.display_name, a.effective_on::text FROM appearance a JOIN app_user u USING (user_id)
		WHERE a.case_id = $1 AND a.user_id = $2 AND a.withdrawn_event_id IS NULL FOR UPDATE OF a`, sc.id, attorney).Scan(&id, &key, &name, &effective)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("This attorney does not appear in the case.")
	} else if err != nil {
		return nil, "", err
	}
	today, err := localDay(ctx, env, sc)
	if err != nil {
		return nil, "", err
	}
	ended, ok := pastDay(in.EndedOn, today)
	if !ok || ended.String() < effective {
		return nil, "Representation must end on a date from " + effective + " to today.", nil
	}
	eventID, err := courtEvent(ctx, env, sc, "appearance.withdraw", map[string]any{"userId": attorney, "participantKey": key, "endedOn": ended})
	if err != nil {
		return nil, "", err
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE appearance SET withdrawn_event_id = $2, until_at = $3, ended_on = $4::date WHERE appearance_id = $1`, id, eventID, env.Now, ended.String()); err != nil {
		return nil, "", err
	}
	n, err := docket(ctx, env, sc, eventID, "Counsel for "+key+" withdrew: "+name+".")
	if err != nil {
		return nil, "", err
	}
	return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1, Docket: []int{n}}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}
