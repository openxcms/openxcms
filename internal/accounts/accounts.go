// Package accounts holds the commands of User Admin (ADR 0030, ADR 0057):
// sign-in accounts and what each may do (account.*), groups (group.*), and
// the court's own roles (role.*). They run on the write path like any court
// transaction, audited, and only roles that have the command may send them.
// An account is linked to exactly one sign-in, by the identity provider's
// issuer and subject; an email address never links an account.
package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/processor"
)

// ManagerRole is a role outside the workspace that may enroll, link, disable
// and enable accounts, for a service that provisions them.
const ManagerRole = "account_manager"

// Handlers returns the account commands.
func Handlers() map[string]processor.Handler {
	return map[string]processor.Handler{
		"account.create":  create,
		"account.link":    link,
		"account.disable": setStatus("disabled"),
		"account.enable":  setStatus("active"),

		"account.update":    update,
		"account.setAccess": setAccess,

		"group.create":     createGroup,
		"group.update":     updateGroup,
		"group.setMembers": setMembers,
		"group.delete":     deleteGroup,

		"role.create": createRole,
		"role.update": updateRole,
		"role.delete": deleteRole,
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

	// What a new account starts with (account.create), or has from now on
	// (account.setAccess).
	Role             string      `json:"role"`
	Groups           []uuid.UUID `json:"groups"`
	Permissions      []string    `json:"permissions"`
	ExpectedRevision json.Number `json:"expectedRevision"`
}

func reject(msg string) (any, string, error) { return nil, msg, nil }

// prepare checks the sender's roles and reads the target account ID.
func prepare(ctx context.Context, env *processor.Env) (*admin, uuid.UUID, input, string, error) {
	var in input
	if len(env.Command.Body.Input) > 0 && json.Unmarshal(env.Command.Body.Input, &in) != nil {
		return nil, uuid.Nil, in, "The request could not be read.", nil
	}
	var t struct {
		UserID uuid.UUID `json:"userId"`
	}
	if err := json.Unmarshal(env.Command.Body.Target, &t); err != nil || "account:"+t.UserID.String() != env.Command.PartitionKey {
		return nil, uuid.Nil, in, "Choose an account.", nil
	}
	a, why, err := authorize(ctx, env)
	if why == "" && err == nil {
		why, err = a.guardUser(ctx, t.UserID)
	}
	return a, t.UserID, in, why, err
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

// violated names the constraint an error is about.
func violated(err error) string {
	if pg := (*pgconn.PgError)(nil); errors.As(err, &pg) {
		return pg.ConstraintName
	}
	return ""
}

// create enrolls an account linked to its sign-in (account.create, input
// { kind, displayName, initials, roleTitle, email?, issuer, subject }).
// The court verifies the person against its personnel or attorney
// registry before sending it (authentication.md).
func create(ctx context.Context, env *processor.Env) (any, string, error) {
	a, id, in, why, err := prepare(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	if why := in.checkPerson(); why != "" {
		return reject(why)
	}
	if in.Kind != "staff" && in.Kind != "external" {
		return reject("The account is for staff or an external reader.")
	}
	if why := checkLink(in.Issuer, in.Subject); why != "" {
		return reject(why)
	}
	_, err = env.Tx.Exec(ctx, `INSERT INTO app_user (user_id, oidc_issuer, oidc_subject, display_name, initials, role_title, email, kind)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, in.Issuer, in.Subject, in.DisplayName, in.Initials, in.RoleTitle, optional(in.Email), in.Kind)
	if uniqueViolation(err) {
		// The error says which; the transaction answers no more queries.
		if violated(err) == "app_user_pkey" {
			return reject("This account already exists.")
		}
		return reject("That sign-in is already linked to another account.")
	} else if err != nil {
		return nil, "", err
	}
	if err := a.changed(ctx, "account.create", "app_user", id.String(), "Account created for "+in.DisplayName+", "+in.RoleTitle+"."); err != nil {
		return nil, "", err
	}
	if in.Role != "" || len(in.Groups) > 0 || len(in.Permissions) > 0 {
		if !a.may {
			return reject("An account manager enrolls people. Their roles are given in User Admin.")
		}
		if _, why, err := a.applyAccess(ctx, id, in.Role, in.Groups, in.Permissions); why != "" || err != nil {
			return nil, why, err
		}
	}
	return map[string]string{"userId": id.String()}, "", nil
}

// checkPerson checks and tidies what an account says about its person.
func (in *input) checkPerson() string {
	in.DisplayName, in.Initials, in.RoleTitle, in.Email = strings.TrimSpace(in.DisplayName), strings.ToUpper(strings.TrimSpace(in.Initials)), strings.TrimSpace(in.RoleTitle), strings.TrimSpace(in.Email)
	initials := utf8.RuneCountInString(in.Initials)
	switch {
	case in.DisplayName == "" || utf8.RuneCountInString(in.DisplayName) > 200:
		return "Give the person's name, up to 200 characters."
	case initials < 1 || initials > 3:
		return "Give one to three initials."
	case in.RoleTitle == "" || utf8.RuneCountInString(in.RoleTitle) > 100:
		return "Give a title, such as Probate clerk or Attorney, up to 100 characters."
	case len(in.Email) > 254:
		return "The email address is too long."
	case in.Email != "" && !reEmail.MatchString(in.Email):
		return "That is not an email address."
	}
	return ""
}

var reEmail = regexp.MustCompile(`^[^\s@]+@[^\s@]+$`)

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// link links an account to another sign-in (account.link, input
// { issuer, subject }), as after the court changes identity provider or
// the person's provider account is replaced. Sessions of the old sign-in
// end, since they no longer match the account's link.
func link(ctx context.Context, env *processor.Env) (any, string, error) {
	a, id, in, why, err := prepare(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	if why := checkLink(in.Issuer, in.Subject); why != "" {
		return reject(why)
	}
	tag, err := env.Tx.Exec(ctx, `UPDATE app_user SET oidc_issuer = $2, oidc_subject = $3, revision = revision + 1 WHERE user_id = $1`, id, in.Issuer, in.Subject)
	if uniqueViolation(err) {
		return reject("That sign-in is already linked to another account.")
	} else if err != nil {
		return nil, "", err
	}
	if tag.RowsAffected() == 0 {
		return reject("There is no such account.")
	}
	// The sign-in itself stays out of the change list.
	return map[string]string{"userId": id.String()}, "", a.changed(ctx, "account.link", "app_user", id.String(), "Linked to another sign-in.")
}

// setStatus disables an account, as on a departure or a suspension, or
// enables it again (input { reason }). A disabled account's sessions end
// at their next request.
func setStatus(status string) processor.Handler {
	return func(ctx context.Context, env *processor.Env) (any, string, error) {
		a, id, in, why, err := prepare(ctx, env)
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
		tag, err := env.Tx.Exec(ctx, `UPDATE app_user SET status = $2, revision = revision + 1 WHERE user_id = $1 AND status <> $2`, id, status)
		if err != nil {
			return nil, "", err
		}
		if tag.RowsAffected() == 0 {
			return reject("The account does not exist, or is already " + status + ".")
		}
		action := map[string]string{"disabled": "account.disable", "active": "account.enable"}[status]
		what := map[string]string{"disabled": "Disabled: ", "active": "Enabled: "}[status] + reason
		if err := a.changed(ctx, action, "app_user", id.String(), what); err != nil {
			return nil, "", err
		}
		if why, err := a.stillAdministered(ctx); why != "" || err != nil {
			return nil, why, err
		}
		return map[string]string{"userId": id.String(), "status": status}, "", env.Publish(ctx, action, map[string]any{"userId": id, "reason": reason})
	}
}
