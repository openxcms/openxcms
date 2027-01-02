package casework

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"openxcms/internal/calendar"
	"openxcms/internal/engine"
	"openxcms/internal/processor"
)

func TestCaseworkText(t *testing.T) {
	today := calendar.MustDate("2027-03-01")
	for _, tc := range []struct {
		name, in, want string // want is empty when refused
	}{
		{"nothing said is today", " \t", "2027-03-01"},
		{"today itself", "2027-03-01", "2027-03-01"},
		{"tomorrow is not past", "2027-03-02", ""},
		{"spaces around a day", " 2027-02-28\n", "2027-02-28"},
		{"a day that never was", "2027-02-29", ""},
	} {
		t.Run("a past day: "+tc.name, func(t *testing.T) {
			d, ok := pastDay(tc.in, today)
			if ok != (tc.want != "") || (ok && d.String() != tc.want) {
				t.Errorf("%v %v", d, ok)
			}
		})
	}
	for _, tc := range []struct{ name, got, want string }{
		{"a number with zeros at its end", itoa(9000), "9000"},
		{"nothing", itoa(0), "0"},
		{"a leap day in words", longDate(calendar.MustDate("2028-02-29")), "February 29, 2028"},
		{"a single-digit day in words", longDate(calendar.MustDate("2027-03-01")), "March 1, 2027"},
		{"a zone nobody knows", zoneOf("Mars/Olympus").String(), "UTC"},
		{"a zone that is a path", zoneOf("../../etc/passwd").String(), "UTC"},
		{"a known zone", zoneOf("America/Phoenix").String(), "America/Phoenix"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	t.Run("text or nothing", func(t *testing.T) {
		if nullable("") != nil || *nullable(" ") != " " || contains([]string{"order.enter"}, "order") || !contains([]string{"a", "b"}, "b") {
			t.Error("nullable or contains")
		}
	})
}

func TestProceedingText(t *testing.T) {
	long := strings.Repeat("ñ", MaxReasonRunes)
	for _, tc := range []struct{ name, input, note, why string }{
		{"spaces around a note", `{"note":"\n Fictional \t"}`, "Fictional", ""},
		{"no input at all", ``, "", ""},
		{"a note that is a number", `{"note":5}`, "", "not in the expected format"},
		{"broken JSON", `{"note":`, "", "not in the expected format"},
		{"the longest note, in letters of two bytes", `{"note":"` + long + `"}`, long, ""},
		{"one letter more", `{"note":"` + long + `ñ"}`, long + "ñ", "limited to"},
		{"a docket text too long", `{"docket":"` + long + `ñ"}`, "", "limited to"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &processor.Env{}
			env.Command.Body.Input = json.RawMessage(tc.input)
			in, why := readProceeding(env)
			if in.Note != tc.note || (why == "") != (tc.why == "") || !strings.Contains(why, tc.why) {
				t.Errorf("%d letters, %q", len([]rune(in.Note)), why)
			}
		})
	}
}

func TestDecodeText(t *testing.T) {
	var in struct{ Note string }
	for text, ok := range map[string]bool{`{"note":"ñ"}`: true, `{"NOTE":"x"}`: true, `{"note":"x","sealed":true}`: false, `null`: true, `"note"`: false, ``: false} {
		t.Run("input "+text, func(t *testing.T) {
			if err := decode(json.RawMessage(text), &in); (err == nil) != ok {
				t.Error(err)
			}
		})
	}
	if _, why, err := rejection(nil); why != "" || err != nil {
		t.Error(why, err)
	}
	if _, why, err := rejection(fmt.Errorf("apply: %w", &engine.Rejection{Message: "Not yet."})); why != "Not yet." || err != nil {
		t.Error(why, err)
	}
}
