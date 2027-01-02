package uigen

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"sort"
	"strings"
	"unicode/utf8"

	"openxcms/ui/brand"
)

// Geometry of the shell, in CSS pixels. natui.css and natui.js use the same values.
const (
	MenuBarHeight    = 40
	CommandBarHeight = 44
	RailWidth        = 48
	RailItemHeight   = 48
	StatusBarHeight  = 24
	MenuItemHeight   = 30
	FontSize         = 13
	MinPaneWidth     = 160
	MaxPaneWidth     = 640
)

// RuntimeMessages are the runtime's own strings. They are localized with the spec.
var RuntimeMessages = map[string]string{
	"filter":                "Filter",
	"sections":              "Sections",
	"needsAttention":        "Needs attention",
	"andMore":               "and {count} more",
	"newestFirst":           "Newest first",
	"rowsShown":             "{shown} of {total} shown",
	"noRowsMatch":           "Nothing matches",
	"eachTitle":             "{title}: {count}",
	"eachDone":              "{done} of {count} done.",
	"eachRefused":           "Not done: {what}: {reason}",
	"eachUnknown":           "The outcome is not known. Run it again to find out.",
	"noNextItem":            "Nothing else in this list",
	"dateKeys":              "In a date: T today, Y yesterday, W a week later, Shift+W a week earlier, B or E the first or last day of the month",
	"reportShowAs":          "Show the report as",
	"reportDashboard":       "Dashboard",
	"reportListing":         "Listing",
	"reportDownload":        "Download CSV",
	"reportShowing":         "Showing {shown} of {total}",
	"reportAsOf":            "As of {when}",
	"reportNoRows":          "Nothing to list",
	"reportNoData":          "No data",
	"reportDownloaded":      "Downloaded {count} rows",
	"allOptions":            "All",
	"clearFilters":          "Clear filters",
	"filterResults":         "Showing {count}",
	"noFilterMatches":       "No matches for these filters",
	"weekOf":                "Week of {date}",
	"themeLight":            "Light theme",
	"themeDark":             "Dark theme",
	"previousWeek":          "Previous week",
	"nextWeek":              "Next week",
	"nextMonth":             "Next month",
	"thisMonth":             "This month",
	"previousMonth":         "Previous month",
	"noItemsThisMonth":      "Nothing this month",
	"calendarView":          "Calendar view",
	"calendar_week":         "Week",
	"calendar_month":        "Month",
	"calendar_agenda":       "Agenda",
	"colors":                "Colors",
	"arrange":               "Arrange",
	"arrangeDone":           "Done",
	"arrangeReset":          "Reset",
	"arrangeTile":           "Arrange {title}",
	"showTile":              "Show {title}",
	"hide":                  "Hide",
	"moveEarlier":           "Move {title} earlier",
	"moveLater":             "Move {title} later",
	"eachRows":              "Send for",
	"fillIn":                "Fill in: {label}",
	"changeIt":              "Change it",
	"thisWeek":              "This week",
	"noItemsThisWeek":       "Nothing this week",
	"loading":               "Loading…",
	"loadFailed":            "Could not load this. Try again.",
	"signOutFailed":         "You could not be signed out. Try again.",
	"noPreviewData":         "No preview data for this item",
	"pending":               "{count} pending",
	"queued":                "{label}: sent",
	"committed":             "{label}: done",
	"rejected":              "{label}: rejected. {reason}",
	"preview":               "Preview mode: commands are simulated and nothing is saved.",
	"shortcuts":             "Keyboard shortcuts",
	"about":                 "OPEN x CMS. Open source under the AGPL-3.0 license.",
	"settings":              "Settings are not available in this preview.",
	"close":                 "Close",
	"confirm":               "Confirm",
	"cancel":                "Cancel",
	"resizePane":            "Resize {label}",
	"historyOf":             "History of {title}",
	"noChanges":             "No changes recorded.",
	"asOf":                  "As it was on {when}. Later changes are not shown.",
	"backToCurrent":         "Show current",
	"annotate":              "Annotate {title}",
	"annotateHint":          "Annotations appear in yellow in place of the recorded value. They do not change the court record.",
	"filterOptions":         "Filter {title}",
	"chosen":                "{count} chosen",
	"annotatedBy":           "Annotated by {who}, {when}. Recorded value: {recorded}",
	"noAnnotatable":         "This record has no fields to annotate.",
	"save":                  "Save",
	"switchUser":            "Switch user (development)",
	"reconciliationPending": "Court staff must verify the outcome. Do not submit a new request.",
	"outcomeUnavailable":    "The outcome of {label} is unknown. Retry to send the same request again.",
	"retry":                 "Retry",
	"dismiss":               "Dismiss this message",
	"backTo":                "Back to {label}",
	"sessionEnding":         "You will be signed out soon",
	"sessionEndingText":     "You have not used the system for a while. You will be signed out at {time} unless you stay signed in.",
	"sessionLimitText":      "This session reaches its time limit at {time}. Sign in again to keep working. Finish or save what you are doing first.",
	"sessionExtendFailed":   "The court's server did not answer. Trying again.",
	"staySignedIn":          "Stay signed in",
	"sessionEnded":          "You were signed out",
	"sessionEndedText":      "Your session ended. Sign in again to continue where you left off.",
	"signInAgain":           "Sign in again",
	"notNow":                "Not now",
	"submissionFailed":      "Could not submit {label}.",
	"noMessages":            "No messages yet.",
	"noMatches":             "No matches",
	"searching":             "Searching…",
	"needsServer":           "Search needs the development server.",
	"removeRef":             "Remove {title}",
	"openRef":               "Open {title}",
	"badge":                 "{label}, {count} unread",
	"signedInAs":            "Signed in as {name} (development)",
	"currentUser":           "Signed in as {name}",
	"bookmarked":            "Bookmarked",
	"recordUpdated":         "Updated by another user",
}

// Options controls generation.
type Options struct {
	// Preview is inlined test data keyed by resolved API path. When set, the
	// runtime reads from it and simulates commands instead of calling the API.
	Preview json.RawMessage
	// HomeHref overrides app.homeHref, for example to link a development
	// deployment back to the page that hosts it.
	HomeHref string
	// APIBase is prefixed to every API path, for example "/workspace" when the
	// API is served under that path. Empty means the site root.
	APIBase string
	// Dev generates development-only features, such as the user switcher.
	// uigen sets it when OPENXCMS_ENV=DEV.
	Dev bool
	// Assets are extra files copied into the output, keyed by output path
	// (for example "assets/avatars/rosa-okafor.svg").
	Assets map[string][]byte
	// Catalog translates the spec's text, keyed by English source text.
	// Generate localizes the spec in place when a catalog is given.
	Catalog map[string]string
	// Roles decides what each user's role sees (ui/roles/*.roles.json). The
	// runtime applies the signed-in user's role; without roles, every user
	// sees everything.
	Roles *Roles
}

// Output is the set of generated files, keyed by file name.
type Output map[string][]byte

// Generate validates the spec and renders the front end.
func Generate(s *Spec, opt Options) (Output, error) {
	if err := Validate(s); err != nil {
		return nil, err
	}
	if opt.HomeHref != "" {
		s.App.HomeHref = opt.HomeHref
		if err := Validate(s); err != nil {
			return nil, err
		}
	}
	if opt.Roles != nil {
		if err := ValidateRoles(s, opt.Roles); err != nil {
			return nil, fmt.Errorf("roles: %w", err)
		}
	}
	if opt.APIBase != "" && (!strings.HasPrefix(opt.APIBase, "/") || strings.HasSuffix(opt.APIBase, "/") || strings.ContainsAny(opt.APIBase, "?#\"<> ")) {
		return nil, fmt.Errorf("api base %q must start with / and not end with /", opt.APIBase)
	}
	r := &renderer{s: s, messages: RuntimeMessages, dev: opt.Dev}
	if opt.Catalog != nil {
		r.messages = s.Localize(opt.Catalog)
	}
	for i := range s.Shell.Rail {
		if i < 9 {
			r.railShortcut = append(r.railShortcut, fmt.Sprintf("Ctrl+Shift+%d", i+1))
		}
	}
	cfg, err := r.config(opt)
	if err != nil {
		return nil, err
	}
	theme := r.themeCSS()
	sum := sha256.Sum256([]byte(string(runtimeJS) + string(runtimeCSS) + theme))
	r.version = hex.EncodeToString(sum[:])[:10] // in asset URLs, so a new deploy is never served from cache
	out := Output{
		"index.html": []byte(r.page(cfg)),
		"theme.css":  []byte(theme),
		"natui.css":  runtimeCSS,
		"natui.js":   runtimeJS,
	}
	for name, data := range opt.Assets {
		if _, taken := out[name]; taken || !strings.HasPrefix(name, "assets/") || strings.Contains(name, "..") {
			return nil, fmt.Errorf("asset %q must be under assets/ and must not replace a generated file", name)
		}
		out[name] = data
	}
	if l := s.App.Logo; l != "" && out[l] == nil {
		return nil, fmt.Errorf("app.logo %q is not among the assets; pass the directory that holds it with -assets", l)
	}
	return out, nil
}

type renderer struct {
	s            *Spec
	b            strings.Builder
	railShortcut []string
	messages     map[string]string
	dev          bool
	version      string
}

func esc(s string) string { return html.EscapeString(s) }

// textWidth estimates rendered width before the runtime measures it.
func textWidth(s string, size float64) float64 {
	return float64(utf8.RuneCountInString(s)) * size * 0.56
}

func (r *renderer) w(format string, args ...any) { fmt.Fprintf(&r.b, format, args...) }

func (r *renderer) page(cfg []byte) string {
	s := r.s
	r.w("<!doctype html>\n<html lang=\"%s\" data-theme=\"%s\">\n<head>\n", esc(s.App.Lang), esc(s.Theme))
	r.w("<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	r.w("<meta name=\"color-scheme\" content=\"dark light\">\n")
	r.w("<title>%s · %s</title>\n", esc(s.App.Title), esc(s.App.ProductName))
	r.w("<link rel=\"stylesheet\" href=\"theme.css?v=%s\">\n<link rel=\"stylesheet\" href=\"natui.css?v=%s\">\n</head>\n<body>\n", r.version, r.version)
	r.iconDefs()
	r.w("<div class=\"app\">\n")
	r.menuBar()
	r.rail()
	r.w("<main class=\"views\" id=\"views\">\n")
	for _, id := range r.viewOrder() {
		r.view(id, s.Views[id])
	}
	r.w("</main>\n")
	r.statusBar()
	r.w("</div>\n")
	r.overlay()
	r.w("<script type=\"application/json\" id=\"natui-config\">%s</script>\n", cfg)
	r.w("<script src=\"natui.js?v=%s\" defer></script>\n</body>\n</html>\n", r.version)
	return r.b.String()
}

func (r *renderer) iconDefs() {
	r.w("<svg class=\"icon-defs\" aria-hidden=\"true\" focusable=\"false\"><defs>\n")
	for _, name := range sortedKeys(Icons) {
		r.w("<symbol id=\"i-%s\" viewBox=\"0 0 24 24\" fill=\"none\" stroke=\"currentColor\" stroke-width=\"1.75\" stroke-linecap=\"round\" stroke-linejoin=\"round\">%s</symbol>\n", name, Icons[name])
	}
	r.w("</defs></svg>\n")
}

func icon(name string, x, y, size float64) string {
	return fmt.Sprintf("<use href=\"#i-%s\" x=\"%g\" y=\"%g\" width=\"%g\" height=\"%g\"/>", name, x, y, size, size)
}

// menuBar draws the product name, the text menus, the search box, and the user avatar.
func (r *renderer) menuBar() {
	s := r.s
	r.w("<header class=\"menubar\">\n")
	x := 46.0 // product name, after the 24px logo at x=14
	brandW := textWidth(s.App.ProductName, 15) + 8
	var menus strings.Builder
	mx := 8.0
	for i, m := range s.Shell.MenuBar {
		w := textWidth(m.Label, FontSize) + 20
		tab := "-1"
		if i == 0 {
			tab = "0"
		}
		fmt.Fprintf(&menus, "<g class=\"menu-title\" role=\"menuitem\" tabindex=\"%s\" aria-haspopup=\"menu\" aria-expanded=\"false\" aria-controls=\"menu-%s\" data-menu=\"%s\" transform=\"translate(%g,0)\">"+
			"<rect class=\"hit\" x=\"0\" y=\"6\" width=\"%g\" height=\"28\" rx=\"4\"/><text x=\"10\" y=\"25\">%s</text></g>\n",
			tab, m.ID, m.ID, mx, w, esc(m.Label))
		mx += w + 2
	}
	// The brand sits outside the menubar role, which may only contain menu items.
	r.w("<svg class=\"menubar-brand\" height=\"%d\" width=\"%g\">", MenuBarHeight, x+brandW+16)
	r.brand(x)
	r.w("</svg>\n<svg class=\"menubar-menus\" height=\"%d\" width=\"%g\" role=\"menubar\" aria-label=\"%s\">\n", MenuBarHeight, mx+8, esc(s.App.Title))
	r.b.WriteString(menus.String())
	r.w("</svg>\n<div class=\"menubar-spacer\"></div>\n")
	if sr := s.Shell.Search; sr != nil {
		r.w("<svg class=\"menubar-search\" height=\"%d\" role=\"search\">"+
			"<rect class=\"search-box\" x=\"0\" y=\"6\" width=\"100%%\" height=\"28\" rx=\"6\"/>%s"+
			"<foreignObject x=\"34\" y=\"6\" width=\"100%%\" height=\"28\">"+
			"<input xmlns=\"http://www.w3.org/1999/xhtml\" id=\"search\" type=\"search\" placeholder=\"%s\" aria-label=\"%s\" data-command=\"%s\" autocomplete=\"off\" role=\"combobox\" aria-autocomplete=\"list\" aria-expanded=\"false\"/>"+
			"</foreignObject></svg>\n",
			MenuBarHeight, icon("search", 10, 11, 18), esc(sr.Placeholder), esc(sr.Placeholder), esc(sr.Command))
		r.w("<div class=\"menubar-spacer\"></div>\n")
	}
	if u := s.Shell.User; u != nil {
		r.userAvatar(u)
	}
	r.w("</header>\n")
}

// userAvatar draws the signed-in user's picture at the same 28px size as the
// initials it falls back to. In development builds with devSwitch it is a
// button that opens the user switcher.
func (r *renderer) userAvatar(u *User) {
	role := `role="img"`
	if r.dev && u.DevSwitch != nil {
		role = fmt.Sprintf(`role="button" tabindex="0" aria-haspopup="menu" aria-expanded="false" data-user-switch="true" aria-description="%s"`, esc(r.messages["switchUser"]))
	}
	r.w("<svg class=\"menubar-user\" width=\"48\" height=\"%d\" %s aria-label=\"\" data-source=\"%s\">"+
		"<defs><clipPath id=\"avatar-clip\"><circle cx=\"24\" cy=\"20\" r=\"14\"/></clipPath></defs>"+
		"<circle class=\"avatar-ring\" cx=\"24\" cy=\"20\" r=\"15.5\"/>"+
		"<circle class=\"avatar-bg\" cx=\"24\" cy=\"20\" r=\"14\"/><text class=\"avatar-initials\" x=\"24\" y=\"24.5\" text-anchor=\"middle\"></text>"+
		"<image class=\"avatar-img\" x=\"10\" y=\"6\" width=\"28\" height=\"28\" clip-path=\"url(#avatar-clip)\" preserveAspectRatio=\"xMidYMid slice\" hidden/>"+
		"<title></title></svg>\n",
		MenuBarHeight, role, esc(u.Source))
}

// brand draws the logo and product name, as a link when app.homeHref is set.
func (r *renderer) brand(textX float64) {
	a := r.s.App
	open, close := "<g class=\"brand-mark\">", "</g>"
	if a.HomeHref != "" {
		open = fmt.Sprintf("<a class=\"brand-mark\" href=\"%s\" aria-label=\"%s\">", esc(a.HomeHref), esc(a.ProductName))
		close = "</a>"
	}
	mark := `<g transform="translate(14 8)">` + brand.Logo + "</g>"
	if a.Logo != "" {
		mark = fmt.Sprintf("<image class=\"logo-img\" href=\"%s\" x=\"14\" y=\"8\" width=\"24\" height=\"24\" preserveAspectRatio=\"xMidYMid meet\" aria-hidden=\"true\"/>", esc(a.Logo))
	}
	r.w("%s<rect class=\"hit\" x=\"8\" y=\"4\" width=\"%g\" height=\"32\" rx=\"6\"/>%s"+
		"<text class=\"brand\" x=\"%g\" y=\"25.5\">%s</text>%s\n",
		open, textX-8+textWidth(a.ProductName, 15)+8, mark, textX, esc(a.ProductName), close)
}

// rail draws the vertical icon menu. Rail items are tabs that switch views.
func (r *renderer) rail() {
	s := r.s
	r.w("<nav class=\"rail\" aria-label=\"Views\">\n")
	r.w("<svg class=\"rail-top\" width=\"%d\" height=\"%d\" role=\"tablist\" aria-orientation=\"vertical\" aria-label=\"Views\">\n", RailWidth, len(s.Shell.Rail)*RailItemHeight+8)
	for i, it := range s.Shell.Rail {
		r.railItem(i, it, true)
	}
	r.w("</svg>\n<div class=\"rail-spacer\"></div>\n")
	if len(s.Shell.RailBottom) > 0 {
		r.w("<svg class=\"rail-bottom\" width=\"%d\" height=\"%d\">\n", RailWidth, len(s.Shell.RailBottom)*RailItemHeight+8)
		for i, it := range s.Shell.RailBottom {
			r.railItem(i, it, false)
		}
		r.w("</svg>\n")
	}
	r.w("</nav>\n")
}

func (r *renderer) railItem(i int, it RailItem, top bool) {
	y := 4 + i*RailItemHeight
	label := it.Label
	attrs := ""
	if it.View != "" {
		short := ""
		if top && i < len(r.railShortcut) {
			short = r.railShortcut[i]
			label += " (" + short + ")"
		}
		attrs = fmt.Sprintf("role=\"tab\" aria-selected=\"false\" aria-controls=\"view-%s\" data-view=\"%s\" data-shortcut=\"%s\"", it.View, it.View, short)
	} else {
		attrs = fmt.Sprintf("role=\"button\" data-command=\"%s\"", esc(it.Command))
	}
	r.w("<g class=\"rail-item\" data-rail-id=\"%s\" %s tabindex=\"-1\" aria-label=\"%s\" transform=\"translate(0,%d)\">"+
		"<title>%s</title><rect class=\"hit\" x=\"4\" y=\"2\" width=\"40\" height=\"44\" rx=\"6\"/>"+
		"<rect class=\"indicator\" x=\"0\" y=\"12\" width=\"3\" height=\"24\" rx=\"1.5\"/>%s</g>\n",
		it.ID, attrs, esc(it.Label), y, esc(label), icon(it.Icon, 12, 12, 24))
}

func (r *renderer) view(id string, v View) {
	r.w("<section class=\"view\" id=\"view-%s\" data-view=\"%s\" role=\"tabpanel\" aria-label=\"%s\" hidden>\n<h1 class=\"sr-only\">%s</h1>\n", id, id, esc(v.Label), esc(v.Label))
	if v.Search != nil || len(v.CommandBar) > 0 {
		r.w("<div class=\"commandbar\">")
		if sr := v.Search; sr != nil {
			r.w("<svg class=\"view-search\" height=\"%d\" role=\"search\" aria-label=\"%s\">"+
				"<rect class=\"search-box\" x=\"0\" y=\"%d\" width=\"100%%\" height=\"30\" rx=\"6\"/>%s"+
				"<foreignObject x=\"34\" y=\"%d\" width=\"100%%\" height=\"30\">"+
				"<input xmlns=\"http://www.w3.org/1999/xhtml\" id=\"search-%s\" class=\"view-search-input\" data-view=\"%s\" type=\"search\" placeholder=\"%s\" aria-label=\"%s\" autocomplete=\"off\"/>"+
				"</foreignObject></svg>",
				CommandBarHeight, esc(sr.Placeholder), CommandBarHeight/2-15, icon("search", 10, float64(CommandBarHeight)/2-9, 18), CommandBarHeight/2-15,
				id, id, esc(sr.Placeholder), esc(sr.Placeholder))
		}
		if len(v.CommandBar) > 0 {
			r.toolbar("commandbar-svg", v.CommandBar, CommandBarHeight, esc(v.Label))
		}
		r.w("</div>\n")
	}
	// In a narrow window the panes show one at a time (ADR 0062); this leads
	// back to the one before. The runtime names it.
	if len(v.Panes) > 1 {
		r.w("<div class=\"pane-back\" hidden><button type=\"button\"><svg width=\"18\" height=\"18\" aria-hidden=\"true\"><g transform=\"rotate(180 9 9)\">%s</g></svg><span></span></button></div>\n", icon("chevronRight", 0, 0, 18))
	}
	r.w("<div class=\"panes\">\n")
	for i, p := range v.Panes {
		last := i == len(v.Panes)-1
		style, cls := "", "pane pane-"+p.Type
		if last {
			cls += " fill"
		} else {
			style = fmt.Sprintf(" style=\"width:%dpx\"", p.Width)
		}
		if p.Compose != nil {
			cls += " has-compose"
		}
		if p.Filters != nil {
			cls += " has-filters"
		}
		r.w("<div class=\"%s\" id=\"pane-%s-%s\" data-view=\"%s\" data-pane=\"%s\" role=\"region\" tabindex=\"-1\" aria-label=\"%s\"%s>", cls, id, p.ID, id, p.ID, esc(p.Label), style)
		if p.Type == "nav" || p.Type == "list" || p.Type == "calendar" { // the others draw their own headings
			r.w("<h2 class=\"sr-only pane-heading\">%s</h2>", esc(p.Label))
		}
		if p.Compose != nil || p.Filters != nil {
			r.w("<div class=\"pane-scroll\"><svg class=\"pane-svg\" width=\"100%%\" height=\"100%%\"></svg></div>")
			if p.Filters != nil {
				r.listFilters(p.Filters)
			} else {
				r.compose(p.Compose)
			}
		} else {
			r.w("<svg class=\"pane-svg\" width=\"100%%\" height=\"100%%\"></svg>")
		}
		r.w("</div>\n")
		if !last {
			r.w("<div class=\"splitter\" role=\"separator\" aria-orientation=\"vertical\" tabindex=\"0\" aria-label=\"%s\" "+
				"aria-valuenow=\"%d\" aria-valuemin=\"%d\" aria-valuemax=\"%d\" data-for=\"pane-%s-%s\"></div>\n",
				esc(strings.ReplaceAll(r.messages["resizePane"], "{label}", p.Label)), p.Width, MinPaneWidth, MaxPaneWidth, id, p.ID)
		}
	}
	r.w("</div>\n</section>\n")
}

func (r *renderer) listFilters(filters *ListFilters) {
	r.w("<form class=\"list-filters\" aria-label=\"%s\"><h3>%s</h3><div class=\"filter-fields\">", esc(r.messages["filter"]), esc(r.messages["filter"]))
	for _, f := range filters.Fields {
		r.w("<label data-field=\"%s\"><span>%s</span>", esc(f.Field), esc(f.Label))
		if f.Type == "select" {
			r.w("<select name=\"%s\"><option value=\"\">%s</option></select>", esc(f.Name), esc(r.messages["allOptions"]))
		} else {
			r.w("<input type=\"date\" name=\"%s\">", esc(f.Name))
		}
		r.w("</label>")
	}
	r.w("</div><button type=\"reset\" hidden>%s</button><span class=\"sr-only\" role=\"status\"></span></form>", esc(r.messages["clearFilters"]))
}

// compose draws the message box and send button at the bottom of a detail pane.
func (r *renderer) compose(cp *Compose) {
	cmd := r.s.Commands[cp.Command]
	r.w("<div class=\"compose\" data-command-for=\"%s\"><svg class=\"compose-refs\" height=\"30\" hidden></svg><div class=\"compose-row\">", esc(cp.Command))
	if a := cp.Attach; a != nil {
		r.w("<svg class=\"compose-attach cmd-btn\" width=\"40\" height=\"40\" role=\"button\" tabindex=\"0\" aria-haspopup=\"dialog\" aria-label=\"%s\" data-attach=\"%s\">"+
			"<title>%s</title><rect class=\"hit\" x=\"0\" y=\"0\" width=\"40\" height=\"40\" rx=\"8\"/>"+
			"<circle class=\"attach-ring\" cx=\"20\" cy=\"20\" r=\"11\"/>%s</svg>", esc(a.Label), esc(cp.Command), esc(a.Label), icon("add", 12, 12, 16))
	}
	r.w(""+
		"<svg class=\"compose-field\" height=\"40\"><rect class=\"compose-box\" x=\"1\" y=\"1\" width=\"100%%\" height=\"38\" rx=\"8\"/>"+
		"<foreignObject x=\"12\" y=\"1\" width=\"100%%\" height=\"38\">"+
		"<input xmlns=\"http://www.w3.org/1999/xhtml\" class=\"compose-input\" type=\"text\" maxlength=\"4000\" autocomplete=\"off\" placeholder=\"%s\" aria-label=\"%s\" data-compose=\"%s\"/>"+
		"</foreignObject></svg>"+
		"<svg class=\"compose-send cmd-btn\" width=\"40\" height=\"40\" role=\"button\" tabindex=\"0\" aria-label=\"%s\" data-send=\"%s\">"+
		"<rect class=\"hit\" x=\"0\" y=\"0\" width=\"40\" height=\"40\" rx=\"8\"/>%s</svg></div></div>",
		esc(cp.Placeholder), esc(cp.Placeholder), esc(cp.Command), esc(cmd.Label), esc(cp.Command), icon("send", 10, 10, 20))
}

// toolbar draws a row of icon-and-label command buttons. The runtime
// re-measures labels and repositions buttons after fonts load.
func (r *renderer) toolbar(class string, cmds []string, height int, label string) {
	r.w("<svg class=\"%s toolbar\" height=\"%d\" role=\"toolbar\" aria-label=\"%s\">", class, height, label)
	x := 8.0
	for _, id := range cmds {
		c := r.s.Commands[id]
		w := textWidth(c.Label, FontSize) + 20
		iconPart := ""
		tx := 10.0
		if c.Icon != "" {
			iconPart = icon(c.Icon, 8, float64(height)/2-9, 18)
			w += 24
			tx = 32
		}
		r.w("<g class=\"cmd-btn\" role=\"button\" tabindex=\"0\" data-command=\"%s\" aria-label=\"%s\"%s transform=\"translate(%g,0)\">"+
			"<rect class=\"hit\" x=\"0\" y=\"%g\" width=\"%g\" height=\"32\" rx=\"4\"/>%s<text x=\"%g\" y=\"%g\">%s</text></g>",
			esc(id), esc(c.Label), keyshortcuts(c.Shortcut), x, float64(height)/2-16, w, iconPart, tx, float64(height)/2+4.5, esc(c.Label))
		x += w + 4
	}
	r.w("</svg>")
}

func keyshortcuts(s string) string {
	if s == "" {
		return ""
	}
	return fmt.Sprintf(" aria-keyshortcuts=\"%s\"", esc(strings.ReplaceAll(s, "Ctrl+", "Control+")))
}

func (r *renderer) statusBar() {
	sb := r.s.Shell.StatusBar
	r.w("<footer class=\"statusbar\" role=\"status\" aria-live=\"polite\">")
	if sb != nil {
		r.statusSide("statusbar-left", sb.Left, sb.Source)
		r.w("<div class=\"menubar-spacer\"></div>")
		r.statusSide("statusbar-right", sb.Right, sb.Source)
	}
	r.w("</footer>\n")
}

func (r *renderer) statusSide(class string, items []StatusItem, source string) {
	r.w("<svg class=\"%s\" height=\"%d\" data-source=\"%s\">", class, StatusBarHeight, esc(source))
	for _, it := range items {
		tone := it.Tone
		if tone == "" {
			tone = "neutral"
		}
		r.w("<g class=\"status-item tone-%s\">", tone)
		if it.Icon != "" {
			r.b.WriteString(icon(it.Icon, 0, 4, 16))
		}
		r.w("<text y=\"16\" data-bind=\"%s\"></text></g>", esc(it.Text))
	}
	if class == "statusbar-left" {
		r.w("<g class=\"status-item status-pending tone-accent\" hidden><text y=\"16\"></text></g>")
	}
	r.w("</svg>")
}

// overlay holds the drop-down menus and toasts, above every pane.
func (r *renderer) overlay() {
	r.w("<svg class=\"overlay\" id=\"overlay\">\n")
	for _, m := range r.s.Shell.MenuBar {
		r.menuPopup(m)
	}
	r.w("</svg>\n")
	// Messages stay in the window, whatever scrolls under them.
	r.w("<svg class=\"overlay toast-layer\"><g id=\"toasts\" role=\"status\" aria-live=\"polite\"></g></svg>\n")
}

func (r *renderer) menuPopup(m Menu) {
	labelW, shortW := 0.0, 0.0
	for _, it := range m.Items {
		if it.Separator {
			continue
		}
		c := r.s.Commands[it.Command]
		labelW = max(labelW, textWidth(c.Label, FontSize))
		shortW = max(shortW, textWidth(c.Shortcut, 12))
	}
	width := max(200, 40+labelW+32+shortW+16)
	r.w("<g class=\"menu-popup\" id=\"menu-%s\" role=\"menu\" aria-label=\"%s\" data-menu=\"%s\" hidden>", m.ID, esc(m.Label), m.ID)
	y := 6.0
	var items strings.Builder
	for _, it := range m.Items {
		if it.Separator {
			fmt.Fprintf(&items, "<line class=\"menu-sep\" x1=\"8\" x2=\"%g\" y1=\"%g\" y2=\"%g\"/>", width-8, y+4, y+4)
			y += 9
			continue
		}
		c := r.s.Commands[it.Command]
		ic := ""
		if c.Icon != "" {
			ic = icon(c.Icon, 12, 6, 18)
		}
		fmt.Fprintf(&items, "<g class=\"menu-item\" role=\"menuitem\" tabindex=\"-1\" data-command=\"%s\" aria-label=\"%s\"%s transform=\"translate(0,%g)\">"+
			"<rect class=\"hit\" x=\"4\" y=\"0\" width=\"%g\" height=\"%d\" rx=\"4\"/>%s<text x=\"40\" y=\"19.5\">%s</text> "+
			"<text class=\"shortcut\" x=\"%g\" y=\"19.5\" text-anchor=\"end\">%s</text></g>",
			esc(it.Command), esc(strings.TrimSuffix(c.Label+", "+c.Shortcut, ", ")), keyshortcuts(c.Shortcut), y, width-8, MenuItemHeight, ic, esc(c.Label), width-16, esc(c.Shortcut))
		y += MenuItemHeight
	}
	r.w("<rect class=\"menu-card\" x=\"0\" y=\"0\" width=\"%g\" height=\"%g\" rx=\"8\"/>%s</g>\n", width, y+6, items.String())
}

func (r *renderer) viewOrder() []string {
	seen := map[string]bool{}
	var order []string
	for _, it := range r.s.Shell.Rail {
		if it.View != "" && !seen[it.View] {
			seen[it.View] = true
			order = append(order, it.View)
		}
	}
	for _, id := range sortedKeys(r.s.Views) {
		if !seen[id] {
			order = append(order, id)
		}
	}
	return order
}

// config is the JSON the runtime reads: the spec, the rail order, messages, and preview data.
func (r *renderer) config(opt Options) ([]byte, error) {
	type railNav struct {
		View     string `json:"view"`
		Shortcut string `json:"shortcut"`
	}
	var nav []railNav
	for i, it := range r.s.Shell.Rail {
		if it.View != "" && i < len(r.railShortcut) {
			nav = append(nav, railNav{it.View, r.railShortcut[i]})
		}
	}
	cfg := map[string]any{
		"spec":      r.s,
		"viewOrder": r.viewOrder(),
		"railNav":   nav,
		"messages":  r.messages,
		"mode":      "live",
		"dev":       r.dev,
		"apiBase":   opt.APIBase,
	}
	if opt.Roles != nil {
		cfg["roles"] = opt.Roles
	}
	if len(opt.Preview) > 0 {
		cfg["mode"] = "preview"
		cfg["preview"] = opt.Preview
	}
	return json.Marshal(cfg)
}

func (r *renderer) themeCSS() string {
	var b strings.Builder
	b.WriteString("/* Generated by uigen from the spec's theme. Do not edit. */\n")
	fmt.Fprintf(&b, ":root {\n  --menubar-h: %dpx;\n  --commandbar-h: %dpx;\n  --rail-w: %dpx;\n  --statusbar-h: %dpx;\n  --font-size: %dpx;\n}\n",
		MenuBarHeight, CommandBarHeight, RailWidth, StatusBarHeight, FontSize)
	for _, theme := range []string{"dark", "light"} {
		t := r.s.TokensResolved(theme)
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintf(&b, "html[data-theme=\"%s\"] {\n  color-scheme: %s;\n", theme, theme)
		for _, k := range keys {
			fmt.Fprintf(&b, "  --%s: %s;\n", kebab(k), t[k])
		}
		b.WriteString("}\n")
	}
	return b.String()
}

func kebab(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= 'A' && c <= 'Z' {
			b.WriteByte('-')
			c += 'a' - 'A'
		}
		b.WriteRune(c)
	}
	return b.String()
}
