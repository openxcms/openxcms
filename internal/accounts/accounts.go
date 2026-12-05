// Package accounts holds the commands that enroll and maintain sign-in
// accounts (roadmap step 6, ADR 0030): account.create, account.link,
// account.disable, and account.enable. They run on the write path like any
// court transaction, audited, and only an account manager may send them.
// An account is linked to exactly one sign-in, by the identity provider's
// issuer and subject; an email address never links an account.
package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/processor"
)

// ManagerRole is the workspace role that may enroll and maintain accounts.
const ManagerRole = "account_manager"

// Handlers returns the account commands.
func Handlers() map[string]processor.Handler {
	return map[string]processor.Handler{
		"account.create":  create,
		"account.link":    link,
		"account.disable": setStatus("disabled"),
		"account.enable":  setStatus("active"),
	}
}

type input struct {
	Kind        string `json:"kind"`
	DisplayName string `json:"displayName"`
	Initials    string `json:"initials"`
	RoleTitle   string `json:"roleTitle"`
	Email       string `json:"email"`
	Issuer      string `json:"issuer"`
	Subject     string `json:"subject"`
	Reason      string `json:"reason"`
}

func reject(msg string) (any, string, error) { return nil, msg, nil }

// prepare checks the sender's role and reads the target account ID.
func prepare(ctx context.Context, env *processor.Env) (uuid.UUID, input, string, error) {
	var in input
	if len(env.Command.Body.Input) > 0 && json.Unmarshal(env.Command.Body.Input, &in) != nil {
		return uuid.Nil, in, "The request could not be read.", nil
	}
	var t struct {
		UserID uuid.UUID `json:"userId"`
	}
	if err := json.Unmarshal(env.Command.Body.Target, &t); err != nil || "account:"+t.UserID.String() != env.Command.PartitionKey {
		return uuid.Nil, in, "Choose an account.", nil
	}
	var roles []string
	rows, err := env.Tx.Query(ctx, `SELECT role FROM user_role WHERE user_id::text = $1
		UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id::text = $1`, env.Command.Authority)
	if err == nil {
		roles, err = pgx.CollectRows(rows, pgx.RowTo[string])
	}
	if err != nil {
		return uuid.Nil, in, "", err
	}
	if !slices.Contains(roles, ManagerRole) {
		return uuid.Nil, in, "Only an account manager may change accounts.", nil
	}
	return t.UserID, in, "", nil
}

// checkLink checks an issuer and subject: an https issuer URL and a
// subject of at most 255 characters, as OpenID Connect allows.
func checkLink(issuer, subject string) string {
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != "https" || u.Host == "" || len(issuer) > 300 {
		return "The issuer must be the identity provider's https address."
	}
	if subject == "" || len(subject) > 255 || strings.ContainsAny(subject, "\r\n") {
		return "The subject must be the identity provider's identifier for the person, up to 255 characters."
	}
	return ""
}

func uniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// create enrolls an account linked to its sign-in (account.create, input
// { kind, displayName, initials, roleTitle, email?, issuer, subject }).
// The court verifies the person against its personnel or attorney
// registry before sending it (authentication.md).
func create(ctx context.Context, env *processor.Env) (any, string, error) {
	id, in, why, err := prepare(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	in.DisplayName, in.Initials, in.RoleTitle, in.Email = strings.TrimSpace(in.DisplayName), strings.ToUpper(strings.TrimSpace(in.Initials)), strings.TrimSpace(in.RoleTitle), strings.TrimSpace(in.Email)
	initials := utf8.RuneCountInString(in.Initials)
	switch {
	case in.Kind != "staff" && in.Kind != "external":
		return reject("The account is for staff or an external reader.")
	case in.DisplayName == "" || utf8.RuneCountInString(in.DisplayName) > 200:
		return reject("Give the person's name, up to 200 characters.")
	case initials < 1 || initials > 3:
		return reject("Give one to three initials.")
	case in.RoleTitle == "" || utf8.RuneCountInString(in.RoleTitle) > 100:
		return reject("Give a title, such as Probate clerk or Attorney, up to 100 characters.")
	case len(in.Email) > 254:
		return reject("The email address is too long.")
	}
	if why := checkLink(in.Issuer, in.Subject); why != "" {
		return reject(why)
	}
	var email *string
	if in.Email != "" {
		email = &in.Email
	}
	_, err = env.Tx.Exec(ctx, `INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email, kind)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, in.Issuer, in.Subject, in.DisplayName, in.Initials, in.RoleTitle, email, in.Kind)
	if uniqueViolation(err) {
		var taken bool
		_ = env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user WHERE user_id = $1)`, id).Scan(&taken)
		if taken {
			return reject("This account already exists.")
		}
		return reject("That sign-in is already linked to another account.")
	} else if err != nil {
		return nil, "", err
	}
	return map[string]string{"userId": id.String()}, "", env.Audit(ctx, "account.create", "app_user", id.String())
}

// link links an account to another sign-in (account.link, input
// { issuer, subject }), as after the court changes identity provider or
// the person's provider account is replaced. Sessions of the old sign-in
// end, since they no longer match the account's link.
func link(ctx context.Context, env *processor.Env) (any, string, error) {
	id, in, why, err := prepare(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	if why := checkLink(in.Issuer, in.Subject); why != "" {
		return reject(why)
	}
	tag, err := env.Tx.Exec(ctx, `UPDATE app_user SET oidc_issuer = $2, oidc_subject = $3 WHERE user_id = $1`, id, in.Issuer, in.Subject)
	if uniqueViolation(err) {
		return reject("That sign-in is already linked to another account.")
	} else if err != nil {
		return nil, "", err
	}
	if tag.RowsAffected() == 0 {
		return reject("There is no such account.")
	}
	return map[string]string{"userId": id.String()}, "", env.Audit(ctx, "account.link", "app_user", id.String())
}

// setStatus disables an account, as on a departure or a suspension, or
// enables it again (input { reason }). A disabled account's sessions end
// at their next request.
func setStatus(status string) processor.Handler {
	return func(ctx context.Context, env *processor.Env) (any, string, error) {
		id, in, why, err := prepare(ctx, env)
		if why != "" || err != nil {
			return nil, why, err
		}
		reason := strings.TrimSpace(in.Reason)
		if reason == "" || utf8.RuneCountInString(reason) > 500 {
			return reject("Give the reason, up to 500 characters.")
		}
		if status == "disabled" && id.String() == env.Command.Authority {
			return reject("You cannot disable your own account.")
		}
		tag, err := env.Tx.Exec(ctx, `UPDATE app_user SET status = $2 WHERE user_id = $1 AND status <> $2`, id, status)
		if err != nil {
			return nil, "", err
		}
		if tag.RowsAffected() == 0 {
			return reject("The account does not exist, or is already " + status + ".")
		}
		action := map[string]string{"disabled": "account.disable", "active": "account.enable"}[status]
		if err := env.Audit(ctx, action, "app_user", id.String()); err != nil {
			return nil, "", err
		}
		return map[string]string{"userId": id.String(), "status": status}, "", env.Publish(ctx, action, map[string]any{"userId": id, "reason": reason})
	}
}
