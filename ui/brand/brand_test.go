package brand

import (
	"strings"
	"testing"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestContrast(t *testing.T) {
	if c, ok := Contrast("#000000", "#ffffff"); !ok || c < 20.99 || c > 21.01 {
		t.Errorf("black on white = %v, %v; want 21", c, ok)
	}
	if c, ok := Contrast("#777777", "#777777"); !ok || c != 1 {
		t.Errorf("same color = %v, %v; want 1", c, ok)
	}
	if _, ok := Contrast("red", "#ffffff"); ok {
		t.Error("a named color must not be accepted")
	}
}

func TestCSSTokens(t *testing.T) {
	css := `:root, html[data-theme="dark"] { --a: #111111; --b-c: #222222; }
html[data-theme="light"] { --a: #eeeeee; }`
	if got := CSSTokens(css, `:root, html[data-theme="dark"]`); got["a"] != "#111111" || got["b-c"] != "#222222" {
		t.Errorf("dark = %v", got)
	}
	if got := CSSTokens(css, `html[data-theme="light"]`); len(got) != 1 || got["a"] != "#eeeeee" {
		t.Errorf("light = %v", got)
	}
	if CSSTokens(css, "body") != nil {
		t.Error("a missing rule must give nil")
	}
}

func TestThemeScript(t *testing.T) {
	if !strings.Contains(ThemeScript, "localStorage.getItem('openxcms.theme')") {
		t.Errorf("ThemeScript does not read %s: %s", ThemeKey, ThemeScript)
	}
}
