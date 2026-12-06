package brand

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// CSSTokens returns the custom properties (--name: value) of the first CSS
// rule whose selector list is exactly selector, without the leading "--".
func CSSTokens(css, selector string) map[string]string {
	i := strings.Index(css, selector+" {")
	if i < 0 {
		return nil
	}
	body := css[i+len(selector)+2:]
	body = body[:strings.Index(body, "}")]
	out := map[string]string{}
	for _, m := range tokenRE.FindAllStringSubmatch(body, -1) {
		out[m[1]] = strings.TrimSpace(m[2])
	}
	return out
}

var tokenRE = regexp.MustCompile(`--([a-z-]+):\s*([^;]+);`)

// Contrast returns the WCAG 2.1 contrast ratio of two #rrggbb colors, and
// false if either is not one.
func Contrast(a, b string) (float64, bool) {
	la, ok1 := luminance(a)
	lb, ok2 := luminance(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05), true
}

func luminance(hex string) (float64, bool) {
	hex = strings.TrimPrefix(hex, "#")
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

// Pair is a foreground token drawn on a background token, with the least
// contrast it needs: 4.5 for text, 3 for lines and focus rings.
type Pair struct {
	Fg, Bg string
	Min    float64
}

// ThemeProblems checks a stylesheet's two themes, the rules
// `:root, html[data-theme="dark"]` and `html[data-theme="light"]`: every
// dark token has a light value, and in both themes each pair meets its
// contrast. It returns one line per problem.
func ThemeProblems(css string, pairs []Pair) []string {
	dark, light := CSSTokens(css, `:root, html[data-theme="dark"]`), CSSTokens(css, `html[data-theme="light"]`)
	if dark == nil || light == nil {
		return []string{"the stylesheet lacks a dark or light theme rule"}
	}
	var out []string
	for k := range dark {
		if _, ok := light[k]; !ok {
			out = append(out, "--"+k+" has no light value")
		}
	}
	for _, th := range []struct {
		name string
		tok  map[string]string
	}{{"dark", dark}, {"light", light}} {
		for _, p := range pairs {
			c, ok := Contrast(th.tok[p.Fg], th.tok[p.Bg])
			switch {
			case !ok:
				out = append(out, fmt.Sprintf("%s: --%s or --%s is not #rrggbb", th.name, p.Fg, p.Bg))
			case c < p.Min:
				out = append(out, fmt.Sprintf("%s: --%s %s on --%s %s is %.2f:1, want %.1f:1", th.name, p.Fg, th.tok[p.Fg], p.Bg, th.tok[p.Bg], c, p.Min))
			}
		}
	}
	return out
}

// TextOn pairs each text token with each background at 4.5:1.
func TextOn(texts, bgs []string) []Pair {
	var out []Pair
	for _, f := range texts {
		for _, b := range bgs {
			out = append(out, Pair{f, b, 4.5})
		}
	}
	return out
}
