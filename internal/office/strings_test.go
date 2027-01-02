package office

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/calendar"
)

// The name of a file someone uploads, made safe to store and to show.
func TestFileNameText(t *testing.T) {
	long := strings.Repeat("ñ", 200)
	for _, tc := range []struct{ name, in, want string }{
		{"a path of two systems", `..\../home/a.pdf`, "a.pdf"},
		{"a folder", "evidence/", "evidence"},
		{"only a slash", "/", "_"},
		{"a drive's stream", "a.pdf:hidden", "a.pdf_hidden"},
		{"a null byte before the real ending", "a.exe\x00.pdf", "a.exe_.pdf"},
		{"spaces around it", "  report.pdf \n", "report.pdf"},
		{"a long name keeps its ending", long + ".docx", strings.Repeat("ñ", 130) + ".docx"},
		{"a false long ending is dropped", long + "." + strings.Repeat("x", 20), strings.Repeat("ñ", 130)},
		{"a hidden file stays named", ".env", ".env"},
		{"a mark that turns text around cannot hide the ending", "invoice\u202efdp.exe", "invoice_fdp.exe"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := fileName(tc.in); got != tc.want {
				t.Errorf("%q: %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSpreadsheetAndSearchText(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		{"a formula that starts with a sign", cell("+1+cmd|' /C calc'!A0"), "'+1+cmd|' /C calc'!A0"},
		{"a formula that starts with a minus", cell("-2+3"), "'-2+3"},
		{"a macro", cell("@SUM(A1)"), "'@SUM(A1)"},
		{"a tab before a formula", cell("\t=1"), "'\t=1"},
		{"an equals sign inside", cell("a=1"), "a=1"},
		{"an empty cell", cell(""), ""},
		{"a letter of two bytes first", cell("Ñ"), "Ñ"},
		{"a percent sign is not everything", like("100%"), `%100\%%`},
		{"an underscore is not any letter", like("a_b"), `%a\_b%`},
		{"a backslash cannot free the next sign", like(`\%`), `%\\\%%`},
		{"nothing matches everything", like(""), "%%"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
}

func TestMergeText(t *testing.T) {
	vals := map[string]string{"name": "O'Neil & Søn", "trick": "{{name}}", "empty": ""}
	for _, tc := range []struct{ name, body, want, unknown string }{
		{"a value with a field in it is not filled again", "To {{trick}}", "To {{name}}", ""},
		{"one field twice", "{{name}}, {{name}}", "O'Neil & Søn, O'Neil & Søn", ""},
		{"an empty value leaves a line to write on", "Date: {{empty}}.", "Date: ________.", ""},
		{"space and a line break inside the braces", "{{\n name\t}}", "O'Neil & Søn", ""},
		{"single braces are text", "{name}", "{name}", ""},
		{"three braces", "{{{name}}}", "{O'Neil & Søn}", ""},
		{"empty braces are text", "{{}}", "{{}}", ""},
		{"the first unknown field is named", "{{name}} {{one}} {{two}}", "", "one"},
		{"names are exact", "{{Name}}", "", "Name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := merge(tc.body, vals)
			if tc.unknown != "" {
				if p, ok := err.(problem); !ok || p.Field != tc.unknown {
					t.Errorf("%v", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("%q %v", got, err)
			}
		})
	}
}

// The words of a drafted document as Word reads them back.
func TestDocumentText(t *testing.T) {
	read := func(t *testing.T, body string) (lines []string, bold int) {
		t.Helper()
		data, err := docx(body)
		if err != nil {
			t.Fatal(err)
		}
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		file, err := z.Open("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			P []struct {
				R struct {
					T string    `xml:"t"`
					B *struct{} `xml:"rPr>b"`
				} `xml:"r"`
			} `xml:"body>p"`
		}
		if err := xml.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		for _, p := range doc.P {
			lines = append(lines, p.R.T)
			if p.R.B != nil {
				bold++
			}
		}
		return lines, bold
	}
	for _, tc := range []struct {
		name, body string
		want       []string
		bold       int
	}{
		{"markup in a name stays text", `</w:t><w:b/>`, []string{`</w:t><w:b/>`}, 0},
		{"Windows line breaks make one line each", "a\r\nb\r\n\r\nc", []string{"a", "b", "", "c"}, 0},
		{"a heading needs its space", "#a\n# b", []string{"#a", "b"}, 1},
		{"a control character is replaced", "a\x01b", []string{"a\ufffdb"}, 0},
		{"quotes and letters of other scripts", "«Ñ» “日本”", []string{"«Ñ» “日本”"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if lines, bold := read(t, tc.body); !slices.Equal(lines, tc.want) || bold != tc.bold {
				t.Errorf("%q, %d bold", lines, bold)
			}
		})
	}
}

// One slip of the finger apart, and no more.
func TestNearText(t *testing.T) {
	for _, tc := range []struct {
		name, a, b string
		want       bool
	}{
		{"a letter missing at the start", "ohnson", "johnson", true},
		{"a letter too many at the end", "smiths", "smith", true},
		{"the first two letters swapped", "msith", "smith", true},
		{"the last two letters swapped", "okafro", "okafor", true},
		{"one accent apart", "muñoz", "munoz", true},
		{"two letters changed", "smith", "smyty", false},
		{"two letters missing", "smith", "smi", false},
		{"letters two apart swapped", "abcde", "cbade", false},
		{"three letters must be equal", "lee", "lea", false},
		{"three letters against four", "lee", "leer", false},
		{"nothing equals nothing", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if near(tc.a, tc.b) != tc.want || near(tc.b, tc.a) != tc.want {
				t.Errorf("%q and %q: %v, %v", tc.a, tc.b, near(tc.a, tc.b), near(tc.b, tc.a))
			}
		})
	}
}

func TestMatchNameText(t *testing.T) {
	for _, tc := range []struct{ name, searched, known, want string }{
		{"a hyphen is a space", "Ana Ruiz-Soto", "Ruiz Soto, Ana", "same"},
		{"an apostrophe splits a name", "Mary O'Brien", "O Brien Mary", "same"},
		{"a name written closed is still close", "Mary OBrien", "Mary O'Brien", "close"},
		{"two slips in two names", "Jhon Smtih", "John Smith", "close"},
		{"an organization's number", "Studio 54 LLC", "Studio 45 LLC", ""},
		{"another script", "Иван Петров", "ПЕТРОВ, Иван", "same"},
		{"only marks", "-- ,", "Rosa Okafor", ""},
		{"a middle initial", "Rosa M. Okafor", "Rosa Okafor", "close"},
		{"the exact word is taken before the near one", "Maria Marla", "Marla Maria", "same"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchName(tc.searched, tc.known); got != tc.want {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
	t.Run("a combining accent splits no word it should not", func(t *testing.T) {
		if got := words("Núñez-O'Neil 3rd"); !slices.Equal(got, []string{"núñez", "o", "neil", "3rd"}) {
			t.Errorf("%q", got)
		}
	})
}

func TestSplitListText(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     []string
	}{
		{"three kinds of separator", "a, b; c\nd", []string{"a", "b", "c", "d"}},
		{"spaces inside a value stay", " Ruiz  Soto ;", []string{"Ruiz  Soto"}},
		{"separators alone", ",;\n ,", nil},
		{"Windows line breaks", "a\r\nb", []string{"a", "b"}},
		{"a value twice is kept twice", "a,a", []string{"a", "a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := splitList(tc.in); !slices.Equal(got, tc.want) {
				t.Errorf("%q", got)
			}
		})
	}
}

// An assessment's questions as an administrator types them.
func TestQuestionsText(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"a colon in the question", "Ever asked: why? : yes=1, no=0", "Ever asked: why?||yes/1 no/0"},
		{"a need in brackets", "Has work [employment]: no=2, yes=0", "Has work|employment|no/2 yes/0"},
		{"brackets that are not at the end", "Age [years] now: 1=1, 2=0", "Age [years] now||1/1 2/0"},
		{"an equals sign in an answer", "Score: a=b=3, c=0", "Score||a=b/3 c/0"},
		{"a need nobody listed", "Has work [luck]: no=2, yes=0", ""},
		{"one answer is no choice", "Alone: yes=1", ""},
		{"points below nothing", "Q: a=-1, b=0", ""},
		{"points over a thousand", "Q: a=1001, b=0", ""},
		{"an answer without words", "Q: =1, b=0", ""},
		{"spaces for an answer", "Q:  =1, b=0", ""},
		{"no question before the colon", ": a=1, b=0", ""},
		{"no colon", "Q a=1 b=0", ""},
		{"only empty lines", "\n \n", ""},
		{"empty lines between questions", "\nQ: a=1, b=0\n\nR: c=1, d=0\n", "Q||a/1 b/0;R||c/1 d/0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			qs, err := questions(tc.in)
			var out []string
			for _, q := range qs {
				var as []string
				for _, a := range q.Answers {
					as = append(as, fmt.Sprintf("%s/%d", a.Text, a.Points))
				}
				out = append(out, q.Text+"|"+q.Need+"|"+strings.Join(as, " "))
			}
			if got := strings.Join(out, ";"); got != tc.want || (err == nil) != (tc.want != "") {
				t.Errorf("%q %v", got, err)
			}
		})
	}
	t.Run("201 questions are too many", func(t *testing.T) {
		if _, err := questions(strings.Repeat("Q: a=1, b=0\n", 201)); err == nil {
			t.Error("accepted")
		}
	})
}

// Levels must cover every score a person can get, once.
func TestLevelsText(t *testing.T) {
	qs, err := questions("A: yes=3, no=1\nB: yes=2, no=0") // 1 to 5 points
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, in string
		ok       bool
	}{
		{"in any order", "maximum: 4-5\nminimum: 0 - 3", true},
		{"a score between two levels", "minimum: 0-2\nmaximum: 4-5", false},
		{"a score in two levels", "minimum: 0-3\nmaximum: 3-5", false},
		{"the lowest score has no level", "minimum: 2-3\nmaximum: 4-5", false},
		{"the highest score has no level", "minimum: 0-3\nmaximum: 4-4", false},
		{"a level nobody has", "extreme: 0-9", false},
		{"backwards", "minimum: 5-0", false},
		{"a level without an end", "minimum: 0", false},
		{"no levels", " \n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := bands(tc.in, qs); (err == nil) != tc.ok {
				t.Errorf("%v", err)
			}
		})
	}
}

func TestScoreText(t *testing.T) {
	form := record{"questions": "Work [employment]: no=2, some=1, yes=0\nHome [housing]: no=3, yes=0", "levels": "minimum: 0-2\nmaximum: 3-5"}
	for _, tc := range []struct {
		name        string
		given       any
		total       int
		level, high string
		ok          bool
	}{
		{"half the points make a need stand out", []any{json.Number("1"), json.Number("1")}, 1, "minimum", "employment", true},
		{"needs are named in the court's order", []any{"0", "0"}, 5, "maximum", "employment housing", true},
		{"no points, no needs", []any{"2", "1"}, 0, "minimum", "", true},
		{"an answer left out", []any{"0"}, 0, "", "", false},
		{"an answer that is not there", []any{"0", "2"}, 0, "", "", false},
		{"an answer in words", []any{"no", "yes"}, 0, "", "", false},
		{"answers that are not a list", "0,0", 0, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			total, level, high, kept, err := score(form, tc.given)
			if total != tc.total || level != tc.level || high != tc.high || (err == nil) != tc.ok || (tc.ok && len(kept) != 2) {
				t.Errorf("%d %q %q %v", total, level, high, err)
			}
		})
	}
	t.Run("a form that cannot be read", func(t *testing.T) {
		if _, _, _, _, err := score(record{"questions": "?"}, []any{}); err == nil {
			t.Error("bad questions scored")
		}
		if _, _, _, _, err := score(record{"questions": "Q: a=1, b=0", "levels": "?"}, []any{"0"}); err == nil {
			t.Error("bad levels scored")
		}
	})
}

func TestOfficeSmallTexts(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		{"a refund", dollars("-5"), "-0.05"},
		{"a large refund", dollars("-120000"), "-1200.00"},
		{"exactly one dollar", dollars("100"), "1.00"},
		{"no digits", dollars(""), "0.00"},
		{"a column with two capitals", column("ssnLast4No"), "ssn_last4_no"},
		{"a name with an empty part", camel("due__on"), "dueOn"},
		{"placeholders for text", places(3), "c1::text, c2::text, c3::text"},
		{"placeholders of another type", places(2, "::uuid"), "c1::uuid, c2::uuid"},
		{"no placeholders", places(0), ""},
		{"a whole number as text", toText(int64(-9007199254740993)), "-9007199254740993"},
		{"a number keeps the digits it was sent with", toText(json.Number("1.50")), "1.50"},
		{"a value that is neither", toText(true), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("%q, want %q", tc.got, tc.want)
			}
		})
	}
	t.Run("text that is not a number counts as none", func(t *testing.T) {
		if num("12x") != 0 || num("12") != 12 || num(nil) != 0 || num(int64(7)) != 7 {
			t.Error(num("12x"), num("12"), num(nil), num(int64(7)))
		}
	})
	t.Run("a missing yes is a no", func(t *testing.T) {
		if orFalse(nil) != false || orFalse(true) != true {
			t.Error("orFalse")
		}
	})
}

// Rows as PostgreSQL writes them, and errors as the log may hold them.
func TestStoredText(t *testing.T) {
	got, err := toRecord([]byte(`{"matter_id":"m","office_id":"o","removed_at":"x","storage_ref":"s","closed_on":null,"title":"Año"}`))
	if err != nil || len(got) != 2 || got["matterId"] != "m" || got["title"] != "Año" {
		t.Errorf("%v %v", got, err)
	}
	if got, err := toRecord([]byte(`null x`)); err == nil && len(got) != 0 {
		t.Errorf("%v", got)
	}
	if _, err := toRecord([]byte(`{`)); err == nil {
		t.Error("broken JSON was read")
	}
	secret := &pgconn.PgError{Code: "23505", ConstraintName: "matter_number_key", Detail: "Key (name)=(Ana Ruiz) already exists.", Message: "Ana Ruiz"}
	if got := redact(fmt.Errorf("save: %w", secret)); got != "database error 23505 matter_number_key" {
		t.Errorf("%s", got)
	}
	if got := redact(errors.New("closed")); got != "closed" {
		t.Errorf("%s", got)
	}
	if merged(record{"a": 1, "b": 2}, record{"b": nil}, "b") != nil || merged(record{"a": 1}, record{}, "a") != 1 {
		t.Error("a value that was cleared came back")
	}
}

// When an office's own deadlines fall, on the court's calendar.
func TestOfficeDueDates(t *testing.T) {
	cal, err := calendar.New(calendar.Version{Calendar: "c", Version: 1, TimeZone: "America/Los_Angeles", From: calendar.MustDate("2027-01-01"), ClosedWeekdays: []string{"saturday", "sunday"},
		Holidays: []calendar.Holiday{{Date: calendar.MustDate("2027-05-31"), Name: "Memorial Day", Authority: "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 3, 16, 6, 0, 0, 0, time.UTC)
	s := &Server{cfg: Config{Calendar: cal, Now: func() time.Time { return now }}}
	for _, tc := range []struct {
		name, from string
		period     int
		unit, kind string
		want       string
	}{
		{"rolls past a weekend and a holiday", "2027-05-19", 10, "days", "response", "2027-06-01"},
		{"a limitation does not roll", "2027-05-19", 10, "days", "limitation", "2027-05-29"},
		{"speedy trial does not roll", "2027-05-19", 10, "days", "speedyTrial", "2027-05-29"},
		{"court days skip the holiday", "2027-05-28", 1, "courtDays", "response", "2027-06-01"},
		{"a month from its last day", "2027-01-31", 1, "months", "limitation", "2027-02-28"},
		{"a year from a leap day", "2028-02-29", 1, "years", "limitation", "2029-02-28"},
		{"a day that never was", "2027-02-29", 1, "days", "response", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := s.due(tc.from, tc.period, tc.unit, tc.kind, "Fictional rule 1")
			got := ""
			if err == nil {
				got = r.Due.String()
			}
			if got != tc.want {
				t.Errorf("%s %v", got, err)
			}
		})
	}
	if s.today().String() != "2027-03-15" || s.zone().String() != "America/Los_Angeles" {
		t.Error(s.today(), s.zone())
	}
	now = time.Date(2026, 3, 16, 6, 0, 0, 0, time.UTC) // before the calendar begins
	if s.today().String() != "2026-03-16" || s.zone() != time.UTC {
		t.Error(s.today(), s.zone())
	}
}
