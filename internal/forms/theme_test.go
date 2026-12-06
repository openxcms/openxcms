package forms

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// themeTokens reads the custom properties of the forms page's dark, light,
// and print themes from forms.css. Print starts from the light theme.
func themeTokens(t *testing.T) map[string]map[string]string {
	t.Helper()
	css := string(runtimeCSS)
	block := func(selector string) map[string]string {
		i := strings.Index(css, selector+" {")
		if i < 0 {
			t.Fatalf("forms.css has no %s block", selector)
		}
		body := css[i+len(selector)+2:]
		body = body[:strings.Index(body, "}")]
		out := map[string]string{}
		for _, m := range regexp.MustCompile(`--([a-z-]+):\s*([^;]+);`).FindAllStringSubmatch(body, -1) {
			out[m[1]] = strings.TrimSpace(m[2])
		}
		return out
	}
	dark, light := block(`:root, html[data-theme="dark"]`), block(`html[data-theme="light"]`)
	print := map[string]string{}
	for k, v := range light {
		print[k] = v
	}
	for k, v := range block("  html[data-theme]") {
		print[k] = v
	}
	return map[string]map[string]string{"dark": dark, "light": light, "print": print}
}

func luminanceOf(hex string) (float64, bool) {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return 0, false
	}
	var c [3]float64
	for i := range c {
		v, err := strconv.ParseUint(hex[2*i:2*i+2], 16, 8)
		if err != nil {
			return 0, false
		}
		s := float64(v) / 255
		if s <= 0.04045 {
			c[i] = s / 12.92
		} else {
			c[i] = math.Pow((s+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2], true
}

// TestFormThemeContrast: in the dark and light themes, and in print, every
// text color meets WCAG 2.1 AA (4.5:1) on each background it is drawn on,
// and the lines, outlines, and focus rings meet 3:1 (1.4.11).
func TestFormThemeContrast(t *testing.T) {
	type pair struct {
		fg, bg string
		min    float64
	}
	text := func(fgs []string, bgs ...string) []pair {
		var out []pair
		for _, f := range fgs {
			for _, b := range bgs {
				out = append(out, pair{f, b, 4.5})
			}
		}
		return out
	}
	page := text([]string{"text", "muted", "accent", "danger"}, "bg", "chrome", "card")
	page = append(page, pair{"accent-text", "accent", 4.5}, pair{"text", "hover", 4.5}, pair{"text", "note-bg", 4.5},
		pair{"text", "error-bg", 4.5}, pair{"error-link", "error-bg", 4.5}, pair{"error-link", "card", 4.5},
		pair{"dialog-text", "dialog-bg", 4.5}, pair{"focus", "bg", 3}, pair{"focus", "card", 3}, pair{"focus", "chrome", 3})
	paper := text([]string{"paper-text", "paper-label", "paper-muted", "ink", "paper-error", "help"}, "paper")
	paper = append(paper, text([]string{"ink", "paper-muted", "paper-text"}, "paper-field", "paper-error-bg")...)
	paper = append(paper, pair{"ink", "paper-field-focus", 4.5}, pair{"paper-muted", "paper-court", 4.5},
		pair{"paper-error", "paper-error-bg", 4.5}, pair{"help-hover", "help-hover-bg", 4.5},
		pair{"paper-line", "paper", 3}, pair{"paper-focus", "paper", 3}, pair{"paper-focus", "paper-field", 3},
		pair{"paper-error", "paper", 3})
	for name, tok := range themeTokens(t) {
		pairs := paper
		if name != "print" {
			pairs = append(append([]pair{}, page...), paper...)
		}
		for _, p := range pairs {
			lf, ok1 := luminanceOf(tok[p.fg])
			lb, ok2 := luminanceOf(tok[p.bg])
			if !ok1 || !ok2 {
				t.Errorf("%s theme: --%s (%q) or --%s (%q) is not a #rrggbb color", name, p.fg, tok[p.fg], p.bg, tok[p.bg])
				continue
			}
			hi, lo := math.Max(lf, lb), math.Min(lf, lb)
			if c := (hi + 0.05) / (lo + 0.05); c < p.min {
				t.Errorf("%s theme: --%s %s on --%s %s has contrast %.2f, want at least %.1f", name, p.fg, tok[p.fg], p.bg, tok[p.bg], c, p.min)
			}
		}
	}
}

// TestFormsPageFollowsTheTheme: the page loads theme.js before its styles,
// starts in the workspace's first theme, and offers the toggle.
func TestFormsPageFollowsTheTheme(t *testing.T) {
	lib := loadLib(t)
	files, err := GeneratePage(lib, PageOptions{APIBase: "/workspace"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["index.html"])
	th, css := strings.Index(page, `<script src="theme.js`), strings.Index(page, `forms.css`)
	if th < 0 || css < 0 || th > css {
		t.Errorf("theme.js must load before forms.css (theme.js at %d, forms.css at %d)", th, css)
	}
	for _, want := range []string{`data-theme="dark"`, `id="theme-toggle"`, `title="Light or dark theme"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	if !strings.Contains(string(files["theme.js"]), "openxcms.theme") {
		t.Error("theme.js does not read the workspace's openxcms.theme choice")
	}
}
