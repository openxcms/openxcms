package uigen

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

func exampleSpecAndRoles(t *testing.T) (*Spec, *Roles) {
	t.Helper()
	s, err := Load(exampleSpec)
	if err != nil {
		t.Fatal(err)
	}
	r, err := LoadRoles(exampleRoles)
	if err != nil {
		t.Fatal(err)
	}
	return s, r
}

func TestExampleRolesAreValid(t *testing.T) {
	s, r := exampleSpecAndRoles(t)
	if err := ValidateRoles(s, r); err != nil {
		t.Fatal(err)
	}
	schema, err := jsonschema.Compile("../../schemas/ui-roles.v2.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(exampleRoles)
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(doc); err != nil {
		t.Fatal(err)
	}
}

func TestRolesRejects(t *testing.T) {
	// Each case edits a fresh copy of the example file.
	cases := []struct {
		name, want string
		edit       func(r *Roles)
	}{
		{"wrong app", "spec's app.id", func(r *Roles) { r.App = "public" }},
		{"unknown default", "defaultRole", func(r *Roles) { r.DefaultRole = "nobody" }},
		{"unknown view", `unknown view "jury"`, func(r *Roles) { j := r.Roles["judge"]; j.Views = append(j.Views, "jury"); r.Roles["judge"] = j }},
		{"start view not allowed", "is not one of the role's views", func(r *Roles) { j := r.Roles["judge"]; j.StartView = "queues"; r.Roles["judge"] = j }},
		{"pattern matches nothing", `"jury.*" matches no command`, func(r *Roles) { j := r.Roles["judge"]; j.Commands = append(j.Commands, "jury.*"); r.Roles["judge"] = j }},
		{"bad pattern", "must be a command id", func(r *Roles) {
			j := r.Roles["judge"]
			j.Commands = append(j.Commands, "filing*")
			r.Roles["judge"] = j
		}},
		{"unknown tile", `unknown tile "weather"`, func(r *Roles) { j := r.Roles["judge"]; j.Tiles = []string{"weather"}; r.Roles["judge"] = j }},
		{"no views", "at least one view", func(r *Roles) { j := r.Roles["judge"]; j.Views = nil; r.Roles["judge"] = j }},
		{"bad role id", "snake_case", func(r *Roles) { r.Roles["Chief Judge"] = r.Roles["judge"] }},
		{"unknown object", `"jury" is not in the object catalog`, func(r *Roles) {
			j := r.Roles["judge"]
			j.Objects["jury"] = ObjectRights{View: []string{"*"}}
			r.Roles["judge"] = j
		}},
		{"unknown field", `"ssn" is not a field of party`, func(r *Roles) {
			j := r.Roles["judge"]
			j.Objects["party"] = ObjectRights{View: []string{"ssn"}}
			r.Roles["judge"] = j
		}},
		{"edit of a read-only field", `"caption" is not an editable field`, func(r *Roles) {
			j := r.Roles["judge"]
			j.Objects["court_case"] = ObjectRights{View: []string{"*"}, Edit: []string{"caption"}}
			r.Roles["judge"] = j
		}},
		{"edit without view", `"phone" is edited but not viewed`, func(r *Roles) {
			j := r.Roles["judge"]
			p := j.Objects["party"]
			p.Edit = []string{"phone"}
			j.Objects["party"] = p
			r.Roles["judge"] = j
		}},
		{"delete a party", "Party records are never deleted", func(r *Roles) {
			c := r.Roles["clerk"]
			c.Objects["party"] = ObjectRights{View: []string{"*"}, Delete: true}
			r.Roles["clerk"] = c
		}},
		{"opens a view of invisible records", "opens cases but can view no court_case fields", func(r *Roles) { j := r.Roles["judge"]; delete(j.Objects, "court_case"); r.Roles["judge"] = j }},
		{"editable field not in the catalog", `"unknown" is not one of the fields`, func(r *Roles) {
			o := r.Objects["hearing"]
			o.Editable = append(o.Editable, "unknown")
			r.Objects["hearing"] = o
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, r := exampleSpecAndRoles(t)
			c.edit(r)
			if err := ValidateRoles(s, r); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
		})
	}
	if _, err := ParseRoles([]byte(`{"rolesSpec":2,"app":"clerk","defaultRole":"x","roles":{},"extra":1}`)); err == nil {
		t.Error("an unknown key was accepted")
	}
}

func TestRoleCommandsAndReads(t *testing.T) {
	s, r := exampleSpecAndRoles(t)
	clerk, _ := r.Effective(s, []string{"clerk"})
	judge, _ := r.Effective(s, []string{"judge"})
	if _, held := r.Effective(s, []string{"no_such_role"}); len(held) != 1 || held[0] != r.DefaultRole {
		t.Errorf("unknown role resolved to %v, want the default %q", held, r.DefaultRole)
	}
	for _, id := range []string{"filing.accept", "filing.issue", "go.queues", "payment.record", "hearing.vacate"} {
		if !clerk.AllowsCommand(s, r, id) {
			t.Errorf("clerk cannot use %s", id)
		}
		if judge.AllowsCommand(s, r, id) {
			t.Errorf("judge can use %s", id)
		}
	}
	for _, id := range []string{"hearing.continue", "go.hearings", "note.add", "flag.case"} {
		if !judge.AllowsCommand(s, r, id) {
			t.Errorf("judge cannot use %s", id)
		}
	}
	allowed, denied := judge.CommandTypes(s, r)
	if !allowed["note.flag"] || !allowed["hearing.continue"] || !denied["filing.accept"] || !denied["filing.issue"] || denied["note.flag"] {
		t.Errorf("judge command types: allowed %v denied %v", allowed, denied)
	}
	// The clerk does everything but User Admin, which is the System Admin's.
	admin := func(typ string) bool {
		area, _, _ := strings.Cut(typ, ".")
		return area == "account" || area == "group" || area == "role"
	}
	for id, role := range r.Roles {
		allowed, denied := role.CommandTypes(s, r)
		for typ := range denied {
			if id == "clerk" && !admin(typ) {
				t.Errorf("clerk is denied %s", typ)
			}
		}
		for typ := range allowed {
			if admin(typ) && id != "system_admin" {
				t.Errorf("%s may send %s", id, typ)
			}
		}
	}

	reads := judge.ForbiddenReads(s)
	forbidden := func(path string) bool {
		for _, re := range reads {
			if re.MatchString(path) {
				return true
			}
		}
		return false
	}
	for _, p := range []string{"/api/v1/queues", "/api/v1/queues/intake/tasks", "/api/v1/tasks/t-101", "/api/v1/ledgers", "/api/v1/accounts/a-1"} {
		if !forbidden(p) {
			t.Errorf("judge may read %s", p)
		}
	}
	for _, p := range []string{"/api/v1/calendars", "/api/v1/hearings/h-1", "/api/v1/search", "/api/v1/notices", "/api/v1/me", "/api/v1/queues/intake/tasks/extra"} {
		if forbidden(p) {
			t.Errorf("judge may not read %s", p)
		}
	}
	for _, re := range clerk.ForbiddenReads(s) {
		if !strings.HasPrefix(re.String(), "^/api/v1/admin/") {
			t.Errorf("clerk may not read %s", re)
		}
	}
	// The user's own bookmarks stay readable for the detail toggles, even
	// for a role whose dashboard hides the Bookmarks tile.
	for _, id := range []string{"judge", "hearing_coordinator", "observer"} {
		for _, re := range r.Roles[id].ForbiddenReads(s) {
			if re.MatchString("/api/v1/bookmarks") {
				t.Errorf("%s may not read its bookmarks", id)
			}
		}
	}
}

func TestObjectRights(t *testing.T) {
	s, r := exampleSpecAndRoles(t)
	judge, _ := r.Effective(s, []string{"judge"})
	examiner, _ := r.Effective(s, []string{"examiner"})
	clerk, _ := r.Effective(s, []string{"clerk"})

	// Fields: the judge sees a party's name but not their address or phone.
	if !judge.CanViewField(r, "party", "name") || judge.CanViewField(r, "party", "address") || judge.CanViewField(r, "party", "phone") {
		t.Error("judge party field view rights")
	}
	party := map[string]any{"id": "p-1", "name": "Avery", "address": "1 Example Way", "phone": "555-0100",
		"annotations": map[string]any{"name": "x", "phone": "y"}}
	red := judge.Redact(r, "party", party)
	if red["id"] != "p-1" || red["name"] != "Avery" || red["address"] != nil || red["phone"] != nil {
		t.Errorf("redacted party %v", red)
	}
	if ann := red["annotations"].(map[string]any); ann["phone"] != nil || ann["name"] != "x" {
		t.Errorf("redacted annotations %v", ann)
	}
	if got := clerk.Redact(r, "party", party); len(got) != len(party) {
		t.Errorf("clerk lost fields: %v", got)
	}
	// Edit: the examiner may correct a case's judge but not its type.
	if !examiner.CanEditField(r, "court_case", "judge") || examiner.CanEditField(r, "court_case", "caseType") || judge.CanEditField(r, "court_case", "judge") {
		t.Error("court_case edit rights")
	}
	// Create and delete come from object rights, through command effects.
	vacate := s.Commands["hearing.vacate"].Effect
	if !clerk.AllowsEffect(r, vacate) || judge.AllowsEffect(r, vacate) || examiner.AllowsEffect(r, s.Commands["hearing.set"].Effect) {
		t.Error("hearing create/delete rights")
	}
	if !judge.AllowsEffect(r, s.Commands["hearing.continue"].Effect) {
		t.Error("the judge cannot continue a hearing (edit start and status)")
	}
}

func TestRolesCombineThroughGroups(t *testing.T) {
	s, r := exampleSpecAndRoles(t)
	// A judge who is also in a group with the hearing coordinator role.
	both, held := r.Effective(s, []string{"judge", "hearing_coordinator", "judge", "unknown"})
	if strings.Join(held, ",") != "judge,hearing_coordinator" || both.Label != "Judge + Hearing coordinator" || both.StartView != "hearings" {
		t.Fatalf("combined %v %q %q", held, both.Label, both.StartView)
	}
	for _, id := range []string{"hearing.set", "hearing.vacate", "hearing.continue", "note.add"} {
		if !both.AllowsCommand(s, r, id) {
			t.Errorf("combined role cannot use %s", id)
		}
	}
	if !both.CanEditField(r, "hearing", "courtroom") || both.CanViewField(r, "party", "address") {
		t.Error("combined field rights should be the union of the roles' rights")
	}
	if both.AllowsCommand(s, r, "filing.accept") {
		t.Error("combined role gained a right neither role has")
	}
	// The coordinator has no explicit tiles: every tile without a view (quick
	// actions, flags, bookmarks, changes, annotations) joins the judge's list.
	if strings.Join(both.Tiles, ",") != "actions,messages,flags,bookmarks,changes,annotations" {
		t.Errorf("combined tiles %v", both.Tiles)
	}
}

func TestGenerateEmbedsRoles(t *testing.T) {
	s, r := exampleSpecAndRoles(t)
	out, err := Generate(s, Options{Roles: r})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out["index.html"]), `"defaultRole":"observer"`) {
		t.Error("roles are not in the page's configuration")
	}
	bad := *r
	bad.DefaultRole = "nobody"
	if _, err := Generate(s, Options{Roles: &bad}); err == nil {
		t.Error("invalid roles were accepted")
	}
}

func TestSpecEffectsMustFitTheCatalog(t *testing.T) {
	cases := []struct {
		name, want string
		edit       func(s *Spec)
	}{
		{"unknown object", `object "jury" is not in the roles' object catalog`, func(s *Spec) {
			c := s.Commands["hearing.set"]
			c.Effect = &Effect{Object: "jury", Action: "create"}
			s.Commands["hearing.set"] = c
		}},
		{"deleting a case", "Case records are never deleted", func(s *Spec) {
			c := s.Commands["hearing.vacate"]
			c.Effect = &Effect{Object: "court_case", Action: "delete"}
			s.Commands["hearing.vacate"] = c
		}},
		{"editing a read-only field", `"caseCaption" is not an editable field of hearing`, func(s *Spec) {
			c := s.Commands["hearing.continue"]
			c.Effect = &Effect{Object: "hearing", Action: "edit", Fields: []string{"caseCaption"}}
			s.Commands["hearing.continue"] = c
		}},
		{"pane object not in catalog", `"jury" is not in the roles' object catalog`, func(s *Spec) { v := s.Views["cases"]; v.Panes[2].Object = "jury"; s.Views["cases"] = v }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, r := exampleSpecAndRoles(t)
			c.edit(s)
			if err := ValidateRoles(s, r); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
		})
	}
}

// TestStaffRoles checks the roles of the other kinds of court staff: the
// court investigator, the courtroom clerk, and the fiscal clerk.
func TestStaffRoles(t *testing.T) {
	s, r := exampleSpecAndRoles(t)
	eff := func(id string) Role {
		t.Helper()
		e, held := r.Effective(s, []string{id})
		if len(held) != 1 || held[0] != id {
			t.Fatalf("%s resolved to %v", id, held)
		}
		return e
	}
	investigator, courtroom, fiscal := eff("court_investigator"), eff("courtroom_clerk"), eff("fiscal_clerk")
	for _, tc := range []struct {
		role         Role
		allow, block []string
	}{
		{investigator,
			[]string{"case.open", "go.hearings", "record.annotate", "flag.party", "note.add", "access.breakGlass"},
			[]string{"go.queues", "filing.accept", "docket.addEntry", "payment.record", "hearing.set", "hearing.continue", "order.sign"}},
		{courtroom,
			[]string{"go.hearings", "hearing.continue", "hearing.outcome", "docket.addEntry", "order.enter", "service.record"},
			[]string{"go.queues", "go.payments", "filing.accept", "hearing.set", "hearing.vacate", "payment.record", "order.sign", "case.seal"}},
		{fiscal,
			[]string{"go.payments", "start.payment", "payment.record", "fee.waive", "ledger.reverse", "case.open"},
			[]string{"go.queues", "go.hearings", "filing.accept", "docket.addEntry", "hearing.set", "order.enter"}},
	} {
		for _, id := range tc.allow {
			if !tc.role.AllowsCommand(s, r, id) {
				t.Errorf("%s cannot use %s", tc.role.Label, id)
			}
		}
		for _, id := range tc.block {
			if tc.role.AllowsCommand(s, r, id) {
				t.Errorf("%s can use %s", tc.role.Label, id)
			}
		}
	}
	// The investigator, who visits people, may correct a party's address
	// and phone, and nothing of the case.
	if !investigator.CanEditField(r, "party", "address") || !investigator.CanEditField(r, "party", "phone") ||
		investigator.CanEditField(r, "party", "name") || investigator.CanEditField(r, "court_case", "judge") {
		t.Error("court investigator edit rights")
	}
	// The courtroom clerk edits hearings but cannot create or delete them.
	if !courtroom.CanEditField(r, "hearing", "courtroom") || courtroom.AllowsEffect(r, s.Commands["hearing.set"].Effect) ||
		courtroom.AllowsEffect(r, s.Commands["hearing.vacate"].Effect) {
		t.Error("courtroom clerk hearing rights")
	}
	// Only the fiscal clerk reads the ledgers; neither other role does.
	forbidden := func(role Role, path string) bool {
		for _, re := range role.ForbiddenReads(s) {
			if re.MatchString(path) {
				return true
			}
		}
		return false
	}
	if forbidden(fiscal, "/api/v1/ledgers") || !forbidden(courtroom, "/api/v1/ledgers") || !forbidden(investigator, "/api/v1/ledgers") {
		t.Error("ledger reads")
	}
	if !forbidden(fiscal, "/api/v1/queues") || !forbidden(investigator, "/api/v1/queues") || !forbidden(courtroom, "/api/v1/queues") {
		t.Error("only clerks and examiners read the work queues")
	}
}

// Every mistake a role file can hold is named with its place, all at once.
func TestEveryProblemInARoleFileIsNamed(t *testing.T) {
	s, err := Load(exampleSpec)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(r *Roles)
		want   string
	}{
		{"an old format", func(r *Roles) { r.RolesSpec = 1 }, "rolesSpec: must be 2"},
		{"no roles", func(r *Roles) { r.Roles = nil }, "roles: define at least one role"},
		{"a record type in capitals", func(r *Roles) { r.Objects["Case"] = Object{Label: "x", Fields: []string{"a"}} }, "objects.Case: object types are snake_case"},
		{"a record type named with spaces", func(r *Roles) { r.Objects["x"] = Object{Label: " \u00a0", Fields: []string{"a"}} }, "objects.x.label: is required"},
		{"a record type without fields", func(r *Roles) { r.Objects["x"] = Object{Label: "x"} }, "objects.x.fields: list the record's fields"},
		{"a field listed twice", func(r *Roles) { r.Objects["x"] = Object{Label: "x", Fields: []string{"a", "b", "a"}} }, `"a" must be a unique field name`},
		{"every field as a field", func(r *Roles) { r.Objects["x"] = Object{Label: "x", Fields: []string{"*"}} }, `"*" must be a unique field name`},
		{"a role without a name", func(r *Roles) { c := r.Roles["clerk"]; c.Label = "\t"; r.Roles["clerk"] = c }, "roles.clerk.label: is required"},
		{"a view twice", func(r *Roles) {
			c := r.Roles["clerk"]
			c.Views = append(slices.Clone(c.Views), c.Views[0])
			r.Roles["clerk"] = c
		}, "is listed twice"},
		{"a permission with a dash", func(r *Roles) {
			c := r.Roles["clerk"]
			c.Permissions = []string{"search-addresses"}
			r.Roles["clerk"] = c
		}, `"search-addresses" must be snake_case`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := LoadRoles(exampleRoles)
			if err != nil {
				t.Fatal(err)
			}
			tc.change(r)
			if err := ValidateRoles(s, r); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v, want %q", err, tc.want)
			}
		})
	}
	r, _ := LoadRoles(exampleRoles)
	rec := map[string]any{"a": 1}
	if got := r.Roles["clerk"].Redact(r, "no_such_record", rec); len(got) != 1 {
		t.Errorf("%v", got)
	}
	if r.Roles["clerk"].AllowsCommand(s, r, "no.such.command") {
		t.Error("a command that is not in the spec")
	}
}
