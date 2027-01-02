package uigen

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"

	"openxcms/internal/testenv"
)

const exampleSpec = "../../ui/specs/clerk.ui.yaml"
const examplePreview = "../../ui/preview/clerk.preview.json"
const exampleRoles = "../../ui/roles/clerk.roles.json"

func loadExample(t *testing.T) *Spec {
	t.Helper()
	return loadedExample(t)
}

var loadedExample = testenv.Loaded(func() (*Spec, error) { return Load(exampleSpec) })

func TestExampleSpecsAreValid(t *testing.T) {
	schema, err := jsonschema.Compile("../../schemas/ui-spec.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../../ui/specs/*.ui.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("UI specs: %v, %v", files, err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var document map[string]any
			if err := yaml.Unmarshal(raw, &document); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(document); err != nil {
				t.Error(err)
			}
			spec, err := Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			if err := Validate(spec); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestGenerateExample(t *testing.T) {
	s := loadExample(t)
	preview, err := os.ReadFile(examplePreview)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, Options{Preview: preview})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "theme.css", "natui.css", "natui.js"} {
		if len(out[name]) == 0 {
			t.Errorf("missing %s", name)
		}
	}
	page := string(out["index.html"])
	checks := map[string]int{
		`role="tab"`:                 len(s.Shell.Rail),
		`class="menu-title"`:         len(s.Shell.MenuBar),
		`role="tabpanel"`:            len(s.Views),
		`aria-controls="view-cases"`: 1,
		`role="separator"`:           21, // two in each of the nine three-pane views, one in Messages, Hearing week, and Reports
		`data-attach=`:               1,
		`class="compose-input"`:      4, // cases, deadlines, parties, messages
	}
	for needle, want := range checks {
		if got := strings.Count(page, needle); got != want {
			t.Errorf("count of %s = %d, want %d", needle, got, want)
		}
	}
	if !strings.Contains(page, `"mode":"preview"`) {
		t.Error("preview mode not set in config")
	}
	if !strings.Contains(page, `aria-keyshortcuts="Alt+N"`) {
		t.Error("New filing should carry its shortcut for assistive technology")
	}
}

func TestPreviewCoversEverySourceWithoutPlaceholders(t *testing.T) {
	s := loadExample(t)
	data, err := os.ReadFile(examplePreview)
	if err != nil {
		t.Fatal(err)
	}
	var preview map[string]json.RawMessage
	if err := json.Unmarshal(data, &preview); err != nil {
		t.Fatal(err)
	}
	sources := []string{s.Shell.User.Source, s.Shell.StatusBar.Source}
	for _, v := range s.Views {
		if p := v.Panes[0]; p.Type == "tiles" {
			for _, tile := range p.Tiles {
				if tile.Source != "" { // a tile of buttons reads nothing
					sources = append(sources, tile.Source)
				}
			}
		} else if p.Source != "" { // a nav pane with fixed items reads nothing
			sources = append(sources, p.Source)
			if p.Filters != nil {
				sources = append(sources, p.Filters.OptionsSource)
			}
		}
	}
	for _, src := range sources {
		if _, ok := preview[src]; !ok {
			t.Errorf("preview data has no entry for %s", src)
		}
	}
}

// validSpec returns a small valid spec that tests then break one way at a time.
func validSpec() string {
	return `
uiSpec: 1
app: { id: test, productName: natcms, title: Test, lang: en, timeZone: America/Chicago, currency: USD }
theme: dark
shell:
  menuBar:
    - { id: file, label: File, items: [ { command: app.refresh } ] }
  rail:
    - { id: home, icon: inbox, label: Home, view: home }
commands:
  app.refresh: { label: Refresh, icon: refresh, shortcut: F5, action: refresh }
  item.open: { label: Open, api: item.open, enabledWhen: { pane: list } }
views:
  home:
    label: Home
    commandBar: [app.refresh, item.open]
    panes:
      - id: list
        type: list
        label: Items
        width: 320
        source: /api/v1/items
        row: { primary: "{title}", meta: "{due|date}" }
      - id: reading
        type: detail
        label: Item
        source: "/api/v1/items/{list.selected.id}"
        header: { title: "{title}" }
        sections:
          - type: fields
            title: Details
            fields: [ { label: Due, value: "{due|date}" } ]
`
}

func TestValidSpecPasses(t *testing.T) {
	s, err := Parse([]byte(validSpec()))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(s); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejects(t *testing.T) {
	cases := []struct {
		name, from, to, want string
	}{
		{"unknown command", "items: [ { command: app.refresh } ]", "items: [ { command: app.nothing } ]", `unknown command "app.nothing"`},
		{"unknown icon", "icon: inbox", "icon: envelope", `unknown icon "envelope"`},
		{"unknown formatter", `meta: "{due|date}"`, `meta: "{due|weekday}"`, `unknown formatter "weekday"`},
		{"placeholder names a later pane", "/api/v1/items/{list.selected.id}", "/api/v1/items/{reading.selected.id}", "must name an earlier pane"},
		{"last pane has a width", "label: Item\n", "label: Item\n        width: 300\n", "the last pane fills the remaining space"},
		{"pane too narrow", "width: 320", "width: 100", "must be between 160 and 640"},
		{"browser-reserved shortcut", "shortcut: F5", "shortcut: Ctrl+T", "reserved by browsers"},
		{"rail shortcut", "shortcut: F5", "shortcut: Ctrl+Shift+2", "reserved for the rail"},
		{"section bar on a list", "width: 320", "width: 320\n        sectionBar: true", "only detail panes have a sectionBar"},
		{"each without asking first", "action: refresh }", "api: item.close, each: { pane: list } }", "asks first"},
		{"skip that is no field", "width: 320", "width: 320\n        skip: \"{x}\"", "skip"},
		{"bad time zone", "America/Chicago", "Central", "must be an IANA time zone"},
		{"condition on a detail pane", "enabledWhen: { pane: list }", "enabledWhen: { pane: reading }", "selects no record"},
		{"condition on missing pane", "enabledWhen: { pane: list }", "enabledWhen: { pane: grid }", `no view has a pane "grid"`},
		{"theme", "theme: dark", "theme: sepia", `must be "dark" or "light"`},
		{"command with two kinds", "action: refresh }", "action: refresh, api: app.refresh }", "exactly one of view, action, api, href, or form"},
		{"form link to a bad packet", "action: refresh }", "form: { href: forms/, packet: account } }", "must be a packet code"},
		{"form link to nothing", "action: refresh }", "form: { href: bench/ } }", "needs a packet"},
		{"form link with a bad key", "action: refresh }", "form: { href: forms/, packet: GC-X, values: { Case.Number: x } } }", "shared answer keys"},
		{"form link with a query", "action: refresh }", "form: { href: \"forms/?x=1\", packet: GC-X } }", "must be the forms page"},
		{"form link bound without a pane", "action: refresh }", "form: { href: forms/, packet: GC-X, values: { case.number: \"{n}\" } } }", "needs enabledWhen"},
		{"command href to another host", "action: refresh }", "href: \"//elsewhere.example/\" }", "must be a relative path"},
		{"command href with a scheme", "action: refresh }", "href: \"javascript:alert(1)\" }", "must be a relative path"},
		{"command with view and href", "action: refresh }", "action: refresh, href: forms/ }", "exactly one of view, action, api, href, or form"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := validSpec()
			if !strings.Contains(src, tc.from) {
				t.Fatalf("test setup: %q not in spec", tc.from)
			}
			s, err := Parse([]byte(strings.Replace(src, tc.from, tc.to, 1)))
			if err != nil {
				t.Fatal(err)
			}
			err = Validate(s)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestUnknownKeysAreErrors(t *testing.T) {
	_, err := Parse([]byte(strings.Replace(validSpec(), "theme: dark", "theme: dark\ncolour: blue", 1)))
	if err == nil || !strings.Contains(err.Error(), "colour") {
		t.Fatalf("want unknown-field error, got %v", err)
	}
}

func TestTextIsEscaped(t *testing.T) {
	s, err := Parse([]byte(strings.Replace(validSpec(), "label: Refresh", `label: "<script>alert(1)</script>"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	page := string(out["index.html"])
	if strings.Contains(page, "<script>alert") {
		t.Fatal("label was not escaped in HTML")
	}
	if !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatal("escaped label missing")
	}
}

func TestLocalize(t *testing.T) {
	s, err := Parse([]byte(validSpec()))
	if err != nil {
		t.Fatal(err)
	}
	texts := s.ExtractTexts()
	for _, want := range []string{"File", "Refresh", "Details", "{title}", "Loading…"} {
		if !contains(texts, want) {
			t.Errorf("ExtractTexts is missing %q", want)
		}
	}
	out, err := Generate(s, Options{Catalog: map[string]string{"File": "Archivo", "Refresh": "Actualizar", "Loading…": "Cargando…"}})
	if err != nil {
		t.Fatal(err)
	}
	page := string(out["index.html"])
	for _, want := range []string{">Archivo<", ">Actualizar<", "Cargando…"} {
		if !strings.Contains(page, want) {
			t.Errorf("localized page is missing %s", want)
		}
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// TestTokenContrast enforces WCAG 2.1 AA (4.5:1) for every text token on every background.
func TestTokenContrast(t *testing.T) {
	for name, theme := range Themes {
		if len(theme) != len(DarkTokens) {
			t.Errorf("%s theme has %d tokens, the dark theme %d", name, len(theme), len(DarkTokens))
		}
		for _, fg := range TextTokens {
			for _, bg := range BackgroundTokens {
				if ratio := contrast(theme[fg], theme[bg]); ratio < 4.5 {
					t.Errorf("%s theme: %s on %s: contrast %.2f, need 4.5", name, fg, bg, ratio)
				}
			}
		}
		for fg, bg := range OnFillTokens {
			if r := contrast(theme[fg], theme[bg]); r < 4.5 {
				t.Errorf("%s theme: %s on %s: contrast %.2f, need 4.5", name, fg, bg, r)
			}
		}
		// Focus rings and borders of controls are non-text: 3:1 (WCAG 1.4.11).
		for _, bg := range BackgroundTokens {
			if r := contrast(theme["focus"], theme[bg]); r < 3 {
				t.Errorf("%s theme: focus on %s: contrast %.2f, need 3", name, bg, r)
			}
		}
	}
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(hex string) float64 {
	ch := func(i int) float64 {
		v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(1) + 0.7152*ch(3) + 0.0722*ch(5)
}

func TestUserSwitcherOnlyInDevBuilds(t *testing.T) {
	for _, dev := range []bool{true, false} {
		out, err := Generate(loadExample(t), Options{Dev: dev})
		if err != nil {
			t.Fatal(err)
		}
		page := string(out["index.html"])
		if got := strings.Contains(page, `data-user-switch="true"`); got != dev {
			t.Errorf("dev=%v: user switcher present = %v", dev, got)
		}
		if got := strings.Contains(page, `"dev":true`); got != dev {
			t.Errorf("dev=%v: config dev flag = %v", dev, got)
		}
		if !strings.Contains(page, `class="avatar-img"`) {
			t.Errorf("dev=%v: avatar image element missing", dev)
		}
	}
}

func TestAssetsStayUnderAssets(t *testing.T) {
	for _, name := range []string{"index.html", "natui.js", "../escape.svg", "assets/../index.html"} {
		_, err := Generate(loadExample(t), Options{Assets: map[string][]byte{name: []byte("x")}})
		if err == nil {
			t.Errorf("asset %q was accepted", name)
		}
	}
	assets := map[string][]byte{"assets/avatars/a.svg": []byte("<svg/>")}
	out, err := Generate(loadExample(t), Options{Assets: assets})
	if err != nil || string(out["assets/avatars/a.svg"]) != "<svg/>" {
		t.Fatalf("asset not copied: %v", err)
	}
}

func TestDevSwitchNeedsID(t *testing.T) {
	src := strings.Replace(validSpec(), "  rail:\n", "  user:\n    source: /api/v1/me\n    label: \"{name}\"\n    initials: \"{initials}\"\n    devSwitch: { source: /api/v1/dev/users, session: /api/v1/dev/session }\n  rail:\n", 1)
	s, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(s); err == nil || !strings.Contains(err.Error(), "shell.user.devSwitch.id: is required") {
		t.Fatalf("want missing id error, got %v", err)
	}
}

// TestDevSeedMatchesPreview keeps the development seed users, the preview
// data, and the avatar images in step.
func TestDevSeedMatchesPreview(t *testing.T) {
	// Workspace users are seeded by 0001 (with their roles in 0004), 0008, and 0010.
	var seed, roleSeed []byte
	for _, f := range []string{"0001_users.sql", "0004_roles.sql", "0008_more_users.sql", "0010_system_admin.sql"} {
		b, err := os.ReadFile("../../migrations/dev-seed/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if f != "0004_roles.sql" {
			seed = append(seed, b...)
		}
		roleSeed = append(roleSeed, b...)
	}
	row := regexp.MustCompile(`\('([0-9a-f-]{36})', '[^']*', '[^']*',\s*'([^']*)', '([^']*)', '([^']*)', '[^']*', '([^']*)'\)`)
	rows := row.FindAllStringSubmatch(string(seed), -1)
	if len(rows) != 11 {
		t.Fatalf("seed has %d workspace users, want 11", len(rows))
	}
	// 0011 renames the System Admin that 0010 added.
	rename, err := os.ReadFile("../../migrations/dev-seed/0011_rename_system_admin.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`display_name = '([^']*)'[^;]*avatar_url = '([^']*)'\s*WHERE user_id = '([0-9a-f-]{36})'`).FindStringSubmatch(string(rename))
	if m == nil {
		t.Fatal("0011 renames nobody")
	}
	for _, r := range rows {
		if r[1] == m[3] {
			r[2], r[5] = m[1], m[2]
		}
	}
	roles, err := LoadRoles(exampleRoles)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(examplePreview)
	if err != nil {
		t.Fatal(err)
	}
	var preview struct {
		Users []struct {
			UserID, DisplayName, Initials, RoleTitle, AvatarURL, Role string
			Roles                                                     []string // own and through groups
		} `json:"/api/v1/dev/users"`
	}
	if err := json.Unmarshal(data, &preview); err != nil {
		t.Fatal(err)
	}
	if len(preview.Users) != len(rows) {
		t.Fatalf("preview has %d dev users, seed has %d", len(preview.Users), len(rows))
	}
	for i, r := range rows {
		u := preview.Users[i]
		got := []string{u.UserID, u.DisplayName, u.Initials, u.RoleTitle, u.AvatarURL}
		if strings.Join(got, "|") != strings.Join(r[1:], "|") {
			t.Errorf("user %d: preview %v, seed %v", i, got, r[1:])
		}
		if _, ok := roles.Roles[u.Role]; !ok {
			t.Errorf("%s has role %q, which ui/roles does not define", u.DisplayName, u.Role)
		}
		for _, r := range u.Roles {
			if _, ok := roles.Roles[r]; !ok {
				t.Errorf("%s holds role %q, which ui/roles does not define", u.DisplayName, r)
			}
		}
		if !strings.Contains(string(roleSeed), "('"+u.UserID+"', '"+u.Role+"')") {
			t.Errorf("%s's role %q is missing from the role seed", u.DisplayName, u.Role)
		}
		if _, err := os.Stat("../../ui/" + u.AvatarURL); err != nil {
			t.Errorf("avatar for %s: %v", u.DisplayName, err)
		}
	}
}

func TestLookupAndAttachValidation(t *testing.T) {
	raw, err := os.ReadFile(exampleSpec)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ from, to, want string }{
		{"source: \"/api/v1/search?q={query}\"\n      title", "source: \"/api/v1/search?q={q}\"\n      title", "contain {query} as its only placeholder"},
		{"- { view: cases, pane: list, id: \"{caseId}\" }\n\n  user:", "- { view: cases, pane: grid, id: \"{caseId}\" }\n\n  user:", `view "cases" has no pane "grid"`},
		{"      - { when: { field: kind, equals: party }, view: parties, pane: list, id: \"{id}\" }\n", "      - { view: parties, pane: list, id: \"{id}\" }\n", "only the last target may omit when"},
		{"label: Add a case or party reference", "label: \"\"", "compose.attach.label: is required"},
		{"label: \"{title}\"\n                icon", "label: \"{title|weekday}\"\n                icon", `unknown formatter "weekday"`},
	}
	for i, tc := range cases {
		src := string(raw)
		if !strings.Contains(src, tc.from) {
			t.Fatalf("case %d: setup text not found", i)
		}
		s, err := Parse([]byte(strings.Replace(src, tc.from, tc.to, 1)))
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if err := Validate(s); tc.want == "" && err != nil {
			t.Errorf("case %d: %v", i, err)
		} else if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("case %d: want error containing %q, got %v", i, tc.want, err)
		}
	}
}

func TestComposeNeedsAPICommand(t *testing.T) {
	raw, err := os.ReadFile(exampleSpec)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse([]byte(strings.Replace(string(raw), "command: message.send\n", "command: app.refresh\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(s); err == nil || !strings.Contains(err.Error(), "must be an api command") {
		t.Fatalf("want api-command error, got %v", err)
	}
}

func TestAPIBase(t *testing.T) {
	for _, bad := range []string{"natcms", "/workspace/", "/a b"} {
		if _, err := Generate(loadExample(t), Options{APIBase: bad}); err == nil {
			t.Errorf("api base %q accepted", bad)
		}
	}
	out, err := Generate(loadExample(t), Options{APIBase: "/workspace"})
	if err != nil || !strings.Contains(string(out["index.html"]), `"apiBase":"/workspace"`) {
		t.Fatalf("api base not in config: %v", err)
	}
}

func TestDialogValidation(t *testing.T) {
	raw, err := os.ReadFile(exampleSpec)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ from, to, want string }{
		{"          type: recipients\n", "          type: dropdown\n", "must be text, textarea, recipients, date, choice, checks, or hidden"},
		{"            - { value: held, label: Held }\n", "", ""},
		{"          optionsFrom: { pane: reading, rows: openDeadlines,", "          optionsFrom: { pane: reading, rows: \"\",", "needs pane, rows, value, label, and empty"},
		{"        - name: date\n          type: date\n", "        - name: date\n          type: date\n          options: [{ value: a, label: A }]\n", "are only for choice fields"},
		{"        - name: recipients\n", "        - name: text\n", `must be a unique lowerCamel name, got "text"`},
		{"    input: { table: task }\n    dialog: &flagDialog", "    input: { table: task, text: x }\n    dialog: &flagDialog", `"text" is also a fixed input`},
		{"      title: Flag for attention\n", "      title: \"\"\n", "needs a title and a submit label"},
		{"    api: note.flag\n    enabledWhen: { pane: list }\n    input: { table: task }", "    action: refresh\n    enabledWhen: { pane: list }\n    input: { table: task }", "is only for api commands"},
	}
	for i, tc := range cases {
		src := string(raw)
		if !strings.Contains(src, tc.from) {
			t.Fatalf("case %d: setup text not found", i)
		}
		s, err := Parse([]byte(strings.Replace(src, tc.from, tc.to, 1)))
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if err := Validate(s); tc.want == "" && err != nil {
			t.Errorf("case %d: %v", i, err)
		} else if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("case %d: want error containing %q, got %v", i, tc.want, err)
		}
	}
}

func TestDialogTextIsTranslated(t *testing.T) {
	s := loadExample(t)
	texts := s.ExtractTexts()
	for _, want := range []string{"Flag for attention", "Message", "Flag to (optional)", "Leave empty to flag to all users.", "Search users and groups"} {
		if !contains(texts, want) {
			t.Errorf("ExtractTexts is missing %q", want)
		}
	}
	out, err := Generate(s, Options{Catalog: map[string]string{"Flag for attention": "Marcar para atención"}})
	if err != nil || !strings.Contains(string(out["index.html"]), "Marcar para atención") {
		t.Fatalf("dialog title not translated: %v", err)
	}
}

func TestHistoryAnnotationsAndTilesValidation(t *testing.T) {
	raw, err := os.ReadFile(exampleSpec)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ from, to, want string }{
		// History and Annotate need a detail pane that supports them.
		{"  payments:\n    label: Payments\n", "  payments:\n    label: Payments\n    commandBar: [record.history]\n", "uses record.history, but no pane has history"},
		{"  week:\n    label: Hearing week\n", "  week:\n    label: Hearing week\n    commandBar: [record.annotate]\n", "uses record.annotate, but no pane has annotations"},
		// Bookmark needs a detail pane with a bookmark.
		{"  messages:\n    label: Messages\n", "  messages:\n    label: Messages\n    commandBar: [record.bookmark]\n", "uses record.bookmark, but no pane has a bookmark"},
		// A detail's field or column may open a related record.
		{`- { label: Document, value: "{title}", href: "{document}" }`, `- { label: Document, value: "{title}", href: "{document}", open: [{ view: cases, pane: list, id: "{id}" }] }`, "a column has href or open, not both"},
		{`- { label: Courtroom, value: "{courtroom}" }`, `- { label: Courtroom, value: "{courtroom}", open: [{ view: courts, pane: list, id: "{id}" }] }`, `unknown view "courts"`},
		{`- { label: Name, value: "{name}", open: [{ view: parties, pane: list, id: "{partyId}" }] }`, `- { label: Name, value: "{name}", open: [{ view: parties, pane: list, id: "{partyId}" }, { view: cases, pane: list, id: "{id}" }] }`, "only the last target may omit when"},
		// A dashboard tile of buttons: commands that need no selection, and no list.
		{"commands: [filing.new, case.open, start.review, start.calendar, start.payment]", "commands: [filing.new, docket.addEntry]", `a dashboard button needs no selected record: "docket.addEntry"`},
		{"commands: [filing.new, case.open, start.review, start.calendar, start.payment]", "commands: [filing.new, nothing.here]", `unknown command "nothing.here"`},
		{"commands: [filing.new, case.open, start.review, start.calendar, start.payment]", "commands: [filing.new]\n            source: /api/v1/queues", "a tile has commands, or a source and item, not both"},
		// A view's search has a placeholder, a lookup with {query}, and where to open a result.
		{"      placeholder: Search cases\n", "      placeholder: Search cases\n      command: app.search\n", "a view's search has a lookup and open, not a command"},
		{`source: "/api/v1/search?kind=case&q={query}"`, `source: "/api/v1/search?kind=case"`, "contain {query} as its only placeholder"},
		{"      open: [{ view: cases, pane: list, id: \"{id}\" }]", "      open: [{ view: cases, pane: docket, id: \"{id}\" }]", "docket"},
		// Tiles panes take their data per tile.
		{"        type: tiles\n        label: Dashboard\n", "        type: tiles\n        label: Dashboard\n        source: /api/v1/queues\n", "a tiles pane has no source"},
		{"          - id: messages\n            title: Latest messages", "          - id: queues\n            title: Latest messages", `unique lowerCamel identifier, got "queues"`},
		{"            view: messages\n            source: /api/v1/dashboard/messages", "            view: inbox\n            source: /api/v1/dashboard/messages", `unknown view "inbox"`},
		// Annotate is an api command without its own dialog.
		{"    annotate: true\n", "    annotate: true\n    confirm: Sure?\n", "needs an api command without dialog or confirm"},
		{"enabledWhen: { pane: list, permission: annotate }", "enabledWhen: { pane: list, permission: Annotate! }", "must be a lowerCamel name"},
		// Effects and pane objects.
		{"effect: { object: hearing, action: create }", "effect: { object: hearing, action: destroy }", "must be create, delete, or edit"},
		{"effect: { object: hearing, action: delete }", "effect: { object: hearing, action: delete, fields: [start] }", "only edit effects list fields"},
		{"action: edit, fields: [start, statusLabel] }", "action: edit }", "an edit effect lists the fields it changes"},
		{"        object: court_case\n        empty: Select a case", "        object: Court Case\n        empty: Select a case", "is an object type such as court_case"},
		{"        object: court_case\n        empty: Select a case", "        object: party\n        empty: Select a case", `must match the pane's object "party"`},
	}
	for i, tc := range cases {
		src := string(raw)
		if !strings.Contains(src, tc.from) {
			t.Fatalf("case %d: setup text not found", i)
		}
		s, err := Parse([]byte(strings.Replace(src, tc.from, tc.to, 1)))
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if err := Validate(s); tc.want == "" && err != nil {
			t.Errorf("case %d: %v", i, err)
		} else if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("case %d: want error containing %q, got %v", i, tc.want, err)
		}
	}
}

func TestDashboardIsTheDefaultView(t *testing.T) {
	out, err := Generate(loadExample(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	page := string(out["index.html"])
	if !strings.Contains(page, `"viewOrder":["dashboard",`) {
		t.Fatal("the dashboard should be the first view")
	}
	if !strings.Contains(page, `data-rail-id="dashboard"`) || !strings.Contains(page, `class="pane pane-tiles fill"`) {
		t.Fatal("dashboard rail item or tiles pane missing")
	}
}

func TestLogo(t *testing.T) {
	s := loadExample(t)
	out, err := Generate(s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if page := string(out["index.html"]); !strings.Contains(page, `class="product-logo"`) || !strings.Contains(page, `class="logo-outline"`) || strings.Contains(page, `class="logo-img"`) {
		t.Error("the clerk workspace should draw the product mark inline")
	}

	// With app.logo the image is drawn and copied.
	s.App.Logo = "assets/custom.svg"
	assets := map[string][]byte{s.App.Logo: []byte("<svg/>")}
	out, err = Generate(s, Options{Assets: assets})
	if err != nil {
		t.Fatal(err)
	}
	page := string(out["index.html"])
	if !strings.Contains(page, `<image class="logo-img" href="assets/custom.svg"`) || strings.Contains(page, `class="product-logo"`) {
		t.Error("app.logo image not drawn in place of the built-in mark")
	}
	if string(out[s.App.Logo]) != "<svg/>" {
		t.Error("logo not copied to the output")
	}

	// A logo that is not among the assets fails generation.
	if _, err := Generate(s, Options{}); err == nil || !strings.Contains(err.Error(), "app.logo") {
		t.Errorf("missing logo asset: got %v", err)
	}

	// A logo outside assets/ is rejected.
	for _, bad := range []string{"logo.png", "assets/../index.html", "https://example.com/logo.png", `assets/a"b.png`} {
		s := loadExample(t)
		s.App.Logo = bad
		if err := Validate(s); err == nil || !strings.Contains(err.Error(), "app.logo") {
			t.Errorf("logo %q: got %v", bad, err)
		}
	}
}

func TestBookmarkValidation(t *testing.T) {
	raw, err := os.ReadFile(exampleSpec)
	if err != nil {
		t.Fatal(err)
	}
	const caseMark = `        bookmark: { table: court_case, id: "{list.selected.id}" }`
	cases := []struct{ from, to, want string }{
		// The toggle names an earlier pane's selection and the pane's table.
		{caseMark, `        bookmark: { table: court_case, id: "{reading.selected.id}" }`, "must name an earlier pane's selection"},
		{caseMark, `        bookmark: { table: court_case, id: "c-31" }`, "must name an earlier pane's selection"},
		{caseMark, `        bookmark: { table: party, id: "{list.selected.id}" }`, `bookmark.table: must match the pane's object "court_case"`},
		{caseMark, `        bookmark: { table: Case, id: "{list.selected.id}" }`, "must be a table name"},
		// Only detail panes have a toggle, and it needs shell.bookmarks.
		{"        width: 380\n        source: \"/api/v1/case-lists/{filters.selected.id}/cases\"\n", "        width: 380\n        bookmark: { table: court_case, id: \"{filters.selected.id}\" }\n        source: \"/api/v1/case-lists/{filters.selected.id}/cases\"\n", "only detail panes have a bookmark"},
		{"  bookmarks:\n    source: /api/v1/bookmarks\n    command: record.bookmark\n", "", "needs shell.bookmarks"},
		{"    command: record.bookmark\n", "    command: go.cases\n", `must be an api command, got "go.cases"`},
		// A tile groups by a field.
		{"            groupBy: group", "            groupBy: \"{group}\"", "must be a field path"},
	}
	for i, tc := range cases {
		src := string(raw)
		if !strings.Contains(src, tc.from) {
			t.Fatalf("case %d: setup text not found", i)
		}
		s, err := Parse([]byte(strings.Replace(src, tc.from, tc.to, 1)))
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if err := Validate(s); tc.want == "" && err != nil {
			t.Errorf("case %d: %v", i, err)
		} else if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("case %d: want error containing %q, got %v", i, tc.want, err)
		}
	}
}

// Each record view has its own search box where the command bar was, and no
// view has a command bar except Cases, whose New filing sits beside the box,
// and User Admin's three, with New user, New group and New role;
// a translated catalog translates the box.
func TestViewSearchReplacesCommandBar(t *testing.T) {
	s := loadExample(t)
	out, err := Generate(s, Options{Catalog: map[string]string{"Search cases": "Buscar casos"}})
	if err != nil {
		t.Fatal(err)
	}
	page := string(out["index.html"])
	for view, kind := range map[string]string{"queues": "task", "cases": "case", "parties": "party", "hearings": "hearing", "payments": "account"} {
		if !strings.Contains(page, `id="search-`+view+`"`) {
			t.Errorf("%s has no search box", view)
		}
		if src := s.Views[view].Search.Lookup.Source; !strings.Contains(src, "kind="+kind+"&") {
			t.Errorf("%s searches %q, want kind=%s", view, src, kind)
		}
	}
	if n := strings.Count(page, "commandbar-svg"); n != 6 {
		t.Errorf("%d command bars, want Cases', Hearings', Deadlines', and User Admin's", n)
	}
	for id, v := range s.Views {
		if want := map[string]string{"cases": "filing.new", "hearings": "hearing.outcomeAll,hearing.continueAll", "deadlines": "deadline.remindAll", "users": "user.create", "userGroups": "group.create", "userRoles": "role.create"}[id]; strings.Join(v.CommandBar, ",") != want {
			t.Errorf("%s command bar %v", id, v.CommandBar)
		}
	}
	if !strings.Contains(page, `placeholder="Buscar casos" aria-label="Buscar casos"`) {
		t.Error("the Cases search box is not translated")
	}
}

func TestCaseFilterControls(t *testing.T) {
	s := loadExample(t)
	raw, err := os.ReadFile("../../ui/i18n/es.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog map[string]string
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	out, err := Generate(s, Options{Catalog: catalog})
	if err != nil {
		t.Fatal(err)
	}
	page := string(out["index.html"])
	for _, control := range []string{
		`class="list-filters" aria-label="Filtro"`, `<span>Presentado desde</span><input type="date" name="filedFrom">`,
		`<span>Condado</span><select name="county">`, `<button type="reset" hidden>Quitar filtros</button>`,
	} {
		if !strings.Contains(page, control) {
			t.Errorf("missing filter control %s", control)
		}
	}
	f := s.Views["cases"].Panes[0].Filters
	f.Fields[1].Name = f.Fields[0].Name
	if err := Validate(s); err == nil || !strings.Contains(err.Error(), "unique lowerCamel") {
		t.Errorf("expected a duplicate filter parameter error, got %v", err)
	}
}
