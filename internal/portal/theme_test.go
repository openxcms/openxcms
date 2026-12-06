package portal

import (
	"strings"
	"testing"

	"openxcms/ui/brand"
)

// TestPortalThemes: the portal starts dark, follows the workspace's theme
// choice, and keeps text at 4.5:1 and lines and the focus ring at 3:1 in
// both themes.
func TestPortalThemes(t *testing.T) {
	files, err := Generate(example(t), Options{APIBase: "/workspace", HomeHref: "/demo/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "advanced/index.html"} {
		page := string(files[name])
		th, css := strings.Index(page, brand.ThemeScript), strings.Index(page, "portal.css")
		if !strings.Contains(page, `data-theme="dark"`) || th < 0 || th < css {
			t.Errorf("%s must start dark and apply the theme script after portal.css", name)
		}
	}
	pairs := append(brand.TextOn([]string{"text", "muted", "accent"}, []string{"bg", "card", "chrome", "field"}),
		brand.TextOn([]string{"text", "muted"}, []string{"selected", "card-hover", "kind", "kind-case", "kind-party", "kind-hearing", "kind-po", "notice-bg"})...)
	pairs = append(pairs, brand.Pair{Fg: "danger", Bg: "chrome", Min: 4.5}, brand.Pair{Fg: "danger", Bg: "bg", Min: 4.5},
		brand.Pair{Fg: "placeholder", Bg: "field", Min: 4.5}, brand.Pair{Fg: "accent-text", Bg: "accent", Min: 4.5},
		brand.Pair{Fg: "accent-text", Bg: "accent-hover", Min: 4.5},
		brand.Pair{Fg: "focus", Bg: "bg", Min: 3}, brand.Pair{Fg: "focus", Bg: "field", Min: 3},
	)
	for _, p := range brand.ThemeProblems(string(runtimeCSS), pairs) {
		t.Error("portal.css: " + p)
	}
}
