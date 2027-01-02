// Package portal generates the public portal: a search page in the style of
// a web search engine, with suggestions on every keypress, a results page,
// full-page records for cases, parties, hearings, and protective orders, and
// an advanced search. The pages read only the public API
// (schemas/public.openapi.yaml), which serves the public projection.
package portal

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"openxcms/ui/brand"
)

//go:embed runtime/portal.js
var runtimeJS []byte

//go:embed runtime/portal.css
var runtimeCSS []byte

// Spec is a portal definition (ui/portal/*.yaml).
type Spec struct {
	PortalSpec  int          `yaml:"portalSpec"`
	State       string       `yaml:"state"`
	Title       string       `yaml:"title"`
	TimeZone    string       `yaml:"timeZone"`
	SearchTypes []SearchType `yaml:"searchTypes"`
}

// SearchType is one choice of the advanced search's "Search by" list.
type SearchType struct {
	Type        string `yaml:"type" json:"type"`
	Label       string `yaml:"label" json:"label"`
	Placeholder string `yaml:"placeholder" json:"placeholder"`
}

// Kinds the public API searches.
var Kinds = []string{"case", "party", "hearing", "po"}

// Messages are the portal's own texts. A catalog keyed by English text
// translates them, and the spec's texts.
var Messages = map[string]string{
	"searchLabel":       "Search cases, parties, hearings, and protective orders",
	"searchPlaceholder": "Case number, name, or PO #",
	"search":            "Search",
	"advanced":          "Advanced Search",
	"fictional":         "Fictional test data for OPEN x CMS development. Not a real court.",
	"poweredBy":         "Powered by",
	"suggestions":       "{n} suggestions. Use the up and down arrows to choose one.",
	"noSuggestions":     "No suggestions.",
	"kind.case":         "Case",
	"kind.party":        "Party",
	"kind.hearing":      "Hearing",
	"kind.po":           "Protective order",
	"resultsFor":        "Results for “{q}”",
	"resultCount":       "{n} results",
	"resultCountOne":    "1 result",
	"resultsCapped":     "Showing the first {shown} of {n} results. Add words, or use Advanced Search, to narrow them.",
	"noResults":         "No public records match “{q}”.",
	"noResultsHint":     "Check the spelling, or try a case number or fewer words. Confidential records, such as family and guardianship cases, are not available on this portal.",
	"county":            "{county} County",
	"filed":             "Filed {date}",
	"issued":            "Issued {date}",
	"expires":           "Expires {date}",
	"roleIn":            "{role} in {case}",
	"andMore":           "and {n} more",
	"loading":           "Loading…",
	"loadFailed":        "The portal could not load this. Check your connection and try again.",
	"notFound":          "Record not found",
	"notFoundText":      "No public record matches this address.",
	"caseNumber":        "Case number",
	"caseType":          "Case type",
	"status":            "Status",
	"filedOn":           "Filed",
	"countyLabel":       "County",
	"judge":             "Judicial officer",
	"parties":           "Parties",
	"name":              "Name",
	"role":              "Role",
	"hearings":          "Hearings",
	"noHearings":        "No hearings.",
	"nextDate":          "Next court date",
	"addToCalendar":     "Add to my calendar",
	"dateMayChange":     "Dates can change. Check this page again the day before.",
	"dateTime":          "Date and time",
	"hearing":           "Hearing",
	"courtroom":         "Courtroom",
	"docket":            "Docket",
	"entryNumber":       "No.",
	"date":              "Date",
	"entry":             "Entry",
	"cases":             "Cases",
	"caption":           "Caption",
	"case":              "Case",
	"poTitle":           "Protective order {number}",
	"orderNumber":       "Order number",
	"orderType":         "Order type",
	"issuedOn":          "Issued",
	"expiresOn":         "Expires",
	"poPrivacy":         "To protect the people involved, the portal does not show their names or the case the order was issued in.",
	"advancedTitle":     "Advanced Search",
	"searchBy":          "Search by",
	"searchText":        "Search text",
	"filedFrom":         "File date from",
	"filedTo":           "To",
	"allCounties":       "All counties",
	"needCriteria":      "Enter search text, a file date, or a county.",
	"badRange":          "The file date “To” is before “From”.",
	"records":           "{n} records",
	"recordsOne":        "1 record",
	"recordsCapped":     "Showing the first {shown} of {n} records. Narrow the search to see the rest.",
	"noRecords":         "No public records match this search.",
	"latestCase":        "Latest case",
	"otherCases":        "Other cases",
}

// Options configure the generated pages.
type Options struct {
	APIBase  string // prefix for API paths, such as /workspace
	HomeHref string // the footer's OPEN x CMS mark links here; empty for none
	Lang     string
	Catalog  map[string]string
}

var reSafeURL = regexp.MustCompile(`^(/|\./|\.\./|https://)[^"'<>\s]*$|^[a-z0-9][^"'<>\s:]*$`)

// Load reads and checks a portal spec.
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
	if s.PortalSpec != 1 {
		return nil, fmt.Errorf("%s: portalSpec must be 1", path)
	}
	if s.State == "" || s.Title == "" {
		return nil, fmt.Errorf("%s: state and title are required", path)
	}
	if s.TimeZone == "" {
		return nil, fmt.Errorf("%s: timeZone is required (the court calendar's IANA zone)", path)
	}
	if _, err := time.LoadLocation(s.TimeZone); err != nil {
		return nil, fmt.Errorf("%s: timeZone: %w", path, err)
	}
	if len(s.SearchTypes) == 0 {
		return nil, fmt.Errorf("%s: searchTypes needs at least one type", path)
	}
	seen := map[string]bool{}
	for i, t := range s.SearchTypes {
		known := false
		for _, k := range Kinds {
			known = known || k == t.Type
		}
		if !known || seen[t.Type] {
			return nil, fmt.Errorf("%s: searchTypes[%d]: type %q must be one of %s, once", path, i, t.Type, strings.Join(Kinds, ", "))
		}
		if t.Label == "" {
			return nil, fmt.Errorf("%s: searchTypes[%d]: label is required", path, i)
		}
		seen[t.Type] = true
	}
	return &s, nil
}

// Generate renders index.html (search, results, and records), advanced/index.html,
// and the shared portal.js and portal.css.
func Generate(s *Spec, opt Options) (map[string][]byte, error) {
	if opt.Lang == "" {
		opt.Lang = "en"
	}
	if opt.HomeHref != "" && !reSafeURL.MatchString(opt.HomeHref) {
		return nil, fmt.Errorf("home link %q must be a relative path, a site path, or an https:// address", opt.HomeHref)
	}
	if opt.APIBase != "" && (!strings.HasPrefix(opt.APIBase, "/") || strings.HasSuffix(opt.APIBase, "/") || !reSafeURL.MatchString(opt.APIBase)) {
		return nil, fmt.Errorf("api base %q must start with / and not end with /", opt.APIBase)
	}
	tr := func(t string) string {
		if v := opt.Catalog[t]; v != "" {
			return v
		}
		return t
	}
	msgs := map[string]string{}
	for k, v := range Messages {
		msgs[k] = tr(v)
	}
	types := make([]SearchType, len(s.SearchTypes))
	for i, t := range s.SearchTypes {
		types[i] = SearchType{Type: t.Type, Label: tr(t.Label), Placeholder: tr(t.Placeholder)}
	}
	sum := sha256.Sum256(append(append([]byte{}, runtimeJS...), runtimeCSS...))
	ver := hex.EncodeToString(sum[:])[:10]
	state, title := tr(s.State), tr(s.Title)
	esc := html.EscapeString
	m := func(k string) string { return esc(msgs[k]) }

	page := func(kind, up, body string) (string, error) {
		cfg := map[string]any{"apiBase": opt.APIBase, "lang": opt.Lang, "timeZone": s.TimeZone, "page": kind, "root": up,
			"state": state, "title": title, "messages": msgs, "types": types}
		raw, err := json.Marshal(cfg)
		if err != nil {
			return "", err
		}
		cfgText := strings.NewReplacer("<", `<`, ">", `>`, "&", `&`).Replace(string(raw))
		mark := brand.Logo + `<span>OPEN x CMS</span>`
		if opt.HomeHref != "" {
			mark = `<a class="foot-brand" href="` + esc(opt.HomeHref) + `">` + mark + `</a>`
		} else {
			mark = `<span class="foot-brand">` + mark + `</span>`
		}
		return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" data-theme="dark">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s · %s</title>
<link rel="stylesheet" href="%sportal.css?v=%s">
%s
<script id="portal-config" type="application/json">%s</script>
<script defer src="%sportal.js?v=%s"></script>
</head>
<body class="page-%s">
%s
<footer class="portal-foot"><span class="foot-powered">%s</span> %s<span class="foot-note">%s</span></footer>
</body>
</html>
`, esc(opt.Lang), esc(title), esc(state), up, ver, brand.ThemeScript, cfgText, up, ver, kind, body, m("poweredBy"), mark, m("fictional")), nil
	}

	nameLink := func(href string) string {
		return `<a class="portal-name" id="portal-name" href="` + href + `"><span class="state">` + esc(state) + `</span> <span class="title">` + esc(title) + `</span></a>`
	}
	searchBody := fmt.Sprintf(`<header class="portal-head">
<div class="name-wrap">%s</div>
<form class="search" id="search-form" role="search" action="./" method="get">
<div class="search-row">
<div class="combo">
<label class="sr-only" for="q">%s</label>
<input id="q" name="q" type="search" autocomplete="off" spellcheck="false" maxlength="200" placeholder="%s">
<ul class="suggest" id="suggest" role="listbox" aria-label="%s" hidden></ul>
</div>
<button class="btn primary" type="submit">%s</button>
</div>
<a class="advanced-link" href="advanced/">%s</a>
<div class="sr-only" id="suggest-status" role="status" aria-live="polite"></div>
</form>
</header>
<main id="main" tabindex="-1"></main>`, nameLink("./"), m("searchLabel"), m("searchPlaceholder"), m("searchLabel"), m("search"), m("advanced"))

	var opts strings.Builder
	for _, t := range types {
		fmt.Fprintf(&opts, `<option value="%s">%s</option>`, esc(t.Type), esc(t.Label))
	}
	advancedBody := fmt.Sprintf(`<header class="portal-head">
<div class="name-wrap">%s</div>
<form class="advanced" id="advanced-form" role="search" action="./" method="get" novalidate aria-labelledby="advanced-title">
<h1 class="sr-only" id="advanced-title">%s</h1>
<div class="field"><label for="a-type">%s</label><select id="a-type" name="type">%s</select></div>
<div class="field grow"><label for="a-q">%s</label><input id="a-q" name="q" type="search" autocomplete="off" maxlength="200"></div>
<div class="field"><label for="a-from">%s</label><input id="a-from" name="filedFrom" type="date"></div>
<div class="field"><label for="a-to">%s</label><input id="a-to" name="filedTo" type="date"></div>
<div class="field"><label for="a-county">%s</label><select id="a-county" name="county"><option value="">%s</option></select></div>
<div class="field"><button class="btn primary" type="submit">%s</button></div>
<p class="form-error" id="a-error" role="alert" hidden></p>
</form>
</header>
<main id="main" tabindex="-1"></main>`, nameLink("../"), m("advancedTitle"), m("searchBy"), opts.String(), m("searchText"),
		m("filedFrom"), m("filedTo"), m("countyLabel"), m("allCounties"), m("search"))

	index, err := page("search", "", searchBody)
	if err != nil {
		return nil, err
	}
	advanced, err := page("advanced", "../", advancedBody)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		"index.html":          []byte(index),
		"advanced/index.html": []byte(advanced),
		"portal.js":           runtimeJS,
		"portal.css":          runtimeCSS,
	}, nil
}
