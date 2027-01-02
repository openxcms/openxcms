package queue

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

// A failure's text must always be storable: if saving it failed too, the
// attempt would not be counted and the command would be tried without end.
func TestErrorText(t *testing.T) {
	for in, want := range map[string]string{
		"":                             "",
		"no se encontró el expediente": "no se encontró el expediente",
		"byte \xff in \xc3":            "byte \uFFFD in \uFFFD",
		"a\x00b\x00":                   "a\uFFFDb\uFFFD",
		strings.Repeat("字", 2001):      strings.Repeat("字", 2000),
		strings.Repeat("ñ", 2000):      strings.Repeat("ñ", 2000),
		"a" + strings.Repeat("é", 1999) + "\xc3": "a" + strings.Repeat("é", 1999),
		strings.Repeat("👩", 1999) + "\x00\x00":   strings.Repeat("👩", 1999) + "\uFFFD",
	} {
		got := ErrorText(errors.New(in))
		if got != want || !utf8.ValidString(got) || strings.ContainsRune(got, 0) || utf8.RuneCountInString(got) > 2000 {
			t.Errorf("%.40q: %.40q (%d characters)", in, got, utf8.RuneCountInString(got))
		}
	}
}
