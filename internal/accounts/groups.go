package accounts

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

type groupInput struct {
	Name             string      `json:"name"`
	Description      string      `json:"description"`
	Roles            []string    `json:"roles"`
	Members          []uuid.UUID `json:"members"`
	ExpectedRevision json.Number `json:"expectedRevision"`
}

type group struct {
	id                uuid.UUID
	name, description string
	revision          int
	roles             []string
}

// prepareGroup checks the sender and reads the target group. Only a System
// Admin may change a group whose roles administer the system.
func prepareGroup(ctx context.Context, env *processor.Env, isNew bool) (*admin, group, groupInput, string, error) {
	var t struct {
		GroupID uuid.UUID `json:"groupId"`
	}
	var in groupInput
	g := group{}
	if !decode(env, &t, &in) || "group:"+t.GroupID.String() != env.Command.PartitionKey {
		return nil, g, in, "Choose a group.", nil
	}
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	in.Roles, in.Members = distinct(in.Roles), distinct(in.Members)
	slices.Sort(in.Roles)
	a, why, err := authorize(ctx, env)
	if why != "" || err != nil {
		return nil, g, in, why, err
	}
	g.id = t.GroupID
	if isNew {
		return a, g, in, "", nil
	}
	err = env.Tx.QueryRow(ctx, `SELECT name, COALESCE(description, ''), revision FROM app_group WHERE group_id = $1`, g.id).Scan(&g.name, &g.description, &g.revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, g, in, "There is no such group.", nil
	} else if err != nil {
		return nil, g, in, "", err
	}
	if g.roles, err = a.strings(ctx, `SELECT role FROM group_role WHERE group_id = $1 ORDER BY role`, g.id); err != nil {
		return nil, g, in, "", err
	}
	return a, g, in, a.guardRoles(g.roles...), nil
}

func (in groupInput) check() string {
	switch {
	case in.Name == "" || utf8.RuneCountInString(in.Name) > 100:
		return "Give the group a name, up to 100 characters."
	case utf8.RuneCountInString(in.Description) > 500:
		return "The description is limited to 500 characters."
	}
	return ""
}

func (a *admin) setGroupRoles(ctx context.Context, id uuid.UUID, names []string) error {
	if _, err := a.env.Tx.Exec(ctx, `DELETE FROM group_role WHERE group_id = $1 AND role <> ALL($2)`, id, names); err != nil {
		return err
	}
	_, err := a.env.Tx.Exec(ctx, `INSERT INTO group_role (group_id, role, granted_at, granted_by) SELECT $1, r, $3, $4::uuid FROM unnest($2::text[]) r ON CONFLICT DO NOTHING`,
		id, names, a.env.Now, a.env.Command.Authority)
	return err
}

// createGroup adds a group (group.create, input { name, description?,
// roles?, members? }). The API derives its ID from the request.
func createGroup(ctx context.Context, env *processor.Env) (any, string, error) {
	a, g, in, why, err := prepareGroup(ctx, env, true)
	if why != "" || err != nil {
		return nil, why, err
	}
	for _, why := range []string{in.check(), a.checkRoles(in.Roles), a.guardRoles(in.Roles...)} {
		if why != "" {
			return reject(why)
		}
	}
	_, err = env.Tx.Exec(ctx, `INSERT INTO app_group (group_id, name, description, created_at) VALUES ($1, $2, $3, $4)`, g.id, in.Name, optional(in.Description), env.Now)
	if uniqueViolation(err) {
		return reject("There is already a group with that name.")
	} else if err != nil {
		return nil, "", err
	}
	if err := a.setGroupRoles(ctx, g.id, in.Roles); err != nil {
		return nil, "", err
	}
	what := "Group created: " + in.Name + "."
	if len(in.Roles) > 0 {
		what += " Roles: " + a.labels(in.Roles) + "."
	}
	if err := a.changed(ctx, "group.create", "app_group", g.id.String(), what); err != nil {
		return nil, "", err
	}
	if len(in.Members) > 0 {
		if _, why, err := a.applyMembers(ctx, g.id, in.Members); why != "" || err != nil {
			return nil, why, err
		}
	}
	return map[string]string{"groupId": g.id.String()}, "", nil
}

// updateGroup changes a group's name, description and roles (group.update,
// input { name, description, roles, expectedRevision }).
func updateGroup(ctx context.Context, env *processor.Env) (any, string, error) {
	a, g, in, why, err := prepareGroup(ctx, env, false)
	if why != "" || err != nil {
		return nil, why, err
	}
	if in.ExpectedRevision.String() != fmt.Sprint(g.revision) {
		return reject(stale)
	}
	for _, why := range []string{in.check(), a.checkRoles(in.Roles), a.guardRoles(in.Roles...)} {
		if why != "" {
			return reject(why)
		}
	}
	var what []string
	if g.name != in.Name {
		what = append(what, "Name: "+g.name+" → "+in.Name)
	}
	if g.description != in.Description {
		what = append(what, "Description: "+list(some(g.description))+" → "+list(some(in.Description)))
	}
	regranted := !slices.Equal(g.roles, in.Roles)
	if regranted {
		what = append(what, "Roles: "+a.labels(g.roles)+" → "+a.labels(in.Roles))
	}
	if len(what) == 0 {
		return reject("Nothing changed.")
	}
	_, err = env.Tx.Exec(ctx, `UPDATE app_group SET name = $2, description = $3, revision = revision + 1 WHERE group_id = $1`, g.id, in.Name, optional(in.Description))
	if uniqueViolation(err) {
		return reject("There is already a group with that name.")
	} else if err != nil {
		return nil, "", err
	}
	if err := a.setGroupRoles(ctx, g.id, in.Roles); err != nil {
		return nil, "", err
	}
	if err := a.changed(ctx, "group.update", "app_group", g.id.String(), strings.Join(what, "; ")); err != nil {
		return nil, "", err
	}
	if regranted {
		members, err := a.members(ctx, g.id)
		if err == nil {
			err = a.tell(ctx, members...)
		}
		if err != nil {
			return nil, "", err
		}
	}
	if why, err := a.stillAdministered(ctx); why != "" || err != nil {
		return nil, why, err
	}
	return map[string]string{"groupId": g.id.String()}, "", nil
}

func (a *admin) members(ctx context.Context, group uuid.UUID) ([]uuid.UUID, error) {
	rows, err := a.env.Tx.Query(ctx, `SELECT user_id FROM user_group WHERE group_id = $1 ORDER BY user_id`, group)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// setMembers replaces a group's members (group.setMembers, input
// { members, expectedRevision }).
func setMembers(ctx context.Context, env *processor.Env) (any, string, error) {
	a, g, in, why, err := prepareGroup(ctx, env, false)
	if why != "" || err != nil {
		return nil, why, err
	}
	if in.ExpectedRevision.String() != fmt.Sprint(g.revision) {
		return reject(stale)
	}
	some, why, err := a.applyMembers(ctx, g.id, in.Members)
	if why != "" || err != nil {
		return nil, why, err
	}
	if !some {
		return reject("Nothing changed.")
	}
	if why, err := a.stillAdministered(ctx); why != "" || err != nil {
		return nil, why, err
	}
	return map[string]string{"groupId": g.id.String()}, "", nil
}

func (a *admin) applyMembers(ctx context.Context, id uuid.UUID, members []uuid.UUID) (bool, string, error) {
	tx := a.env.Tx
	var staff int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_user WHERE user_id = ANY($1) AND kind = 'staff'`, members).Scan(&staff); err != nil {
		return false, "", err
	}
	if staff != len(members) {
		return false, "Only staff accounts can be members of a group.", nil
	}
	old, err := a.members(ctx, id)
	if err != nil {
		return false, "", err
	}
	var added, removed []uuid.UUID
	for _, m := range members {
		if !slices.Contains(old, m) {
			added = append(added, m)
		}
	}
	for _, m := range old {
		if !slices.Contains(members, m) {
			removed = append(removed, m)
		}
	}
	if len(added)+len(removed) == 0 {
		return false, "", nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM user_group WHERE group_id = $1 AND user_id = ANY($2)`, id, removed); err != nil {
		return false, "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO user_group (group_id, user_id, joined_at) SELECT $1, u, $3 FROM unnest($2::uuid[]) u`, id, added, a.env.Now); err != nil {
		return false, "", err
	}
	// Each account's own change list says so too, and a form open on it is stale.
	if _, err := tx.Exec(ctx, `UPDATE app_user SET revision = revision + 1 WHERE user_id = ANY($1)`, append(slices.Clone(added), removed...)); err != nil {
		return false, "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE app_group SET revision = revision + 1 WHERE group_id = $1`, id); err != nil {
		return false, "", err
	}
	var name string
	if err := tx.QueryRow(ctx, `SELECT name FROM app_group WHERE group_id = $1`, id).Scan(&name); err != nil {
		return false, "", err
	}
	var what []string
	for _, c := range []struct {
		word, own string
		users     []uuid.UUID
	}{{"Added: ", "Joined group: ", added}, {"Removed: ", "Left group: ", removed}} {
		if len(c.users) == 0 {
			continue
		}
		names, err := a.strings(ctx, `SELECT display_name FROM app_user WHERE user_id = ANY($1) ORDER BY display_name`, c.users)
		if err != nil {
			return false, "", err
		}
		what = append(what, c.word+strings.Join(names, ", "))
		for _, u := range c.users {
			if err := a.changed(ctx, "group.setMembers", "app_user", u.String(), c.own+name); err != nil {
				return false, "", err
			}
		}
		if err := a.tell(ctx, c.users...); err != nil {
			return false, "", err
		}
	}
	return true, "", a.changed(ctx, "group.setMembers", "app_group", id.String(), strings.Join(what, "; "))
}

// deleteGroup removes a group with its memberships and roles (group.delete).
// A group that received messages stays, because the messages name it.
func deleteGroup(ctx context.Context, env *processor.Env) (any, string, error) {
	a, g, _, why, err := prepareGroup(ctx, env, false)
	if why != "" || err != nil {
		return nil, why, err
	}
	var used bool
	if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM message WHERE recipient_group_id = $1) OR EXISTS (SELECT 1 FROM message_read WHERE group_id = $1)`, g.id).Scan(&used); err != nil {
		return nil, "", err
	}
	if used {
		return reject("This group has messages, so it cannot be deleted. Remove its members and roles instead.")
	}
	members, err := a.members(ctx, g.id)
	if err != nil {
		return nil, "", err
	}
	for _, m := range members {
		if err := a.changed(ctx, "group.delete", "app_user", m.String(), "Left group: "+g.name+" (deleted)"); err != nil {
			return nil, "", err
		}
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE app_user SET revision = revision + 1 WHERE user_id = ANY($1)`, members); err != nil {
		return nil, "", err
	}
	if _, err := env.Tx.Exec(ctx, `DELETE FROM app_group WHERE group_id = $1`, g.id); err != nil {
		return nil, "", err
	}
	if err := a.tell(ctx, members...); err != nil {
		return nil, "", err
	}
	if err := a.changed(ctx, "group.delete", "app_group", g.id.String(), "Group deleted: "+g.name); err != nil {
		return nil, "", err
	}
	if why, err := a.stillAdministered(ctx); why != "" || err != nil {
		return nil, why, err
	}
	return map[string]string{"groupId": g.id.String()}, "", nil
}
