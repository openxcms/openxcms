package pdfa

import (
	"encoding/xml"
	"io"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func TestColorText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		r, g, b  float64
		ok       bool
	}{
		{"three digits are doubled", "#0f8", 0, 1, 136.0 / 255, true},
		{"capitals and spaces", " #FF8000 ", 1, 128.0 / 255, 0, true},
		{"no color", "None", 0, 0, 0, false},
		{"black by name", " BLACK ", 0, 0, 0, true},
		{"nothing said", "", 0, 0, 0, false},
		{"white by name", "WHITE", 1, 1, 1, true},
		{"four digits print black", "#fff8", 0, 0, 0, true},
		{"letters that are not digits print black", "#gggggg", 0, 0, 0, true},
		{"a sign is not a digit", "#+fffff", 0, 0, 0, true},
		{"a name nobody knows prints black", "rebeccapurple", 0, 0, 0, true},
		{"three letters of two bytes do not stop it", "#ñññ", 0, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, g, b, ok := color(tc.in)
			if ok != tc.ok || math.Abs(r-tc.r)+math.Abs(g-tc.g)+math.Abs(b-tc.b) > 1e-9 {
				t.Errorf("%v %v %v %v", r, g, b, ok)
			}
		})
	}
}

func TestPathText(t *testing.T) {
	for _, tc := range []struct{ name, d, want string }{
		{"pairs after a move are lines", "M0 0 10 0 10 10", "1 2 m;11 2 l;11 12 l"},
		{"a small letter counts from the last point", "m1 1 l2 2 l-1,0", "2 3 m;4 5 l;3 5 l"},
		{"numbers that touch", "M1-2L.5.5", "2 0 m;1.5 2.5 l"},
		{"closing goes back to the start", "M5 5h10v10z l1 1", "6 7 m;16 7 l;16 17 l;h;7 8 l"},
		{"across and down from the page's corner", "M5 5H1V2", "6 7 m;2 7 l;2 4 l"},
		{"no path", "", ""},
		{"a point without its second number", "M5", "!cut short"},
		{"a letter where a number belongs", "M5 L", "!cut short"},
		{"a line across without a length", "M0 0h", "!cut short"},
		{"a curve is refused, not flattened", "M0 0C1 1 2 2 3 3", "!not supported"},
		{"numbers before any letter", "5 5", "!not supported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pathOps(tc.d, 1, 2)
			if why, bad := strings.CutPrefix(tc.want, "!"); bad {
				if err == nil || !strings.Contains(err.Error(), why) {
					t.Errorf("%q %v", got, err)
				}
				return
			}
			if got = strings.ReplaceAll(strings.TrimSpace(got), "\n", ";"); err != nil || got != tc.want {
				t.Errorf("%q %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestPrintedNumbersAndTags(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		{"no minus before nothing", f2(-0.0001), "0"},
		{"three places at most", f2(1.23456), "1.235"},
		{"no zeros at the end", f2(2.5000), "2.5"},
		{"a heading of level 6", textTag(&node{attr: map[string]string{"role": "heading", "aria-level": "6"}}), "H6"},
		{"a heading of level 7", textTag(&node{attr: map[string]string{"role": "heading", "aria-level": "7"}}), "H1"},
		{"a heading whose level is a word", textTag(&node{attr: map[string]string{"role": "heading", "aria-level": "two"}}), "H1"},
		{"a level without a heading", textTag(&node{attr: map[string]string{"aria-level": "2"}}), "P"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	t.Run("a length with its unit", func(t *testing.T) {
		if number(" 12.5px ") != 12.5 || number("wide") != 0 {
			t.Error(number(" 12.5px "), number("wide"))
		}
	})
	t.Run("a document's facts stay XML whatever its title", func(t *testing.T) {
		m := xmp(Meta{Title: `</rdf:li>&"<ñ`, Author: "O'Neil & Co", Subject: "a < b", Created: time.Date(2027, 1, 1, 1, 0, 0, 0, time.FixedZone("", 7200))})
		dec, words := xml.NewDecoder(strings.NewReader(m)), ""
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if c, ok := tok.(xml.CharData); ok {
				words += string(c)
			}
		}
		for _, want := range []string{`</rdf:li>&"<ñ`, "O'Neil & Co", "a < b", "2026-12-31T23:00:00Z"} {
			if !strings.Contains(words, want) {
				t.Errorf("no %q", want)
			}
		}
	})
}

func TestSmallDrawings(t *testing.T) {
	fonts, err := LoadFonts(os.Getenv("OPENXCMS_FONT_DIR"))
	if err != nil {
		t.Skip(err)
	}
	meta := Meta{Created: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"what is hidden is not drawn", `<g display="none"><path d="M0 0C1 1 2 2 3 3"/></g>`, true},
		{"a group that is moved", `<g transform="translate(5, 5)"><rect width="1" height="1"/></g>`, true},
		{"a group that is turned, inside another", `<g><g transform="rotate(5)"/></g>`, false},
		{"a picture", `<image href="x.png"/>`, false},
		{"text without a size or a color", `<text x="1" y="9">José <tspan x="2" y="5">a</tspan><tspan> </tspan></text>`, true},
		{"text with a note for screen readers", `<text x="1" y="9"><title>ñ</title><desc>d</desc>a</text>`, true},
		{"words inside a link inside text", `<text x="1" y="9">Pay <a href="#x">$1,250</a></text>`, false},
		{"text along a curve", `<text><textPath href="#p">granted</textPath></text>`, false},
		{"text nobody can see", `<text fill="none">x</text>`, true},
		{"a path that stops short", `<path stroke="black" d="M0 0L1"/>`, false},
		{"across and stops", `<path stroke="black" d="M0 0 H"/>`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := FromSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20">`+tc.body+`</svg>`), fonts, meta)
			if (err == nil) != tc.ok {
				t.Error(err)
			}
		})
	}
	if _, err := FromSVG([]byte(`<svg viewBox="0 0 1 1"/>`), nil, meta); err == nil {
		t.Error("drawn without fonts")
	}
	if _, err := parseSVG([]byte(`<svg/><svg/>`)); err == nil {
		t.Error("two roots")
	}
}
