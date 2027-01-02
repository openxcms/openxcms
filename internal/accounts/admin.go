package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/processor"
	"openxcms/internal/uigen"
	"openxcms/ui/roles"
)

// admin is the sender of a User Admin command, authorized for it.
type admin struct {
	env    *processor.Env
	config *uigen.Roles // the built-in roles and the court's own
	super  bool         // holds the System Admin role
	may    bool         // holds the command itself, not only ManagerRole
}

const stale = "Someone else changed this after you opened it. Open it again to see the current values."

// authorize checks that the sender's roles have the command. Commands of
// User Admin run one at a time, so a check over several accounts, such as
// "one System Admin remains", holds when the command commits.
func authorize(ctx context.Context, env *processor.Env) (*admin, string, error) {
	if _, err := env.Tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('openxcms user admin'))`); err != nil {
		return nil, "", err
	}
	names, err := access.RolesOf(ctx, env.Tx, env.Command.Authority)
	if err != nil {
		return nil, "", err
	}
	held, err := access.Resolve(ctx, env.Tx, names)
	if err != nil {
		return nil, "", err
	}
	typ := env.Command.Body.Type
	manager := slices.Contains(names, ManagerRole) && slices.Contains([]string{"account.create", "account.link", "account.disable", "account.enable"}, typ)
	if !manager && !held.May(typ) {
		return nil, held.Denies(typ), nil
	}
	custom, err := access.Custom(ctx, env.Tx)
	if err != nil {
		return nil, "", err
	}
	return &admin{env: env, config: access.Config(custom), super: slices.Contains(names, roles.SystemAdmin), may: held.May(typ)}, "", nil
}

// changed records what a command did: the audit entry, the record's change
// list, and the live update of screens that show it.
func (a *admin) changed(ctx context.Context, action, table, row, what string) error {
	if r := []rune(what); len(r) > 4000 {
		what = string(r[:3999]) + "…"
	}
	if _, err := a.env.Tx.Exec(ctx, `INSERT INTO access_change (table_name, row_id, at, actor_id, what, command_id) VALUES ($1, $2, $3, $4::uuid, $5, $6)`,
		table, row, a.env.Now, a.env.Command.Authority, what, a.env.Command.ID); err != nil {
		return err
	}
	if err := a.env.Audit(ctx, action, table, row); err != nil {
		return err
	}
	return a.env.RecordChanged(ctx, table, row)
}

// guardRoles refuses a sender who is not a System Admin when any of the
// roles administers the system (access.Administers).
func (a *admin) guardRoles(names ...string) string {
	if !a.super && slices.ContainsFunc(names, func(n string) bool { return access.Administers(a.config, n) }) {
		return "Only a System Admin may give, change or take away a role that administers the system."
	}
	return ""
}

// guardUser refuses the same for an account that holds such a role, which
// linking to another sign-in would hand over.
func (a *admin) guardUser(ctx context.Context, id uuid.UUID) (string, error) {
	if a.super {
		return "", nil
	}
	names, err := access.RolesOf(ctx, a.env.Tx, id.String())
	if err != nil {
		return "", err
	}
	if a.guardRoles(names...) != "" {
		return "Only a System Admin may change this account.", nil
	}
	return "", nil
}

// stillAdministered refuses a change that leaves no active System Admin, or
// that takes the role from the System Admin who sends it. Nobody could undo
// the first, and the second is usually a mistake. Call it after the change.
func (a *admin) stillAdministered(ctx context.Context) (string, error) {
	if !a.super {
		return "", nil
	}
	var me bool
	var left int
	err := a.env.Tx.QueryRow(ctx, `SELECT count(*), COALESCE(bool_or(user_id = as_id($2)), false) FROM app_user u WHERE status = 'active' AND kind = 'staff' AND (
		EXISTS (SELECT 1 FROM user_role r WHERE r.user_id = u.user_id AND r.role = $1) OR
		EXISTS (SELECT 1 FROM user_group g JOIN group_role r USING (group_id) WHERE g.user_id = u.user_id AND r.role = $1))`,
		roles.SystemAdmin, a.env.Command.Authority).Scan(&left, &me)
	switch {
	case err != nil:
		return "", err
	case left == 0:
		return "The court needs at least one active System Admin.", nil
	case !me:
		return "You cannot take the System Admin role from yourself. Ask another System Admin.", nil
	}
	return "", nil
}

func (a *admin) label(role string) string { return access.Label(a.config, role) }

func (a *admin) labels(names []string) string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = a.label(n)
	}
	return list(out)
}

func list(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

func (a *admin) checkRoles(names []string) string {
	for _, n := range names {
		if _, ok := a.config.Roles[n]; !ok && access.ServiceRoles[n] == "" {
			return "There is no such role: " + n + "."
		}
	}
	return ""
}

// Permissions are the individual rights an account can be given: those the
// built-in roles grant.
func Permissions() []string {
	var out []string
	for _, r := range roles.Workspace().Roles {
		for _, p := range r.Permissions {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return out
}

func distinct[T comparable](in []T) []T {
	out := []T{} // never nil: SQL reads a nil list as NULL
	for _, v := range in {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// strings reads one text column.
func (a *admin) strings(ctx context.Context, sql string, args ...any) ([]string, error) {
	rows, err := a.env.Tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// update changes what an account says about its person (account.update,
// input { displayName, initials, roleTitle, email, expectedRevision }).
func update(ctx context.Context, env *processor.Env) (any, string, error) {
	a, id, in, why, err := prepare(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	if why := in.checkPerson(); why != "" {
		return reject(why)
	}
	var name, initials, title, email string
	var revision int
	err = env.Tx.QueryRow(ctx, `SELECT display_name, initials, role_title, COALESCE(email, ''), revision FROM app_user WHERE user_id = $1`, id).Scan(&name, &initials, &title, &email, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("There is no such account.")
	} else if err != nil {
		return nil, "", err
	}
	if in.ExpectedRevision.String() != fmt.Sprint(revision) {
		return reject(stale)
	}
	var what []string
	for _, c := range []struct{ label, from, to string }{{"Name", name, in.DisplayName}, {"Initials", initials, in.Initials}, {"Title", title, in.RoleTitle}, {"Email", email, in.Email}} {
		if c.from != c.to {
			what = append(what, c.label+": "+list(some(c.from))+" → "+list(some(c.to)))
		}
	}
	if len(what) == 0 {
		return reject("Nothing changed.")
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE app_user SET display_name = $2, initials = $3, role_title = $4, email = $5, revision = revision + 1 WHERE user_id = $1`,
		id, in.DisplayName, in.Initials, in.RoleTitle, optional(in.Email)); err != nil {
		return nil, "", err
	}
	return map[string]string{"userId": id.String()}, "", a.changed(ctx, "account.update", "app_user", id.String(), strings.Join(what, "; "))
}

func some(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

// setAccess replaces an account's role, groups and individual permissions
// (account.setAccess, input { role, groups, permissions, expectedRevision }).
func setAccess(ctx context.Context, env *processor.Env) (any, string, error) {
	a, id, in, why, err := prepare(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	var revision int
	err = env.Tx.QueryRow(ctx, `SELECT revision FROM app_user WHERE user_id = $1`, id).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("There is no such account.")
	} else if err != nil {
		return nil, "", err
	}
	if in.ExpectedRevision.String() != fmt.Sprint(revision) {
		return reject(stale)
	}
	some, why, err := a.applyAccess(ctx, id, in.Role, in.Groups, in.Permissions)
	if why != "" || err != nil {
		return nil, why, err
	}
	if !some {
		return reject("Nothing changed.")
	}
	if why, err := a.stillAdministered(ctx); why != "" || err != nil {
		return nil, why, err
	}
	return map[string]string{"userId": id.String()}, "", a.tell(ctx, id)
}

// tell lets a user know that their screen no longer matches their rights.
func (a *admin) tell(ctx context.Context, users ...uuid.UUID) error {
	for _, id := range users {
		if id.String() == a.env.Command.Authority {
			continue
		}
		if err := a.env.Notice(ctx, id.String(), "Your roles or groups changed. Reload the page to see your current menus."); err != nil {
			return err
		}
	}
	return nil
}

func (a *admin) applyAccess(ctx context.Context, id uuid.UUID, role string, groups []uuid.UUID, permissions []string) (bool, string, error) {
	tx, granter := a.env.Tx, a.env.Command.Authority
	groups, permissions = distinct(groups), distinct(permissions)
	var kind string
	if err := tx.QueryRow(ctx, `SELECT kind FROM app_user WHERE user_id = $1`, id).Scan(&kind); err != nil {
		return false, "", err
	}
	if kind != "staff" && (role != "" || len(groups)+len(permissions) > 0) {
		return false, "An external reader holds no workspace roles, groups or permissions.", nil
	}
	if role != "" {
		if why := a.checkRoles([]string{role}); why != "" {
			return false, why, nil
		}
	}
	for _, p := range permissions {
		if !slices.Contains(Permissions(), p) {
			return false, "There is no such permission: " + p + ".", nil
		}
	}
	// The account's present state, for the change list and the guards.
	var oldRole string
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT role FROM user_role WHERE user_id = $1), '')`, id).Scan(&oldRole); err != nil {
		return false, "", err
	}
	if role != oldRole {
		if why := a.guardRoles(role, oldRole); why != "" {
			return false, why, nil
		}
	}
	names := func(sql string) ([]string, error) { return a.strings(ctx, sql, id) }
	const groupSQL = `SELECT g.name FROM user_group JOIN app_group g USING (group_id) WHERE user_id = $1 ORDER BY g.name`
	const permissionSQL = `SELECT permission FROM user_permission WHERE user_id = $1 ORDER BY permission`
	oldGroups, err := names(groupSQL)
	if err != nil {
		return false, "", err
	}
	oldPermissions, err := names(permissionSQL)
	if err != nil {
		return false, "", err
	}
	var known int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_group WHERE group_id = ANY($1)`, groups).Scan(&known); err != nil {
		return false, "", err
	}
	if known != len(groups) {
		return false, "One of the groups no longer exists. Open the account again.", nil
	}
	// Joining or leaving a group gives or takes its roles.
	moved, err := a.strings(ctx, `SELECT DISTINCT gr.role FROM group_role gr WHERE (gr.group_id = ANY($2)) <> EXISTS (SELECT 1 FROM user_group ug WHERE ug.group_id = gr.group_id AND ug.user_id = $1)`, id, groups)
	if err != nil {
		return false, "", err
	}
	if why := a.guardRoles(moved...); why != "" {
		return false, why, nil
	}
	if role == "" {
		_, err = tx.Exec(ctx, `DELETE FROM user_role WHERE user_id = $1`, id)
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO user_role (user_id, role, granted_at, granted_by) VALUES ($1, $2, $3, $4::uuid)
			ON CONFLICT (user_id) DO UPDATE SET role = excluded.role, granted_at = excluded.granted_at, granted_by = excluded.granted_by WHERE user_role.role <> excluded.role`, id, role, a.env.Now, granter)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM user_group WHERE user_id = $1 AND group_id <> ALL($2)`, []any{id, groups}},
		{`INSERT INTO user_group (group_id, user_id, joined_at) SELECT g, $1, $3 FROM unnest($2::uuid[]) g ON CONFLICT DO NOTHING`, []any{id, groups, a.env.Now}},
		{`DELETE FROM user_permission WHERE user_id = $1 AND permission <> ALL($2)`, []any{id, permissions}},
		{`INSERT INTO user_permission (user_id, permission, granted_at, granted_by) SELECT $1, p, $3, $4::uuid FROM unnest($2::text[]) p ON CONFLICT DO NOTHING`, []any{id, permissions, a.env.Now, granter}},
	} {
		if err == nil {
			_, err = tx.Exec(ctx, q.sql, q.args...)
		}
	}
	if err != nil {
		return false, "", err
	}
	newGroups, err := names(groupSQL)
	if err != nil {
		return false, "", err
	}
	slices.Sort(permissions)
	var what []string
	if role != oldRole {
		what = append(what, "Role: "+a.labelOrNone(oldRole)+" → "+a.labelOrNone(role))
	}
	if !slices.Equal(oldGroups, newGroups) {
		what = append(what, "Groups: "+list(oldGroups)+" → "+list(newGroups))
	}
	if !slices.Equal(oldPermissions, permissions) {
		what = append(what, "Permissions: "+list(oldPermissions)+" → "+list(permissions))
	}
	if len(what) == 0 {
		return false, "", nil
	}
	if _, err := tx.Exec(ctx, `UPDATE app_user SET revision = revision + 1 WHERE user_id = $1`, id); err != nil {
		return false, "", err
	}
	return true, "", a.changed(ctx, "account.setAccess", "app_user", id.String(), strings.Join(what, "; "))
}

func (a *admin) labelOrNone(role string) string {
	if role == "" {
		return "none"
	}
	return a.label(role)
}

// decode reads a command's target and input.
func decode(env *processor.Env, target, in any) bool {
	if json.Unmarshal(env.Command.Body.Target, target) != nil {
		return false
	}
	return len(env.Command.Body.Input) == 0 || json.Unmarshal(env.Command.Body.Input, in) == nil
}
