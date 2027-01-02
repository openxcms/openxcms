package ical

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

var made = time.Date(2027, 3, 1, 8, 0, 0, 0, time.FixedZone("", -8*3600))

// unfold joins folded lines as a calendar program does.
func unfold(b []byte) string { return strings.ReplaceAll(string(b), "\r\n ", "") }

func TestCalendarText(t *testing.T) {
	at, end := time.Date(2027, 11, 7, 1, 30, 0, 0, time.FixedZone("", -7*3600)), time.Date(2027, 11, 7, 1, 30, 0, 0, time.FixedZone("", -8*3600))
	for _, tc := range []struct {
		name string
		e    Event
		want []string
		not  []string
	}{
		{"separators are escaped", Event{Title: "Smith, Ann; motion", Day: "2027-03-02"}, []string{`SUMMARY:Smith\, Ann\; motion` + "\r\n"}, nil},
		{"a backslash is escaped once", Event{Title: `a\n`, Day: "2027-03-02"}, []string{`SUMMARY:a\\n` + "\r\n"}, nil},
		{"a line break cannot start a property", Event{Title: "x\r\nATTACH:http://evil.example", Day: "2027-03-02"}, []string{`SUMMARY:x\nATTACH:http://evil.example`}, []string{"\r\nATTACH"}},
		{"nor can one in the place", Event{Location: "9\nEND:VEVENT", Day: "2027-03-02"}, []string{`LOCATION:9\nEND:VEVENT`}, nil},
		{"no place, no line", Event{Title: "x", Day: "2027-03-02"}, nil, []string{"LOCATION"}},
		{"a whole day has no time", Event{Day: "2028-02-29"}, []string{"DTSTART;VALUE=DATE:20280229\r\n"}, []string{"DTEND"}},
		{"the hour that comes twice", Event{Starts: &at, Ends: &end}, []string{"DTSTART:20271107T083000Z", "DTEND:20271107T093000Z"}, nil},
		{"a start without an end", Event{Starts: &at}, []string{"DTSTART:20271107T083000Z"}, []string{"DTEND"}},
		{"a time wins over a day", Event{Starts: &at, Day: "2027-01-01"}, []string{"DTSTART:2027"}, []string{"VALUE=DATE"}},
		{"when it was made is in UTC", Event{ID: "h1", Day: "2027-03-02"}, []string{"UID:h1@openxcms\r\nDTSTAMP:20270301T160000Z\r\n"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := unfold(File("Test", []Event{tc.e}, made))
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("no %q in\n%s", w, got)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(got, n) {
					t.Errorf("%q in\n%s", n, got)
				}
			}
			if strings.Count(got, "\r\nEND:VEVENT\r\n") != 1 {
				t.Errorf("events:\n%s", got)
			}
		})
	}
	t.Run("no events is still a calendar", func(t *testing.T) {
		if got := string(File("Bench", nil, made)); got != "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//OPEN x CMS//Bench//EN\r\nEND:VCALENDAR\r\n" {
			t.Errorf("%q", got)
		}
	})
}

// Lines fold at 75 bytes, never inside a character, and unfold to the same
// words.
func TestFoldingText(t *testing.T) {
	for name, title := range map[string]string{
		"one byte each":                    strings.Repeat("a", 400),
		"two bytes each":                   strings.Repeat("ñ", 200),
		"three bytes each":                 strings.Repeat("法", 150),
		"four bytes each":                  strings.Repeat("𝔸", 120),
		"sizes mixed":                      strings.Repeat("añ法𝔸", 40),
		"spaces where the folds fall":      strings.Repeat(" ", 160) + "end",
		"an escape across a fold":          strings.Repeat("a", 65) + strings.Repeat(",", 60),
		"exactly to the edge":              strings.Repeat("a", 66),
		"one character more than the edge": strings.Repeat("a", 67),
	} {
		t.Run(name, func(t *testing.T) {
			raw := File("T", []Event{{Title: title, Day: "2027-03-02"}}, made)
			for _, l := range strings.Split(string(raw), "\r\n") {
				if len(l) > 75 || !utf8.ValidString(l) {
					t.Errorf("a line of %d bytes: %q", len(l), l)
				}
			}
			if want := "SUMMARY:" + strings.ReplaceAll(title, ",", `\,`) + "\r\n"; !strings.Contains(unfold(raw), want) {
				t.Errorf("the title changed:\n%s", raw)
			}
		})
	}
}
