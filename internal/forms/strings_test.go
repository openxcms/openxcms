package forms

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanFileNameText(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"a Windows path", `C:\Users\Ann\deed.pdf`, "deed.pdf"},
		{"a line break in the middle", "de\r\ned.pdf", "deed.pdf"},
		{"only control characters", "\x01\x7f", "attachment.pdf"},
		{"the folder above", "..", "attachment.pdf"},
		{"the folder above behind a control character", "\x01..", "attachment.pdf"},
		{"nothing after the last slash is the folder's name", "a/b/", "b"},
		{"200 characters of three bytes", strings.Repeat("法", 201), strings.Repeat("法", 200)},
		{"a mark that turns text around", "deed\u202efdp.exe", "deedfdp.exe"},
		{"letters written from the right stay", "עברית.pdf", "עברית.pdf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := CleanFileName(tc.in); got != tc.want {
				t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestMoneyText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		cents    int64
		ok       bool
	}{
		{"twelve digits", "999999999999", 99999999999900, true},
		{"thirteen digits", "9999999999999", 0, false},
		{"four groups", "999,999,999,999.99", 99999999999999, true},
		{"five groups", "1,000,000,000,000", 0, false},
		{"one decimal", "$5.0", 0, false},
		{"a dollar sign alone", "$", 0, false},
		{"zeros in front", "0005.05", 505, true},
		{"spaces alone are no answer", "   ", 0, true},
	} {
		t.Run("cents: "+tc.name, func(t *testing.T) {
			if got, ok := Cents(tc.in); got != tc.cents || ok != tc.ok {
				t.Errorf("%q: %d %v", tc.in, got, ok)
			}
		})
	}
	for _, tc := range []struct{ name, in, want string }{
		{"commas are put right", "1234567", "$1,234,567.00"},
		{"commas in the wrong place go", "12,34", "$1,234.00"},
		{"zeros in front go", "000", "$0.00"},
		{"what is not an amount stays as it was", "about $5", "about $5"},
		{"one decimal stays as it was", "5.5", "5.5"},
		{"letters for cents stay as they were", "5.ab", "5.ab"},
		{"cents alone stay as they were", ".50", ".50"},
		{"a hundred has no comma", "$100.25", "$100.25"},
	} {
		t.Run("printed: "+tc.name, func(t *testing.T) {
			if got := formatMoney(tc.in); got != tc.want {
				t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// Words put into a message are only words: they cannot name another slot.
func TestFillText(t *testing.T) {
	signed := "Signed electronically by {name} on {date} at {time}."
	for _, tc := range []struct {
		name, msg string
		args      map[string]string
		want      string
	}{
		{"a signer named like a slot", signed, map[string]string{"name": "{date}", "date": "{time}", "time": "9:00"}, "Signed electronically by {date} on {time} at 9:00."},
		{"a slot used twice", "{n} of {n}", map[string]string{"n": "2"}, "2 of 2"},
		{"a slot nobody filled stays", "{n} of {m}", map[string]string{"n": "2"}, "2 of {m}"},
		{"an empty word", "a{n}b", map[string]string{"n": ""}, "ab"},
		{"nothing to fill", "a { b } c", nil, "a { b } c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 50 { // a map has no order: the answer must not depend on it
				if got := fill(tc.msg, tc.args); got != tc.want {
					t.Fatalf("%q, want %q", got, tc.want)
				}
			}
		})
	}
	for _, tc := range []struct{ name, tmpl, want string }{
		{"a value with braces is not filled again", "Estate of {a}", "Estate of {b}"},
		{"a value nobody gave is empty", "[{none}]", "[]"},
		{"braces inside braces", "{{b}}", "{x}"},
		{"a brace that never closes", "{b", "{b"},
	} {
		t.Run("template: "+tc.name, func(t *testing.T) {
			if got := FillTemplate(tc.tmpl, map[string]string{"a": "{b}", "b": "x"}); got != tc.want {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
}

// Lines on paper: every line fits, and no word is lost.
func TestWrapText(t *testing.T) {
	const size, width = 10, 100
	for name, in := range map[string]string{
		"a word longer than the line":        strings.Repeat("w", 90),
		"a long word after a short one":      "see " + strings.Repeat("x", 60),
		"a long word before a short one":     strings.Repeat("x", 60) + " ends",
		"a long word of two bytes a letter":  strings.Repeat("ñ", 70),
		"a long word of four bytes a letter": strings.Repeat("𝔸", 50),
		"many short words":                   strings.Repeat("in re ", 40),
		"a sentence":                         "The petitioner asks the court to appoint a guardian of the person and the estate.",
	} {
		t.Run(name, func(t *testing.T) {
			lines := wrap(in, size, false, width)
			for _, l := range lines {
				if !utf8.ValidString(l) || textWidth(l, size, false) > width || l == "" {
					t.Errorf("line %q is %.1f wide", l, textWidth(l, size, false))
				}
			}
			if got, want := strings.ReplaceAll(strings.Join(lines, ""), " ", ""), strings.ReplaceAll(in, " ", ""); got != want {
				t.Errorf("words changed: %q", got)
			}
		})
	}
	t.Run("a line too narrow for a letter still ends", func(t *testing.T) {
		if got := wrap("añ𝔸", size, false, 0.1); !slices.Equal(got, []string{"a", "ñ", "𝔸"}) {
			t.Errorf("%q", got)
		}
	})
	t.Run("no words are one empty line", func(t *testing.T) {
		if got := wrap(" \n\t", size, false, width); !slices.Equal(got, []string{""}) {
			t.Errorf("%q", got)
		}
	})
	t.Run("bold words are wider", func(t *testing.T) {
		if textWidth("Order", size, true) <= textWidth("Order", size, false) || textWidth("iii", size, false) >= textWidth("WWW", size, false) {
			t.Error("widths")
		}
	})
}

// Every answer a filer can type, and what the clerk is told about it.
func TestAnswerText(t *testing.T) {
	opts := []Option{{Value: "a", Label: "A"}, {Value: "b", Label: "B"}}
	one := func(s string) Value { return Value{Text: s} }
	for _, tc := range []struct {
		name string
		fd   Field
		v    Value
		want string // part of the message, empty when the answer is good
	}{
		{"a line break in a line", Field{Type: "text"}, one("a\nb"), "cannot be printed"},
		{"a line break in a narrative", Field{Type: "textarea"}, one("a\n\tb"), ""},
		{"a bell in a narrative", Field{Type: "textarea"}, one("a\ab"), "cannot be printed"},
		{"200 letters of two bytes", Field{Type: "text"}, one(strings.Repeat("ñ", 200)), ""},
		{"201 letters", Field{Type: "text"}, one(strings.Repeat("ñ", 201)), "limited to 200 characters"},
		{"4001 letters of narrative", Field{Type: "textarea"}, one(strings.Repeat("a", 4001)), "limited to 4000"},
		{"a limit of its own", Field{Type: "text", Max: 3}, one("abcd"), "limited to 3"},
		{"a leap day", Field{Type: "date"}, one(" 2028-02-29 "), ""},
		{"a day that never was", Field{Type: "date"}, one("2027-02-29"), "must be a date"},
		{"a negative number", Field{Type: "number"}, one("-12"), ""},
		{"a number with a point", Field{Type: "number"}, one("1.0"), "whole number"},
		{"ten digits", Field{Type: "number"}, one("1234567890"), "whole number"},
		{"an amount in words", Field{Type: "money"}, one("five"), "amount in dollars"},
		{"an address with a name", Field{Type: "email"}, one("Ann <ann@example.test>"), "email address"},
		{"an address with letters of another script", Field{Type: "email"}, one("josé@example.test"), ""},
		{"two addresses", Field{Type: "email"}, one("a@example.test, b@example.test"), "email address"},
		{"a telephone number with an extension", Field{Type: "tel"}, one("555-0100 x12"), "phone number"},
		{"a telephone number from abroad", Field{Type: "tel"}, one("+44 (20) 7946.0100"), ""},
		{"an option in capitals", Field{Type: "choice", Options: opts}, one("A"), "not on the form"},
		{"a box ticked with another word", Field{Type: "check"}, one("true"), "checked or left empty"},
		{"one option twice", Field{Type: "checks", Options: opts}, Value{List: []string{"a", "a"}}, "not on the form"},
		{"both options", Field{Type: "checks", Options: opts}, Value{List: []string{"b", "a"}}, ""},
		{"text for a list", Field{Type: "checks", Options: opts}, one("a"), "list of options"},
		{"a list for text", Field{Type: "text"}, Value{List: []string{"a"}}, "single answer"},
		{"spaces for a required answer", Field{Type: "text", Required: true}, one("  "), "is required"},
		{"an answer in the court's own box", Field{Type: "text", CourtUse: true}, one("GC-1"), "court use only"},
		{"the court's own box left alone", Field{Type: "text", CourtUse: true, Required: true}, Value{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.fd.Label = "The answer"
			got := checkValue(&tc.fd, tc.v)
			if (got == "") != (tc.want == "") || !strings.Contains(got, tc.want) || (got != "" && !strings.HasPrefix(got, "The answer")) {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
}

// Sums on a form: an answer that is wrong by itself does not also fail them.
func TestSumText(t *testing.T) {
	ck := Check{Add: []string{"start", "in"}, Subtract: []string{"out"}, Equals: "end"}
	for _, tc := range []struct {
		name                string
		start, in, out, end string
		bad                 string
		ok, checked         bool
	}{
		{"it adds up in three styles", "$1,000", "250.50", "50", "1200.50", "", true, true},
		{"one cent off", "1000", "0", "0", "999.99", "", false, true},
		{"a blank counts as nothing", "", "5", "", "5.00", "", true, true},
		{"an amount in words is not summed", "ten", "0", "0", "10", "", false, false},
		{"an answer already refused is not summed", "10", "0", "0", "10", "end", false, false},
		{"payments larger than all", "10", "0", "20", "0", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := map[string]Value{"start": {Text: tc.start}, "in": {Text: tc.in}, "out": {Text: tc.out}, "end": {Text: tc.end}}
			if ok, checked := ck.holds(v, map[string]bool{tc.bad: true}); ok != tc.ok || checked != tc.checked {
				t.Errorf("%v %v", ok, checked)
			}
		})
	}
}

// Answers printed on a document, as SVG.
func TestPrintedAnswerText(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines []string
		want  []string
		not   string
		spans int
	}{
		{"markup is text", []string{`<b>&"`}, []string{"&lt;b&gt;&amp;"}, "<b>", 0},
		{"an empty line moves the next one down two", []string{"a", " ", "b"}, []string{`dy="20"`}, "", 1},
		{"empty lines at the end go", []string{"a", "", " "}, []string{">a</text>"}, "tspan", 0},
		{"an empty first line", []string{"", "b"}, []string{`y="30"`, ">b</text>"}, "tspan", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := valueText(tc.lines, 5, 20, 10)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("no %q in %s", w, got)
				}
			}
			if (tc.not != "" && strings.Contains(got, tc.not)) || strings.Count(got, "<tspan") != tc.spans {
				t.Errorf("%s", got)
			}
		})
	}
	t.Run("nothing to print", func(t *testing.T) {
		if got := valueText([]string{" ", ""}, 0, 0, 10); got != "" {
			t.Errorf("%q", got)
		}
	})
	t.Run("only single answers become texts", func(t *testing.T) {
		got := Texts(map[string]Value{"a": {Text: "x"}, "b": {List: []string{"y"}}, "c": {}})
		if _, list := got["b"]; list || len(got) != 2 || got["a"] != "x" {
			t.Errorf("%v", got)
		}
	})
}
