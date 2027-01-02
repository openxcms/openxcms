package brand

import (
	"math"
	"testing"
)

func TestColorCodeText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     float64
		ok       bool
	}{
		{"green weighs the most", "#00ff00", 0.7152, true},
		{"without its sign, in capitals", "0000FF", 0.0722, true},
		{"the darkest shades are in proportion", "#0a0a0a", 10.0 / 255 / 12.92, true},
		{"three digits", "#fff", 0, false},
		{"a sign for a digit", "#+f0000", 0, false},
		{"three letters of two bytes", "ñññ", 0, false},
		{"two signs", "##12345", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := luminance(tc.in)
			if ok != tc.ok || math.Abs(got-tc.want) > 1e-6 {
				t.Errorf("%v %v", got, ok)
			}
		})
	}
	t.Run("every text on every background", func(t *testing.T) {
		if got := TextOn([]string{"a", "b"}, []string{"x", "y"}); len(got) != 4 || got[1] != (Pair{"a", "y", 4.5}) {
			t.Errorf("%v", got)
		}
	})
}

func TestThemeProblemsAreNamed(t *testing.T) {
	const dark, light = `:root, html[data-theme="dark"] { `, `} html[data-theme="light"] { `
	pair := []Pair{{"text", "bg", 4.5}}
	for _, tc := range []struct{ name, css, want string }{
		{"all is well", dark + "--text: #ffffff; --bg: #000000;" + light + "--text: #000000; --bg: #ffffff; }", ""},
		{"one theme only", dark + "--text: #ffffff; }", "the stylesheet lacks a dark or light theme rule"},
		{"a color the light theme lacks", dark + "--text: #ffffff; --bg: #000000; --x: #111111;" + light + "--text: #000000; --bg: #ffffff; }", "--x has no light value"},
		{"grey on grey", dark + "--text: #777777; --bg: #888888;" + light + "--text: #000000; --bg: #ffffff; }", "dark: --text #777777 on --bg #888888 is 1.26:1, want 4.5:1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ThemeProblems(tc.css, pair)
			if tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || got[0] != tc.want) {
				t.Errorf("%q", got)
			}
		})
	}
	t.Run("a color by name", func(t *testing.T) {
		if got := ThemeProblems(dark+"--text: white; --bg: #000000;"+light+"--text: #000000; --bg: #ffffff; }", pair); len(got) == 0 {
			t.Error("passed")
		}
	})
}
