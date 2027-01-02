// Package demo generates the demo start page: a tile for each development
// user, which opens the clerk workspace signed in as that user, and tiles for
// the court forms and the public portal. The court forms page lists use cases,
// each opening its packet on the filing page or marked as planned.
//
// The demo is a development aid. Users come from the preview data's
// development users, their role names and descriptions from the roles file,
// and packet titles from the form definitions, so nothing is written twice.
package demo

import (
	"bytes"
	_ "embed"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"openxcms/internal/forms"
	"openxcms/internal/uigen"
	"openxcms/ui/brand"
)

//go:embed demo.css
var css []byte

//go:embed form-finder.js
var formFinderJS []byte

// Spec is a demo page definition (ui/demo/*.yaml).
type Spec struct {
	DemoSpec     int    `yaml:"demoSpec"`
	Title        string `yaml:"title"`
	Heading      string `yaml:"heading"`
	Intro        string `yaml:"intro"`
	UsersHeading string `yaml:"usersHeading"`
	MoreHeading  string `yaml:"moreHeading"`
	More         []Tile `yaml:"more"`
	Forms        struct {
		Title    string    `yaml:"title"`
		Heading  string    `yaml:"heading"`
		Intro    string    `yaml:"intro"`
		UseCases []UseCase `yaml:"useCases"`
		// Library lists every form of the research collection (ADR 0034)
		// by practice area, each drawn as its fictional completed example.
		Library struct {
			Heading string        `yaml:"heading"`
			Intro   string        `yaml:"intro"`
			Areas   []LibraryArea `yaml:"areas"`
		} `yaml:"library"`
	} `yaml:"forms"`
}

// Tile is a start page tile other than a user: a link, or planned.
type Tile struct {
	ID          string `yaml:"id"`
	Icon        string `yaml:"icon"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Href        string `yaml:"href"`
	Planned     bool   `yaml:"planned"`
}

// UseCase is one thing a filer may need to do. It opens a packet, or is
// planned. A packet's title and description are the defaults.
type UseCase struct {
	Area        string `yaml:"area"`
	Packet      string `yaml:"packet"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Planned     bool   `yaml:"planned"`
}

// LibraryArea is one practice area of the form library: the folder of
// its examples (docs/research/legal-forms/examples/<folder>) and its heading.
type LibraryArea struct {
	Folder string `yaml:"folder"`
	Title  string `yaml:"title"`
}

// Example is a fictional completed form of the research collection, in
// the folder of its practice area.
type Example struct {
	Folder string
	Doc    forms.Completed
}

// LoadExamples reads every <folder>/<code>.form in dir.
func LoadExamples(dir string) ([]Example, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*", "*"+forms.FormExt))
	if err != nil {
		return nil, err
	}
	var out []Example
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		doc, err := forms.ReadCompleted(raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, Example{Folder: filepath.Base(filepath.Dir(p)), Doc: doc})
	}
	return out, nil
}

// User is a development user, as in the preview data's /api/v1/dev/users.
type User struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	Initials    string `json:"initials"`
	RoleTitle   string `json:"roleTitle"`
	Role        string `json:"role"`
	AvatarURL   string `json:"avatarUrl"`
}

// Messages are the pages' own texts. A catalog translates them with the spec's texts.
var Messages = map[string]string{
	"finderLabel":       "Find the right forms",
	"finderHint":        "Describe what you want to do using fictional details only. Your question is sent to OpenRouter to look for demo packets.",
	"finderSample":      "Example: I want to report how I managed someone’s finances as their conservator.",
	"finderSubmit":      "Find forms",
	"finderSearching":   "Looking for demo packets…",
	"finderFound":       "Suggested demo packets",
	"finderNoMatch":     "No demo packet matched. Try describing your goal another way or browse the list below.",
	"finderBusy":        "The form finder is busy. Try again in a moment.",
	"finderUnavailable": "The form finder is unavailable. You can browse the packets below.",

	"filedWith":     "Filed with: {packets}",
	"issuedWith":    "Issued by the court with: {packets}",
	"signedByJudge": "Signed by the judge on the order page",

	"fictional":  "Everything here is fictional test data for OPEN x CMS development. Do not enter real information.",
	"comingSoon": "Coming soon",
	"demo":       "Demo",
}

// Options configure the generated pages.
type Options struct {
	WorkspaceHref string // the clerk workspace, such as /workspace/
	FormsHref     string // the court forms filing page, such as /workspace/forms/
	HomeHref      string // the logo and product name link here; empty for none
	Lang          string // the page's language, such as en or es
	Catalog       map[string]string
	// Examples are drawn on the forms page's library, one SVG each.
	Examples []Example
}

var (
	reCode    = regexp.MustCompile(`^[A-Z][A-Z0-9-]*$`)
	reID      = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	reSafeURL = regexp.MustCompile(`^(/|\./|\.\./|https://)[^"'<>\s]*$|^[a-z0-9][^"'<>\s:]*$`)
)

// Load reads and checks a demo spec.
func Load(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var s Spec
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if s.DemoSpec != 1 {
		return nil, fmt.Errorf("%s: demoSpec must be 1", path)
	}
	if s.Title == "" || s.Heading == "" || s.Forms.Title == "" || s.Forms.Heading == "" {
		return nil, fmt.Errorf("%s: title, heading, forms.title, and forms.heading are required", path)
	}
	seen := map[string]bool{}
	for i, t := range s.More {
		switch {
		case !reID.MatchString(t.ID) || seen[t.ID]:
			return nil, fmt.Errorf("%s: more[%d]: id %q must be unique, lowercase letters, digits, and dashes", path, i, t.ID)
		case t.Title == "" || t.Description == "":
			return nil, fmt.Errorf("%s: more[%d]: title and description are required", path, i)
		case t.Planned == (t.Href != ""):
			return nil, fmt.Errorf("%s: more[%d]: give an href or mark it planned, not both", path, i)
		case t.Href != "" && !reSafeURL.MatchString(t.Href):
			return nil, fmt.Errorf("%s: more[%d]: href %q must be a relative path, a site path, or an https:// address", path, i, t.Href)
		case t.Icon != "" && icons[t.Icon] == "":
			return nil, fmt.Errorf("%s: more[%d]: unknown icon %q", path, i, t.Icon)
		}
		seen[t.ID] = true
	}
	folders := map[string]bool{}
	for i, a := range s.Forms.Library.Areas {
		if !reID.MatchString(a.Folder) || folders[a.Folder] || a.Title == "" {
			return nil, fmt.Errorf("%s: forms.library.areas[%d]: needs a unique folder and a title", path, i)
		}
		folders[a.Folder] = true
	}
	if len(s.Forms.Library.Areas) > 0 && s.Forms.Library.Heading == "" {
		return nil, fmt.Errorf("%s: forms.library.heading is required", path)
	}
	for i, u := range s.Forms.UseCases {
		switch {
		case u.Area == "":
			return nil, fmt.Errorf("%s: forms.useCases[%d]: area is required", path, i)
		case u.Planned == (u.Packet != ""):
			return nil, fmt.Errorf("%s: forms.useCases[%d]: name a packet or mark it planned, not both", path, i)
		case u.Planned && (u.Title == "" || u.Description == ""):
			return nil, fmt.Errorf("%s: forms.useCases[%d]: a planned use case needs a title and description", path, i)
		}
	}
	return &s, nil
}

// Generate renders the start page (index.html), the court forms page
// (forms/index.html), and their style sheet. Every user needs a role in
// roles, and every packet a use case names must be in lib.
func Generate(s *Spec, users []User, roles *uigen.Roles, lib *forms.Library, opt Options) (map[string][]byte, error) {
	if opt.Lang == "" {
		opt.Lang = "en"
	}
	for name, u := range map[string]string{"workspace": opt.WorkspaceHref, "forms": opt.FormsHref, "home": opt.HomeHref} {
		if u != "" && !reSafeURL.MatchString(u) {
			return nil, fmt.Errorf("%s link %q must be a relative path, a site path, or an https:// address", name, u)
		}
	}
	if len(users) == 0 {
		return nil, fmt.Errorf("no development users")
	}
	tr := func(s string) string {
		if t := opt.Catalog[s]; t != "" {
			return t
		}
		return s
	}
	msg := func(key string, args ...string) string {
		t := tr(Messages[key])
		for i := 0; i+1 < len(args); i += 2 {
			t = strings.ReplaceAll(t, "{"+args[i]+"}", args[i+1])
		}
		return t
	}
	esc := html.EscapeString

	// The start page.
	var b strings.Builder
	fmt.Fprintf(&b, `<section aria-labelledby="users-title"><h2 id="users-title">%s</h2><ul class="tiles">`+"\n", esc(tr(s.UsersHeading)))
	for _, u := range users {
		role, ok := roles.Roles[u.Role]
		if !ok {
			return nil, fmt.Errorf("user %s has role %q, which the roles file does not define", u.DisplayName, u.Role)
		}
		href := opt.WorkspaceHref + "?as=" + url.QueryEscape(u.UserID)
		avatar := fmt.Sprintf(`<span class="avatar" aria-hidden="true">%s</span>`, esc(u.Initials))
		if u.AvatarURL != "" {
			src := u.AvatarURL
			if !strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "https://") {
				src = opt.WorkspaceHref + src
			}
			if !reSafeURL.MatchString(src) {
				return nil, fmt.Errorf("user %s: avatar %q is not a safe address", u.DisplayName, u.AvatarURL)
			}
			avatar = fmt.Sprintf(`<img class="avatar" src="%s" alt="" width="48" height="48">`, esc(src))
		}
		// Several users share a role, so the tile is titled by the user's own
		// job title, such as Civil clerk, and names the role below it.
		title, who := tr(u.RoleTitle), u.DisplayName+" · "+tr(role.Label)
		if title == "" {
			title, who = tr(role.Label), u.DisplayName
		}
		fmt.Fprintf(&b, `<li><a class="tile" href="%s" data-user-id="%s">%s<span class="tile-text"><span class="tile-title">%s</span><span class="tile-who">%s</span><span class="tile-desc">%s</span></span></a></li>`+"\n",
			esc(href), esc(u.UserID), avatar, esc(title), esc(who), esc(tr(role.Description)))
	}
	b.WriteString("</ul></section>\n")
	if len(s.More) > 0 {
		fmt.Fprintf(&b, `<section aria-labelledby="more-title"><h2 id="more-title">%s</h2><ul class="tiles">`+"\n", esc(tr(s.MoreHeading)))
		for _, t := range s.More {
			b.WriteString(card(t.ID, icons[t.Icon], tr(t.Title), tr(t.Description), t.Href, t.Planned, msg("comingSoon")))
		}
		b.WriteString("</ul></section>\n")
	}
	start := page(opt, "", tr(s.Title), tr(s.Heading), tr(s.Intro), msg("fictional"), "", b.String())

	// The court forms page, grouped by area in the order areas first appear.
	var f strings.Builder
	fmt.Fprintf(&f, `<form id="form-finder" class="form-finder" action="/workspace/api/v1/public/form-finder" method="post" hidden
  data-searching="%s" data-found="%s" data-no-match="%s" data-busy="%s" data-unavailable="%s">
  <label for="finder-prompt">%s</label>
  <p id="finder-hint">%s</p>
  <textarea id="finder-prompt" name="prompt" aria-describedby="finder-hint" placeholder="%s" maxlength="600" required></textarea>
  <button type="submit">%s</button>
  <p role="status"></p>
  <ul class="tiles"></ul>
</form>
<script src="form-finder.js" defer></script>
`, esc(msg("finderSearching")), esc(msg("finderFound")), esc(msg("finderNoMatch")), esc(msg("finderBusy")), esc(msg("finderUnavailable")),
		esc(msg("finderLabel")), esc(msg("finderHint")), esc(msg("finderSample")), esc(msg("finderSubmit")))
	var areas []string
	byArea := map[string][]UseCase{}
	for _, u := range s.Forms.UseCases {
		if _, ok := byArea[u.Area]; !ok {
			areas = append(areas, u.Area)
		}
		byArea[u.Area] = append(byArea[u.Area], u)
	}
	for ai, area := range areas {
		fmt.Fprintf(&f, `<section aria-labelledby="area-%d"><h2 id="area-%d">%s</h2><ul class="tiles">`+"\n", ai, ai, esc(tr(area)))
		for _, u := range byArea[area] {
			title, desc, href := u.Title, u.Description, ""
			if u.Packet != "" {
				p, ok := lib.Packet(u.Packet)
				if !ok {
					return nil, fmt.Errorf("use case %q names packet %q, which is not defined", area, u.Packet)
				}
				if title == "" {
					title = p.Title
				}
				if desc == "" {
					desc = p.Description
				}
				href = opt.FormsHref + "#packet=" + url.QueryEscape(p.Code)
			}
			f.WriteString(card(u.Packet, icons["forms"], tr(title), tr(desc), href, u.Planned, msg("comingSoon")))
		}
		f.WriteString("</ul></section>\n")
	}
	extra := map[string][]byte{}
	if len(s.Forms.Library.Areas) > 0 {
		lib, files, err := library(s, lib, opt, tr, msg)
		if err != nil {
			return nil, err
		}
		f.WriteString(lib)
		for k, v := range files {
			extra[k] = v
		}
	}
	back := ""
	if len(s.More) > 0 {
		back = `<a class="bar-link" href="../">` + esc(msg("demo")) + `</a>`
	}
	formsPage := page(opt, "../", tr(s.Forms.Title), tr(s.Forms.Heading), tr(s.Forms.Intro), msg("fictional"), back, f.String())

	out := map[string][]byte{"index.html": []byte(start), "forms/index.html": []byte(formsPage), "demo.css": css, "forms/form-finder.js": formFinderJS}
	for k, v := range extra {
		out[k] = v
	}
	return out, nil
}

// library lists every example form by practice area, and draws each as
// forms/examples/<code>.svg. Each entry says how the form is used: filed
// with a packet, issued by the court with one, or signed on the order page.
func library(s *Spec, lib *forms.Library, opt Options, tr func(string) string, msg func(string, ...string) string) (string, map[string][]byte, error) {
	esc := html.EscapeString
	filed, issued, signed := map[string][]string{}, map[string][]string{}, map[string]bool{}
	for _, p := range lib.Packets {
		for _, pf := range p.Forms {
			if p.Order != nil {
				signed[pf.Form] = true
			} else {
				filed[pf.Form] = append(filed[pf.Form], tr(p.Title))
			}
		}
		for _, is := range p.Issues {
			if !slices.Contains(filed[is.Form], tr(p.Title)) {
				issued[is.Form] = append(issued[is.Form], tr(p.Title))
			}
		}
	}
	byFolder := map[string][]forms.Completed{}
	files := map[string][]byte{}
	for _, ex := range opt.Examples {
		f := lib.Forms[ex.Doc.Name]
		if f == nil || !reCode.MatchString(ex.Doc.Name) {
			return "", nil, fmt.Errorf("example %s has no form definition", ex.Doc.Name)
		}
		svg, _, err := ex.Doc.Render(lib, nil)
		if err != nil {
			return "", nil, fmt.Errorf("example %s: %w", ex.Doc.Name, err)
		}
		files["forms/examples/"+ex.Doc.Name+".svg"] = []byte(svg)
		byFolder[ex.Folder] = append(byFolder[ex.Folder], ex.Doc)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<section class="library" aria-labelledby="library-title"><h2 id="library-title">%s</h2><p>%s</p>`+"\n", esc(tr(s.Forms.Library.Heading)), esc(tr(s.Forms.Library.Intro)))
	for ai, a := range s.Forms.Library.Areas {
		docs := byFolder[a.Folder]
		slices.SortFunc(docs, func(x, y forms.Completed) int { return strings.Compare(x.Name, y.Name) })
		fmt.Fprintf(&b, `<h3 id="library-%d">%s <span class="count">(%d)</span></h3><ul class="form-list" aria-labelledby="library-%d">`+"\n", ai, esc(tr(a.Title)), len(docs), ai)
		for _, d := range docs {
			f := lib.Forms[d.Name]
			var uses []string
			if p := filed[d.Name]; len(p) > 0 {
				uses = append(uses, msg("filedWith", "packets", strings.Join(p, "; ")))
			}
			if p := issued[d.Name]; len(p) > 0 {
				uses = append(uses, msg("issuedWith", "packets", strings.Join(p, "; ")))
			}
			if signed[d.Name] {
				uses = append(uses, msg("signedByJudge"))
			}
			fmt.Fprintf(&b, `<li><a href="examples/%s.svg"><span class="code">%s</span> %s</a><span class="form-use">%s</span></li>`+"\n",
				esc(d.Name), esc(d.Name), esc(tr(f.Title)), esc(strings.Join(uses, " · ")))
		}
		b.WriteString("</ul>\n")
	}
	b.WriteString("</section>\n")
	return b.String(), files, nil
}

// card is one tile: a link, or a planned tile that cannot be opened.
func card(id, icon, title, desc, href string, planned bool, soon string) string {
	esc := html.EscapeString
	data := ""
	if id != "" {
		data = ` data-id="` + esc(id) + `"`
	}
	ic := ""
	if icon != "" {
		ic = `<span class="tile-icon" aria-hidden="true">` + icon + `</span>`
	}
	body := fmt.Sprintf(`%s<span class="tile-text"><span class="tile-title">%s</span><span class="tile-desc">%s</span>`, ic, esc(title), esc(desc))
	if planned {
		return fmt.Sprintf(`<li><div class="tile planned"%s>%s<span class="soon">%s</span></span></div></li>`+"\n", data, body, esc(soon))
	}
	return fmt.Sprintf(`<li><a class="tile" href="%s"%s>%s</span></a></li>`+"\n", esc(href), data, body)
}

func page(opt Options, up, title, heading, intro, fictional, barLink, body string) string {
	esc := html.EscapeString
	mark := brand.Logo + `<span>OPEN x CMS</span>`
	if opt.HomeHref != "" {
		mark = `<a class="brand" href="` + esc(opt.HomeHref) + `">` + mark + `</a>`
	} else {
		mark = `<span class="brand">` + mark + `</span>`
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" data-theme="dark">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s · OPEN x CMS</title>
<link rel="stylesheet" href="%sdemo.css">
%s
</head>
<body>
<header class="bar">%s<span class="bar-title">%s</span><span class="bar-spacer"></span>%s</header>
<main id="main">
<h1>%s</h1>
<p>%s</p>
<p class="fictional">%s</p>
%s</main>
</body>
</html>
`, esc(opt.Lang), esc(title), up, brand.ThemeScript, mark, esc(title), barLink, esc(heading), esc(intro), esc(fictional), body)
}

// icons are 24×24 outline glyphs for tiles.
var icons = map[string]string{
	"forms":       `<svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"><path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4M9 12h6M9 15.5h6M9 19h4"/></svg>`,
	"supervision": `<svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="9" cy="8" r="3.5"/><path d="M3 20c0-3.5 2.7-6 6-6s6 2.5 6 6M15 11l2.2 2.2L21 9"/></svg>`,
	"counsel":     `<svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M4 8h16v11H4zM9 8V5h6v3M4 13h16M12 12v2"/></svg>`,
	"portal":      `<svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.7 3.6 5.7 3.6 9s-1.1 6.3-3.6 9c-2.5-2.7-3.6-5.7-3.6-9S9.5 5.7 12 3z"/></svg>`,
}
