package uigen

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

var (
	reSnake     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	reHref      = regexp.MustCompile(`^([a-z0-9][^"'<>\s:]*|/([^/"'<>\s][^"'<>\s]*)?|https://[^"'<>\s]+)$`)
	reID        = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)
	reCommandID = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*(\.[a-z][a-zA-Z0-9]*)+$`)
	rePath      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)
	reBinding   = regexp.MustCompile(`\{([^{}]*)\}`)
	reHex       = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	reCurrency  = regexp.MustCompile(`^[A-Z]{3}$`)
	reShortcut  = regexp.MustCompile(`^(Ctrl\+)?(Alt\+)?(Shift\+)?([A-Z0-9?/]|F[0-9]{1,2}|Enter|Delete|Escape)$`)
	reRailKey   = regexp.MustCompile(`^Ctrl\+Shift\+[1-9]$`)
)

// browserReserved shortcuts cannot be intercepted by a web page in common browsers.
var browserReserved = map[string]bool{
	"Ctrl+N": true, "Ctrl+T": true, "Ctrl+W": true, "Ctrl+Shift+N": true, "Ctrl+Shift+T": true, "Ctrl+Shift+W": true,
	"Ctrl+1": true, "Ctrl+2": true, "Ctrl+3": true, "Ctrl+4": true, "Ctrl+5": true, "Ctrl+6": true, "Ctrl+7": true, "Ctrl+8": true, "Ctrl+9": true,
}

// Formatters available in bindings: {field|formatter}.
var Formatters = map[string]bool{"date": true, "datetime": true, "time": true, "money": true, "number": true, "percent": true, "month": true}

// Actions are the built-in commands handled by the runtime, not the API.
var Actions = map[string]bool{
	"focusSearch": true, "refresh": true, "print": true, "signOut": true,
	"settings": true, "shortcuts": true, "about": true,
	"toggleTheme": true, // switches between the light and dark themes, remembered by the browser
	"history":     true, // opens the current view's record history
	"nextItem":    true, // opens the next record of the current view's list
	"goToSection": true, // moves to the section bar of the record shown
	"openWindow":  true, // opens the record shown in a window of its own
}

// Tones are the semantic colors a badge, flag, or status item may use.
var Tones = map[string]bool{"neutral": true, "accent": true, "success": true, "warning": true, "danger": true}

// Errors lists every problem found in a spec.
type Errors []string

func (e Errors) Error() string { return strings.Join(e, "\n") }

type checker struct {
	s    *Spec
	errs Errors
}

func (c *checker) fail(path, format string, args ...any) {
	c.errs = append(c.errs, path+": "+fmt.Sprintf(format, args...))
}

// Validate checks structure and every cross-reference in the spec.
// It returns nil or an Errors value listing all problems, sorted.
func Validate(s *Spec) error {
	c := &checker{s: s}
	c.app()
	c.tokens()
	c.shell()
	c.bookmarks()
	c.commands()
	c.views()
	c.reachability()
	if len(c.errs) == 0 {
		return nil
	}
	sort.Strings(c.errs)
	return c.errs
}

func (c *checker) app() {
	s := c.s
	if s.UISpec != 1 {
		c.fail("uiSpec", "must be 1, got %d", s.UISpec)
	}
	if Themes[s.Theme] == nil {
		c.fail("theme", "must be \"dark\" or \"light\" (the theme users see first), got %q", s.Theme)
	}
	a := s.App
	if !reID.MatchString(a.ID) {
		c.fail("app.id", "must be a lowerCamel identifier, got %q", a.ID)
	}
	for k, v := range map[string]string{"productName": a.ProductName, "title": a.Title, "lang": a.Lang} {
		if strings.TrimSpace(v) == "" {
			c.fail("app."+k, "is required")
		}
	}
	if _, err := time.LoadLocation(a.TimeZone); err != nil || a.TimeZone == "" || a.TimeZone == "Local" {
		c.fail("app.timeZone", "must be an IANA time zone such as America/Chicago, got %q", a.TimeZone)
	}
	if a.HomeHref != "" && !strings.HasPrefix(a.HomeHref, "/") && !strings.HasPrefix(a.HomeHref, "https://") {
		c.fail("app.homeHref", "must be a site path such as / or an https:// address, got %q", a.HomeHref)
	}
	if a.Logo != "" && (!strings.HasPrefix(a.Logo, "assets/") || strings.Contains(a.Logo, "..") || strings.ContainsAny(a.Logo, "\"'<>?# ")) {
		c.fail("app.logo", "must be a file under assets/ such as assets/logo.png, got %q", a.Logo)
	}
	if !reCurrency.MatchString(a.Currency) {
		c.fail("app.currency", "must be an ISO 4217 code such as USD, got %q", a.Currency)
	}
}

func (c *checker) tokens() {
	for k, v := range c.s.Tokens {
		if _, ok := DarkTokens[k]; !ok {
			c.fail("tokens."+k, "is not a theme token (see docs/ui-specification.md)")
		}
		if !reHex.MatchString(v) {
			c.fail("tokens."+k, "must be a #rrggbb color, got %q", v)
		}
	}
}

func (c *checker) icon(path, name string) {
	if _, ok := Icons[name]; !ok {
		c.fail(path, "unknown icon %q", name)
	}
}

func (c *checker) command(path, id string) {
	if _, ok := c.s.Commands[id]; !ok {
		c.fail(path, "unknown command %q", id)
	}
}

func (c *checker) tone(path, tone string) {
	if tone != "" && !Tones[tone] {
		c.fail(path, "unknown tone %q", tone)
	}
}

func (c *checker) fieldPath(path, p string) {
	if !rePath.MatchString(p) {
		c.fail(path, "must be a field path such as status or fee.amount, got %q", p)
	}
}

// binding checks a text template such as "{caseNumber} · {due|date}".
func (c *checker) binding(path, text string) {
	if strings.Count(text, "{") != strings.Count(text, "}") {
		c.fail(path, "unbalanced braces in %q", text)
		return
	}
	for _, m := range reBinding.FindAllStringSubmatch(text, -1) {
		field, format, hasFormat := strings.Cut(m[1], "|")
		if !rePath.MatchString(field) {
			c.fail(path, "bad field path %q in %q", field, text)
		}
		if hasFormat && !Formatters[format] {
			c.fail(path, "unknown formatter %q in %q", format, text)
		}
	}
}

// apiPath checks a source URL. Placeholders must name an earlier pane's selection.
func (c *checker) apiPath(path, src string, earlier map[string]bool) {
	if !strings.HasPrefix(src, "/api/") {
		c.fail(path, "must start with /api/, got %q", src)
	}
	for _, m := range reBinding.FindAllStringSubmatch(src, -1) {
		parts := strings.Split(m[1], ".")
		if len(parts) < 3 || parts[1] != "selected" || !rePath.MatchString(m[1]) {
			c.fail(path, "placeholder {%s} must look like {pane.selected.field}", m[1])
			continue
		}
		if !earlier[parts[0]] {
			c.fail(path, "placeholder {%s} must name an earlier pane in this view", m[1])
		}
	}
}

// dialog checks a command's form: unique field names that do not collide with
// fixed input, known field types, and a lookup for each recipients field.
func (c *checker) dialog(path string, d *Dialog, cmd Command) {
	if cmd.API == "" {
		c.fail(path, "is only for api commands")
	}
	if cmd.Confirm != "" {
		c.fail(path, "use either confirm or dialog, not both")
	}
	if d.Title == "" || d.Submit == "" {
		c.fail(path, "needs a title and a submit label")
	}
	if len(d.Fields) == 0 {
		c.fail(path+".fields", "needs at least one field")
	}
	seen := map[string]bool{}
	for i, f := range d.Fields {
		fp := fmt.Sprintf("%s.fields[%d]", path, i)
		if !reID.MatchString(f.Name) || seen[f.Name] {
			c.fail(fp+".name", "must be a unique lowerCamel name, got %q", f.Name)
		}
		seen[f.Name] = true
		if _, fixed := cmd.Input[f.Name]; fixed {
			c.fail(fp+".name", "%q is also a fixed input", f.Name)
		}
		if f.Label == "" {
			c.fail(fp+".label", "is required (it is the field's accessible name)")
		}
		if f.Type != "recipients" && f.Lookup != nil {
			c.fail(fp+".lookup", "is only for recipients fields")
		}
		if f.Type != "choice" && f.Options != nil || f.Type != "choice" && f.Type != "checks" && f.OptionsFrom != nil {
			c.fail(fp+".options", "are only for choice fields")
		}
		if v := f.ValueFrom; v != nil {
			if !slices.Contains([]string{"text", "textarea", "hidden"}, f.Type) {
				c.fail(fp+".valueFrom", "is only for text, textarea, and hidden fields")
			}
			if (v.Pane == "") == (v.Source == "") || v.Field == "" {
				c.fail(fp+".valueFrom", "needs field, and either pane or source")
			}
			if v.Source != "" {
				c.apiPath(fp+".valueFrom.source", v.Source, nil)
			}
		}
		if o := f.OptionsFrom; o != nil {
			if (o.Pane == "") == (o.Source == "") || o.Rows == "" || o.Value == "" || o.Label == "" || o.Empty == "" {
				c.fail(fp+".optionsFrom", "needs pane, rows, value, label, and empty")
			}
			if o.Source != "" {
				c.apiPath(fp+".optionsFrom.source", o.Source, nil)
			}
			if o.Group != "" && f.Type != "checks" {
				c.fail(fp+".optionsFrom.group", "is only for checks fields")
			}
		}
		switch f.Type {
		case "textarea", "text", "date":
		case "choice":
			if (len(f.Options) > 0) == (f.OptionsFrom != nil) {
				c.fail(fp, "a choice field needs either options or optionsFrom")
			}
			for j, o := range f.Options {
				if o.Value == "" || o.Label == "" {
					c.fail(fmt.Sprintf("%s.options[%d]", fp, j), "needs a value and a label")
				}
			}
		case "checks":
			if f.OptionsFrom == nil {
				c.fail(fp+".optionsFrom", "is required for a checks field")
			}
		case "hidden":
			if f.ValueFrom == nil {
				c.fail(fp+".valueFrom", "is required for a hidden field")
			}
		case "recipients":
			if f.Lookup == nil {
				c.fail(fp+".lookup", "is required for a recipients field")
			} else {
				c.lookup(fp+".lookup", f.Lookup)
			}
		default:
			c.fail(fp+".type", "must be text, textarea, recipients, date, choice, checks, or hidden, got %q", f.Type)
		}
	}
}

var (
	rePacketCode = regexp.MustCompile(`^[A-Z][A-Z0-9-]{0,63}$`)
	reSharedKey  = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
)

// formLink checks a command that opens a court packet: the forms page, a
// packet code, and answers bound to the selected item.
func (c *checker) formLink(path string, cmd Command) {
	f := cmd.Form
	if !reHref.MatchString(f.Href) || strings.ContainsAny(f.Href, "#?") {
		c.fail(path+".href", "must be the forms page as a relative path, a site path, or an https:// address, got %q", f.Href)
	}
	if f.Packet == "" && len(f.Values) == 0 {
		c.fail(path, "needs a packet, or the values the page opens with")
	}
	if f.Packet != "" && !rePacketCode.MatchString(f.Packet) {
		c.fail(path+".packet", "must be a packet code such as GC-ACCOUNT-PACKET, got %q", f.Packet)
	}
	for k, v := range f.Values {
		if !reSharedKey.MatchString(k) {
			c.fail(path+".values", "keys are shared answer keys such as case.number, got %q", k)
		}
		if strings.Contains(v, "{") && cmd.EnabledWhen == nil {
			c.fail(path+".values", "a value bound to a record needs enabledWhen to name the pane it comes from")
		}
	}
}

// lookup checks an instant search. Its source has exactly one placeholder, {query}.
func (c *checker) lookup(path string, l *Lookup) {
	if !strings.HasPrefix(l.Source, "/api/") || strings.Count(l.Source, "{") != 1 || !strings.Contains(l.Source, "{query}") {
		c.fail(path+".source", "must start with /api/ and contain {query} as its only placeholder, got %q", l.Source)
	}
	if l.Title == "" {
		c.fail(path+".title", "is required")
	}
	for k, v := range map[string]string{"title": l.Title, "subtitle": l.Subtitle, "kind": l.Kind, "icon": l.Icon} {
		c.binding(path+"."+k, v)
	}
}

// opens checks a list of open targets. Every target but the last needs a when.
func (c *checker) opens(path string, list []Open) {
	for i := range list {
		p := fmt.Sprintf("%s[%d]", path, i)
		c.open(p, &list[i])
		if w := list[i].When; w != nil {
			c.fieldPath(p+".when.field", w.Field)
		} else if i < len(list)-1 {
			c.fail(p+".when", "only the last target may omit when")
		}
	}
}

// open checks that a view and pane exist and that the pane is not the first,
// since selecting in the first pane needs no target.
func (c *checker) open(path string, o *Open) {
	v, ok := c.s.Views[o.View]
	if !ok {
		c.fail(path+".view", "unknown view %q", o.View)
		return
	}
	found := false
	for _, p := range v.Panes {
		found = found || p.ID == o.Pane
	}
	if !found {
		c.fail(path+".pane", "view %q has no pane %q", o.View, o.Pane)
	}
	if o.ID == "" {
		c.fail(path+".id", "is required")
	}
	c.binding(path+".id", o.ID)
}

func (c *checker) shell() {
	sh := c.s.Shell
	if len(sh.MenuBar) == 0 {
		c.fail("shell.menuBar", "needs at least one menu")
	}
	menuIDs := map[string]bool{}
	for i, m := range sh.MenuBar {
		p := fmt.Sprintf("shell.menuBar[%d]", i)
		if !reID.MatchString(m.ID) {
			c.fail(p+".id", "must be a lowerCamel identifier, got %q", m.ID)
		}
		if menuIDs[m.ID] {
			c.fail(p+".id", "duplicate menu id %q", m.ID)
		}
		menuIDs[m.ID] = true
		if m.Label == "" {
			c.fail(p+".label", "is required")
		}
		if len(m.Items) == 0 {
			c.fail(p+".items", "needs at least one item")
		}
		for j, it := range m.Items {
			ip := fmt.Sprintf("%s.items[%d]", p, j)
			switch {
			case it.Separator && it.Command != "":
				c.fail(ip, "is either a command or a separator, not both")
			case it.Separator:
			case it.Command == "":
				c.fail(ip, "needs a command or separator: true")
			default:
				c.command(ip+".command", it.Command)
			}
		}
	}
	if sr := sh.Search; sr != nil {
		if sr.Command == "" && sr.Lookup == nil {
			c.fail("shell.search", "needs a command, a lookup, or both")
		}
		if sr.Command != "" {
			c.command("shell.search.command", sr.Command)
		}
		if sr.Lookup != nil {
			c.lookup("shell.search.lookup", sr.Lookup)
			if len(sr.Open) == 0 {
				c.fail("shell.search.open", "is required with a lookup")
			}
		}
		c.opens("shell.search.open", sr.Open)
	}
	if u := sh.User; u != nil {
		c.apiPath("shell.user.source", u.Source, nil)
		c.binding("shell.user.label", u.Label)
		c.binding("shell.user.initials", u.Initials)
		c.binding("shell.user.avatar", u.Avatar)
		if d := u.DevSwitch; d != nil {
			c.apiPath("shell.user.devSwitch.source", d.Source, nil)
			c.apiPath("shell.user.devSwitch.session", d.Session, nil)
			if d.ID == "" {
				c.fail("shell.user.devSwitch.id", "is required")
			}
			c.binding("shell.user.devSwitch.id", d.ID)
			c.binding("shell.user.devSwitch.detail", d.Detail)
		}
	}
	if len(sh.Rail) == 0 {
		c.fail("shell.rail", "needs at least one item")
	}
	railIDs := map[string]bool{}
	for name, items := range map[string][]RailItem{"rail": sh.Rail, "railBottom": sh.RailBottom} {
		for i, r := range items {
			p := fmt.Sprintf("shell.%s[%d]", name, i)
			if !reID.MatchString(r.ID) {
				c.fail(p+".id", "must be a lowerCamel identifier, got %q", r.ID)
			}
			if railIDs[r.ID] {
				c.fail(p+".id", "duplicate rail id %q", r.ID)
			}
			railIDs[r.ID] = true
			c.icon(p+".icon", r.Icon)
			if b := r.Badge; b != nil {
				c.apiPath(p+".badge.source", b.Source, nil)
				c.binding(p+".badge.value", b.Value)
			}
			if r.Label == "" {
				c.fail(p+".label", "is required (it is the accessible name and tooltip)")
			}
			switch {
			case (r.View == "") == (r.Command == ""):
				c.fail(p, "needs exactly one of view or command")
			case r.View != "":
				if _, ok := c.s.Views[r.View]; !ok {
					c.fail(p+".view", "unknown view %q", r.View)
				}
			default:
				c.command(p+".command", r.Command)
			}
		}
	}
	if sb := sh.StatusBar; sb != nil {
		if sb.Source != "" {
			c.apiPath("shell.statusBar.source", sb.Source, nil)
		}
		for side, items := range map[string][]StatusItem{"left": sb.Left, "right": sb.Right} {
			for i, it := range items {
				p := fmt.Sprintf("shell.statusBar.%s[%d]", side, i)
				c.binding(p+".text", it.Text)
				c.tone(p+".tone", it.Tone)
				if it.Icon != "" {
					c.icon(p+".icon", it.Icon)
				}
			}
		}
	}
}

func (c *checker) commands() {
	shortcuts := map[string]string{}
	paneIDs := map[string]bool{}
	for _, v := range c.s.Views {
		for _, p := range v.Panes {
			paneIDs[p.ID] = true
		}
	}
	for _, id := range sortedKeys(c.s.Commands) {
		cmd := c.s.Commands[id]
		p := "commands." + id
		if !reCommandID.MatchString(id) {
			c.fail(p, "command ids are dotted lowerCamel names such as filing.accept")
		}
		if cmd.Label == "" {
			c.fail(p+".label", "is required")
		}
		if cmd.Icon != "" {
			c.icon(p+".icon", cmd.Icon)
		}
		set := 0
		for _, v := range []string{cmd.View, cmd.Action, cmd.API, cmd.Href} {
			if v != "" {
				set++
			}
		}
		if cmd.Form != nil {
			set++
			c.formLink(p+".form", cmd)
		}
		if set != 1 {
			c.fail(p, "needs exactly one of view, action, api, href, or form")
		}
		if e := cmd.Effect; e != nil {
			if cmd.API == "" {
				c.fail(p+".effect", "only api commands have an effect")
			}
			if !reSnake.MatchString(e.Object) {
				c.fail(p+".effect.object", "must be an object type such as court_case, got %q", e.Object)
			}
			switch e.Action {
			case "create", "delete":
				if len(e.Fields) > 0 {
					c.fail(p+".effect.fields", "only edit effects list fields")
				}
			case "edit":
				if len(e.Fields) == 0 {
					c.fail(p+".effect.fields", "an edit effect lists the fields it changes")
				}
			default:
				c.fail(p+".effect.action", "must be create, delete, or edit, got %q", e.Action)
			}
		}
		if cmd.Href != "" && !reHref.MatchString(cmd.Href) {
			c.fail(p+".href", "must be a relative path, a site path, or an https:// address, got %q", cmd.Href)
		}
		if cmd.View != "" {
			if _, ok := c.s.Views[cmd.View]; !ok {
				c.fail(p+".view", "unknown view %q", cmd.View)
			}
		}
		if cmd.Action != "" && !Actions[cmd.Action] {
			c.fail(p+".action", "unknown built-in action %q", cmd.Action)
		}
		if cmd.API != "" && !reCommandID.MatchString(cmd.API) {
			c.fail(p+".api", "must be a command type such as filing.accept, got %q", cmd.API)
		}
		if cmd.Shortcut != "" {
			if !reShortcut.MatchString(cmd.Shortcut) {
				c.fail(p+".shortcut", "must look like Ctrl+N, Shift+?, or F5, got %q", cmd.Shortcut)
			}
			if reRailKey.MatchString(cmd.Shortcut) {
				c.fail(p+".shortcut", "Ctrl+Shift+1 to Ctrl+Shift+9 are reserved for the rail")
			}
			if browserReserved[cmd.Shortcut] {
				c.fail(p+".shortcut", "%s is reserved by browsers and cannot be used", cmd.Shortcut)
			}
			if other, dup := shortcuts[cmd.Shortcut]; dup {
				c.fail(p+".shortcut", "%s is already used by %s", cmd.Shortcut, other)
			}
			shortcuts[cmd.Shortcut] = id
		}
		for k := range cmd.Input {
			if !reID.MatchString(k) {
				c.fail(p+".input."+k, "must be a lowerCamel name")
			}
		}
		if cmd.Input != nil && cmd.API == "" {
			c.fail(p+".input", "is only for api commands")
		}
		if d := cmd.Dialog; d != nil {
			c.dialog(p+".dialog", d, cmd)
		}
		if e := cmd.Each; e != nil {
			switch {
			case cmd.API == "" || cmd.Dialog == nil && cmd.Confirm == "":
				c.fail(p+".each", "needs an api command that asks first, with a dialog or confirm")
			case cmd.EnabledWhen != nil:
				c.fail(p+".each", "takes the place of enabledWhen: the command needs a row that meets it")
			case !paneIDs[e.Pane]:
				c.fail(p+".each.pane", "no view has a pane %q", e.Pane)
			}
			if e.Field != "" {
				c.fieldPath(p+".each.field", e.Field)
			}
		}
		if w := cmd.EnabledWhen; w != nil {
			if !paneIDs[w.Pane] {
				c.fail(p+".enabledWhen.pane", "no view has a pane %q", w.Pane)
			} else if !selects(c.s, w.Pane) {
				c.fail(p+".enabledWhen.pane", "%q selects no record; name the list beside it, whose open record is asked too", w.Pane)
			}
			if w.Field != "" {
				c.fieldPath(p+".enabledWhen.field", w.Field)
			}
			if (len(w.In) > 0 || w.Truthy) && w.Field == "" {
				c.fail(p+".enabledWhen", "in and truthy need a field")
			}
			if len(w.In) > 0 && w.Truthy {
				c.fail(p+".enabledWhen", "use either in or truthy, not both")
			}
			if w.Permission != "" && !reID.MatchString(w.Permission) {
				c.fail(p+".enabledWhen.permission", "must be a lowerCamel name, got %q", w.Permission)
			}
		}
		if cmd.Annotate && (cmd.API == "" || cmd.Dialog != nil || cmd.Confirm != "") {
			c.fail(p+".annotate", "needs an api command without dialog or confirm")
		}
	}
}

// recordCommands checks that history, annotate, and bookmark commands are
// used only in views whose detail pane supports them.
func (c *checker) recordCommands(vp string, v View) {
	var history, annotations, bookmark bool
	for _, p := range v.Panes {
		history = history || p.History != nil
		annotations = annotations || p.Annotations != nil
		bookmark = bookmark || p.Bookmark != nil
	}
	used := append([]string{}, v.CommandBar...)
	for _, p := range v.Panes {
		used = append(used, p.Actions...)
	}
	for _, id := range used {
		cmd, ok := c.s.Commands[id]
		if !ok {
			continue
		}
		if cmd.Action == "history" && !history {
			c.fail(vp, "uses %s, but no pane has history", id)
		}
		if cmd.Annotate && !annotations {
			c.fail(vp, "uses %s, but no pane has annotations", id)
		}
		if c.s.Shell.Bookmarks != nil && id == c.s.Shell.Bookmarks.Command && !bookmark {
			c.fail(vp, "uses %s, but no pane has a bookmark", id)
		}
	}
}

// bookmarks checks shell.bookmarks: a source, and an api command to set one.
func (c *checker) bookmarks() {
	b := c.s.Shell.Bookmarks
	if b == nil {
		return
	}
	c.apiPath("shell.bookmarks.source", b.Source, nil)
	if cmd, ok := c.s.Commands[b.Command]; !ok || cmd.API == "" {
		c.fail("shell.bookmarks.command", "must be an api command, got %q", b.Command)
	}
}

// reSelection matches a template naming a pane's selection, such as
// "{list.selected.id}".
var reSelection = regexp.MustCompile(`^\{(\w+)\.selected\.[\w.]+\}$`)

// paneBookmark checks a detail pane's bookmark record.
func (c *checker) paneBookmark(pp string, p Pane, earlier map[string]bool) {
	b := p.Bookmark
	if p.Type != "detail" {
		c.fail(pp+".bookmark", "only detail panes have a bookmark")
	}
	if c.s.Shell.Bookmarks == nil {
		c.fail(pp+".bookmark", "needs shell.bookmarks")
	}
	if !reSnake.MatchString(b.Table) {
		c.fail(pp+".bookmark.table", "must be a table name such as court_case, got %q", b.Table)
	}
	if p.Object != "" && b.Table != p.Object {
		c.fail(pp+".bookmark.table", "must match the pane's object %q", p.Object)
	}
	if m := reSelection.FindStringSubmatch(b.ID); m == nil || !earlier[m[1]] {
		c.fail(pp+".bookmark.id", "must name an earlier pane's selection, such as {list.selected.id}, got %q", b.ID)
	}
}

// tiles checks a dashboard's cards.
func (c *checker) tiles(pp string, tiles []Tile) {
	if len(tiles) == 0 {
		c.fail(pp+".tiles", "a tiles pane needs at least one tile")
	}
	seen := map[string]bool{}
	for i, t := range tiles {
		tp := fmt.Sprintf("%s.tiles[%d]", pp, i)
		if !reID.MatchString(t.ID) || seen[t.ID] {
			c.fail(tp+".id", "must be a unique lowerCamel identifier, got %q", t.ID)
		}
		seen[t.ID] = true
		if t.Title == "" {
			c.fail(tp+".title", "is required")
		}
		if t.Icon != "" {
			c.icon(tp+".icon", t.Icon)
		}
		if t.View != "" {
			if _, ok := c.s.Views[t.View]; !ok {
				c.fail(tp+".view", "unknown view %q", t.View)
			}
		}
		if len(t.Commands) > 0 {
			if t.Source != "" || t.Item != (TileItem{}) || t.Limit != 0 || t.Empty != "" || t.GroupBy != "" || len(t.Open) > 0 {
				c.fail(tp, "a tile has commands, or a source and item, not both")
			}
			for j, id := range t.Commands {
				cp := fmt.Sprintf("%s.commands[%d]", tp, j)
				cmd, ok := c.s.Commands[id]
				if !ok {
					c.fail(cp, "unknown command %q", id)
				} else if cmd.EnabledWhen != nil || cmd.API != "" {
					c.fail(cp, "a dashboard button needs no selected record: %q must open a view, run an action, or open a page", id)
				}
			}
			continue
		}
		c.apiPath(tp+".source", t.Source, nil)
		if t.Limit < 0 || t.Limit > 20 {
			c.fail(tp+".limit", "must be between 1 and 20, got %d", t.Limit)
		}
		if t.Item.Primary == "" {
			c.fail(tp+".item.primary", "is required")
		}
		for k, v := range map[string]string{"primary": t.Item.Primary, "secondary": t.Item.Secondary, "meta": t.Item.Meta, "icon": t.Item.Icon} {
			c.binding(tp+".item."+k, v)
		}
		if t.Item.Bold != "" {
			c.fieldPath(tp+".item.bold", t.Item.Bold)
		}
		if t.GroupBy != "" {
			c.fieldPath(tp+".groupBy", t.GroupBy)
		}
		c.opens(tp+".open", t.Open)
	}
}

func (c *checker) views() {
	if len(c.s.Views) == 0 {
		c.fail("views", "needs at least one view")
	}
	for _, vid := range sortedKeys(c.s.Views) {
		v := c.s.Views[vid]
		vp := "views." + vid
		if !reID.MatchString(vid) {
			c.fail(vp, "view ids are lowerCamel identifiers")
		}
		if v.Label == "" {
			c.fail(vp+".label", "is required")
		}
		for i, id := range v.CommandBar {
			c.command(fmt.Sprintf("%s.commandBar[%d]", vp, i), id)
		}
		if sr := v.Search; sr != nil {
			if sr.Command != "" {
				c.fail(vp+".search.command", "a view's search has a lookup and open, not a command")
			}
			if sr.Placeholder == "" {
				c.fail(vp+".search.placeholder", "is required: it is also the box's accessible name")
			}
			if sr.Lookup == nil {
				c.fail(vp+".search.lookup", "is required")
			} else {
				c.lookup(vp+".search.lookup", sr.Lookup)
			}
			if len(sr.Open) == 0 {
				c.fail(vp+".search.open", "is required")
			}
			c.opens(vp+".search.open", sr.Open)
		}
		if len(v.Panes) == 0 {
			c.fail(vp+".panes", "needs at least one pane")
		}
		earlier := map[string]bool{}
		for i, p := range v.Panes {
			pp := fmt.Sprintf("%s.panes[%d]", vp, i)
			if !reID.MatchString(p.ID) {
				c.fail(pp+".id", "must be a lowerCamel identifier, got %q", p.ID)
			}
			if earlier[p.ID] {
				c.fail(pp+".id", "duplicate pane id %q", p.ID)
			}
			if p.Label == "" {
				c.fail(pp+".label", "is required (it is the pane's accessible name)")
			}
			last := i == len(v.Panes)-1
			switch {
			case last && p.Width != 0:
				c.fail(pp+".width", "the last pane fills the remaining space; remove width")
			case !last && (p.Width < MinPaneWidth || p.Width > MaxPaneWidth):
				c.fail(pp+".width", "must be between %d and %d, got %d", MinPaneWidth, MaxPaneWidth, p.Width)
			}
			if p.Type == "tiles" {
				if p.Source != "" {
					c.fail(pp+".source", "a tiles pane has no source; each tile has its own")
				}
			} else if len(p.Items) > 0 {
				if p.Source != "" {
					c.fail(pp+".source", "a nav pane with items has no source")
				}
			} else {
				c.apiPath(pp+".source", p.Source, earlier)
			}
			if p.History != nil {
				c.apiPath(pp+".history.source", p.History.Source, earlier)
				for k, v := range map[string]string{"when": p.History.Entry.When, "who": p.History.Entry.Who, "what": p.History.Entry.What} {
					c.binding(pp+".history.entry."+k, v)
				}
				if p.History.Entry.What == "" {
					c.fail(pp+".history.entry.what", "is required")
				}
				c.fieldPath(pp+".history.entry.at", p.History.Entry.At)
			}
			if a := p.Annotations; a != nil {
				c.fieldPath(pp+".annotations.field", a.Field)
				if !regexp.MustCompile(`^[a-z][a-z_]*$`).MatchString(a.Table) {
					c.fail(pp+".annotations.table", "must be a table name such as court_case, got %q", a.Table)
				}
			}
			if (p.History != nil || p.Annotations != nil) && p.Type != "detail" {
				c.fail(pp, "only detail panes have history or annotations")
			}
			if b := p.Bookmark; b != nil {
				c.paneBookmark(pp, p, earlier)
			}
			if p.GroupBy != "" {
				c.fieldPath(pp+".groupBy", p.GroupBy)
			}
			if filters := p.Filters; filters != nil {
				if p.Type != "nav" || last || v.Panes[i+1].Type != "list" {
					c.fail(pp+".filters", "requires a nav pane followed by a list pane")
				}
				c.apiPath(pp+".filters.optionsSource", filters.OptionsSource, nil)
				if len(filters.Fields) == 0 {
					c.fail(pp+".filters.fields", "requires at least one field")
				}
				names := map[string]bool{}
				for j, f := range filters.Fields {
					fp := fmt.Sprintf("%s.filters.fields[%d]", pp, j)
					if !reID.MatchString(f.Name) || names[f.Name] {
						c.fail(fp+".name", "requires a unique lowerCamel identifier")
					}
					names[f.Name] = true
					if f.Label == "" || (f.Type != "from" && f.Type != "to" && f.Type != "select") {
						c.fail(fp, "requires a label and type from, to, or select")
					}
					c.fieldPath(fp+".field", f.Field)
				}
			}
			c.pane(pp, p)
			if p.Type == "report" {
				c.reportPane(pp, p, v.Panes[:i])
			}
			earlier[p.ID] = true
		}
		c.recordCommands(vp, v)
	}
}

func (c *checker) pane(pp string, p Pane) {
	if p.Object != "" && (p.Type != "detail" && p.Type != "list" || !reSnake.MatchString(p.Object)) {
		c.fail(pp+".object", "is an object type such as court_case, on a detail or list pane")
	}
	if p.Annotations != nil && p.Object != "" && p.Annotations.Table != p.Object {
		c.fail(pp+".annotations.table", "must match the pane's object %q", p.Object)
	}
	if p.Type == "tiles" {
		c.tiles(pp, p.Tiles)
	} else if len(p.Tiles) > 0 {
		c.fail(pp+".tiles", "only tiles panes have tiles")
	}
	switch p.Type {
	case "tiles", "report":
	case "nav":
		if p.Item == nil {
			c.fail(pp+".item", "is required for a nav pane")
			return
		}
		c.binding(pp+".item.id", p.Item.ID)
		c.binding(pp+".item.label", p.Item.Label)
		c.binding(pp+".item.count", p.Item.Count)
		c.binding(pp+".item.icon", p.Item.Icon)
		if p.Item.ID == "" || p.Item.Label == "" {
			c.fail(pp+".item", "needs id and label")
		}
		ids := map[string]bool{}
		for i, it := range p.Items {
			ip := fmt.Sprintf("%s.items[%d]", pp, i)
			if !reID.MatchString(it.ID) || ids[it.ID] {
				c.fail(ip+".id", "requires a unique lowerCamel identifier, got %q", it.ID)
			}
			ids[it.ID] = true
			if it.Label == "" {
				c.fail(ip+".label", "is required")
			}
			if it.Icon != "" {
				c.icon(ip+".icon", it.Icon)
			}
		}
	case "calendar":
		g := p.Calendar
		if g == nil {
			c.fail(pp+".calendar", "is required for a calendar pane")
			return
		}
		c.fieldPath(pp+".calendar.start", g.Start)
		if g.Color != "" {
			c.fieldPath(pp+".calendar.color", g.Color)
		}
		if g.Days < 1 || g.Days > 7 {
			c.fail(pp+".calendar.days", "must be 1 to 7, got %d", g.Days)
		}
		if g.FirstHour < 0 || g.LastHour > 24 || g.FirstHour >= g.LastHour {
			c.fail(pp+".calendar", "firstHour must come before lastHour, within 0 to 24")
		}
		if g.Minutes < 5 || g.Minutes > 480 {
			c.fail(pp+".calendar.minutes", "must be 5 to 480, got %d", g.Minutes)
		}
		if strings.Contains(p.Source, "?") {
			c.fail(pp+".source", "a calendar pane's source takes its week as ?week=; give it without a query")
		}
		if r := p.Row; r == nil || r.Primary == "" {
			c.fail(pp+".row.primary", "is required for a calendar pane")
		} else {
			c.binding(pp+".row.primary", r.Primary)
			c.binding(pp+".row.secondary", r.Secondary)
			if r.Preview != "" || r.Meta != "" || r.Bold != "" || len(r.Flags) > 0 || len(r.Badges) > 0 {
				c.fail(pp+".row", "a calendar item has only primary and secondary")
			}
		}
	case "list":
		r := p.Row
		if r == nil || r.Primary == "" {
			c.fail(pp+".row.primary", "is required for a list pane")
			return
		}
		for k, v := range map[string]string{"primary": r.Primary, "secondary": r.Secondary, "preview": r.Preview, "meta": r.Meta} {
			c.binding(pp+".row."+k, v)
		}
		if r.Bold != "" {
			c.fieldPath(pp+".row.bold", r.Bold)
		}
		for i, f := range r.Flags {
			fp := fmt.Sprintf("%s.row.flags[%d]", pp, i)
			c.fieldPath(fp+".when", f.When)
			c.icon(fp+".icon", f.Icon)
			c.tone(fp+".tone", f.Tone)
			if f.Label == "" {
				c.fail(fp+".label", "is required (screen readers announce it)")
			}
		}
		c.badges(pp+".row.badges", r.Badges)
	case "detail":
		if p.Header == nil || p.Header.Title == "" {
			c.fail(pp+".header.title", "is required for a detail pane")
		} else {
			c.binding(pp+".header.title", p.Header.Title)
			c.binding(pp+".header.subtitle", p.Header.Subtitle)
			c.badges(pp+".header.chips", p.Header.Chips)
		}
		for i, id := range p.Actions {
			c.command(fmt.Sprintf("%s.actions[%d]", pp, i), id)
		}
		for i, s := range p.Sections {
			c.section(fmt.Sprintf("%s.sections[%d]", pp, i), s)
		}
		if cp := p.Compose; cp != nil {
			c.command(pp+".compose.command", cp.Command)
			if cmd, ok := c.s.Commands[cp.Command]; ok && cmd.API == "" {
				c.fail(pp+".compose.command", "must be an api command, since it sends the text")
			}
			if cp.Placeholder == "" {
				c.fail(pp+".compose.placeholder", "is required (it is the text box's accessible name)")
			}
			for k := range cp.Input {
				if !reID.MatchString(k) || k == "text" || k == "references" {
					c.fail(pp+".compose.input."+k, "must be a lowerCamel name other than text and references")
				}
			}
			if a := cp.Attach; a != nil {
				if a.Label == "" {
					c.fail(pp+".compose.attach.label", "is required (it names the + button)")
				}
				c.lookup(pp+".compose.attach.lookup", &a.Lookup)
			}
		}
	default:
		c.fail(pp+".type", "must be nav, list, calendar, detail, tiles, or report, got %q", p.Type)
	}
	if p.Type != "list" && p.Type != "calendar" && p.Row != nil {
		c.fail(pp+".row", "only list and calendar panes have a row")
	}
	if p.Type != "calendar" && p.Calendar != nil {
		c.fail(pp+".calendar", "only calendar panes have a calendar")
	}
	if p.Type != "nav" && p.Item != nil {
		c.fail(pp+".item", "only nav panes have an item")
	}
	if p.Type != "nav" && len(p.Items) > 0 {
		c.fail(pp+".items", "only nav panes have items")
	}
	if p.Skip != "" {
		if p.Type != "list" {
			c.fail(pp+".skip", "only list panes have a row to skip")
		}
		c.fieldPath(pp+".skip", p.Skip)
	}
	if p.Type != "detail" && (p.SectionBar || len(p.Attention) > 0) {
		c.fail(pp, "only detail panes have a sectionBar or attention")
	}
	for i, a := range p.Attention {
		ap := fmt.Sprintf("%s.attention[%d]", pp, i)
		if (a.Rows == "") == (a.When == "") {
			c.fail(ap, "needs rows or when, not both")
		}
		if a.Rows != "" {
			c.fieldPath(ap+".rows", a.Rows)
		}
		if a.When != "" {
			c.fieldPath(ap+".when", a.When)
		}
		if a.Text == "" {
			c.fail(ap+".text", "is required")
		}
		c.binding(ap+".text", a.Text)
		c.icon(ap+".icon", a.Icon)
		c.tone(ap+".tone", a.Tone)
		if len(a.Open) > 0 {
			c.opens(ap+".open", a.Open)
		}
	}
	if p.Type != "report" && len(p.Reports) > 0 {
		c.fail(pp+".reports", "only report panes have reports")
	}
	if p.Type != "detail" && (p.Header != nil || len(p.Sections) > 0 || len(p.Actions) > 0 || p.Compose != nil) {
		c.fail(pp, "only detail panes have header, actions, sections, or compose")
	}
}

// reportPane checks a report pane: it follows a nav pane with items, and
// has exactly one report for each item, each with figures and a listing.
func (c *checker) reportPane(pp string, p Pane, before []Pane) {
	if len(before) == 0 || before[len(before)-1].Type != "nav" || len(before[len(before)-1].Items) == 0 {
		c.fail(pp, "a report pane follows a nav pane with items, one for each report")
		return
	}
	items := map[string]bool{}
	for _, it := range before[len(before)-1].Items {
		items[it.ID] = true
	}
	if len(p.Reports) == 0 {
		c.fail(pp+".reports", "needs at least one report")
	}
	seen := map[string]bool{}
	for i, r := range p.Reports {
		rp := fmt.Sprintf("%s.reports[%d]", pp, i)
		if seen[r.ID] {
			c.fail(rp+".id", "duplicate report %q", r.ID)
		}
		seen[r.ID] = true
		if !items[r.ID] {
			c.fail(rp+".id", "%q is not an item of the nav pane before it", r.ID)
		}
		if r.Description == "" {
			c.fail(rp+".description", "is required (it says what the report counts)")
		}
		if len(r.Stats) == 0 {
			c.fail(rp+".stats", "needs at least one figure for the dashboard")
		}
		for j, st := range r.Stats {
			sp := fmt.Sprintf("%s.stats[%d]", rp, j)
			if st.Label == "" || st.Value == "" {
				c.fail(sp, "needs a label and a value")
			}
			c.binding(sp+".value", st.Value)
			c.binding(sp+".hint", st.Hint)
			c.tone(sp+".tone", st.Tone)
		}
		for j, ch := range r.Charts {
			cp := fmt.Sprintf("%s.charts[%d]", rp, j)
			if ch.Title == "" {
				c.fail(cp+".title", "is required (it names the chart)")
			}
			if ch.Type != "bars" && ch.Type != "columns" {
				c.fail(cp+".type", "must be bars or columns, got %q", ch.Type)
			}
			c.fieldPath(cp+".items", ch.Items)
			if ch.Label == "" {
				c.fail(cp+".label", "is required")
			}
			c.binding(cp+".label", ch.Label)
			if (ch.Value == "") == (len(ch.Series) == 0) {
				c.fail(cp, "needs a value or series, not both")
			}
			if ch.Value != "" {
				c.fieldPath(cp+".value", ch.Value)
			}
			if len(ch.Series) > 3 {
				c.fail(cp+".series", "draws at most 3 series, got %d", len(ch.Series))
			}
			for k, se := range ch.Series {
				if se.Label == "" {
					c.fail(fmt.Sprintf("%s.series[%d].label", cp, k), "is required (the legend shows it)")
				}
				c.fieldPath(fmt.Sprintf("%s.series[%d].value", cp, k), se.Value)
			}
			if ch.Format != "" && ch.Format != "number" && ch.Format != "percent" {
				c.fail(cp+".format", "must be number or percent, got %q", ch.Format)
			}
		}
		if r.Listing.Type != "table" {
			c.fail(rp+".listing.type", "must be table, got %q", r.Listing.Type)
		}
		c.section(rp+".listing", r.Listing)
	}
	for id := range items {
		if !seen[id] {
			c.fail(pp+".reports", "has no report for the nav item %q", id)
		}
	}
}

func (c *checker) badges(path string, bs []Badge) {
	for i, b := range bs {
		bp := fmt.Sprintf("%s[%d]", path, i)
		if b.Text == "" {
			c.fail(bp+".text", "is required")
		}
		c.binding(bp+".text", b.Text)
		c.tone(bp+".tone", b.Tone)
		if b.When != "" {
			c.fieldPath(bp+".when", b.When)
		}
	}
}

func (c *checker) section(sp string, s Section) {
	if s.Title == "" {
		c.fail(sp+".title", "is required")
	}
	if s.HideEmpty && s.Rows == "" && s.Items == "" {
		c.fail(sp+".hideEmpty", "is for a table, timeline, or thread")
	}
	if s.Filter != "" && s.Type != "table" {
		c.fail(sp+".filter", "is for a table")
	}
	switch s.Type {
	case "fields":
		if len(s.Fields) == 0 {
			c.fail(sp+".fields", "needs at least one field")
		}
		for i, f := range s.Fields {
			fp := fmt.Sprintf("%s.fields[%d]", sp, i)
			if f.Label == "" {
				c.fail(fp+".label", "is required")
			}
			c.binding(fp+".value", f.Value)
			c.opens(fp+".open", f.Open)
		}
	case "table":
		c.fieldPath(sp+".rows", s.Rows)
		if len(s.Columns) == 0 {
			c.fail(sp+".columns", "needs at least one column")
		}
		flex := 0
		for i, col := range s.Columns {
			cp := fmt.Sprintf("%s.columns[%d]", sp, i)
			c.binding(cp+".value", col.Value)
			if col.Href != "" {
				c.binding(cp+".href", col.Href)
			}
			if col.Href != "" && len(col.Open) > 0 {
				c.fail(cp, "a column has href or open, not both")
			}
			c.opens(cp+".open", col.Open)
			if col.Width == 0 {
				flex++
			} else if col.Width < 24 || col.Width > 400 {
				c.fail(cp+".width", "must be between 24 and 400, got %d", col.Width)
			}
			if col.Align != "" && col.Align != "start" && col.Align != "end" {
				c.fail(cp+".align", "must be start or end, got %q", col.Align)
			}
		}
		if flex != 1 && len(s.Columns) > 0 {
			c.fail(sp+".columns", "exactly one column must omit width so it fills the rest, got %d", flex)
		}
	case "timeline", "thread":
		c.fieldPath(sp+".items", s.Items)
		if s.Entry == nil || s.Entry.Text == "" {
			c.fail(sp+".entry", "is required for a %s, with text", s.Type)
		} else {
			c.binding(sp+".entry.when", s.Entry.When)
			c.binding(sp+".entry.text", s.Entry.Text)
			c.binding(sp+".entry.author", s.Entry.Author)
			c.binding(sp+".entry.tag", s.Entry.Tag)
			if s.Entry.Mine != "" {
				c.fieldPath(sp+".entry.mine", s.Entry.Mine)
			}
			if s.Type == "timeline" && (s.Entry.Author != "" || s.Entry.Mine != "" || s.Entry.Refs != nil || s.Entry.Tag != "") {
				c.fail(sp+".entry", "author, mine, refs, and tag are for thread sections")
			}
			if rf := s.Entry.Refs; rf != nil {
				c.fieldPath(sp+".entry.refs.items", rf.Items)
				c.binding(sp+".entry.refs.label", rf.Label)
				if rf.Icon != "" {
					c.binding(sp+".entry.refs.icon", rf.Icon)
				}
				c.opens(sp+".entry.refs.open", rf.Open)
			}
		}
	case "text":
		if s.Text == "" {
			c.fail(sp+".text", "is required")
		}
		c.binding(sp+".text", s.Text)
	default:
		c.fail(sp+".type", "must be fields, table, timeline, thread, or text, got %q", s.Type)
	}
}

// reachability requires every view to be opened by the rail or a command.
func (c *checker) reachability() {
	reached := map[string]bool{}
	for _, r := range append(append([]RailItem{}, c.s.Shell.Rail...), c.s.Shell.RailBottom...) {
		reached[r.View] = true
	}
	for _, cmd := range c.s.Commands {
		reached[cmd.View] = true
	}
	for _, id := range sortedKeys(c.s.Views) {
		if !reached[id] {
			c.fail("views."+id, "is not opened by any rail item or command")
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// selects tells whether some view's pane of this ID has rows to select.
func selects(s *Spec, id string) bool {
	for _, v := range s.Views {
		for _, p := range v.Panes {
			if p.ID == id && p.Type != "detail" {
				return true
			}
		}
	}
	return false
}
