package office

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestMatchName(t *testing.T) {
	for _, c := range []struct{ a, b, want string }{
		{"Rosa Okafor", "Okafor, Rosa", "same"},
		{"ROSA OKAFOR", "rosa okafor", "same"},
		{"Rosa Okafor", "Rosa Maria Okafor", "close"},
		{"Rosa Okafor", "Rosa Okofor", "close"},
		{"Rosa Okafor", "Roas Okafor", "close"},
		{"Rosa Okafor", "Rosa Okafo", "close"},
		{"Rosa Okafor", "Rosa Lindqvist", ""},
		{"Okafor", "Rosa Okafor", ""}, // one name alone is no match
		{"Northgate", "northgate", "same"},
		{"José Núñez", "NÚÑEZ José", "same"},
		{"Ann Lee", "Ana Lee", ""}, // short words must be equal
		{"", "Rosa", ""},
		{"Rosa Rosa", "Rosa Okafor", ""}, // a word is used once
	} {
		if got := matchName(c.a, c.b); got != c.want {
			t.Errorf("%q and %q: %q, want %q", c.a, c.b, got, c.want)
		}
	}
}

func TestMerge(t *testing.T) {
	vals := map[string]string{"matter.title": "Smith & Co", "court.number": ""}
	got, err := merge("Re: {{ matter.title }} no. {{court.number}}", vals)
	if err != nil || got != "Re: Smith & Co no. ________" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := merge("{{matter.titel}}", vals); err == nil || err.(problem).Field != "matter.titel" {
		t.Errorf("an unknown field: %v", err)
	}
}

func TestDocx(t *testing.T) {
	data, err := docx("# HEAD\nA & B <c>\n  indented")
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := io.ReadAll(f)
	for _, want := range []string{"<w:b/>", "HEAD", "A &amp; B &lt;c&gt;", "  indented"} {
		if !strings.Contains(string(doc), want) {
			t.Errorf("no %q in %s", want, doc)
		}
	}
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{"../../etc/passwd": "passwd", `C:\x\a.pdf`: "a.pdf", "": "document", "..": "document", "a\nb.txt": "a_b.txt", `q"uote.txt`: "q_uote.txt"} {
		if got := fileName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if n := len([]rune(fileName(strings.Repeat("é", 400) + ".pdf"))); n > 150 {
		t.Errorf("a long name keeps %d characters", n)
	}
}

func TestICS(t *testing.T) {
	at := time.Date(2027, 2, 1, 17, 0, 0, 0, time.UTC)
	out := string(ics([]entry{{ID: "a", Title: "Meet; talk, " + strings.Repeat("ñ", 60), Starts: &at, Number: "2027-00001"}, {ID: "b", Title: "Due", On: "2027-02-03"}}, at))
	for _, l := range strings.Split(out, "\r\n") {
		if len(l) > 75 {
			t.Errorf("a line of %d bytes", len(l))
		}
	}
	plain := strings.ReplaceAll(out, "\r\n ", "")
	for _, want := range []string{"DTSTART:20270201T170000Z", `SUMMARY:2027-00001 Meet\; talk\, `, "DTSTART;VALUE=DATE:20270203"} {
		if !strings.Contains(plain, want) {
			t.Errorf("no %q in\n%s", want, plain)
		}
	}
}

func TestClashes(t *testing.T) {
	at := func(h, m int) *time.Time { v := time.Date(2027, 2, 1, h, m, 0, 0, time.UTC); return &v }
	list := []entry{{ID: "1", Who: "a", Starts: at(9, 0)}, {ID: "2", Who: "a", Starts: at(9, 30)}, {ID: "3", Who: "b", Starts: at(9, 0)},
		{ID: "4", Who: "a", Starts: at(10, 30)}, {ID: "5", Starts: at(9, 0)}, {ID: "6", Who: "a", On: "2027-02-01"}}
	clashes(list)
	var hit []string
	for _, e := range list {
		if e.Clash {
			hit = append(hit, e.ID)
		}
	}
	if !slices.Equal(hit, []string{"1", "2"}) {
		t.Errorf("clashes %v", hit)
	}
}

func TestDollarsAndCells(t *testing.T) {
	for in, want := range map[string]string{"0": "0.00", "5": "0.05", "120000": "1200.00"} {
		if got := dollars(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	if cell("=1+1") != "'=1+1" || cell("ok") != "ok" {
		t.Error("a formula reaches the spreadsheet")
	}
}

// Every kind can be read and written by someone, its lists and lookups name
// real fields, and its names survive the trip to a column and back.
func TestKinds(t *testing.T) {
	refs := []string{"line", "text", "date", "instant", "integer", "number", "money", "boolean", "choice", "json", "names", "account", "answers", "courtCase", "member"}
	for _, k := range slices.Concat(KindsOf[Law], KindsOf[Supervision]) {
		if len(k.Read) == 0 || len(k.Write) == 0 || k.Sort == "" {
			t.Errorf("%s: no readers, writers, or order", k.Name)
		}
		for _, n := range k.List {
			if k.field(n) == nil && n != "createdAt" {
				t.Errorf("%s lists %s, which it does not have", k.Name, n)
			}
		}
		for _, f := range k.Fields {
			if camel(column(f.Name)) != f.Name {
				t.Errorf("%s.%s becomes %s", k.Name, f.Name, camel(column(f.Name)))
			}
			if !slices.Contains(refs, f.Type) && !slices.ContainsFunc(slices.Concat(KindsOf[Law], KindsOf[Supervision]), func(x *Kind) bool { return x.Name == f.Type }) {
				t.Errorf("%s.%s has type %s", k.Name, f.Name, f.Type)
			}
			if (f.Type == "choice") != (len(f.Options) > 0) {
				t.Errorf("%s.%s: choices %v", k.Name, f.Name, f.Options)
			}
			if d, ok := f.Default.(string); ok && !slices.Contains(f.Options, d) {
				t.Errorf("%s.%s: default %q is no choice", k.Name, f.Name, d)
			}
		}
	}
}

// Every text the page can show has words in English and Spanish.
func TestWords(t *testing.T) {
	raw, err := web.ReadFile("web/messages.json")
	if err != nil {
		t.Fatal(err)
	}
	var words map[string][]string
	if err := json.Unmarshal(raw, &words); err != nil {
		t.Fatal(err)
	}
	for k, w := range words {
		if len(w) != 2 || w[0] == "" || w[1] == "" {
			t.Errorf("%s: %q", k, w)
		}
	}
	need := func(keys ...string) {
		if !slices.ContainsFunc(keys, func(k string) bool { return words[k] != nil }) {
			t.Errorf("no words for %s", keys[0])
		}
	}
	kinds := append(slices.Concat(KindsOf[Law], KindsOf[Supervision]), custody)
	for _, k := range kinds {
		if k != custody {
			need("kind." + k.Name)
			need("kinds." + k.Name)
		}
		for _, f := range k.Fields {
			need("field."+k.Name+"."+f.Name, "field."+f.Name)
			for _, o := range f.Options {
				need("option."+f.Name+"."+o, "option."+o)
			}
		}
		for _, n := range k.List {
			need("field."+k.Name+"."+n, "field."+n)
		}
	}
	for _, r := range reports {
		need("report." + r.Name)
		need("reportHelp." + r.Name)
		for _, c := range r.Columns {
			need("column." + c.Name)
		}
	}
	for _, r := range []string{"client"} {
		need("option.role."+r, "option."+r)
	}
	for _, w := range strings.Fields("contactDue testPending missedContact termEnds reassess requirementDue alertOpen violationOpen replyDue reportDue consentEnds paymentDue") {
		need("attention." + w)
	}
	for _, w := range strings.Fields("moved workChanged policeContact needsHelp") {
		need("checkIn." + w)
		need("field.checkIn." + w)
	}
	for _, w := range strings.Fields("endsOn contact soberDays phase criteria next balance responses officer lastCheckIn") {
		need("standing." + w)
	}
	for _, w := range strings.Fields("instrument standard guide phaseRule") {
		need("setup." + w)
	}
	need("field.draw.group")
	need("field.draw.count")
	need("field.assign.role")
	need("field.checkIn.message")
	// Codes and actions, as the source writes them.
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for re, prefix := range map[string]string{`bad\("(\w+)"`: "error.", `problem\{[\w.]+, "(\w+)"`: "error.", `notes = append\(notes, "(\w+)"`: "notice.", `action(?:: |, a\.kind, a\.id = |[ ]*= )"(\w+)"`: "act."} {
			for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(string(src), -1) {
				need(prefix + m[1])
			}
		}
	}
	src, err := web.ReadFile("web/office.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`\bt\("([\w.]*\w)"`).FindAllStringSubmatch(string(src), -1) {
		need(m[1])
	}
	for _, m := range regexp.MustCompile(`\["(\w+)", \[["\]]`).FindAllStringSubmatch(string(src), -1) {
		need("tab." + m[1])
	}
}

// The contract lists the routes the service has, and no others.
func TestContract(t *testing.T) {
	src, err := os.ReadFile("office.go")
	if err != nil {
		t.Fatal(err)
	}
	param := regexp.MustCompile(`\{\w+\}`)
	have := []string{"GET /offices"}
	for _, m := range regexp.MustCompile(`"(GET|POST|PUT|PATCH|DELETE) (/[^"]*)?":`).FindAllStringSubmatch(string(src), -1) {
		have = append(have, m[1]+" /offices/{}"+param.ReplaceAllString(m[2], "{}"))
	}
	for _, m := range regexp.MustCompile(`r\.Handle\("(GET|POST) "\+mine(?:\+"([^"]*)")?,`).FindAllStringSubmatch(string(src), -1) {
		have = append(have, m[1]+" /supervision"+param.ReplaceAllString(m[2], "{}"))
	}
	raw, err := os.ReadFile("../../schemas/office.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var said []string
	for p, ops := range doc.Paths {
		for method := range ops {
			said = append(said, strings.ToUpper(method)+" "+param.ReplaceAllString(p, "{}"))
		}
	}
	slices.Sort(have)
	slices.Sort(said)
	if len(have) < 25 || !slices.Equal(have, said) {
		t.Errorf("routes\n%v\ncontract\n%v", have, said)
	}
}
