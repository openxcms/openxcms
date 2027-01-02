package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/processor"
	"openxcms/internal/uigen"
	"openxcms/ui/roles"
	"openxcms/ui/specs"
)

// roleInput is a new role, or the parts of a role to change: a part left out
// stays as it is.
type roleInput struct {
	From             string      `json:"from"`
	Label            *string     `json:"label"`
	Description      *string     `json:"description"`
	StartView        *string     `json:"startView"`
	Views            *[]string   `json:"views"`
	Tiles            *[]string   `json:"tiles"`
	Commands         *[]string   `json:"commands"`
	Permissions      *[]string   `json:"permissions"`
	Rights           *[]string   `json:"rights"`
	ExpectedRevision json.Number `json:"expectedRevision"`
}

var reNotSlug = regexp.MustCompile(`[^a-z0-9]+`)

// RoleID names a role after its label, such as night_clerk.
func RoleID(label string) string {
	id := strings.Trim(reNotSlug.ReplaceAllString(strings.ToLower(label), "_"), "_")
	if id == "" || id[0] < 'a' {
		id = "role_" + id
	}
	if len(id) > 50 {
		id = strings.Trim(id[:50], "_")
	}
	return strings.TrimSuffix(id, "_")
}

// createRole copies a role into one of the court's own (role.create, input
// { from, label, description? }). Its parts are then changed one by one.
func createRole(ctx context.Context, env *processor.Env) (any, string, error) {
	var t struct{}
	var in roleInput
	if !decode(env, &t, &in) || env.Command.PartitionKey != "role:new" {
		return reject("The request could not be read.")
	}
	a, why, err := authorize(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	from, ok := a.config.Roles[in.From]
	if !ok {
		return reject("Choose the role to copy.")
	}
	r := a.config.Expand(specs.Workspace, from)
	r.Description = ""
	if why := in.apply(a.config, &r); why != "" {
		return reject(why)
	}
	id := RoleID(r.Label)
	if _, taken := a.config.Roles[id]; taken || access.ServiceRoles[id] != "" {
		return reject("There is already a role with that name.")
	}
	if why := a.saveRole(id, r, true); why != "" {
		return reject(why)
	}
	def, _ := json.Marshal(r)
	if _, err := env.Tx.Exec(ctx, `INSERT INTO workspace_role (role, definition, created_at, created_by) VALUES ($1, $2, $3, $4::uuid)`, id, def, env.Now, env.Command.Authority); err != nil {
		return nil, "", err
	}
	return map[string]string{"role": id}, "", a.changed(ctx, "role.create", "workspace_role", id, "Role created: "+r.Label+", copied from "+from.Label+".")
}

// prepareRole checks the sender and reads the court's own role a command
// targets. The built-in roles are set in the role file.
func prepareRole(ctx context.Context, env *processor.Env) (*admin, string, uigen.Role, int, roleInput, string, error) {
	var t struct {
		Role string `json:"role"`
	}
	var in roleInput
	var r uigen.Role
	if !decode(env, &t, &in) || t.Role == "" || "role:"+t.Role != env.Command.PartitionKey {
		return nil, "", r, 0, in, "Choose a role.", nil
	}
	a, why, err := authorize(ctx, env)
	if why != "" || err != nil {
		return nil, "", r, 0, in, why, err
	}
	if _, builtIn := roles.Workspace().Roles[t.Role]; builtIn {
		return nil, "", r, 0, in, "This role is built in. Copy it and change the copy.", nil
	}
	var def []byte
	var revision int
	err = env.Tx.QueryRow(ctx, `SELECT definition, revision FROM workspace_role WHERE role = $1`, t.Role).Scan(&def, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", r, 0, in, "There is no such role.", nil
	}
	if err == nil {
		err = json.Unmarshal(def, &r)
	}
	if err != nil {
		return nil, "", r, 0, in, "", err
	}
	return a, t.Role, r, revision, in, a.guardRoles(t.Role), nil
}

// updateRole changes parts of one of the court's own roles (role.update).
func updateRole(ctx context.Context, env *processor.Env) (any, string, error) {
	a, id, old, revision, in, why, err := prepareRole(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	if in.ExpectedRevision.String() != fmt.Sprint(revision) {
		return reject(stale)
	}
	r := old
	if why := in.apply(a.config, &r); why != "" {
		return reject(why)
	}
	what := describe(a.config, old, r)
	if len(what) == 0 {
		return reject("Nothing changed.")
	}
	if why := a.saveRole(id, r, false); why != "" {
		return reject(why)
	}
	def, _ := json.Marshal(r)
	if _, err := env.Tx.Exec(ctx, `UPDATE workspace_role SET definition = $2, revision = revision + 1 WHERE role = $1`, id, def); err != nil {
		return nil, "", err
	}
	return map[string]string{"role": id}, "", a.changed(ctx, "role.update", "workspace_role", id, strings.Join(what, "; "))
}

// deleteRole removes one of the court's own roles that nobody holds
// (role.delete).
func deleteRole(ctx context.Context, env *processor.Env) (any, string, error) {
	a, id, r, _, _, why, err := prepareRole(ctx, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	var held bool
	if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_role WHERE role = $1) OR EXISTS (SELECT 1 FROM group_role WHERE role = $1)`, id).Scan(&held); err != nil {
		return nil, "", err
	}
	if held {
		return reject("Users or groups still have this role. Give them another role first.")
	}
	if _, err := env.Tx.Exec(ctx, `DELETE FROM workspace_role WHERE role = $1`, id); err != nil {
		return nil, "", err
	}
	return map[string]string{"role": id}, "", a.changed(ctx, "role.delete", "workspace_role", id, "Role deleted: "+r.Label)
}

// saveRole checks a definition as the role file is checked, and that only a
// System Admin makes a role that administers the system.
func (a *admin) saveRole(id string, r uigen.Role, isNew bool) string {
	for other, x := range a.config.Roles {
		if (other != id || isNew) && strings.EqualFold(x.Label, r.Label) {
			return "There is already a role with that name."
		}
	}
	if !a.super && access.AdministersRole(a.config, r) {
		return "Only a System Admin may give, change or take away a role that administers the system."
	}
	if len(r.Views) == 0 {
		return "Choose at least one view."
	}
	if !slices.Contains(r.Views, r.StartView) {
		return "The start view must be one of the role's views."
	}
	for _, v := range r.Views {
		for _, p := range specs.Workspace.Views[v].Panes {
			o, ok := a.config.Objects[p.Object]
			if p.Type == "detail" && ok && len(r.Objects[p.Object].Fields(o, false)) == 0 {
				return fmt.Sprintf("The role opens %s but sees no field of a %s. Give it record rights there, or leave out the view.", specs.Workspace.Views[v].Label, strings.ToLower(o.Label))
			}
		}
	}
	candidate := *a.config
	candidate.Roles = maps.Clone(candidate.Roles)
	candidate.Roles[id] = r
	if err := uigen.ValidateRoles(specs.Workspace, &candidate); err != nil {
		first, _, _ := strings.Cut(err.Error(), "\n")
		return "The role is not valid: " + strings.TrimPrefix(first, "roles."+id+".")
	}
	return ""
}

// apply puts the parts given into a definition.
func (in roleInput) apply(config *uigen.Roles, r *uigen.Role) string {
	if in.Label != nil {
		r.Label = strings.TrimSpace(*in.Label)
	}
	if n := utf8.RuneCountInString(r.Label); n == 0 || n > 60 {
		return "Give the role a name, up to 60 characters."
	}
	if in.Description != nil {
		r.Description = strings.TrimSpace(*in.Description)
	}
	if utf8.RuneCountInString(r.Description) > 500 {
		return "The description is limited to 500 characters."
	}
	if in.StartView != nil {
		r.StartView = *in.StartView
	}
	if in.Views != nil {
		r.Views = distinct(*in.Views)
	}
	if in.Tiles != nil {
		r.Tiles = distinct(*in.Tiles)
	}
	if in.Permissions != nil {
		r.Permissions = distinct(*in.Permissions)
		for _, p := range r.Permissions {
			if !slices.Contains(Permissions(), p) {
				return "There is no such permission: " + p + "."
			}
		}
	}
	if in.Commands != nil {
		for _, c := range *in.Commands {
			if _, ok := specs.Workspace.Commands[c]; !ok {
				return "There is no such command: " + c + "."
			}
		}
		r.Commands = distinct(*in.Commands)
		// Menu entries that open a view are limited by the role's views.
		for _, id := range slices.Sorted(maps.Keys(specs.Workspace.Commands)) {
			if specs.Workspace.Commands[id].View != "" && !slices.Contains(r.Commands, id) {
				r.Commands = append(r.Commands, id)
			}
		}
	}
	if in.Rights != nil {
		r.Objects = map[string]uigen.ObjectRights{}
		for _, right := range distinct(*in.Rights) {
			object, rest, _ := strings.Cut(right, ":")
			verb, field, _ := strings.Cut(rest, ":")
			o, ok := config.Objects[object]
			x := r.Objects[object]
			switch {
			case ok && verb == "view" && slices.Contains(o.Fields, field):
				x.View = append(x.View, field)
			case ok && verb == "edit" && slices.Contains(o.Editable, field):
				x.Edit = append(x.Edit, field)
			case ok && verb == "create" && field == "":
				x.Create = true
			case ok && verb == "delete" && field == "" && o.Deletable:
				x.Delete = true
			default:
				return "There is no such record right: " + right + "."
			}
			r.Objects[object] = x
		}
		// Whoever may change a field sees it.
		for id, x := range r.Objects {
			for _, f := range x.Edit {
				if !slices.Contains(x.View, f) {
					x.View = append(x.View, f)
				}
			}
			r.Objects[id] = x
		}
	}
	return ""
}

// Rights lists what a role may do with records, as role.update takes them.
func Rights(config *uigen.Roles, r uigen.Role) []string {
	var out []string
	for _, id := range slices.Sorted(maps.Keys(config.Objects)) {
		o, x := config.Objects[id], r.Objects[id]
		for _, f := range x.Fields(o, false) {
			out = append(out, id+":view:"+f)
		}
		for _, f := range x.Fields(o, true) {
			out = append(out, id+":edit:"+f)
		}
		if x.Create {
			out = append(out, id+":create")
		}
		if x.Delete && o.Deletable {
			out = append(out, id+":delete")
		}
	}
	return out
}

func describe(config *uigen.Roles, old, r uigen.Role) []string {
	var what []string
	value := func(label, from, to string) {
		if from != to {
			what = append(what, label+": "+list(some(from))+" → "+list(some(to)))
		}
	}
	set := func(label string, from, to []string) {
		var added, removed []string
		for _, x := range to {
			if !slices.Contains(from, x) {
				added = append(added, x)
			}
		}
		for _, x := range from {
			if !slices.Contains(to, x) {
				removed = append(removed, x)
			}
		}
		if len(added) > 0 {
			what = append(what, label+" added: "+list(added))
		}
		if len(removed) > 0 {
			what = append(what, label+" removed: "+list(removed))
		}
	}
	commands := func(x uigen.Role) []string {
		var out []string
		for _, id := range slices.Sorted(maps.Keys(specs.Workspace.Commands)) {
			if specs.Workspace.Commands[id].View == "" && x.Names(id) {
				out = append(out, id)
			}
		}
		return out
	}
	value("Name", old.Label, r.Label)
	value("Description", old.Description, r.Description)
	value("Start view", old.StartView, r.StartView)
	set("Views", old.Views, r.Views)
	set("Dashboard tiles", old.Tiles, r.Tiles)
	set("Commands", commands(old), commands(r))
	set("Permissions", old.Permissions, r.Permissions)
	set("Record rights", Rights(config, old), Rights(config, r))
	return what
}
