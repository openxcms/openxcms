// Package access says what a user's roles allow in the workspace (ADR 0014,
// ADR 0057). It joins the built-in roles of the role file with the roles the
// court made in User Admin, which are kept in the database, and gives the
// API and the command processor the same answer. It decides views, commands
// and record rights. Which cases a user may see is decided elsewhere.
package access

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/processor"
	"openxcms/internal/uigen"
	"openxcms/ui/roles"
	"openxcms/ui/specs"
)

// Querier reads the primary (inside a command) or a replica.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Held is what a user's roles allow together.
type Held struct {
	Role uigen.Role
	// Names are the known roles held. Without one, the default role.
	Names []string
	// Custom are the definitions of the roles held that are the court's own.
	Custom map[string]uigen.Role
	config *uigen.Roles
}

// RolesOf lists the roles a user holds, their own first, then their groups'.
func RolesOf(ctx context.Context, q Querier, user string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT role FROM (
			SELECT role, 0 AS o FROM user_role WHERE user_id = as_id($1)
			UNION ALL SELECT gr.role, 1 FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = as_id($1)) r
		GROUP BY role ORDER BY min(o), role`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Custom reads the court's own roles, or only the named ones.
func Custom(ctx context.Context, q Querier, names ...string) (map[string]uigen.Role, error) {
	where, args := "", []any{}
	if len(names) > 0 {
		where, args = " WHERE role = ANY($1)", []any{names}
	}
	rows, err := q.Query(ctx, `SELECT role, definition FROM workspace_role`+where, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]uigen.Role{}
	var id string
	var body []byte
	_, err = pgx.ForEachRow(rows, []any{&id, &body}, func() error {
		var r uigen.Role
		if err := json.Unmarshal(body, &r); err != nil {
			return fmt.Errorf("role %s: %w", id, err)
		}
		// A role the file later gives the same name wins.
		if _, taken := roles.Workspace().Roles[id]; !taken {
			out[id] = r
		}
		return nil
	})
	return out, err
}

// Config is the role file with the court's own roles added.
func Config(custom map[string]uigen.Role) *uigen.Roles {
	c := *roles.Workspace()
	c.Roles = maps.Clone(c.Roles)
	maps.Copy(c.Roles, custom)
	return &c
}

// Resolve combines roles by name. It reads the database only for names the
// role file does not define.
func Resolve(ctx context.Context, q Querier, names []string) (Held, error) {
	var unknown []string
	for _, n := range names {
		if _, ok := roles.Workspace().Roles[n]; !ok {
			unknown = append(unknown, n)
		}
	}
	h := Held{config: roles.Workspace()}
	if len(unknown) > 0 {
		var err error
		if h.Custom, err = Custom(ctx, q, unknown...); err != nil {
			return h, err
		}
		h.config = Config(h.Custom)
	}
	h.Role, h.Names = h.config.Effective(specs.Workspace, names)
	return h, nil
}

// Of combines the roles a user holds.
func Of(ctx context.Context, q Querier, user string) (Held, error) {
	names, err := RolesOf(ctx, q, user)
	if err != nil {
		return Held{}, err
	}
	return Resolve(ctx, q, names)
}

// Sends reports whether the workspace has a command of an API type. Other
// types, such as filing.submit from the forms page, have their own checks.
func Sends(typ string) bool {
	for _, c := range specs.Workspace.Commands {
		if c.API == typ {
			return true
		}
	}
	return false
}

// May reports whether a command the roles allow sends the type.
func (h Held) May(typ string) bool {
	for id, c := range specs.Workspace.Commands {
		if c.API == typ && h.Role.AllowsCommand(specs.Workspace, h.config, id) {
			return true
		}
	}
	return false
}

// Denies is the reason the roles may not send a type of the workspace, or "".
func (h Held) Denies(typ string) string {
	if !Sends(typ) || h.May(typ) {
		return ""
	}
	return fmt.Sprintf("The %s role cannot do this (%s).", h.Role.Label, typ)
}

// Reads reports whether the roles may read an API path: only paths that
// nothing but their hidden views read are refused.
func (h Held) Reads(path string) bool {
	return !slices.ContainsFunc(h.Role.ForbiddenReads(specs.Workspace), func(re *regexp.Regexp) bool { return re.MatchString(path) })
}

// AdminTypes are the commands of User Admin.
var AdminTypes = []string{"account.create", "account.update", "account.setAccess", "account.link", "account.disable", "account.enable",
	"group.create", "group.update", "group.setMembers", "group.delete", "role.create", "role.update", "role.delete"}

// ServiceRoles are roles outside the workspace that a group or user can hold.
// They open no view; some commands ask for them by name.
var ServiceRoles = map[string]string{
	"account_manager":       "Account manager",
	"configuration_manager": "Configuration manager",
}

// Label names a role of any kind.
func Label(config *uigen.Roles, id string) string {
	if r, ok := config.Roles[id]; ok {
		return r.Label
	}
	if l := ServiceRoles[id]; l != "" {
		return l
	}
	return id
}

// Administers reports whether a role can open the configuration area or use
// User Admin. Only a System Admin may give, change or take away such a role,
// so nobody can use part of User Admin to give themselves the rest.
func Administers(config *uigen.Roles, id string) bool {
	if id == roles.SystemAdmin || ServiceRoles[id] != "" {
		return true
	}
	r, ok := config.Roles[id]
	return ok && AdministersRole(config, r)
}

// AdministersRole is Administers for a definition that is not saved yet.
func AdministersRole(config *uigen.Roles, r uigen.Role) bool {
	for id, c := range specs.Workspace.Commands {
		if slices.Contains(AdminTypes, c.API) && r.AllowsCommand(specs.Workspace, config, id) {
			return true
		}
	}
	return false
}

// Enforce refuses, at commit time, any workspace command the sender's roles
// do not allow. The services' own commands are not a user's.
func Enforce(handlers map[string]processor.Handler) map[string]processor.Handler {
	out := make(map[string]processor.Handler, len(handlers))
	for typ, h := range handlers {
		out[typ] = h
		if !Sends(typ) {
			continue
		}
		out[typ] = func(ctx context.Context, env *processor.Env) (any, string, error) {
			if !strings.HasPrefix(env.Command.Authority, "service:") {
				held, err := Of(ctx, env.Tx, env.Command.Authority)
				if err != nil {
					return nil, "", err
				}
				if why := held.Denies(typ); why != "" {
					return nil, why, nil
				}
			}
			return h(ctx, env)
		}
	}
	return out
}

// Redact removes the fields of a record these roles may not view.
func (h Held) Redact(object string, record map[string]any) map[string]any {
	return h.Role.Redact(h.config, object, record)
}
