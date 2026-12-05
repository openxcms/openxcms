// Package splash generates the openxcms.org home page from a splash spec
// (ui/splash/splash.yaml): what OPEN x CMS is, why it is free and
// vendor-neutral, how it keeps the record secure and auditable, and links to
// try it, read the documentation, and download it.
//
// The page is static HTML and CSS with no script and no external requests.
// Every text comes from the spec and passes through a translation catalog.
package splash

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"openxcms/ui/brand"
)

//go:embed splash.css
var css []byte

//go:embed splash.html
var pageHTML string

// Point is a titled paragraph, with an optional icon.
type Point struct {
	Icon  string `yaml:"icon"`
	Title string `yaml:"title"`
	Text  string `yaml:"text"`
}

// Section is a band of the page: a kicker, a heading, a lead, and points.
type Section struct {
	ID      string  `yaml:"id"`
	Kicker  string  `yaml:"kicker"`
	Heading string  `yaml:"heading"`
	Lead    string  `yaml:"lead"`
	Points  []Point `yaml:"points"`
}

// Spec is a splash page definition.
type Spec struct {
	SplashSpec  int    `yaml:"splashSpec"`
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Nav         struct {
		Try      string `yaml:"try"`
		Docs     string `yaml:"docs"`
		Download string `yaml:"download"`
	} `yaml:"nav"`
	Hero struct {
		Eyebrow  string `yaml:"eyebrow"`
		Title    string `yaml:"title"`
		Lead     string `yaml:"lead"`
		Try      string `yaml:"try"`
		TryNote  string `yaml:"tryNote"`
		Docs     string `yaml:"docs"`
		Download string `yaml:"download"`
	} `yaml:"hero"`
	Stats []struct {
		Value string `yaml:"value"`
		Label string `yaml:"label"`
	} `yaml:"stats"`
	Free  Section `yaml:"free"`
	Trust struct {
		Section    `yaml:",inline"`
		TrailTitle string `yaml:"trailTitle"`
		Trail      []struct {
			Time   string `yaml:"time"`
			Label  string `yaml:"label"`
			Detail string `yaml:"detail"`
		} `yaml:"trail"`
	} `yaml:"trust"`
	Features struct {
		ID      string  `yaml:"id"`
		Kicker  string  `yaml:"kicker"`
		Heading string  `yaml:"heading"`
		Items   []Point `yaml:"items"`
	} `yaml:"features"`
	Areas struct {
		Section `yaml:",inline"`
		Items   []struct {
			Name    string `yaml:"name"`
			Status  string `yaml:"status"`
			Current bool   `yaml:"current"`
		} `yaml:"items"`
	} `yaml:"areas"`
	Contribute struct {
		Section `yaml:",inline"`
		Docs    string `yaml:"docs"`
	} `yaml:"contribute"`
	Download struct {
		Section      `yaml:",inline"`
		Requirements []string `yaml:"requirements"`
		Pending      string   `yaml:"pending"`
		Href         string   `yaml:"href"`
		Button       string   `yaml:"button"`
		License      string   `yaml:"license"`
	} `yaml:"download"`
	Footer struct {
		Text    string `yaml:"text"`
		License string `yaml:"license"`
	} `yaml:"footer"`
}

// Options configure the generated page.
type Options struct {
	TryHref      string // the demo start page, such as /try/
	DocsHref     string // the documentation binder, such as /docs/
	DownloadHref string // the source repository; overrides the spec's download.href
	Lang         string // the page's language, such as en or es
	Catalog      map[string]string
}

var (
	reID       = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	reLogoPath = regexp.MustCompile(`(?s)\sd="([^"]+)"`)
	reSafeURL  = regexp.MustCompile(`^(/|\./|\.\./|#|https://)[^"'<>\s]*$|^[a-z0-9][^"'<>\s:]*$`)
)

// Load reads and checks a splash spec.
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
	if err := s.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &s, nil
}

func (s *Spec) check() error {
	if s.SplashSpec != 1 {
		return fmt.Errorf("splashSpec must be 1")
	}
	required := map[string]string{
		"title": s.Title, "description": s.Description,
		"nav.try": s.Nav.Try, "contribute.docs": s.Contribute.Docs, "nav.docs": s.Nav.Docs, "nav.download": s.Nav.Download,
		"hero.title": s.Hero.Title, "hero.lead": s.Hero.Lead,
		"hero.try": s.Hero.Try, "hero.docs": s.Hero.Docs, "hero.download": s.Hero.Download,
		"download.button": s.Download.Button, "download.pending": s.Download.Pending,
	}
	for name, v := range required {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	ids := map[string]bool{}
	for _, sec := range []struct {
		name string
		id   string
	}{{"free", s.Free.ID}, {"trust", s.Trust.ID}, {"features", s.Features.ID}, {"areas", s.Areas.ID}, {"contribute", s.Contribute.ID}, {"download", s.Download.ID}} {
		if !reID.MatchString(sec.id) || ids[sec.id] {
			return fmt.Errorf("%s.id %q must be unique, lowercase letters, digits, and dashes", sec.name, sec.id)
		}
		ids[sec.id] = true
	}
	for name, pts := range map[string][]Point{"free.points": s.Free.Points, "trust.points": s.Trust.Points, "features.items": s.Features.Items, "contribute.points": s.Contribute.Points} {
		for i, p := range pts {
			if p.Title == "" || p.Text == "" {
				return fmt.Errorf("%s[%d]: title and text are required", name, i)
			}
			if p.Icon != "" && Icons[p.Icon] == "" {
				return fmt.Errorf("%s[%d]: unknown icon %q", name, i, p.Icon)
			}
		}
	}
	for i, st := range s.Stats {
		if st.Value == "" || st.Label == "" {
			return fmt.Errorf("stats[%d]: value and label are required", i)
		}
	}
	if s.Download.Href != "" && !reSafeURL.MatchString(s.Download.Href) {
		return fmt.Errorf("download.href %q must be a relative path, a site path, or an https:// address", s.Download.Href)
	}
	return nil
}

// Generate renders the home page (index.html) and its style sheet (splash.css).
func Generate(s *Spec, opt Options) (map[string][]byte, error) {
	if opt.Lang == "" {
		opt.Lang = "en"
	}
	if opt.TryHref == "" {
		opt.TryHref = "/try/"
	}
	if opt.DocsHref == "" {
		opt.DocsHref = "/docs/"
	}
	download := s.Download.Href
	if opt.DownloadHref != "" {
		download = opt.DownloadHref
	}
	external := download != ""
	if !external {
		download = "#" + s.Download.ID
	}
	for name, u := range map[string]string{"try": opt.TryHref, "docs": opt.DocsHref, "download": download} {
		if !reSafeURL.MatchString(u) {
			return nil, fmt.Errorf("%s link %q must be a relative path, a site path, a fragment, or an https:// address", name, u)
		}
	}
	m := reLogoPath.FindStringSubmatch(brand.Logo)
	if m == nil {
		return nil, fmt.Errorf("the brand logo has no path")
	}
	logoPath := strings.Join(strings.Fields(m[1]), " ")
	tr := func(s string) string {
		if t := opt.Catalog[s]; t != "" {
			return t
		}
		return s
	}
	funcs := template.FuncMap{
		"tr":   tr,
		"icon": func(name string) template.HTML { return template.HTML(Icons[name]) },
		"inc":  func(i int) int { return i + 1 },
	}
	t, err := template.New("splash").Funcs(funcs).Parse(pageHTML)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = t.Execute(&b, map[string]any{
		"S":        s,
		"Lang":     opt.Lang,
		"Try":      opt.TryHref,
		"Docs":     opt.DocsHref,
		"Download": download,
		"External": external,
		"Logo":     template.HTML(brand.Logo),
		"LogoPath": logoPath,
		"Favicon":  template.URL("data:image/svg+xml," + url.PathEscape(brand.Logo)),
	})
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"index.html": b.Bytes(), "splash.css": css}, nil
}

// Icons are 24×24 outline glyphs, drawn in the current text color.
var Icons = map[string]string{
	"coin":     `<path d="M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18z"/><path d="M15 9.2c-.6-1-1.7-1.6-3-1.6-1.7 0-3 .9-3 2.2 0 3 6 1.5 6 4.4 0 1.3-1.3 2.2-3 2.2-1.4 0-2.5-.6-3.1-1.6M12 6v1.6M12 16.4V18"/>`,
	"unlock":   `<rect x="4" y="11" width="16" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 7.7-1.5"/><path d="M12 15v2"/>`,
	"branch":   `<circle cx="6" cy="5" r="2"/><circle cx="6" cy="19" r="2"/><circle cx="18" cy="8" r="2"/><path d="M6 7v10M18 10c0 4-6 3-11.2 7.5"/>`,
	"sliders":  `<path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0"/><circle cx="16" cy="6" r="2"/><circle cx="10" cy="12" r="2"/><circle cx="18" cy="18" r="2"/>`,
	"shield":   `<path d="M12 3l8 3v6c0 4.5-3.4 8-8 9-4.6-1-8-4.5-8-9V6z"/><path d="M8.5 12l2.5 2.5 4.5-5"/>`,
	"eye":      `<path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/><path d="M4 20L20 4"/>`,
	"key":      `<circle cx="8" cy="15" r="4"/><path d="M11 12l9-9M16 7l3 3M14 9l2 2"/>`,
	"history":  `<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5M12 7v5l3 2"/>`,
	"folder":   `<path d="M3 6a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z"/><path d="M7 12h10M7 15.5h6"/>`,
	"calendar": `<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M3 10h18M8 3v4M16 3v4M7.5 14h2M11 14h2M14.5 14h2M7.5 17.5h2M11 17.5h2"/>`,
	"forms":    `<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4M9 12h6M9 15.5h6M9 19h4"/>`,
	"globe":    `<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.7 3.6 5.7 3.6 9s-1.1 6.3-3.6 9c-2.5-2.7-3.6-5.7-3.6-9S9.5 5.7 12 3z"/>`,
	"ledger":   `<path d="M5 3h12a2 2 0 0 1 2 2v16H7a2 2 0 0 1-2-2z"/><path d="M5 19a2 2 0 0 1 2-2h12M9 7h6M9 10.5h6M12 7v3.5"/>`,
	"people":   `<circle cx="9" cy="8" r="3"/><circle cx="17" cy="9" r="2.4"/><path d="M3 19c.6-3.3 3-5 6-5s5.4 1.7 6 5M15 14.4c.6-.2 1.3-.4 2-.4 2.3 0 4 1.4 4.5 4"/>`,
	"access":   `<circle cx="12" cy="4.5" r="1.8"/><path d="M5 8.5c2.3.7 4.6 1 7 1s4.7-.3 7-1M12 9.5V14M12 14l-3 6.5M12 14l3 6.5"/>`,
	"bolt":     `<path d="M13 2L4 14h7l-1 8 9-12h-7z"/>`,
}
