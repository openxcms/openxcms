package casework

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/processor"
)

// MaxDocketRunes limits a clerk's docket entry.
const MaxDocketRunes = 2000

// Practice-neutral clerk commands on an open case (roadmap step 4, ADR
// 0025): a docket entry in the clerk's words, and setting a hearing. They
// are court events that every case type has, so they are not in case type
// definitions: each is a case_event under the case's pinned version, by a
// staff role of that case type, and moves the case's revision.

type staffCase struct {
	id       uuid.UUID
	state    string
	revision int
	version  uuid.UUID
	court    court
	def      *engine.Version
}

// staffOnCase locks an open case and checks that the actor holds a staff
// role of its case type.
func (w *worker) staffOnCase(ctx context.Context, env *processor.Env, verb string) (*staffCase, string, error) {
	return w.caseFor(ctx, env, verb, "staff")
}

// caseFor locks a case and checks that the actor holds a role of one of
// the kinds given in its case type, such as staff or judicial_officer.
func (w *worker) caseFor(ctx context.Context, env *processor.Env, verb string, kinds ...string) (*staffCase, string, error) {
	var t struct {
		CaseID uuid.UUID `json:"caseId"`
	}
	if err := json.Unmarshal(env.Command.Body.Target, &t); err != nil || t.CaseID.String() != env.Command.PartitionKey {
		return nil, "Choose a case to " + verb + ".", nil
	}
	sc := &staffCase{id: t.CaseID}
	var courtID uuid.UUID
	err := env.Tx.QueryRow(ctx, `SELECT state, revision, case_type_version_id, court_id FROM court_case WHERE case_id = $1 FOR UPDATE`, t.CaseID).
		Scan(&sc.state, &sc.revision, &sc.version, &courtID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "Choose a case to " + verb + ".", nil
	} else if err != nil {
		return nil, "", err
	}
	v, err := w.version(ctx, env.Tx, sc.version)
	if err != nil {
		return nil, "", err
	}
	roles, err := workspaceRoles(ctx, env.Tx, env.Command.Authority)
	if err != nil {
		return nil, "", err
	}
	staff := false
	for _, r := range v.Def.Roles {
		staff = staff || (contains(kinds, r.Kind) && contains(roles, r.Code))
	}
	if !staff {
		if contains(kinds, "judicial_officer") {
			return nil, "Only court staff and judicial officers may " + verb + ".", nil
		}
		return nil, "Only court staff may " + verb + ".", nil
	}
	sc.def = v
	if sc.court, err = w.court(ctx, env.Tx, "court_id = $1", courtID); err != nil {
		return nil, "", err
	}
	return sc, "", nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// courtEvent records a practice-neutral event and moves the revision.
func courtEvent(ctx context.Context, env *processor.Env, sc *staffCase, code string, outcome any) (int64, error) {
	b, _ := json.Marshal(outcome)
	var id int64
	err := env.Tx.QueryRow(ctx, `INSERT INTO case_event (case_id, revision, event_code, from_state, to_state, case_type_version_id, actor, occurred_at, outcome, command_id)
		VALUES ($1, $2, $3, $4, $4, $5, $6, $7, $8, $9) RETURNING case_event_id`,
		sc.id, sc.revision+1, code, sc.state, sc.version, env.Command.Authority, env.Now, b, env.Command.ID).Scan(&id)
	if err != nil {
		return 0, err
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE court_case SET revision = revision + 1 WHERE case_id = $1`, sc.id); err != nil {
		return 0, err
	}
	return id, env.Audit(ctx, code, "court_case", sc.id.String())
}

// addEntry adds the clerk's own docket entry (docket.addEntry, input { text }).
func (w *worker) addEntry(ctx context.Context, env *processor.Env) (any, string, error) {
	var in struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(env.Command.Body.Input, &in)
	text := strings.TrimSpace(in.Text)
	switch {
	case text == "":
		return reject("The docket entry is empty.")
	case utf8.RuneCountInString(text) > MaxDocketRunes:
		return reject("Docket entries are limited to %d characters.", MaxDocketRunes)
	}
	sc, why, err := w.staffOnCase(ctx, env, "add a docket entry to")
	if sc == nil {
		return nil, why, err
	}
	eventID, err := courtEvent(ctx, env, sc, "docket.addEntry", map[string]any{"docket": []map[string]string{{"text": text}}})
	if err != nil {
		return nil, "", err
	}
	var n int
	if err := env.Tx.QueryRow(ctx, `INSERT INTO docket_entry (case_id, entry_number, text, entered_at, case_event_id, command_id)
		SELECT $1, COALESCE(max(entry_number), 0) + 1, $2, $3, $4, $5 FROM docket_entry WHERE case_id = $1 RETURNING entry_number`,
		sc.id, text, env.Now, eventID, env.Command.ID).Scan(&n); err != nil {
		return nil, "", err
	}
	return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1, Docket: []int{n}}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// setHearing sets the case's next hearing (hearing.set): at the setting its
// petition's issued citation names, or HearingAfterDays out on a court day,
// at the court's hearing time and room. A case has one scheduled hearing
// (one without an outcome) at a time.
func (w *worker) setHearing(ctx context.Context, env *processor.Env) (any, string, error) {
	sc, why, err := w.staffOnCase(ctx, env, "set a hearing in")
	if sc == nil {
		return nil, why, err
	}
	var scheduled time.Time
	err = env.Tx.QueryRow(ctx, `SELECT s.starts_at FROM hearing h JOIN calendar_session s USING (session_id)
		WHERE h.case_id = $1 AND NOT EXISTS (SELECT 1 FROM hearing_outcome o WHERE o.hearing_id = h.hearing_id) ORDER BY s.starts_at LIMIT 1`, sc.id).Scan(&scheduled)
	if err == nil {
		loc, _ := sc.court.Calendar.Location(calendar.DateOf(scheduled))
		if loc != nil {
			scheduled = scheduled.In(loc)
		}
		return reject("This case already has a hearing set for %s.", scheduled.Format("January 2, 2006"))
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", err
	}
	today, err := sc.court.Calendar.Today(env.Now)
	if err != nil {
		why, err := uncovered(err)
		return nil, why, err
	}
	purpose := "Hearing"
	var on *string
	err = env.Tx.QueryRow(ctx, `SELECT hearing_on::text FROM filing WHERE case_id = $1 AND hearing_on IS NOT NULL AND hearing_on > $2::date
		AND NOT EXISTS (SELECT 1 FROM hearing h WHERE h.case_id = $1) ORDER BY received_at LIMIT 1`,
		sc.id, today.String()).Scan(&on)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", err
	}
	var day calendar.Date
	if on != nil {
		purpose = "Hearing on the petition"
		day, err = calendar.ParseDate(*on)
	} else {
		var r calendar.Result
		r, err = calendar.Compute(sc.court.Calendar, calendar.Request{From: today, Add: calendar.Offset{Days: w.cfg.HearingAfterDays}, Roll: calendar.RollNext, Rule: "hearing setting"})
		day = r.Due
	}
	if err != nil {
		why, err := uncovered(err)
		return nil, why, err
	}
	hearing, start, err := w.placeHearing(ctx, env, sc, day, purpose, nil)
	if err != nil {
		return nil, "", err
	}
	if _, err := courtEvent(ctx, env, sc, "hearing.set", map[string]any{"hearing": hearing, "start": start, "purpose": purpose}); err != nil {
		return nil, "", err
	}
	return map[string]any{"caseId": sc.id.String(), "state": sc.state, "revision": sc.revision + 1, "hearingId": hearing.String(),
		"start": start.Format(time.RFC3339)}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// placeHearing puts a hearing of the case on a day, at the court's hearing
// time and room, in the calendar session shared by hearings at the same
// time and room (created with the first judicial officer if none exists).
func (w *worker) placeHearing(ctx context.Context, env *processor.Env, sc *staffCase, day calendar.Date, purpose string, continued *uuid.UUID) (uuid.UUID, time.Time, error) {
	hh, mm := 9, 0
	if t, err := time.Parse("3:04 PM", w.cfg.HearingTime); err == nil {
		hh, mm = t.Hour(), t.Minute()
	}
	start, err := sc.court.Calendar.Instant(day, hh, mm)
	if err != nil {
		return uuid.Nil, start, err
	}
	var session uuid.UUID
	err = env.Tx.QueryRow(ctx, `SELECT session_id FROM calendar_session WHERE court_id = $1 AND starts_at = $2 AND location = $3 LIMIT 1`, sc.court.ID, start, w.cfg.HearingRoom).Scan(&session)
	if errors.Is(err, pgx.ErrNoRows) {
		session = uuid.New()
		_, err = env.Tx.Exec(ctx, `INSERT INTO calendar_session (session_id, court_id, starts_at, location, judicial_officer, command_id)
			VALUES ($1, $2, $3, $4, (SELECT u.user_id FROM app_user u JOIN user_role r USING (user_id) WHERE r.role = 'judge' AND u.status = 'active' ORDER BY u.display_name LIMIT 1), $5)`,
			session, sc.court.ID, start, w.cfg.HearingRoom, env.Command.ID)
	}
	if err != nil {
		return uuid.Nil, start, err
	}
	hearing := uuid.New()
	if _, err := env.Tx.Exec(ctx, `INSERT INTO hearing (hearing_id, session_id, case_id, purpose, continued_from, command_id) VALUES ($1, $2, $3, $4, $5, $6)`,
		hearing, session, sc.id, purpose, continued, env.Command.ID); err != nil {
		return uuid.Nil, start, err
	}
	return hearing, start, env.RecordChanged(ctx, "hearing", hearing.String())
}
