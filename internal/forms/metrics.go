package forms

import (
	"strings"
	"time"
	"unicode/utf8"
)

// FontFamily is the forms' typeface. Widths below are Helvetica's (Arial and
// Liberation Sans share them), in thousandths of an em, for ASCII 32–126.
const FontFamily = "Arial, Helvetica, 'Liberation Sans', sans-serif"

var helvetica = [95]int{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278, // space–/
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, // 0–9
	278, 278, 584, 584, 584, 556, 1015, // :–@
	667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, // A–M
	722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, // N–Z
	278, 278, 278, 469, 556, 333, // [–`
	556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, // a–m
	556, 556, 556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, // n–z
	334, 260, 334, 584, // {–~
}

// fontSlack widens every measurement so text also fits in fallback fonts
// wider than Arial, such as DejaVu Sans on Linux.
const fontSlack = 1.15

// textWidth estimates the width of s in points. Bold text is about 6% wider.
func textWidth(s string, size float64, bold bool) float64 {
	units := 0
	for _, r := range s {
		if r >= 32 && r <= 126 {
			units += helvetica[r-32]
		} else {
			units += 600
		}
	}
	w := float64(units) * size / 1000 * fontSlack
	if bold {
		w *= 1.06
	}
	return w
}

// wrap breaks s into lines no wider than w. A word longer than a line is
// broken across lines.
func wrap(s string, size float64, bold bool, w float64) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		for textWidth(word, size, bold) > w {
			// Break a long word at the last rune that fits.
			_, cut := utf8.DecodeRuneInString(word) // at least one rune per line
			for i := range word {
				if i == 0 {
					continue
				}
				if textWidth(word[:i], size, bold) > w {
					break
				}
				cut = i
			}
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			lines = append(lines, word[:cut])
			word = word[cut:]
		}
		switch {
		case line == "":
			line = word
		case textWidth(line+" "+word, size, bold) <= w:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" || len(lines) == 0 {
		lines = append(lines, line)
	}
	return lines
}

// clip shortens s with an ellipsis to fit w.
func clip(s string, size float64, bold bool, w float64) string {
	if textWidth(s, size, bold) <= w {
		return s
	}
	for len(s) > 0 && textWidth(s+"…", size, bold) > w {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s + "…"
}

func parseDate(s string) (time.Time, error) { return time.Parse(time.DateOnly, s) }
