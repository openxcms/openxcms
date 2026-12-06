package demo

import (
	"strings"
	"testing"

	"openxcms/ui/brand"
)

// TestDemoThemes: the demo pages start dark, follow the workspace's theme
// choice, and keep text at 4.5:1 and lines and the focus ring at 3:1 in
// both themes.
func TestDemoThemes(t *testing.T) {
	s, users, roles, lib := load(t)
	files, err := Generate(s, users, roles, lib, Options{WorkspaceHref: "/workspace/", FormsHref: "/workspace/forms/", HomeHref: "/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "forms/index.html"} {
		page := string(files[name])
		th, css := strings.Index(page, brand.ThemeScript), strings.Index(page, "demo.css")
		if !strings.Contains(page, `<html lang="en" data-theme="dark">`) || th < 0 || th < css {
			t.Errorf("%s must start dark and apply the theme script after demo.css", name)
		}
	}
	pairs := append(brand.TextOn([]string{"text", "muted", "accent"}, []string{"bg", "card", "card-hover", "chrome"}),
		brand.Pair{Fg: "text", Bg: "note-bg", Min: 4.5}, brand.Pair{Fg: "accent-text", Bg: "accent", Min: 4.5},
		brand.Pair{Fg: "accent", Bg: "icon-bg", Min: 3}, brand.Pair{Fg: "muted", Bg: "icon-planned", Min: 3},
		brand.Pair{Fg: "focus", Bg: "bg", Min: 3}, brand.Pair{Fg: "focus", Bg: "card", Min: 3}, brand.Pair{Fg: "field-border", Bg: "bg", Min: 3})
	for _, p := range brand.ThemeProblems(string(files["demo.css"]), pairs) {
		t.Error("demo.css: " + p)
	}
}
