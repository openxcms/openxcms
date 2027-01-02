package intake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/processor"
)

// MaxReasonRunes limits a return reason, which the filer reads.
const MaxReasonRunes = 2000

// RestrictedRole is the workspace role that works confidential filings
// (ADR 0024). Other staff see only that such a filing exists in a count.
const RestrictedRole = "clerk"

// StaffRoles returns a user's workspace roles, directly and through
// groups. A user with none is not court staff.
func StaffRoles(ctx context.Context, tx pgx.Tx, user string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT role FROM user_role WHERE user_id = as_id($1)
		UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = as_id($1)`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Filing is a filing that waits for a clerk.
type Filing struct {
	ID           uuid.UUID
	Status       string
	Confidential bool
	SubmittedBy  string
	Receipt      string
	Assignee     *uuid.UUID
}

// TaskPartition keeps work on an opening filing on its original partition,
// even when a retry arrives after acceptance has filled in the case ID.
// Filings submitted into an existing case share that case's command order.
func TaskPartition(filingID uuid.UUID, caseID *uuid.UUID) string {
	if caseID != nil && *caseID != CaseIDFor(filingID) {
		return caseID.String()
	}
	return filingID.String()
}

// Waiting locks the filing a clerk command targets and checks that
// the actor may work it while it waits for review.
func Waiting(ctx context.Context, env *processor.Env, verb string) (*Filing, string, error) {
	var t struct {
		FilingID uuid.UUID `json:"filingId"`
	}
	if err := json.Unmarshal(env.Command.Body.Target, &t); err != nil || t.FilingID == uuid.Nil {
		return nil, "Choose a filing in a work queue to " + verb + ".", nil
	}
	roles, err := StaffRoles(ctx, env.Tx, env.Command.Authority)
	if err != nil {
		return nil, "", err
	}
	f := &Filing{ID: t.FilingID}
	var caseID *uuid.UUID
	err = env.Tx.QueryRow(ctx, `SELECT status, confidential, submitted_by::text, receipt_number, assignee, case_id FROM filing WHERE filing_id = $1 FOR UPDATE`, t.FilingID).
		Scan(&f.Status, &f.Confidential, &f.SubmittedBy, &f.Receipt, &f.Assignee, &caseID)
	if errors.Is(err, pgx.ErrNoRows) || len(roles) == 0 || (f.Confidential && !slices.Contains(roles, RestrictedRole)) {
		return nil, "Choose a filing in a work queue to " + verb + ".", nil
	}
	if err != nil {
		return nil, "", err
	}
	if TaskPartition(t.FilingID, caseID) != env.Command.PartitionKey {
		return nil, "The filing must be processed in its case's command order. Submit the action again.", nil
	}
	if f.Status != "received" {
		return nil, "This filing was already " + f.Status + ".", nil
	}
	return f, "", nil
}

// assign gives a waiting filing to the clerk who asks (task.assign, Assign
// to me). Only filing tasks are on the write path so far.
func assign(ctx context.Context, env *processor.Env) (any, string, error) {
	f, why, err := Waiting(ctx, env, "assign")
	if f == nil {
		return nil, why, err
	}
	me, err := uuid.Parse(env.Command.Authority)
	if err != nil {
		return reject("Sign in to assign filings.")
	}
	if f.Assignee != nil && *f.Assignee == me {
		return map[string]string{"filingId": f.ID.String()}, "", nil
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE filing SET assignee = $2, revision = revision + 1 WHERE filing_id = $1`, f.ID, me); err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "filing.assign", "filing", f.ID.String()); err != nil {
		return nil, "", err
	}
	return map[string]string{"filingId": f.ID.String()}, "", env.RecordChanged(ctx, "filing", f.ID.String())
}

// giveBack returns a waiting filing to its filer with the clerk's reason,
// and tells the filer (a user.notice through the outbox).
func giveBack(ctx context.Context, env *processor.Env) (any, string, error) {
	var in struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(env.Command.Body.Input, &in)
	reason := strings.TrimSpace(in.Reason)
	switch {
	case reason == "":
		return reject("Give the filer a reason for returning the filing.")
	case utf8.RuneCountInString(reason) > MaxReasonRunes:
		return reject("The reason is limited to %d characters.", MaxReasonRunes)
	}
	f, why, err := Waiting(ctx, env, "return")
	if f == nil {
		return nil, why, err
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE filing SET status = 'returned', return_reason = $2, decided_at = $3, revision = revision + 1 WHERE filing_id = $1`,
		f.ID, reason, env.Now); err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "filing.return", "filing", f.ID.String()); err != nil {
		return nil, "", err
	}
	if f.SubmittedBy != env.Command.Authority {
		if err := env.Notice(ctx, f.SubmittedBy, fmt.Sprintf("The court returned your filing %s: %s", f.Receipt, reason)); err != nil {
			return nil, "", err
		}
	}
	return map[string]string{"filingId": f.ID.String()}, "", env.RecordChanged(ctx, "filing", f.ID.String())
}

// ReviewRole is the workspace role that reviews filings a packet sends to
// an examiner before acceptance (reviewBeforeAccept).
const ReviewRole = "examiner"

// review records the examiner's review: review.recommend recommends
// approval with the findings, which lets the clerk accept the filing;
// review.question sends the filer questions and keeps it waiting.
func review(recommend bool) processor.Handler {
	return func(ctx context.Context, env *processor.Env) (any, string, error) {
		var in struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(env.Command.Body.Input, &in)
		text := strings.TrimSpace(in.Text)
		switch {
		case text == "" && recommend:
			return reject("Record what you found.")
		case text == "":
			return reject("Write the questions for the filer.")
		case utf8.RuneCountInString(text) > MaxReasonRunes:
			return reject("The review is limited to %d characters.", MaxReasonRunes)
		}
		f, why, err := Waiting(ctx, env, "review")
		if f == nil {
			return nil, why, err
		}
		roles, err := StaffRoles(ctx, env.Tx, env.Command.Authority)
		if err != nil {
			return nil, "", err
		}
		if !slices.Contains(roles, ReviewRole) {
			return reject("Only an examiner may review a filing.")
		}
		var state string
		if err := env.Tx.QueryRow(ctx, `SELECT review FROM filing WHERE filing_id = $1`, f.ID).Scan(&state); err != nil {
			return nil, "", err
		}
		if state != "pending" && state != "questioned" {
			return reject("This filing does not need a review now.")
		}
		action := "review.question"
		if recommend {
			action = "review.recommend"
			_, err = env.Tx.Exec(ctx, `UPDATE filing SET review = 'recommended', reviewer = $2::uuid, findings = $3, revision = revision + 1 WHERE filing_id = $1`, f.ID, env.Command.Authority, text)
		} else {
			_, err = env.Tx.Exec(ctx, `UPDATE filing SET review = 'questioned', revision = revision + 1 WHERE filing_id = $1`, f.ID)
			if err == nil && f.SubmittedBy != env.Command.Authority {
				err = env.Notice(ctx, f.SubmittedBy, fmt.Sprintf("The court has questions about your filing %s: %s", f.Receipt, text))
			}
		}
		if err != nil {
			return nil, "", err
		}
		if err := env.Audit(ctx, action, "filing", f.ID.String()); err != nil {
			return nil, "", err
		}
		return map[string]string{"filingId": f.ID.String()}, "", env.RecordChanged(ctx, "filing", f.ID.String())
	}
}

// caseFromFiling derives the ID of the case a filing opens, so a
// redelivered acceptance names the same case, and the API can route a
// command on the filing's task to that case's partition.
var caseFromFiling = uuid.MustParse("3e5f7a91-c2d4-4b68-8e0a-1f3b5d7c9e24")

// CaseIDFor is the ID of the case that accepting the filing opens.
func CaseIDFor(filingID uuid.UUID) uuid.UUID { return uuid.NewSHA1(caseFromFiling, filingID[:]) }
