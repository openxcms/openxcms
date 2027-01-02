package casework

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/forms"
	"openxcms/internal/history"
	"openxcms/internal/processor"
)

// PublishRole is the workspace role that may publish a case type version
// to a court (docs/case-type-definitions.md, Publication).
const PublishRole = "configuration_manager"

var reCode = regexp.MustCompile(`^[A-Z][A-Z0-9-]*$`)

// publish adopts a validated case type version for a court. The version is
// stored as its resolved definition with its digest; it never changes. An
// open-ended version stays in effect until a later one starts, and no other
// overlap is allowed (check 6, ADR 0054). Publications of one case type
// share a partition, so they are checked one at a time.
//
// Target: {"court": "<code>", "caseType": "<code>"}. Input: {"definition": {...}}.
func (w *worker) publish(ctx context.Context, env *processor.Env) (any, string, error) {
	var target struct {
		Court    string `json:"court"`
		CaseType string `json:"caseType"`
	}
	var input struct {
		Definition json.RawMessage `json:"definition"`
	}
	if err := decode(env.Command.Body.Target, &target); err != nil {
		return reject("The target is not valid.")
	}
	if err := decode(env.Command.Body.Input, &input); err != nil {
		return reject("The input is not valid.")
	}
	held, err := workspaceRoles(ctx, env.Tx, env.Command.Authority)
	if err != nil {
		return nil, "", err
	}
	if !slices.Contains(held, PublishRole) {
		return reject("Only a configuration manager may publish a case type version.")
	}
	var d engine.Definition
	if err := decode(input.Definition, &d); err != nil {
		return reject("The definition is not valid: %v", err)
	}
	if d.CaseType.Code != target.CaseType {
		return reject("The definition is for %s, not %s.", d.CaseType.Code, target.CaseType)
	}
	v, err := engine.Validate(&d, engine.Options{UseCases: w.cfg.UseCases})
	if err != nil {
		return reject("%v", err)
	}
	c, err := w.court(ctx, env.Tx, "code = $1", target.Court)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("There is no court %s.", target.Court)
	} else if err != nil {
		return nil, "", err
	}
	effective := "[" + d.Version.Effective.From + "," + d.Version.Effective.To + ")"
	var overlaps bool
	if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM case_type_version WHERE court_id = $1 AND case_type_code = $2 AND version <> $3 AND effective && $4::daterange
		AND NOT (upper_inf(effective) AND version < $3 AND lower(effective) < lower($4::daterange))
		AND NOT (upper_inf($4::daterange) AND version > $3 AND lower(effective) > lower($4::daterange)))`,
		c.ID, d.CaseType.Code, d.Version.Number, effective).Scan(&overlaps); err != nil {
		return nil, "", err
	}
	if overlaps {
		return reject("%s overlaps another published version of %s.", d.ID(), d.CaseType.Code)
	}
	id := uuid.New()
	def, _ := json.Marshal(&d)
	_, err = env.Tx.Exec(ctx, `INSERT INTO case_type_version (case_type_version_id, court_id, case_type_code, version, practice_area, effective, digest, definition, published_at, command_id)
		VALUES ($1, $2, $3, $4, $5, $6::daterange, $7, $8, $9, $10)`,
		id, c.ID, d.CaseType.Code, d.Version.Number, d.CaseType.PracticeArea, effective, v.Digest, def, env.Now, env.Command.ID)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return reject("%s is already published for %s.", d.ID(), target.Court)
	}
	if err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "caseType.publish", "case_type_version", id.String()); err != nil {
		return nil, "", err
	}
	return map[string]any{"caseTypeVersionId": id, "digest": v.Digest}, "", nil
}

func workspaceRoles(ctx context.Context, tx pgx.Tx, user string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT role FROM user_role WHERE user_id = as_id($1)
		UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = as_id($1)`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// eventInput is a case command's input: the engine's input, plus what the
// court record needs beside it.
type eventInput struct {
	Event            string     `json:"event"`
	ExpectedRevision int        `json:"expectedRevision,omitempty"`
	Caption          string     `json:"caption,omitempty"` // case.open only
	FilingID         *uuid.UUID `json:"-"`                 // Set only by acceptance.
	files            *forms.Files
	Input            map[string]any `json:"input"`
}

// open starts a case with a creating event, under the case type version in
// effect on the court's today. Target: {"caseId", "court", "caseType"}; the
// API derives the case ID from the request, and it is the partition key.
func (w *worker) open(ctx context.Context, env *processor.Env) (any, string, error) {
	var target struct {
		CaseID   uuid.UUID `json:"caseId"`
		Court    string    `json:"court"`
		CaseType string    `json:"caseType"`
	}
	var in eventInput
	if err := decode(env.Command.Body.Target, &target); err != nil || target.CaseID.String() != env.Command.PartitionKey {
		return reject("The target is not valid.")
	}
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The input is not valid.")
	}
	return w.openCase(ctx, env, target.CaseID, target.Court, target.CaseType, in, "")
}

// openCase opens a case with a creating event under the version of the
// case type in effect on the court's today.
func (w *worker) openCase(ctx context.Context, env *processor.Env, caseID uuid.UUID, courtCode, caseType string, in eventInput, number string) (any, string, error) {
	if in.Caption == "" || utf8.RuneCountInString(in.Caption) > 500 {
		return reject("The case needs a caption of at most 500 characters.")
	}
	var exists bool
	if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM court_case WHERE case_id = $1)`, caseID).Scan(&exists); err != nil {
		return nil, "", err
	}
	if exists {
		return reject("The case already exists.")
	}
	c, err := w.court(ctx, env.Tx, "code = $1", courtCode)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("There is no court %s.", courtCode)
	} else if err != nil {
		return nil, "", err
	}
	today, err := c.Calendar.Today(env.Now)
	if err != nil {
		return rejection(err)
	}
	var versionID uuid.UUID
	err = env.Tx.QueryRow(ctx, `SELECT case_type_version_id FROM case_type_version WHERE court_id = $1 AND case_type_code = $2 AND effective @> $3::date ORDER BY lower(effective) DESC LIMIT 1`,
		c.ID, caseType, today.String()).Scan(&versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("%s has no version of %s in effect on %s.", courtCode, caseType, today)
	} else if err != nil {
		return nil, "", err
	}
	v, err := w.version(ctx, env.Tx, versionID)
	if err != nil {
		return nil, "", err
	}
	if in.FilingID != nil {
		var ok bool
		if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM filing WHERE filing_id = $1 AND status = 'received' AND case_id IS NULL)`, *in.FilingID).Scan(&ok); err != nil {
			return nil, "", err
		}
		if !ok || caseID != CaseIDFor(*in.FilingID) {
			return reject("The filing is not on file.")
		}
	}
	return w.apply(ctx, env, applyArgs{caseID: caseID, court: c, versionID: versionID, v: v, in: in, today: today, number: number})
}

// event applies an event to an existing case. Target: {"caseId"}.
func (w *worker) event(ctx context.Context, env *processor.Env) (any, string, error) {
	var target struct {
		CaseID uuid.UUID `json:"caseId"`
	}
	var in eventInput
	if err := decode(env.Command.Body.Target, &target); err != nil || target.CaseID.String() != env.Command.PartitionKey {
		return reject("The target is not valid.")
	}
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The input is not valid.")
	}
	return w.caseEvent(ctx, env, target.CaseID, in)
}

// caseEvent applies an event to an existing case under its pinned version.
func (w *worker) caseEvent(ctx context.Context, env *processor.Env, caseID uuid.UUID, in eventInput) (any, string, error) {
	cs, versionID, courtID, err := w.loadCase(ctx, env.Tx, caseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("There is no such case.")
	} else if err != nil {
		return nil, "", err
	}
	c, err := w.court(ctx, env.Tx, "court_id = $1", courtID)
	if err != nil {
		return nil, "", err
	}
	v, err := w.version(ctx, env.Tx, versionID)
	if err != nil {
		return nil, "", err
	}
	today, err := c.Calendar.Today(env.Now)
	if err != nil {
		return rejection(err)
	}
	if in.files != nil {
		in.Event = in.files.EventFor(cs.State)
	}
	return w.apply(ctx, env, applyArgs{caseID: caseID, cs: cs, court: c, versionID: versionID, v: v, in: in, today: today})
}

type applyArgs struct {
	caseID    uuid.UUID
	cs        *engine.Case // nil when opening
	court     court
	versionID uuid.UUID
	v         *engine.Version
	in        eventInput
	today     calendar.Date
	number    string // a case number already reserved for an opening case
}

// apply lets the engine decide, then writes its outcome.
func (w *worker) apply(ctx context.Context, env *processor.Env, a applyArgs) (any, string, error) {
	if _, supplied := a.in.Input["filing"]; a.in.FilingID == nil && (supplied || a.v.RequiresFiling(a.in.Event)) {
		return reject("Use filing acceptance for reviewed filings.")
	}
	roles, err := actorRoles(ctx, env.Tx, env.Command.Authority, a.v)
	if err != nil {
		return nil, "", err
	}
	out, err := a.v.Apply(a.cs, engine.Command{Event: a.in.Event, Actor: engine.Actor{ID: env.Command.Authority, Roles: roles},
		Input: a.in.Input, Now: env.Now, ExpectedRevision: a.in.ExpectedRevision}, engine.Env{Calendar: a.court.Calendar, UseCases: w.cfg.UseCases})
	if err != nil {
		return rejection(err)
	}
	// Documents named on the docket must be on file.
	docs := map[string]uuid.UUID{}
	for _, d := range out.Docket {
		for _, ref := range d.Documents {
			id, err := uuid.Parse(ref)
			if err != nil {
				return reject("Document %q is not on file.", ref)
			}
			var ok bool
			if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM document_version WHERE document_version_id = $1
				AND ($2::uuid IS NULL OR EXISTS (
					SELECT 1 FROM filing_document WHERE filing_id = $2 AND document_version_id = $1)))`, id, a.in.FilingID).Scan(&ok); err != nil {
				return nil, "", err
			}
			if !ok {
				return reject("Document %s is not on file.", ref)
			}
			docs[ref] = id
		}
	}
	tx, cmdID := env.Tx, env.Command.ID
	fields, _ := json.Marshal(out.Fields)
	res := Result{CaseID: a.caseID.String(), State: out.To, Revision: out.Revision}
	if a.cs == nil {
		if _, err := tx.Exec(ctx, `INSERT INTO court_case (case_id, court_id, case_type_version_id, state, revision, fields, filing_id, opened_at, command_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, a.caseID, a.court.ID, a.versionID, out.To, out.Revision, fields, a.in.FilingID, env.Now, cmdID); err != nil {
			return nil, "", err
		}
		if res.CaseNumber, err = w.number(ctx, tx, a, env); err != nil {
			return nil, "", err
		}
		if _, err := history.Record(ctx, tx, history.CaseCaption, map[string]any{"case_id": a.caseID, "caption": a.in.Caption}, a.today,
			history.Source{Kind: "filing", ID: a.in.FilingID, CommandID: cmdID}, env.Now); err != nil {
			return nil, "", err
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE court_case SET state = $2, revision = $3, fields = fields || $4 WHERE case_id = $1`,
			a.caseID, out.To, out.Revision, fields); err != nil {
			return nil, "", err
		}
	}
	outcome, _ := json.Marshal(out)
	from := &out.From
	if out.From == "" {
		from = nil
	}
	var eventID int64
	if err := tx.QueryRow(ctx, `INSERT INTO case_event (case_id, revision, event_code, from_state, to_state, case_type_version_id, actor, occurred_at, outcome, command_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING case_event_id`,
		a.caseID, out.Revision, out.Event, from, out.To, a.versionID, env.Command.Authority, env.Now, outcome, cmdID).Scan(&eventID); err != nil {
		return nil, "", err
	}
	if err := w.participants(ctx, env, a, out); err != nil {
		return rejection(err) // a person who is not on record is the caller's to correct, not a failure to retry
	}
	for _, d := range out.Docket {
		var n int
		if err := tx.QueryRow(ctx, `INSERT INTO docket_entry (case_id, entry_number, text, entered_at, case_event_id, command_id)
			SELECT $1, COALESCE(max(entry_number), 0) + 1, $2, $3, $4, $5 FROM docket_entry WHERE case_id = $1 RETURNING entry_number`,
			a.caseID, d.Text, env.Now, eventID, cmdID).Scan(&n); err != nil {
			return nil, "", err
		}
		for _, ref := range d.Documents {
			if _, err := tx.Exec(ctx, `INSERT INTO docket_entry_document (case_id, entry_number, document_version_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
				a.caseID, n, docs[ref]); err != nil {
				return nil, "", err
			}
		}
		res.Docket = append(res.Docket, n)
	}
	if len(out.CompleteIn) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE task SET status = 'done', closed_event_id = $3 WHERE case_id = $1 AND queue = ANY($2) AND status = 'open'`,
			a.caseID, out.CompleteIn, eventID); err != nil {
			return nil, "", err
		}
	}
	for _, t := range out.OpenTasks {
		if _, err := tx.Exec(ctx, `INSERT INTO task (task_id, case_id, queue, title, opened_event_id) VALUES ($1, $2, $3, $4, $5)`,
			uuid.New(), a.caseID, t.Queue, t.Title, eventID); err != nil {
			return nil, "", err
		}
	}
	for _, ref := range out.Satisfied {
		if _, err := tx.Exec(ctx, `UPDATE deadline SET status = 'satisfied', closed_event_id = $4
			WHERE case_id = $1 AND rule = $2 AND status = 'open' AND ($3 = '' OR responsible_participant = $3)`,
			a.caseID, ref.Rule, ref.Participant, eventID); err != nil {
			return nil, "", err
		}
	}
	for _, d := range out.Deadlines {
		trace, _ := json.Marshal(d.Trace)
		if _, err := tx.Exec(ctx, `INSERT INTO deadline (deadline_id, case_id, rule, authority, responsible_role, responsible_participant, due, trace, created_event_id)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), $7::date, $8, $9)`,
			uuid.New(), a.caseID, d.Rule, d.Authority, d.Responsible, d.Participant, d.Due.String(), trace, eventID); err != nil {
			return nil, "", err
		}
	}
	for _, r := range out.Restrictions {
		if _, err := tx.Exec(ctx, `INSERT INTO disclosure_restriction (restriction_id, case_id, rule, authority, target, audience, effective, case_event_id)
			VALUES ($1, $2, $3, $4, $5, $6, tstzrange($7, NULL), $8)`,
			uuid.New(), a.caseID, r.Rule, r.Authority, r.Target, r.Audience, env.Now, eventID); err != nil {
			return nil, "", err
		}
	}
	for _, r := range out.Records {
		s := w.stores[r.Kind]
		if s == nil {
			return nil, "", fmt.Errorf("casework: no store for %s records", r.Kind)
		}
		if err := s.Save(ctx, tx, a.caseID, eventID, r); err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && (pe.Code == "23P01" || pe.Code == "23514") {
				return reject("The %s record conflicts with the case's other records.", r.Kind)
			}
			return nil, "", err
		}
	}
	for _, n := range out.Notices {
		if err := env.Publish(ctx, "case.notice", map[string]any{"caseId": a.caseID, "caseEventId": eventID, "purpose": n.Purpose, "audience": n.Audience}); err != nil {
			return nil, "", err
		}
		var doc *uuid.UUID
		for _, d := range out.Docket {
			for _, ref := range d.Documents {
				if id, ok := docs[ref]; ok && doc == nil {
					doc = &id
				}
			}
		}
		var text string
		if len(out.Docket) > 0 {
			text = out.Docket[0].Text
		}
		if err := sendNotices(ctx, env, a.caseID, eventID, n.Purpose, n.Audience, nil, doc, text, a.today); err != nil {
			return nil, "", err
		}
	}
	if err := env.Audit(ctx, "case."+out.Event, "court_case", a.caseID.String()); err != nil {
		return nil, "", err
	}
	if err := env.RecordChanged(ctx, "court_case", a.caseID.String()); err != nil {
		return nil, "", err
	}
	return res, "", nil
}

// number gives the opening case its number: the one already named on
// documents issued for its filing, or the next in the case type's series
// for the year, such as GC-CONS-ESTATE-2027-000001. Numbers are never reused.
func (w *worker) number(ctx context.Context, tx pgx.Tx, a applyArgs, env *processor.Env) (string, error) {
	series := a.v.Def.CaseType.Code
	number := a.number
	if number == "" {
		var err error
		if number, err = reserveNumber(ctx, tx, a.court.ID, series, a.today.Year); err != nil {
			return "", err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO case_number (case_id, court_id, series, number, issued_at) VALUES ($1, $2, $3, $4, $5)`,
		a.caseID, a.court.ID, series, number, env.Now)
	return number, err
}

// reserveNumber takes the next number in a court's series for a year.
func reserveNumber(ctx context.Context, tx pgx.Tx, courtID uuid.UUID, series string, year int) (string, error) {
	if !reCode.MatchString(series) {
		return "", fmt.Errorf("casework: series %q", series)
	}
	var n int
	if err := tx.QueryRow(ctx, `INSERT INTO case_number_series (court_id, series, year, next) VALUES ($1, $2, $3, 2)
		ON CONFLICT (court_id, series, year) DO UPDATE SET next = case_number_series.next + 1 RETURNING next - 1`,
		courtID, series, year).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%d-%06d", series, year, n), nil
}

// participants records the participants an event adds. Each is a party in
// the person index: an existing one when the input names its partyId, or a
// new person with the given legal name.
func (w *worker) participants(ctx context.Context, env *processor.Env, a applyArgs, out *engine.Outcome) error {
	if len(out.Participants) == 0 {
		return nil
	}
	raw, _ := a.in.Input["participants"].([]any)
	partyOf, addressOf := map[string]string{}, map[string]string{}
	for _, it := range raw {
		m, _ := it.(map[string]any)
		id, _ := m["id"].(string)
		party, _ := m["partyId"].(string)
		partyOf[id] = party
		if addr, _ := m["address"].(string); strings.TrimSpace(addr) != "" {
			addressOf[id] = strings.TrimSpace(addr)
		}
	}
	for _, p := range out.Participants {
		var party uuid.UUID
		// The same participant in another role is the same party.
		err := env.Tx.QueryRow(ctx, `SELECT party_id FROM case_participation WHERE case_id = $1 AND participant_key = $2 LIMIT 1`, a.caseID, p.ID).Scan(&party)
		switch {
		case err == nil:
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		case partyOf[p.ID] != "":
			if party, err = uuid.Parse(partyOf[p.ID]); err != nil {
				return &engine.Rejection{Code: "invalid_input", Message: "A participant's partyId is not valid."}
			}
			var known bool
			if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM party WHERE party_id = $1)`, party).Scan(&known); err != nil {
				return err
			}
			if !known {
				return &engine.Rejection{Code: "invalid_input", Message: "A participant's partyId names no person on record."}
			}
		default:
			party = uuid.New()
			if _, err := env.Tx.Exec(ctx, `INSERT INTO party (party_id, kind, created_at, command_id) VALUES ($1, 'person', $2, $3)`, party, env.Now, env.Command.ID); err != nil {
				return err
			}
			if p.Name != "" {
				if _, err := history.Record(ctx, env.Tx, history.PartyName, map[string]any{"party_id": party, "name_type": "legal", "full_name": p.Name}, a.today,
					history.Source{Kind: "filing", ID: a.in.FilingID, CommandID: env.Command.ID}, env.Now); err != nil {
					return err
				}
			}
			// The address given in the filing is the new party's mailing
			// address of record, where the court mails notices (ADR 0032).
			if addr := addressOf[p.ID]; addr != "" && len([]rune(addr)) <= 500 {
				if _, err := history.Record(ctx, env.Tx, history.PartyAddress, map[string]any{"party_id": party, "purpose": "mailing", "address": addr}, a.today,
					history.Source{Kind: "filing", ID: a.in.FilingID, CommandID: env.Command.ID}, env.Now); err != nil {
					return err
				}
			}
		}
		if _, err := env.Tx.Exec(ctx, `INSERT INTO case_participation (case_id, participant_key, role, party_id, from_at, command_id) VALUES ($1, $2, $3, $4, $5, $6)`,
			a.caseID, p.ID, p.Role, party, env.Now, env.Command.ID); err != nil {
			return err
		}
	}
	return nil
}
