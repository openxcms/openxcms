package uigen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// Roles is a workspace's role configuration (*.roles.json): what each role
// sees and may do, down to the fields of each kind of record. A user holds
// roles directly and through their groups; their rights are the union of
// those roles. The runtime shows each user only what their roles allow, and
// the API enforces the same configuration, so hiding is never the only
// control. See docs/roles.md.
type Roles struct {
	Schema    string `json:"$schema,omitempty"`
	RolesSpec int    `json:"rolesSpec"`
	// App is the app.id of the UI spec these roles apply to.
	App string `json:"app"`
	// DefaultRole applies to a user who holds no known role. Make it the
	// least privileged role.
	DefaultRole string `json:"defaultRole"`
	// Objects is the catalog of record types and their fields that roles
	// give rights over, such as court_case or hearing.
	Objects map[string]Object `json:"objects"`
	Roles   map[string]Role   `json:"roles"`
}

// Object is one kind of record and its fields.
type Object struct {
	Label string `json:"label"`
	// Fields are the record's fields, as the API returns them.
	Fields []string `json:"fields"`
	// Editable are the fields that can be changed at all (a subset of Fields).
	Editable []string `json:"editable,omitempty"`
	// Deletable says whether a record of this type can ever be deleted.
	// Cases and parties cannot: a case is closed and parties are linked
	// through the person index, never deleted (AGENTS.md).
	Deletable bool `json:"deletable,omitempty"`
}

// Role is what one role sees and may do.
type Role struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	// StartView opens when the user signs in.
	StartView string `json:"startView"`
	// Views are the views the role can open.
	Views []string `json:"views"`
	// Commands are command ids or patterns: "filing.*" matches every command
	// whose id starts with "filing.", and "*" matches all. A command that
	// opens a view is also limited to the role's views, and a command with
	// an effect to the role's object rights.
	Commands []string `json:"commands"`
	// Tiles are the dashboard tiles shown, by id. Omitted means every tile
	// whose view the role can open (tiles without a view always show).
	Tiles []string `json:"tiles,omitempty"`
	// Permissions are rights the role grants, such as "annotate".
	Permissions []string `json:"permissions,omitempty"`
	// Objects are the role's rights over each kind of record. A record type
	// the role does not list shows no fields and cannot be created, edited,
	// or deleted.
	Objects map[string]ObjectRights `json:"objects,omitempty"`
}

// ObjectRights are a role's rights over one kind of record.
type ObjectRights struct {
	// View and Edit list field names, or "*" for all (all editable for Edit).
	// A field the role cannot view is left out of every API response.
	View []string `json:"view,omitempty"`
	Edit []string `json:"edit,omitempty"`
	// Create and Delete allow commands with those effects on the type.
	Create bool `json:"create,omitempty"`
	Delete bool `json:"delete,omitempty"`
}

var reRole = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
var reCommandPattern = regexp.MustCompile(`^(\*|[a-z][a-zA-Z0-9]*(\.[a-z][a-zA-Z0-9]*)*(\.\*)?)$`)

// LoadRoles reads a role configuration strictly: unknown keys are errors.
func LoadRoles(path string) (*Roles, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseRoles(data)
}

// ParseRoles decodes a role configuration strictly.
func ParseRoles(data []byte) (*Roles, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r Roles
	if err := dec.Decode(&r); err != nil {
		return nil, fmt.Errorf("parse roles: %w", err)
	}
	return &r, nil
}

// ValidateRoles checks a role configuration against its UI spec. All problems
// are reported at once.
func ValidateRoles(s *Spec, r *Roles) error {
	var errs []string
	fail := func(path, format string, args ...any) {
		errs = append(errs, path+": "+fmt.Sprintf(format, args...))
	}
	if r.RolesSpec != 2 {
		fail("rolesSpec", "must be 2")
	}
	if r.App != s.App.ID {
		fail("app", "is %q but the spec's app.id is %q", r.App, s.App.ID)
	}
	if len(r.Roles) == 0 {
		fail("roles", "define at least one role")
	}
	if _, ok := r.Roles[r.DefaultRole]; !ok {
		fail("defaultRole", "%q is not a role", r.DefaultRole)
	}
	// The object catalog.
	for _, id := range sortedKeys(r.Objects) {
		o := r.Objects[id]
		p := "objects." + id
		if !reRole.MatchString(id) {
			fail(p, "object types are snake_case")
		}
		if strings.TrimSpace(o.Label) == "" {
			fail(p+".label", "is required")
		}
		if len(o.Fields) == 0 {
			fail(p+".fields", "list the record's fields")
		}
		seen := map[string]bool{}
		for _, f := range o.Fields {
			if f == "" || f == "*" || seen[f] {
				fail(p+".fields", "%q must be a unique field name", f)
			}
			seen[f] = true
		}
		for _, f := range o.Editable {
			if !seen[f] {
				fail(p+".editable", "%q is not one of the fields", f)
			}
		}
	}
	// What the spec does to records must be in the catalog.
	effects := map[string]*Effect{}
	for _, cid := range sortedKeys(s.Commands) {
		c := s.Commands[cid]
		if c.Effect == nil {
			continue
		}
		p := "spec commands." + cid + ".effect"
		o, ok := r.Objects[c.Effect.Object]
		switch {
		case !ok:
			fail(p, "object %q is not in the roles' object catalog", c.Effect.Object)
		case c.Effect.Action == "delete" && !o.Deletable:
			fail(p, "%s records are never deleted", o.Label)
		case c.Effect.Action == "edit":
			for _, f := range c.Effect.Fields {
				if !slices.Contains(o.Editable, f) {
					fail(p, "%q is not an editable field of %s", f, c.Effect.Object)
				}
			}
		}
		if prev, ok := effects[c.API]; ok && !sameEffect(prev, c.Effect) {
			fail(p, "commands that send %s must have the same effect", c.API)
		}
		effects[c.API] = c.Effect
	}
	for _, vid := range sortedKeys(s.Views) {
		for _, pane := range s.Views[vid].Panes {
			if pane.Object != "" {
				if _, ok := r.Objects[pane.Object]; !ok {
					fail("spec views."+vid+"."+pane.ID+".object", "%q is not in the roles' object catalog", pane.Object)
				}
			}
		}
	}
	tiles := map[string]bool{}
	for _, v := range s.Views {
		for _, p := range v.Panes {
			for _, t := range p.Tiles {
				tiles[t.ID] = true
			}
		}
	}
	for _, id := range sortedKeys(r.Roles) {
		role := r.Roles[id]
		p := "roles." + id
		if !reRole.MatchString(id) {
			fail(p, "role ids are snake_case")
		}
		if strings.TrimSpace(role.Label) == "" {
			fail(p+".label", "is required")
		}
		if len(role.Views) == 0 {
			fail(p+".views", "a role needs at least one view")
		}
		seen := map[string]bool{}
		for _, v := range role.Views {
			if _, ok := s.Views[v]; !ok {
				fail(p+".views", "unknown view %q", v)
			}
			if seen[v] {
				fail(p+".views", "%q is listed twice", v)
			}
			seen[v] = true
		}
		if !slices.Contains(role.Views, role.StartView) {
			fail(p+".startView", "%q is not one of the role's views", role.StartView)
		}
		for _, pat := range role.Commands {
			if !reCommandPattern.MatchString(pat) {
				fail(p+".commands", "%q must be a command id, prefix.*, or *", pat)
				continue
			}
			matched := false
			for cid := range s.Commands {
				matched = matched || matchCommand(pat, cid)
			}
			if !matched {
				fail(p+".commands", "%q matches no command", pat)
			}
		}
		for _, t := range role.Tiles {
			if !tiles[t] {
				fail(p+".tiles", "unknown tile %q", t)
			}
		}
		for _, perm := range role.Permissions {
			if !reRole.MatchString(perm) {
				fail(p+".permissions", "%q must be snake_case", perm)
			}
		}
		for _, oid := range sortedKeys(role.Objects) {
			rights := role.Objects[oid]
			op := p + ".objects." + oid
			o, ok := r.Objects[oid]
			if !ok {
				fail(op, "%q is not in the object catalog", oid)
				continue
			}
			for _, f := range rights.View {
				if f != "*" && !slices.Contains(o.Fields, f) {
					fail(op+".view", "%q is not a field of %s", f, oid)
				}
			}
			for _, f := range rights.Edit {
				switch {
				case f == "*":
				case !slices.Contains(o.Editable, f):
					fail(op+".edit", "%q is not an editable field of %s", f, oid)
				case !rights.CanView(o, f):
					fail(op+".edit", "%q is edited but not viewed", f)
				}
			}
			if rights.Delete && !o.Deletable {
				fail(op+".delete", "%s records are never deleted", o.Label)
			}
		}
		// A role that opens a view of records must be able to see some of them.
		for _, vid := range role.Views {
			v, ok := s.Views[vid]
			if !ok {
				continue
			}
			for _, pane := range v.Panes {
				if pane.Type != "detail" || pane.Object == "" {
					continue
				}
				if o, ok := r.Objects[pane.Object]; ok && len(role.Objects[pane.Object].Fields(o, false)) == 0 {
					fail(p+".objects", "the role opens %s but can view no %s fields", vid, pane.Object)
				}
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

func sameEffect(a, b *Effect) bool {
	return a.Object == b.Object && a.Action == b.Action && slices.Equal(a.Fields, b.Fields)
}

func matchCommand(pattern, id string) bool {
	switch {
	case pattern == "*":
		return true
	case strings.HasSuffix(pattern, ".*"):
		return strings.HasPrefix(id, strings.TrimSuffix(pattern, "*"))
	}
	return pattern == id
}

// Fields lists the fields of o that these rights let the role view (or, with
// edit, edit).
func (rights ObjectRights) Fields(o Object, edit bool) []string {
	list, from := rights.View, o.Fields
	if edit {
		list, from = rights.Edit, o.Editable
	}
	var out []string
	for _, f := range from {
		if slices.Contains(list, "*") || slices.Contains(list, f) {
			if !edit || rights.CanView(o, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// CanView reports whether the rights show a field.
func (rights ObjectRights) CanView(o Object, f string) bool {
	return slices.Contains(o.Fields, f) && (slices.Contains(rights.View, "*") || slices.Contains(rights.View, f))
}

// CanEdit reports whether the rights allow changing a field.
func (rights ObjectRights) CanEdit(o Object, f string) bool {
	return slices.Contains(rights.Fields(o, true), f)
}

// Effective combines the roles a user holds, directly and through groups,
// into one: the union of their views, commands, tiles, permissions, and
// object rights. The first known role decides the start view and leads the
// label. Unknown names are ignored; with none known, the default role
// applies. It also returns the names of the roles combined.
func (r *Roles) Effective(s *Spec, names []string) (Role, []string) {
	var held []string
	for _, n := range names {
		if _, ok := r.Roles[n]; ok && !slices.Contains(held, n) {
			held = append(held, n)
		}
	}
	if len(held) == 0 {
		held = []string{r.DefaultRole}
	}
	if len(held) == 1 {
		return r.expand(s, r.Roles[held[0]]), held
	}
	out := Role{StartView: r.Roles[held[0]].StartView, Objects: map[string]ObjectRights{}}
	var labels []string
	for _, n := range held {
		role := r.expand(s, r.Roles[n])
		labels = append(labels, role.Label)
		out.Views = union(out.Views, role.Views)
		out.Commands = union(out.Commands, role.Commands)
		out.Tiles = union(out.Tiles, role.Tiles)
		out.Permissions = union(out.Permissions, role.Permissions)
		for oid, rights := range role.Objects {
			o := r.Objects[oid]
			cur := out.Objects[oid]
			cur.View = union(cur.View, rights.Fields(o, false))
			cur.Edit = union(cur.Edit, rights.Fields(o, true))
			cur.Create = cur.Create || rights.Create
			cur.Delete = cur.Delete || rights.Delete
			out.Objects[oid] = cur
		}
	}
	out.Label = strings.Join(labels, " + ")
	return out, held
}

// expand makes a role's implicit tile list explicit, so roles can be merged.
func (r *Roles) expand(s *Spec, role Role) Role {
	if role.Tiles != nil {
		return role
	}
	tiles := []string{}
	for _, vid := range sortedKeys(s.Views) {
		for _, p := range s.Views[vid].Panes {
			for _, t := range p.Tiles {
				if t.View == "" || role.AllowsView(t.View) {
					tiles = append(tiles, t.ID)
				}
			}
		}
	}
	role.Tiles = tiles
	return role
}

func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// AllowsView reports whether the role can open a view.
func (role Role) AllowsView(view string) bool { return slices.Contains(role.Views, view) }

// AllowsEffect reports whether the role's object rights allow an effect.
func (role Role) AllowsEffect(r *Roles, e *Effect) bool {
	if e == nil {
		return true
	}
	rights, o := role.Objects[e.Object], r.Objects[e.Object]
	switch e.Action {
	case "create":
		return rights.Create
	case "delete":
		return rights.Delete && o.Deletable
	case "edit":
		for _, f := range e.Fields {
			if !rights.CanEdit(o, f) {
				return false
			}
		}
		return true
	}
	return false
}

// AllowsCommand reports whether the role may use a command of the spec.
func (role Role) AllowsCommand(s *Spec, r *Roles, id string) bool {
	c, ok := s.Commands[id]
	if !ok {
		return false
	}
	if c.View != "" && !role.AllowsView(c.View) {
		return false
	}
	if !role.AllowsEffect(r, c.Effect) {
		return false
	}
	return slices.ContainsFunc(role.Commands, func(p string) bool { return matchCommand(p, id) })
}

// CommandTypes splits the spec's API command types into those the role may
// send and those it may not. A type is allowed when any allowed command
// sends it (several commands, such as Flag on tasks and on cases, share one).
func (role Role) CommandTypes(s *Spec, r *Roles) (allowed, denied map[string]bool) {
	allowed, denied = map[string]bool{}, map[string]bool{}
	for id, c := range s.Commands {
		if c.API != "" && role.AllowsCommand(s, r, id) {
			allowed[c.API] = true
		}
	}
	for _, c := range s.Commands {
		if c.API != "" && !allowed[c.API] {
			denied[c.API] = true
		}
	}
	return allowed, denied
}

// AllowsTile reports whether the role's dashboard shows a tile.
func (role Role) AllowsTile(t Tile) bool {
	if role.Tiles != nil {
		return slices.Contains(role.Tiles, t.ID)
	}
	return t.View == "" || role.AllowsView(t.View)
}

// HasPermission reports whether the role grants a right.
func (role Role) HasPermission(p string) bool { return slices.Contains(role.Permissions, p) }

// CanEditField reports whether the role may change one field of a record type.
func (role Role) CanEditField(r *Roles, object, field string) bool {
	o, ok := r.Objects[object]
	return ok && role.Objects[object].CanEdit(o, field)
}

// CanViewField reports whether the role may see one field of a record type.
// Types that are not in the catalog are not limited.
func (role Role) CanViewField(r *Roles, object, field string) bool {
	o, ok := r.Objects[object]
	return !ok || !slices.Contains(o.Fields, field) || role.Objects[object].CanView(o, field)
}

// Redact removes from a record the fields of its object type that the role
// cannot view. Keys that are not fields of the type (such as id) are kept,
// and an "annotations" map keeps only viewable columns. A type that is not
// in the catalog is returned unchanged.
func (role Role) Redact(r *Roles, object string, record map[string]any) map[string]any {
	o, ok := r.Objects[object]
	if !ok {
		return record
	}
	rights := role.Objects[object]
	out := make(map[string]any, len(record))
	for k, v := range record {
		if slices.Contains(o.Fields, k) && !rights.CanView(o, k) {
			continue
		}
		if k == "annotations" {
			if m, ok := v.(map[string]any); ok {
				kept := map[string]any{}
				for col, a := range m {
					if rights.CanView(o, col) {
						kept[col] = a
					}
				}
				v = kept
			}
		}
		out[k] = v
	}
	return out
}

// ForbiddenReads returns the API read paths the role may not use: those that
// only the role's hidden views and tiles read (pane, history, and tile
// sources, and rail badges). A path also read by a view the role can see, or
// by the shell (search, user, status), stays readable. Placeholders such as
// {list.selected.id} match one path segment.
func (role Role) ForbiddenReads(s *Spec) []*regexp.Regexp {
	byView := map[string][]string{}
	hiddenTiles := "\x00tiles" // pseudo-view: tiles the role does not show
	for id, v := range s.Views {
		for _, p := range v.Panes {
			if p.Source != "" {
				byView[id] = append(byView[id], p.Source)
			}
			if p.Filters != nil {
				byView[id] = append(byView[id], p.Filters.OptionsSource)
			}
			if p.History != nil {
				byView[id] = append(byView[id], p.History.Source)
			}
			for _, t := range p.Tiles {
				if t.Source == "" { // a card of buttons reads nothing
					continue
				}
				if role.AllowsTile(t) {
					byView[id] = append(byView[id], t.Source)
				} else {
					byView[hiddenTiles] = append(byView[hiddenTiles], t.Source)
				}
			}
		}
	}
	for _, it := range s.Shell.Rail {
		if it.Badge != nil && it.View != "" {
			byView[it.View] = append(byView[it.View], it.Badge.Source)
		}
	}
	readable := map[string]bool{}
	for id, sources := range byView {
		if role.AllowsView(id) {
			for _, src := range sources {
				readable[sourcePath(src)] = true
			}
		}
	}
	// The shell reads the user's own bookmarks for every Bookmark button, so
	// they stay readable even where the Bookmarks tile is hidden.
	if b := s.Shell.Bookmarks; b != nil {
		readable[sourcePath(b.Source)] = true
	}
	seen := map[string]bool{}
	var out []*regexp.Regexp
	for _, id := range sortedKeys(byView) {
		if role.AllowsView(id) {
			continue
		}
		for _, src := range byView[id] {
			p := sourcePath(src)
			if p == "" || readable[p] || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, sourcePattern(p))
		}
	}
	return out
}

func sourcePath(src string) string {
	p, _, _ := strings.Cut(src, "?")
	return p
}

var rePlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

func sourcePattern(path string) *regexp.Regexp {
	parts := rePlaceholder.Split(path, -1)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile("^" + strings.Join(parts, "[^/]+") + "$")
}

// Names reports whether the role's list of commands names one, by id or by
// pattern, whatever the role's views and record rights are.
func (role Role) Names(id string) bool {
	return slices.ContainsFunc(role.Commands, func(p string) bool { return matchCommand(p, id) })
}

// Expand makes a role's implicit dashboard tiles explicit.
func (r *Roles) Expand(s *Spec, role Role) Role { return r.expand(s, role) }
