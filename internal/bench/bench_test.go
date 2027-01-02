package bench

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"openxcms/internal/calendar"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func date(t *testing.T, s string) calendar.Date {
	t.Helper()
	d, err := calendar.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFieldValues(t *testing.T) {
	for _, tc := range []struct {
		f    Field
		in   any
		ok   bool
		want any
	}{
		{f("t", "line"), " a ", true, "a"},
		{f("t", "line"), strings.Repeat("é", 300), true, strings.Repeat("é", 300)},
		{f("t", "line"), strings.Repeat("a", 301), false, nil},
		{f("t", "line"), "a\x00", false, nil},
		{f("t", "line").must(), "  ", false, nil},
		{f("t", "line"), "", true, nil},
		{f("t", "line"), true, false, nil},
		{f("n", "integer"), json.Number("7"), true, int64(7)},
		{f("n", "integer"), json.Number("-1"), false, nil},
		{f("n", "integer"), json.Number("1.5"), false, nil},
		{f("n", "integer"), "7", false, nil},
		{f("n", "fraction"), json.Number("0.25"), true, 0.25},
		{f("n", "fraction"), json.Number("1.2"), false, nil},
		{f("d", "date"), "2027-02-30", false, nil},
		{f("d", "date"), "2027-02-28", true, "2027-02-28"},
		{f("d", "time"), "24:00", false, nil},
		{f("d", "time"), "09:30", true, "09:30"},
		{f("c", "case"), "dept9-0316", true, "dept9-0316"},
		{f("c", "case"), "../me", false, nil},
		{f("c", "document"), "/api/v1/cases/c-1/documents/0a1b", true, "/api/v1/cases/c-1/documents/0a1b"},
		{f("c", "document"), "/api/v1/filings/f1/items/2", true, "/api/v1/filings/f1/items/2"},
		{f("c", "document"), "https://example.org/x", false, nil},
		{f("c", "document"), "/api/v1/cases/../me", false, nil},
		{f("u", "url"), "https://law.example.org/a?b=c", true, "https://law.example.org/a?b=c"},
		{f("u", "url"), "http://law.example.org", false, nil},
		{f("u", "url"), "javascript:alert(1)", false, nil},
		{f("u", "url"), "https://user:pass@example.org", false, nil},
		{f("p", "person"), "not-a-uuid", false, nil},
		{pick("k", "a b"), "c", false, nil},
		{f("b", "boolean"), "true", false, nil},
	} {
		got, ok := tc.f.value(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s %v: got %v, %v", tc.f.Type, tc.in, got, ok)
		}
	}
}

func TestOccurs(t *testing.T) {
	start, until := date(t, "2027-03-01"), date(t, "2027-03-29")
	for _, tc := range []struct {
		day, repeats string
		want         bool
	}{
		{"2027-03-01", "none", true}, {"2027-03-08", "none", false}, {"2027-02-22", "weekly", false},
		{"2027-03-08", "weekly", true}, {"2027-03-09", "weekly", false}, {"2027-03-29", "weekly", true}, {"2027-04-05", "weekly", false},
		{"2027-03-08", "biweekly", false}, {"2027-03-15", "biweekly", true},
	} {
		if got := Occurs(start, date(t, tc.day), tc.repeats, &until); got != tc.want {
			t.Errorf("%s %s: %v", tc.repeats, tc.day, got)
		}
	}
}

func TestColumnNames(t *testing.T) {
	for in, want := range map[string]string{"caseId": "case_id", "documentTitle": "document_title", "x": "x", "untilOn": "until_on"} {
		if got := column(in); got != want {
			t.Errorf("column(%s) = %s", in, got)
		}
		if got := camel(want); got != in {
			t.Errorf("camel(%s) = %s", want, got)
		}
	}
}

// Every word the page asks for is in the catalog, in English and Spanish,
// and so is a name for every kind, field, and choice.
func TestPageWords(t *testing.T) {
	files, err := Page(`/"x`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files["index.html"]), `href="/&#34;x"`) {
		t.Error("the home address is not escaped")
	}
	words := map[string][]string{}
	if err := json.Unmarshal(files["messages.json"], &words); err != nil {
		t.Fatal(err)
	}
	for k, v := range words {
		if len(v) != 2 || v[0] == "" || v[1] == "" {
			t.Errorf("%s has no English or no Spanish", k)
			continue
		}
		vars := regexp.MustCompile(`\{\w+\}`)
		a, b := vars.FindAllString(v[0], -1), vars.FindAllString(v[1], -1)
		if len(a) != len(b) {
			t.Errorf("%s: the languages take different values", k)
		}
	}
	need := func(keys ...string) {
		for _, k := range keys {
			if words[k] != nil {
				return
			}
		}
		t.Errorf("no words for %s", strings.Join(keys, " or "))
	}
	for _, m := range regexp.MustCompile(`\bt\("([^"]+)"`).FindAllStringSubmatch(string(files["bench.js"]), -1) {
		if !strings.HasSuffix(m[1], ".") {
			need(m[1])
		}
	}
	silent := regexp.MustCompile(`const SILENT = \[(.*)\]`).FindStringSubmatch(string(files["bench.js"]))[1]
	for _, k := range Kinds {
		if k.Name != "watch" {
			need("kind." + k.Name)
		}
		for _, f := range k.Fields {
			if strings.Contains(silent, `"`+f.Name+`"`) || k.Name == "draft" || (k.Name == "note" && f.Name == "kind") {
				continue
			}
			need("field."+k.Name+"."+f.Name, "field."+f.Name)
			for _, o := range f.Options {
				need("option."+f.Name+"."+o, "option."+o)
			}
		}
	}
}

// Every address the bench serves is in its contract, and nothing else is.
func TestContract(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/bench.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	want, have := []string{}, []string{"GET /api/v1/bench"}
	for p, ops := range doc.Paths {
		for m := range ops {
			want = append(want, strings.ToUpper(m)+" "+p)
		}
	}
	for r := range (&Server{}).routes() {
		m, p, _ := strings.Cut(r, " ")
		have = append(have, m+" /api/v1/bench/{judge}"+p)
	}
	slices.Sort(want)
	slices.Sort(have)
	if !slices.Equal(want, have) {
		t.Errorf("contract:\n%s\nserved:\n%s", strings.Join(want, "\n"), strings.Join(have, "\n"))
	}
	for _, k := range Kinds {
		if !strings.Contains(string(raw), k.Name) {
			t.Errorf("the contract does not name the kind %s", k.Name)
		}
	}
}
