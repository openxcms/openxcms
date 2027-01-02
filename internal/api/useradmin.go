package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/accounts"
	"openxcms/internal/uigen"
	"openxcms/ui/roles"
	"openxcms/ui/specs"
)

// User Admin (ADR 0057): accounts, groups and roles as the workspace's Users,
// Groups and Roles views read them, from the replica. A view's reads are for
// users whose roles open that view. Changes are commands (internal/accounts).

const (
	usersView  = "users"
	groupsView = "userGroups"
	rolesView  = "userRoles"
)

func (s *Server) userAdminRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/admin/options", s.adminRead(s.adminOptions, usersView, groupsView, rolesView))
	s.mux.HandleFunc("GET "+b+"/admin/search", s.adminRead(s.adminSearch, usersView, groupsView, rolesView))
	s.mux.HandleFunc("GET "+b+"/admin/user-lists", s.adminRead(s.adminUserLists, usersView))
	s.mux.HandleFunc("GET "+b+"/admin/user-lists/{id}/users", s.adminRead(s.adminUsers, usersView))
	s.mux.HandleFunc("GET "+b+"/admin/users/{id}", s.adminRead(s.adminUser, usersView))
	s.mux.HandleFunc("GET "+b+"/admin/group-lists", s.adminRead(s.adminGroupLists, groupsView))
	s.mux.HandleFunc("GET "+b+"/admin/group-lists/{id}/groups", s.adminRead(s.adminGroups, groupsView))
	s.mux.HandleFunc("GET "+b+"/admin/groups/{id}", s.adminRead(s.adminGroup, groupsView))
	s.mux.HandleFunc("GET "+b+"/admin/role-lists", s.adminRead(s.adminRoleLists, rolesView))
	s.mux.HandleFunc("GET "+b+"/admin/role-lists/{id}/roles", s.adminRead(s.adminRoles, rolesView))
	s.mux.HandleFunc("GET "+b+"/admin/roles/{id}", s.adminRead(s.adminRole, rolesView))
}

// errNoRecord answers 404.
var errNoRecord = errors.New("no such record")

type record = map[string]any

// adminRead answers a read for users whose roles open one of the views.
func (s *Server) adminRead(read func(r *http.Request, config *uigen.Roles, held access.Held) (any, error), views ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := s.cfg.Auth.User(r)
		if me == "" {
			fail(w, http.StatusUnauthorized, "sign in")
			return
		}
		if !s.consistent(w, r) {
			return
		}
		ctx, db := r.Context(), s.cfg.Replica.Pool
		held, err := access.Of(ctx, db, me)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		if !slices.ContainsFunc(views, held.Role.AllowsView) {
			fail(w, http.StatusForbidden, "your role cannot read this")
			return
		}
		custom, err := access.Custom(ctx, db)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		out, err := read(r, access.Config(custom), held)
		switch {
		case errors.Is(err, errNoRecord):
			fail(w, http.StatusNotFound, "no such record")
		case err != nil:
			s.readFailed(w, err)
		default:
			writeJSON(w, http.StatusOK, out)
		}
	}
}

// adminAccount is an account with its roles and groups.
type adminAccount struct {
	ID, Name, Initials, Title, Email, Status, Kind string
	Issuer, Subject                                string
	Created                                        time.Time
	Revision                                       int
	Role                                           string
	Permissions, GroupIDs                          []string
}

func (s *Server) adminAccounts(ctx context.Context, where string, args ...any) ([]adminAccount, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT u.user_id::text, u.display_name, u.initials, u.role_title, COALESCE(u.email, ''), u.status, u.kind, u.oidc_issuer, u.oidc_subject,
			u.created_at, u.revision, COALESCE((SELECT role FROM user_role r WHERE r.user_id = u.user_id), ''),
			ARRAY(SELECT permission FROM user_permission p WHERE p.user_id = u.user_id ORDER BY 1),
			ARRAY(SELECT g.group_id::text FROM user_group ug JOIN app_group g USING (group_id) WHERE ug.user_id = u.user_id ORDER BY g.name)
		FROM app_user u WHERE `+where+` ORDER BY lower(u.display_name), u.user_id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[adminAccount])
}

type adminGroupRow struct {
	ID, Name, Description string
	Created               time.Time
	Revision              int
	Roles, MemberIDs      []string
}

func (s *Server) adminGroupRows(ctx context.Context) ([]adminGroupRow, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT g.group_id::text, g.name, COALESCE(g.description, ''), g.created_at, g.revision,
			ARRAY(SELECT role FROM group_role r WHERE r.group_id = g.group_id ORDER BY 1),
			ARRAY(SELECT ug.user_id::text FROM user_group ug JOIN app_user u USING (user_id) WHERE ug.group_id = g.group_id ORDER BY lower(u.display_name))
		FROM app_group g ORDER BY lower(g.name), g.group_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[adminGroupRow])
}

// adminChanges is a record's change list, newest first.
func (s *Server) adminChanges(ctx context.Context, table, row string) ([]record, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT c.at, u.display_name, c.what FROM access_change c JOIN app_user u ON u.user_id = c.actor_id
		WHERE c.table_name = $1 AND c.row_id = $2 ORDER BY c.change_id DESC LIMIT 100`, table, row)
	if err != nil {
		return nil, err
	}
	out := []record{}
	var at time.Time
	var who, what string
	_, err = pgx.ForEachRow(rows, []any{&at, &who, &what}, func() error {
		out = append(out, record{"at": at, "user": who, "what": what})
		return nil
	})
	return out, err
}

func roleLabel(config *uigen.Roles, id string) string {
	return access.Label(config, id)
}

func roleLabels(config *uigen.Roles, ids []string) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = roleLabel(config, id)
	}
	return strings.Join(out, ", ")
}

// sortedRoles lists role IDs by label.
func sortedRoles(config *uigen.Roles) []string {
	return slices.SortedFunc(maps.Keys(config.Roles), func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(config.Roles[a].Label), strings.ToLower(config.Roles[b].Label)), cmp.Compare(a, b))
	})
}

func builtIn(id string) bool { _, ok := roles.Workspace().Roles[id]; return ok }

// roleOptions are the roles a sender may give: one that administers the
// system is a System Admin's to give.
func roleOptions(config *uigen.Roles, by access.Held, has func(string) bool) []record {
	out := []record{}
	for _, id := range append(sortedRoles(config), slices.Sorted(maps.Keys(access.ServiceRoles))...) {
		if !has(id) && !slices.Contains(by.Names, roles.SystemAdmin) && access.Administers(config, id) {
			continue
		}
		out = append(out, record{"id": id, "label": roleLabel(config, id), "held": has(id)})
	}
	return out
}

func permissionOptions(held []string) []record {
	out := []record{}
	for _, p := range accounts.Permissions() {
		out = append(out, record{"id": p, "label": words(p), "held": slices.Contains(held, p)})
	}
	return out
}

func groupOptions(config *uigen.Roles, groups []adminGroupRow, held []string) []record {
	out := []record{}
	for _, g := range groups {
		label := g.Name
		if len(g.Roles) > 0 {
			label += " (" + roleLabels(config, g.Roles) + ")"
		}
		out = append(out, record{"id": g.ID, "label": label, "held": slices.Contains(held, g.ID)})
	}
	return out
}

func userOptions(users []adminAccount, held []string) []record {
	out := []record{}
	for _, u := range users {
		if u.Status != "active" && !slices.Contains(held, u.ID) {
			continue
		}
		out = append(out, record{"id": u.ID, "label": u.Name + " · " + u.Title, "held": slices.Contains(held, u.ID)})
	}
	return out
}

// words writes a field or permission name such as caseCount as "Case count".
func words(name string) string {
	var b strings.Builder
	for i, c := range name {
		switch {
		case i == 0:
			b.WriteRune(unicode.ToUpper(c))
		case unicode.IsUpper(c):
			b.WriteRune(' ')
			b.WriteRune(unicode.ToLower(c))
		default:
			b.WriteRune(c)
		}
	}
	return strings.ReplaceAll(b.String(), "_", " ")
}

// adminOptions is what the New user, New group and New role forms offer.
func (s *Server) adminOptions(r *http.Request, config *uigen.Roles, by access.Held) (any, error) {
	ctx := r.Context()
	groups, err := s.adminGroupRows(ctx)
	if err != nil {
		return nil, err
	}
	staff, err := s.adminAccounts(ctx, `u.kind = 'staff'`)
	if err != nil {
		return nil, err
	}
	// Most accounts sign in through one provider, so the form starts with it.
	var issuer string
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT oidc_issuer FROM app_user WHERE kind = 'staff' GROUP BY 1 ORDER BY count(*) DESC, 1 LIMIT 1`).Scan(&issuer)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	none := func(string) bool { return false }
	return record{"issuer": issuer, "roleOptions": roleOptions(config, by, none), "groupOptions": groupOptions(config, groups, nil),
		"userOptions": userOptions(staff, nil), "permissionOptions": permissionOptions(nil)}, nil
}

// adminSearch finds users, groups or roles by the start of any word.
func (s *Server) adminSearch(r *http.Request, config *uigen.Roles, by access.Held) (any, error) {
	q, kind := strings.Fields(strings.ToLower(r.URL.Query().Get("q"))), r.URL.Query().Get("kind")
	out := []record{}
	view := map[string]string{"user": usersView, "group": groupsView, "role": rolesView}[kind]
	if len(q) == 0 || view == "" || !by.Role.AllowsView(view) {
		return out, nil
	}
	add := func(id, title, subtitle, icon, text string) {
		found := strings.Fields(strings.ToLower(text))
		for _, w := range q {
			if !slices.ContainsFunc(found, func(f string) bool { return strings.HasPrefix(f, w) }) {
				return
			}
		}
		if len(out) < 12 {
			out = append(out, record{"kind": kind, "kindLabel": words(kind), "id": id, "title": title, "subtitle": subtitle, "icon": icon})
		}
	}
	ctx := r.Context()
	switch kind {
	case "user":
		users, err := s.adminAccounts(ctx, `true`)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			add(u.ID, u.Name, u.Title, "person", u.Name+" "+u.Title+" "+u.Email)
		}
	case "group":
		groups, err := s.adminGroupRows(ctx)
		if err != nil {
			return nil, err
		}
		for _, g := range groups {
			add(g.ID, g.Name, g.Description, "people", g.Name+" "+g.Description)
		}
	case "role":
		for _, id := range sortedRoles(config) {
			add(id, config.Roles[id].Label, config.Roles[id].Description, "lock", config.Roles[id].Label)
		}
	}
	return out, nil
}

// userLists are the lists of the Users view. A list of a role counts the
// users who hold it, directly or through a group.
func (s *Server) userLists(ctx context.Context, config *uigen.Roles) (lists []record, members map[string][]adminAccount, err error) {
	users, err := s.adminAccounts(ctx, `true`)
	if err != nil {
		return nil, nil, err
	}
	groups, err := s.adminGroupRows(ctx)
	if err != nil {
		return nil, nil, err
	}
	members = map[string][]adminAccount{}
	for _, u := range users {
		held := heldRoles(u, groups)
		in := []string{"all", u.Status}
		if u.Kind == "external" {
			in = append(in, "external")
		} else if len(held) == 0 {
			in = append(in, "no-role")
		}
		for id := range held {
			in = append(in, "role-"+id)
		}
		for _, l := range in {
			members[l] = append(members[l], u)
		}
	}
	add := func(id, label, group, icon string) {
		lists = append(lists, record{"id": id, "label": label, "group": group, "icon": icon, "count": len(members[id])})
	}
	add("all", "All users", "Accounts", "people")
	add("active", "Active", "Accounts", "check")
	add("disabled", "Disabled", "Accounts", "lock")
	add("external", "External readers", "Accounts", "person")
	add("no-role", "Staff without a role", "Accounts", "alert")
	for _, id := range sortedRoles(config) {
		add("role-"+id, config.Roles[id].Label, "By role", "folder")
	}
	return lists, members, nil
}

// heldRoles maps each role an account holds to where it comes from.
func heldRoles(u adminAccount, groups []adminGroupRow) map[string][]string {
	held := map[string][]string{}
	if u.Role != "" {
		held[u.Role] = append(held[u.Role], "Own role")
	}
	for _, g := range groups {
		if slices.Contains(u.GroupIDs, g.ID) {
			for _, r := range g.Roles {
				held[r] = append(held[r], g.Name)
			}
		}
	}
	return held
}

func (s *Server) adminUserLists(r *http.Request, config *uigen.Roles, _ access.Held) (any, error) {
	lists, _, err := s.userLists(r.Context(), config)
	return lists, err
}

func (s *Server) adminUsers(r *http.Request, config *uigen.Roles, _ access.Held) (any, error) {
	lists, members, err := s.userLists(r.Context(), config)
	if err != nil {
		return nil, err
	}
	id := r.PathValue("id")
	if !slices.ContainsFunc(lists, func(l record) bool { return l["id"] == id }) {
		return nil, errNoRecord
	}
	out := []record{}
	for _, u := range members[id] {
		role := "No role"
		if u.Role != "" {
			role = roleLabel(config, u.Role)
		}
		if u.Kind == "external" {
			role = "External reader"
		}
		out = append(out, record{"id": u.ID, "name": u.Name, "title": u.Title, "roleLabel": role, "status": u.Status, "disabled": u.Status != "active", "kind": u.Kind})
	}
	return out, nil
}

func (s *Server) adminUser(r *http.Request, config *uigen.Roles, by access.Held) (any, error) {
	ctx, id := r.Context(), r.PathValue("id")
	users, err := s.adminAccounts(ctx, `u.user_id::text = $1`, id)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		return nil, errNoRecord
	}
	u := users[0]
	groups, err := s.adminGroupRows(ctx)
	if err != nil {
		return nil, err
	}
	changes, err := s.adminChanges(ctx, "app_user", u.ID)
	if err != nil {
		return nil, err
	}
	held := heldRoles(u, groups)
	names := []record{}
	ids := slices.SortedFunc(maps.Keys(held), func(a, b string) int { return cmp.Compare(roleLabel(config, a), roleLabel(config, b)) })
	for _, id := range ids {
		names = append(names, record{"id": id, "label": roleLabel(config, id), "from": strings.Join(held[id], ", ")})
	}
	mine := []record{}
	for _, g := range groups {
		if slices.Contains(u.GroupIDs, g.ID) {
			mine = append(mine, record{"id": g.ID, "name": g.Name, "roles": roleLabels(config, g.Roles)})
		}
	}
	// What the roles add up to, as the workspace applies it.
	allowed := "—"
	if u.Kind == "staff" {
		if u.Role != "" { // the user's own role comes first
			ids = append([]string{u.Role}, ids...)
		}
		role, _ := config.Effective(specs.Workspace, ids)
		allowed = viewLabels(role.Views)
	}
	permissions := make([]string, len(u.Permissions))
	for i, p := range u.Permissions {
		permissions[i] = words(p)
	}
	return record{"id": u.ID, "displayName": u.Name, "initials": u.Initials, "roleTitle": u.Title, "email": u.Email, "kind": u.Kind, "status": u.Status,
		"kindLabel": map[string]string{"staff": "Court staff", "external": "External reader"}[u.Kind], "statusLabel": words(u.Status),
		"disabled": u.Status != "active", "created": u.Created, "issuer": u.Issuer, "subject": u.Subject, "revision": u.Revision,
		"role": u.Role, "roles": names, "groups": mine, "permissions": strings.Join(permissions, ", "), "views": allowed, "changes": changes,
		"roleOptions":  roleOptions(config, by, func(id string) bool { return id == u.Role }),
		"groupOptions": groupOptions(config, groups, u.GroupIDs), "permissionOptions": permissionOptions(u.Permissions)}, nil
}

// viewLabels names views in the order of the rail.
func viewLabels(views []string) string {
	var out []string
	for _, v := range orderedViews() {
		if slices.Contains(views, v) {
			out = append(out, viewLabel(v))
		}
	}
	return strings.Join(out, ", ")
}

// viewLabel names a view. The views of User Admin have short labels of
// their own that would be unclear beside the others.
func viewLabel(id string) string {
	l := specs.Workspace.Views[id].Label
	if slices.Contains([]string{usersView, groupsView, rolesView}, id) {
		return "User Admin: " + l
	}
	return l
}

func orderedViews() []string {
	var out []string
	for _, it := range specs.Workspace.Shell.Rail {
		if it.View != "" {
			out = append(out, it.View)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(specs.Workspace.Views)) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func groupLists(groups []adminGroupRow) (lists []record, members map[string][]adminGroupRow) {
	members = map[string][]adminGroupRow{"all": groups}
	for _, g := range groups {
		in := "no-roles"
		if len(g.Roles) > 0 {
			in = "with-roles"
		}
		members[in] = append(members[in], g)
		if len(g.MemberIDs) == 0 {
			members["empty"] = append(members["empty"], g)
		}
	}
	for _, l := range [][3]string{{"all", "All groups", "people"}, {"with-roles", "Give roles", "check"}, {"no-roles", "Without roles", "folder"}, {"empty", "Without members", "alert"}} {
		lists = append(lists, record{"id": l[0], "label": l[1], "icon": l[2], "count": len(members[l[0]])})
	}
	return lists, members
}

func (s *Server) adminGroupLists(r *http.Request, _ *uigen.Roles, _ access.Held) (any, error) {
	groups, err := s.adminGroupRows(r.Context())
	lists, _ := groupLists(groups)
	return lists, err
}

func (s *Server) adminGroups(r *http.Request, config *uigen.Roles, _ access.Held) (any, error) {
	groups, err := s.adminGroupRows(r.Context())
	if err != nil {
		return nil, err
	}
	lists, members := groupLists(groups)
	id := r.PathValue("id")
	if !slices.ContainsFunc(lists, func(l record) bool { return l["id"] == id }) {
		return nil, errNoRecord
	}
	out := []record{}
	for _, g := range members[id] {
		role := roleLabels(config, g.Roles)
		if role == "" {
			role = "No roles"
		}
		out = append(out, record{"id": g.ID, "name": g.Name, "roles": role, "members": len(g.MemberIDs)})
	}
	return out, nil
}

func (s *Server) adminGroup(r *http.Request, config *uigen.Roles, by access.Held) (any, error) {
	ctx := r.Context()
	groups, err := s.adminGroupRows(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(groups, func(g adminGroupRow) bool { return g.ID == r.PathValue("id") })
	if i < 0 {
		return nil, errNoRecord
	}
	g := groups[i]
	staff, err := s.adminAccounts(ctx, `u.kind = 'staff'`)
	if err != nil {
		return nil, err
	}
	changes, err := s.adminChanges(ctx, "app_group", g.ID)
	if err != nil {
		return nil, err
	}
	members := []record{}
	for _, u := range staff {
		if slices.Contains(g.MemberIDs, u.ID) {
			members = append(members, record{"id": u.ID, "name": u.Name, "title": u.Title, "status": words(u.Status)})
		}
	}
	return record{"id": g.ID, "name": g.Name, "description": g.Description, "created": g.Created, "revision": g.Revision,
		"roles": roleLabels(config, g.Roles), "members": members, "memberCount": len(members), "changes": changes,
		"roleOptions": roleOptions(config, by, func(id string) bool { return slices.Contains(g.Roles, id) }),
		"userOptions": userOptions(staff, g.MemberIDs)}, nil
}

func (s *Server) adminRoleLists(_ *http.Request, config *uigen.Roles, _ access.Held) (any, error) {
	own := 0
	for id := range config.Roles {
		if !builtIn(id) {
			own++
		}
	}
	return []record{{"id": "all", "label": "All roles", "icon": "list", "count": len(config.Roles)},
		{"id": "built-in", "label": "Built in", "icon": "lock", "count": len(config.Roles) - own},
		{"id": "court", "label": "Made by the court", "icon": "edit", "count": own}}, nil
}

func (s *Server) adminRoles(r *http.Request, config *uigen.Roles, _ access.Held) (any, error) {
	list := r.PathValue("id")
	if !slices.Contains([]string{"all", "built-in", "court"}, list) {
		return nil, errNoRecord
	}
	_, members, err := s.userLists(r.Context(), config)
	if err != nil {
		return nil, err
	}
	out := []record{}
	for _, id := range sortedRoles(config) {
		if list == "all" || (list == "built-in") == builtIn(id) {
			out = append(out, record{"id": id, "name": config.Roles[id].Label, "description": config.Roles[id].Description, "users": len(members["role-"+id]), "custom": !builtIn(id), "builtIn": builtIn(id)})
		}
	}
	return out, nil
}

func (s *Server) adminRole(r *http.Request, config *uigen.Roles, _ access.Held) (any, error) {
	ctx, id := r.Context(), r.PathValue("id")
	saved, ok := config.Roles[id]
	if !ok {
		return nil, errNoRecord
	}
	role, spec := config.Expand(specs.Workspace, saved), specs.Workspace
	revision := 0
	if !builtIn(id) {
		if err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT revision FROM workspace_role WHERE role = $1`, id).Scan(&revision); err != nil {
			return nil, err
		}
	}
	_, members, err := s.userLists(ctx, config)
	if err != nil {
		return nil, err
	}
	groups, err := s.adminGroupRows(ctx)
	if err != nil {
		return nil, err
	}
	changes, err := s.adminChanges(ctx, "workspace_role", id)
	if err != nil {
		return nil, err
	}
	users, through := []record{}, []record{}
	for _, u := range members["role-"+id] {
		users = append(users, record{"id": u.ID, "name": u.Name, "from": strings.Join(heldRoles(u, groups)[id], ", ")})
	}
	for _, g := range groups {
		if slices.Contains(g.Roles, id) {
			through = append(through, record{"id": g.ID, "name": g.Name, "members": len(g.MemberIDs)})
		}
	}
	views := []record{}
	for _, v := range orderedViews() {
		views = append(views, record{"id": v, "label": viewLabel(v), "held": role.AllowsView(v)})
	}
	starts := []record{}
	for _, v := range orderedViews() {
		starts = append(starts, record{"id": v, "label": viewLabel(v), "held": v == role.StartView})
	}
	tiles := []record{}
	for _, p := range spec.Views["dashboard"].Panes {
		for _, t := range p.Tiles {
			tiles = append(tiles, record{"id": t.ID, "label": t.Title, "held": slices.Contains(role.Tiles, t.ID)})
		}
	}
	// Commands, under the part of the workspace their id names. Those that
	// only open a view follow the role's views.
	commands, may := []record{}, []record{}
	for _, cid := range slices.Sorted(maps.Keys(spec.Commands)) {
		c := spec.Commands[cid]
		if c.View != "" {
			continue
		}
		area, _, _ := strings.Cut(cid, ".")
		commands = append(commands, record{"id": cid, "label": c.Label, "group": commandArea(area), "held": role.Names(cid)})
		if role.AllowsCommand(spec, config, cid) {
			may = append(may, record{"label": c.Label, "area": commandArea(area)})
		}
	}
	rights, records := []record{}, []record{}
	held := accounts.Rights(config, role)
	for _, oid := range slices.Sorted(maps.Keys(config.Objects)) {
		o, x := config.Objects[oid], role.Objects[oid]
		add := func(right, label string) {
			rights = append(rights, record{"id": oid + ":" + right, "label": label, "group": o.Label, "held": slices.Contains(held, oid+":"+right)})
		}
		for _, f := range o.Fields {
			add("view:"+f, "See "+words(f))
			if slices.Contains(o.Editable, f) {
				add("edit:"+f, "Change "+words(f))
			}
		}
		add("create", "Create")
		if o.Deletable {
			add("delete", "Delete")
		}
		if see := x.Fields(o, false); len(see) > 0 || x.Create || x.Delete {
			records = append(records, record{"record": o.Label, "see": countOf(len(see), len(o.Fields)), "change": countOf(len(x.Fields(o, true)), len(o.Editable)),
				"create": yes(x.Create), "delete": yes(x.Delete && o.Deletable)})
		}
	}
	permissions := make([]string, len(role.Permissions))
	for i, p := range role.Permissions {
		permissions[i] = words(p)
	}
	return record{"id": id, "label": role.Label, "description": role.Description, "revision": revision, "custom": !builtIn(id), "builtIn": builtIn(id),
		"kindLabel": map[bool]string{true: "Built in", false: "Made by the court"}[builtIn(id)],
		"startView": role.StartView, "startViewLabel": viewLabel(role.StartView), "views": viewLabels(role.Views), "permissions": strings.Join(permissions, ", "),
		"commands": may, "records": records, "users": users, "groups": through, "changes": changes,
		"viewOptions": views, "startOptions": starts, "tileOptions": tiles, "commandOptions": commands, "rightOptions": rights, "permissionOptions": permissionOptions(role.Permissions)}, nil
}

func commandArea(prefix string) string {
	if l := map[string]string{"app": "Workspace", "go": "Navigation", "start": "Quick actions", "user": "User Admin: users", "group": "User Admin: groups", "role": "User Admin: roles"}[prefix]; l != "" {
		return l
	}
	return words(prefix)
}

func countOf(n, all int) string {
	switch n {
	case 0:
		return "None"
	case all:
		return "All fields"
	}
	return format(n) + " of " + format(all)
}

func format(n int) string { b, _ := json.Marshal(n); return string(b) }

func yes(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

// Targets of User Admin's commands: the record chosen in the view's list, or
// named by its own key.

func adminTarget(c wireCommand, key string) string {
	if id := c.Target[key]; id != "" {
		return id
	}
	return c.Target["list"]
}

// groupNamespace derives group IDs for group.create.
var groupNamespace = uuid.MustParse("5d0a6e1b-7f43-4c2e-9b18-3a9d5c7e2f64")

func onGroup(me string, c wireCommand) (string, any, error) {
	id, err := uuid.Parse(adminTarget(c, "groupId"))
	if err != nil {
		return "", nil, errors.New(c.Type + " targets a groupId")
	}
	return "group:" + id.String(), map[string]string{"groupId": id.String()}, nil
}

func onRole(me string, c wireCommand) (string, any, error) {
	id := adminTarget(c, "role")
	if !reRoleID.MatchString(id) {
		return "", nil, errors.New(c.Type + " targets a role")
	}
	return "role:" + id, map[string]string{"role": id}, nil
}
