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

	"openxcms/internal/processor"
)

// Access to the court record (roadmap step 5, ADR 0028). Sealing,
// unsealing, and expungement are court events on the case, entered by its
// staff or judicial officers, each citing its authority. Break-glass and
// audited reads are not case transactions: they leave an audit entry, and
// break-glass a time-limited grant, but no case event and no new revision.
// What each viewer may then see is decided on every read path by the
// primary's case_disclosure function.

// Limits on what these commands carry.
const (
	MaxAuthorityRunes = 500
	MinReasonRunes    = 10 // a break-glass reason must say something
)

type accessInput struct {
	Authority string `json:"authority"` // the order or rule, such as "Order of March 3, 2027"
	Reason    string `json:"reason"`
	Read      string `json:"read"`  // audit.read: what was read
	Row       string `json:"row"`   // audit.read: its ID
	Level     string `json:"level"` // audit.read: sealed or confidential
}

func readAccess(env *processor.Env) (accessInput, string) {
	var in accessInput
	if len(env.Command.Body.Input) > 0 && json.Unmarshal(env.Command.Body.Input, &in) != nil {
		return in, "The request could not be read."
	}
	in.Authority, in.Reason = strings.TrimSpace(in.Authority), strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(in.Authority) > MaxAuthorityRunes {
		return in, fmt.Sprintf("The authority is limited to %d characters.", MaxAuthorityRunes)
	}
	if utf8.RuneCountInString(in.Reason) > MaxReasonRunes {
		return in, fmt.Sprintf("The reason is limited to %d characters.", MaxReasonRunes)
	}
	return in, ""
}

// wholeCase reads the case's active whole-case restrictions.
func wholeCase(ctx context.Context, tx pgx.Tx, caseID uuid.UUID) (sealed, expunged bool, err error) {
	rows, err := tx.Query(ctx, `SELECT kind FROM disclosure_restriction WHERE case_id = $1 AND target = 'case' AND ended_event_id IS NULL`, caseID)
	if err != nil {
		return false, false, err
	}
	kinds, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, k := range kinds {
		sealed = sealed || k == "seal"
		expunged = expunged || k == "expunge"
	}
	return sealed, expunged, err
}

// sealCase seals a whole case (case.seal, input { authority }). The seal's
// audience is the case type's staff and judicial officers and the case's
// participants; everyone else, the public projection included, loses it.
func (w *worker) sealCase(ctx context.Context, env *processor.Env) (any, string, error) {
	return w.restrictCase(ctx, env, "seal")
}

// expungeCase expunges a case (case.expunge, input { authority }): it
// leaves every read path, for everyone. It cannot be undone here.
func (w *worker) expungeCase(ctx context.Context, env *processor.Env) (any, string, error) {
	return w.restrictCase(ctx, env, "expunge")
}

func (w *worker) restrictCase(ctx context.Context, env *processor.Env, kind string) (any, string, error) {
	in, why := readAccess(env)
	if why != "" {
		return reject("%s", why)
	}
	if in.Authority == "" {
		return reject("Cite the order or rule that %ss the case.", kind)
	}
	sc, why, err := w.caseFor(ctx, env, kind+" a case", "staff", "judicial_officer")
	if sc == nil {
		return nil, why, err
	}
	sealed, expunged, err := wholeCase(ctx, env.Tx, sc.id)
	switch {
	case err != nil:
		return nil, "", err
	case expunged:
		return reject("This case has been expunged.")
	case sealed && kind == "seal":
		return reject("This case is already sealed.")
	}
	var audience []string
	for _, r := range sc.def.Def.Roles {
		if r.Kind == "staff" || r.Kind == "judicial_officer" {
			audience = append(audience, r.Code)
		}
	}
	if kind == "expunge" {
		audience = []string{} // no one
	}
	eventID, err := courtEvent(ctx, env, sc, "case."+kind, map[string]any{"authority": in.Authority, "audience": audience})
	if err != nil {
		return nil, "", err
	}
	if _, err := env.Tx.Exec(ctx, `INSERT INTO disclosure_restriction (restriction_id, case_id, rule, authority, target, audience, effective, case_event_id, kind, participants)
		VALUES ($1, $2, $3, $4, 'case', $5, tstzrange($6, NULL), $7, $3, $8)`,
		uuid.NewSHA1(env.Command.ID, []byte(kind)), sc.id, kind, in.Authority, audience, env.Now, eventID, kind == "seal"); err != nil {
		return nil, "", err
	}
	res := Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1}
	if kind == "seal" { // an expunged case has no docket anyone may read
		n, err := docket(ctx, env, sc, eventID, "Case sealed. Authority: "+in.Authority)
		if err != nil {
			return nil, "", err
		}
		res.Docket = []int{n}
	}
	return res, "", touchCase(ctx, env, sc.id)
}

// unsealCase lifts every active seal on a case (case.unseal, input
// { authority }), under its own authority. An expungement stays.
func (w *worker) unsealCase(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readAccess(env)
	if why != "" {
		return reject("%s", why)
	}
	if in.Authority == "" {
		return reject("Cite the order or rule that unseals the case.")
	}
	sc, why, err := w.caseFor(ctx, env, "unseal a case", "staff", "judicial_officer")
	if sc == nil {
		return nil, why, err
	}
	sealed, expunged, err := wholeCase(ctx, env.Tx, sc.id)
	switch {
	case err != nil:
		return nil, "", err
	case expunged:
		return reject("This case has been expunged.")
	case !sealed:
		return reject("This case is not sealed.")
	}
	eventID, err := courtEvent(ctx, env, sc, "case.unseal", map[string]any{"authority": in.Authority})
	if err != nil {
		return nil, "", err
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE disclosure_restriction SET effective = tstzrange(lower(effective), GREATEST(lower(effective), $2)), ended_event_id = $3
		WHERE case_id = $1 AND target = 'case' AND kind = 'seal' AND ended_event_id IS NULL`, sc.id, env.Now, eventID); err != nil {
		return nil, "", err
	}
	n, err := docket(ctx, env, sc, eventID, "Seal lifted. Authority: "+in.Authority)
	if err != nil {
		return nil, "", err
	}
	return Result{CaseID: sc.id.String(), State: sc.state, Revision: sc.revision + 1, Docket: []int{n}}, "", touchCase(ctx, env, sc.id)
}

// touchCase publishes a change to the case and to everything shown apart
// from it (its hearings and filings), since who may read them all changed.
func touchCase(ctx context.Context, env *processor.Env, caseID uuid.UUID) error {
	if err := env.RecordChanged(ctx, "court_case", caseID.String()); err != nil {
		return err
	}
	rows, err := env.Tx.Query(ctx, `SELECT 'hearing', hearing_id::text FROM hearing WHERE case_id = $1
		UNION ALL SELECT 'filing', filing_id::text FROM court_case WHERE case_id = $1 AND filing_id IS NOT NULL
		UNION ALL SELECT 'filing', filing_id::text FROM filing_recording WHERE case_id = $1 AND result = 'recorded'`, caseID)
	if err != nil {
		return err
	}
	type ref struct{ Table, Row string }
	refs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ref])
	if err != nil {
		return err
	}
	for _, r := range refs {
		if err := env.RecordChanged(ctx, r.Table, r.Row); err != nil {
			return err
		}
	}
	return nil
}

// breakGlass lets a staff user outside a restricted case's audience read
// it for a stated reason, for a limited time (access.breakGlass, input
// { reason }). It is audited, published for review, and told to the user.
func (w *worker) breakGlass(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readAccess(env)
	if why != "" {
		return reject("%s", why)
	}
	if utf8.RuneCountInString(in.Reason) < MinReasonRunes {
		return reject("State why you need this case, in at least %d characters.", MinReasonRunes)
	}
	var t struct {
		CaseID uuid.UUID `json:"caseId"`
	}
	if err := json.Unmarshal(env.Command.Body.Target, &t); err != nil || t.CaseID.String() != env.Command.PartitionKey {
		return reject("Choose a case.")
	}
	roles, err := workspaceRoles(ctx, env.Tx, env.Command.Authority)
	if err != nil {
		return nil, "", err
	}
	if len(roles) == 0 {
		return reject("Only court staff may open a restricted case.")
	}
	var number, zone string
	var confidential bool
	err = env.Tx.QueryRow(ctx, `SELECT COALESCE(n.number, ''), COALESCE(f.confidential, false), ct.time_zone FROM court_case c
		JOIN court ct USING (court_id) LEFT JOIN case_number n USING (case_id) LEFT JOIN filing f ON f.filing_id = c.filing_id
		WHERE c.case_id = $1 FOR SHARE OF c`, t.CaseID).Scan(&number, &confidential, &zone)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("There is no such case.")
	} else if err != nil {
		return nil, "", err
	}
	sealed, expunged, err := wholeCase(ctx, env.Tx, t.CaseID)
	switch {
	case err != nil:
		return nil, "", err
	case expunged:
		return reject("There is no such case.") // an expunged case is not there to open
	case !sealed && !confidential:
		return reject("This case is not restricted; it needs no break-glass access.")
	}
	// The grant runs by the database's clock, which every read path checks.
	grant := uuid.NewSHA1(env.Command.ID, []byte("grant"))
	var until time.Time
	if err := env.Tx.QueryRow(ctx, `INSERT INTO access_grant (grant_id, case_id, user_id, reason, effective, command_id)
		VALUES ($1, $2, $3::uuid, $4, tstzrange(now(), now() + make_interval(secs => $5)), $6) RETURNING upper(effective)`,
		grant, t.CaseID, env.Command.Authority, in.Reason, w.cfg.BreakGlassFor.Seconds(), env.Command.ID).Scan(&until); err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "access.breakGlass", "court_case", t.CaseID.String()); err != nil {
		return nil, "", err
	}
	if err := env.Publish(ctx, "access.breakGlass", map[string]any{"grant": grant, "caseId": t.CaseID, "user": env.Command.Authority,
		"reason": in.Reason, "until": until.Format(time.RFC3339)}); err != nil {
		return nil, "", err
	}
	label := number
	if label == "" {
		label = "the case"
	}
	if err := env.Notice(ctx, env.Command.Authority, fmt.Sprintf("You may open %s until %s. Your reason is recorded, and your access will be reviewed.",
		label, until.In(zoneOf(zone)).Format("Jan 2 3:04 PM MST"))); err != nil {
		return nil, "", err
	}
	return map[string]any{"caseId": t.CaseID.String(), "caseNumber": number}, "", env.RecordChanged(ctx, "court_case", t.CaseID.String())
}

// auditRead records that a user read restricted material (audit.read,
// input { read, row, level }). The API releases the material only once
// this command is in the queue database; this records it on the primary.
func (w *worker) auditRead(ctx context.Context, env *processor.Env) (any, string, error) {
	in, why := readAccess(env)
	if why != "" {
		return reject("%s", why)
	}
	tables := map[string]string{"case": "court_case", "documents": "court_case", "history": "court_case", "hearing": "hearing", "task": "filing", "document": "filing_document", "docketDocument": "document_version"}
	table, ok := tables[in.Read]
	if !ok || (in.Level != "sealed" && in.Level != "confidential") || in.Row == "" || len(in.Row) > 100 {
		return reject("The read could not be recorded.")
	}
	return map[string]string{"read": in.Read}, "", env.Audit(ctx, "read."+in.Level+"."+in.Read, table, in.Row)
}

func zoneOf(name string) *time.Location {
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return time.UTC
}
