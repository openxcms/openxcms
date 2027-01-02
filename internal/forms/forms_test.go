package forms

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"

	"openxcms/internal/testenv"
)

const defsDir = "../../definitions/forms"

func loadLib(t *testing.T) *Library {
	t.Helper()
	return loadedLib(t)
}

var loadedLib = testenv.Loaded(func() (*Library, error) { return Load(defsDir) })

// sample returns a valid value for a field. Shared fields get one value per key.
func sample(f *Form, fd *Field) Value {
	key := fd.Shared
	if key == "" {
		key = f.Code + "." + fd.ID
	}
	switch fd.Type {
	case "date":
		return Value{Text: "2027-03-16"}
	case "number":
		return Value{Text: "3"}
	case "money":
		return Value{Text: "1250.00"}
	case "email":
		return Value{Text: "filer@example.test"}
	case "tel":
		return Value{Text: "555-0100"}
	case "choice":
		return Value{Text: fd.Options[0].Value}
	case "checks":
		return Value{List: []string{fd.Options[0].Value}}
	case "check":
		return Value{Text: "yes"}
	case "textarea":
		return Value{Text: "Fictional answer for " + key + "."}
	}
	return Value{Text: "Test " + key}
}

// submission fills every form of a packet with valid values.
func submission(lib *Library, code string, optional bool) Submission {
	p, _ := lib.Packet(code)
	s := Submission{Packet: code, Lang: "en"}
	for _, pf := range p.Forms {
		if pf.Optional && !optional {
			continue
		}
		f := lib.Forms[pf.Form]
		fv := FormValues{Code: f.Code, Edition: f.Edition, Values: map[string]Value{}}
		for _, fd := range f.AllFields() {
			if !fd.CourtUse {
				fv.Values[fd.ID] = sample(f, fd)
			}
		}
		// Make each cross-field check hold: equals is the sum of add minus subtract.
		for _, ck := range f.Checks {
			if fd, ok := f.Field(ck.Equals); ok && fd.CourtUse {
				continue
			}
			cents := 125000 * (len(ck.Add) - len(ck.Subtract)) // sample money is 1250.00
			fv.Values[ck.Equals] = Value{Text: fmt.Sprintf("%d.%02d", cents/100, cents%100)}
		}
		s.Forms = append(s.Forms, fv)
	}
	return s
}

func TestDefinitionsConformToSchemas(t *testing.T) {
	for pattern, kind := range map[string]string{"*.form.yaml": "court-form", "*.packet.yaml": "form-packet"} {
		files, _ := filepath.Glob(filepath.Join(defsDir, pattern))
		if len(files) == 0 {
			t.Fatalf("no %s files", pattern)
		}
		for _, file := range files {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var doc any
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			doc = jsonish(doc)
			versionKey := "formSpec"
			if kind == "form-packet" {
				versionKey = "packetSpec"
			}
			schemaFile := fmt.Sprintf("../../schemas/%s.v%v.schema.json", kind, doc.(map[string]any)[versionKey])
			schema, err := jsonschema.Compile(schemaFile)
			if err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(doc); err != nil {
				t.Errorf("%s: %v", filepath.Base(file), err)
			}
		}
	}
	lib := loadLib(t)
	if len(lib.Forms) < 8 || len(lib.Packets) < 3 {
		t.Errorf("want at least 8 forms and 3 packets, got %d and %d", len(lib.Forms), len(lib.Packets))
	}
}

// jsonish turns YAML values into the types JSON Schema validation expects.
func jsonish(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = jsonish(e)
		}
	case []any:
		for i, e := range x {
			x[i] = jsonish(e)
		}
	case time.Time:
		return x.Format(time.DateOnly)
	case int:
		return json.Number(itoa(x))
	}
	return v
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestValidateRejects(t *testing.T) {
	cases := []struct {
		name, want string
		edit       func(l *Library)
	}{
		{"unknown field type", "unknown type", func(l *Library) { l.Forms["GC-PETITION"].Sections[0].Fields[0].Type = "slider" }},
		{"duplicate field id", "used twice", func(l *Library) {
			s := &l.Forms["GC-PETITION"].Sections[0]
			s.Fields[1].ID = s.Fields[0].ID
		}},
		{"choice without options", "options are required", func(l *Library) { l.Forms["GC-PETITION"].Sections[1].Fields[3].Options = nil }},
		{"required court-use field", "court-use field cannot be required", func(l *Library) {
			fd := &l.Forms["GC-PETITION"].Sections[0].Fields[0]
			fd.CourtUse = true
		}},
		{"half-width textarea", "must be full width", func(l *Library) {
			fd := &l.Forms["GC-PETITION"].Sections[4].Fields[0]
			fd.Width = "half"
		}},
		{"packet lists unknown form", "unknown form", func(l *Library) { l.Packets[0].Forms[0].Form = "NO-SUCH" }},
		{"packet lists court form", "issued by the court", func(l *Library) { l.Packets[0].Forms = append(l.Packets[0].Forms, PacketForm{Form: "GC-ORDER"}) }},
		{"caption slot not shared", "not a shared key", func(l *Library) { l.Packets[0].Caption = "Guardianship of {nobody.name}" }},
		{"shared key type conflict", "different types", func(l *Library) {
			for i := range l.Forms["GC-CITATION"].Sections {
				for j := range l.Forms["GC-CITATION"].Sections[i].Fields {
					if fd := &l.Forms["GC-CITATION"].Sections[i].Fields[j]; fd.Shared == "filer.address" {
						fd.Type = "textarea"
					}
				}
			}
		}},
		{"issue when not in packet", "is not a form of the packet", func(l *Library) { l.Packets[0].Issues[2].When = "CV-COVER" }},
		{"issue with nothing to complete", "nothing for the court to complete", func(l *Library) { l.Packets[0].Issues = append(l.Packets[0].Issues, Issue{Form: "FW-WAIVER"}) }},
		{"bad revised date", "revised", func(l *Library) { l.Forms["FW-WAIVER"].Revised = "July 2026" }},
		{"case packet without parties", "at least one party", func(l *Library) { l.Packets[0].Parties = nil }},
		{"case packet without practice", "caseType and a practice", func(l *Library) { l.Packets[0].Practice = "maritime" }},
		{"party name not shared", "not a shared key", func(l *Library) { l.Packets[0].Parties[0].Name = "nobody.name" }},
		{"party name not text", "must be a text answer", func(l *Library) { l.Packets[0].Parties[0].Name = "respondent.birth_date" }},
		{"party without role", "role: is required", func(l *Library) { l.Packets[0].Parties[0].Role = " " }},
		{"party listed twice", "listed twice", func(l *Library) { l.Packets[0].Parties = append(l.Packets[0].Parties, l.Packets[0].Parties[0]) }},
		{"parties before spec 3", "need packetSpec 3", func(l *Library) { l.Packets[0].PacketSpec = 2 }},
		{"checks before spec 3", "checks require formSpec 3", func(l *Library) { l.Forms["GC-ACCOUNT"].FormSpec = 2 }},
		{"check on a text field", "not a money field", func(l *Library) { l.Forms["GC-ACCOUNT"].Checks[0].Add[0] = "conservator_name" }},
		{"check without message", "message: is required", func(l *Library) { l.Forms["GC-ACCOUNT"].Checks[0].Message = "" }},
		{"parties on an existing case", "already has its type and parties", func(l *Library) {
			l.Packets[2].PacketSpec, l.Packets[2].Parties = 3, []PacketParty{{Role: "Applicant", Name: "filer.name"}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			lib := loadLib(t)
			c.edit(lib)
			err := lib.Validate()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, err)
			}
		})
	}
}

func TestLoadRejectsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	raw, _ := os.ReadFile(filepath.Join(defsDir, "fw-waiver.form.yaml"))
	os.WriteFile(filepath.Join(dir, "fw-waiver.form.yaml"), []byte(strings.Replace(string(raw), "edition: 1", "edition: 1\ncolour: blue", 1)), 0o644)
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "colour") {
		t.Fatalf("want unknown-key error, got %v", err)
	}
}

var reAttr = regexp.MustCompile(`\b(id|aria-labelledby|aria-describedby)="([^"]+)"`)

func TestFillableFormsAreLabeledAndUnique(t *testing.T) {
	lib := loadLib(t)
	for code, f := range lib.Forms {
		html := RenderFillable(f, "p0-"+code, nil)
		ids := map[string]int{}
		var refs []string
		for _, m := range reAttr.FindAllStringSubmatch(html, -1) {
			if m[1] == "id" {
				ids[m[2]]++
			} else {
				refs = append(refs, m[2])
			}
		}
		for id, n := range ids {
			if n > 1 {
				t.Errorf("%s: id %s used %d times", code, id, n)
			}
		}
		for _, r := range refs {
			if ids[r] == 0 {
				t.Errorf("%s: reference to missing id %s", code, r)
			}
		}
		for _, fd := range f.AllFields() {
			id := "p0-" + code + "-" + fd.ID
			if fd.CourtUse {
				if ids[id] > 0 {
					t.Errorf("%s: court-use field %s has a control", code, fd.ID)
				}
				continue
			}
			if fd.Type == "choice" || fd.Type == "checks" {
				if !strings.Contains(html, `name="`+id+`"`) {
					t.Errorf("%s: no options for %s", code, fd.ID)
				}
			} else if ids[id] != 1 {
				t.Errorf("%s: no control for %s", code, fd.ID)
			}
			if fd.Required && fd.Type != "check" && !strings.Contains(html, `aria-required="true"`) {
				t.Errorf("%s: required field %s not marked", code, fd.ID)
			}
		}
	}
}

// Every element of every page stays inside the page and above the footer.
func TestLayoutStaysOnThePage(t *testing.T) {
	lib := loadLib(t)
	for code, f := range lib.Forms {
		values := map[string]Value{}
		for _, fd := range f.AllFields() {
			v := sample(f, fd)
			if fd.Type == "text" {
				v.Text = strings.Repeat("Wide Name ", fd.MaxLen()/10)[:fd.MaxLen()]
			}
			values[fd.ID] = v
		}
		for mode, vals := range map[string]map[string]Value{"blank": nil, "filled": values} {
			l := newLayout(f, vals, nil)
			for pi, p := range l.pages {
				for _, o := range p.ops {
					if o.kind == opGroup || o.kind == opGroupEnd {
						continue
					}
					right := o.x + o.w
					if o.kind == opText && o.anchor != "middle" && o.anchor != "end" {
						right = o.x + textWidth(o.text, o.size, o.bold)
						for _, line := range o.lines {
							right = max(right, o.x+textWidth(line, o.size, o.bold))
						}
					}
					if o.x < margin-0.5 || right > PageW-margin+0.5 {
						t.Errorf("%s %s page %d: %q spans x %.1f–%.1f, outside the margins", code, mode, pi+1, o.text, o.x, right)
					}
					if o.kind != opText && o.kind != opLine && o.kind != opGroup && o.kind != opGroupEnd && o.y+o.h > bottomY+0.5 {
						t.Errorf("%s %s page %d: %v %s ends at y %.1f, below the content area", code, mode, pi+1, o.kind, fieldID(o), o.y+o.h)
					}
					for _, line := range o.lines {
						if w := textWidth(line, sizeValue, false); o.kind == opInput && w > o.w {
							t.Errorf("%s: value line %q is wider than its field", code, line)
						}
					}
				}
			}
		}
	}
}

func fieldID(o op) string {
	if o.field != nil {
		return o.field.ID
	}
	return ""
}

func TestLongAnswersContinueOnNextPage(t *testing.T) {
	lib := loadLib(t)
	f := lib.Forms["GC-PETITION"]
	_, blank := RenderDocument(f, nil, nil)
	long := strings.Repeat("The respondent left the stove on and missed several bills this month. ", 120)
	svg, pages := RenderDocument(f, map[string]Value{"facts": {Text: long + "END-OF-FACTS"}}, nil)
	if pages <= blank {
		t.Fatalf("long answer: %d pages, want more than the blank form's %d", pages, blank)
	}
	if !strings.Contains(svg, "END-OF-FACTS") || !strings.Contains(svg, "Facts "+Messages["continued"]) {
		t.Error("the answer's end, or the continued label, is missing")
	}
	if !strings.Contains(svg, "Page "+itoa(pages)+" of "+itoa(pages)) {
		t.Error("page numbers do not count the continued pages")
	}
}

func TestDocumentEscapesValues(t *testing.T) {
	lib := loadLib(t)
	svg, _ := RenderDocument(lib.Forms["CV-COMPLAINT"], map[string]Value{"plaintiff_name": {Text: `<script>alert("x")</script> & Sons`}}, nil)
	if strings.Contains(svg, "<script>") || !strings.Contains(svg, "&lt;script&gt;") || !strings.Contains(svg, "&amp; Sons") {
		t.Fatal("value was not escaped in the document")
	}
	if !strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg"`) {
		t.Fatal("document is not a standalone SVG")
	}
}

func TestDocumentDrawsChoicesAndMoney(t *testing.T) {
	lib := loadLib(t)
	svg, _ := RenderDocument(lib.Forms["GC-PETITION"], map[string]Value{
		"appointment_type":     {List: []string{"guardian_person", "conservator_estate"}},
		"respondent_residence": {Text: "hospital"}, "estate_value": {Text: "85000"},
	}, nil)
	if n := strings.Count(svg, `class="mark"`); n != 2 {
		t.Errorf("want 2 checked boxes, got %d", n)
	}
	if n := strings.Count(svg, `class="dot"`); n != 1 {
		t.Errorf("want 1 chosen option, got %d", n)
	}
	if !strings.Contains(svg, "$85,000.00") {
		t.Error("money not formatted as $85,000.00")
	}
	for in, want := range map[string]string{"1250.5": "1250.5", "$1,250.00": "$1,250.00", "0": "$0.00", "1234567.89": "$1,234,567.89", "abc": "abc"} {
		if got := formatMoney(in); got != want {
			t.Errorf("formatMoney(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckSubmission(t *testing.T) {
	lib := loadLib(t)
	for _, p := range lib.Packets {
		for _, optional := range []bool{false, true} {
			if _, errs := lib.Check(submission(lib, p.Code, optional)); len(errs) > 0 {
				t.Errorf("%s (optional forms %v): valid submission rejected: %v", p.Code, optional, errs)
			}
		}
	}
	cases := []struct {
		name, want string
		edit       func(s *Submission)
	}{
		{"missing required", "is required", func(s *Submission) { delete(s.Forms[0].Values, "facts") }},
		{"bad date", "must be a date", func(s *Submission) { s.Forms[0].Values["respondent_birth_date"] = Value{Text: "03/16/1950"} }},
		{"bad money", "amount in dollars", func(s *Submission) { s.Forms[0].Values["estate_value"] = Value{Text: "lots"} }},
		{"bad option", "not on the form", func(s *Submission) { s.Forms[0].Values["respondent_residence"] = Value{Text: "castle"} }},
		{"checks as text", "list of options", func(s *Submission) { s.Forms[0].Values["appointment_type"] = Value{Text: "guardian_person"} }},
		{"court-use filled", "court use only", func(s *Submission) { s.Forms[1].Values["hearing_date"] = Value{Text: "2027-04-01"} }},
		{"unknown field", "Unknown field", func(s *Submission) { s.Forms[0].Values["favorite_color"] = Value{Text: "blue"} }},
		{"shared mismatch", "must match", func(s *Submission) { s.Forms[1].Values["respondent_name"] = Value{Text: "Someone Else"} }},
		{"missing required form", "is required in this packet", func(s *Submission) { s.Forms = s.Forms[:1] }},
		{"old edition", "no longer accepted", func(s *Submission) { s.Forms[0].Edition = 1 }},
		{"too long", "limited to", func(s *Submission) { s.Forms[0].Values["petitioner_name"] = Value{Text: strings.Repeat("x", 201)} }},
		{"control characters", "cannot be printed", func(s *Submission) { s.Forms[0].Values["appointee_name"] = Value{Text: "A\x00B"} }},
		{"form not in packet", "not part of this packet", func(s *Submission) { s.Forms = append(s.Forms, FormValues{Code: "CV-COVER", Edition: 1}) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := submission(lib, "GC-PETITION-PACKET", false)
			c.edit(&s)
			_, errs := lib.Check(s)
			if len(errs) == 0 || !strings.Contains(errs[0].Message, c.want) {
				t.Fatalf("want error containing %q, got %v", c.want, errs)
			}
		})
	}
	if _, errs := lib.Check(Submission{Packet: "NO-SUCH"}); len(errs) == 0 {
		t.Error("unknown packet accepted")
	}
}

func TestSharedAnswersPreserveSelections(t *testing.T) {
	lib := loadLib(t)
	s := submission(lib, "CA-CV-SERVICE-PACKET", false)
	s.Forms[0].Values["documents_served"] = Value{List: []string{"complaint", "summons"}}
	s.Forms[0].Values["defendant"] = Value{Text: "  Northwind Cartworks  "}
	if _, errs := lib.Check(s); len(errs) > 0 {
		t.Fatal(errs)
	}
	text, checks := lib.SharedAnswers(s)
	if text["defendant.name"] != "Northwind Cartworks" || text["service.date"] != "2027-03-16" ||
		!slices.Equal(checks["service.documents"], []string{"complaint", "summons"}) ||
		!slices.Equal(checks["service.methods"], []string{"personal_service"}) {
		t.Fatalf("shared answers: %v %v", text, checks)
	}
	if _, ok := lib.SharedValues(s)["service.documents"]; ok {
		t.Error("a list became caption text")
	}
}

func TestCivilAndCriminalFormTranslations(t *testing.T) {
	lib := loadLib(t)
	raw, err := os.ReadFile("../../ui/i18n/es.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog map[string]string
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"CV-ANSWER-PACKET", "CR-COMPLAINT-PACKET", "CA-CV-SERVICE-PACKET", "CA-CR-PLEA-PACKET"} {
		p, ok := lib.Packet(code)
		if !ok {
			t.Fatalf("missing packet %s", code)
		}
		packet := Library{Packets: []*Packet{p}, Forms: map[string]*Form{}}
		for _, pf := range p.Forms {
			packet.Forms[pf.Form] = lib.Forms[pf.Form]
		}
		packet.walkTexts(func(text *string) {
			if *text != "" && catalog[*text] == "" {
				t.Errorf("%s is missing a Spanish translation for %q", code, *text)
			}
		})
	}
}

func TestSubmissionJSON(t *testing.T) {
	var s Submission
	in := `{"packet":"X","forms":[{"code":"A","edition":1,"values":{"a":"text","b":["x","y"]}}]}`
	if err := json.Unmarshal([]byte(in), &s); err != nil {
		t.Fatal(err)
	}
	if v := s.Forms[0].Values; v["a"].Text != "text" || len(v["b"].List) != 2 {
		t.Fatalf("decoded %+v", v)
	}
	out, _ := json.Marshal(s.Forms[0].Values)
	if !strings.Contains(string(out), `"b":["x","y"]`) || !strings.Contains(string(out), `"a":"text"`) {
		t.Fatalf("encoded %s", out)
	}
}

var courtContext = map[string]Value{
	KeyCaseNumber: {Text: "GC-2027-900001"}, KeyToday: {Text: "2027-03-16"}, KeyClerk: {Text: "Test Clerk"},
	KeyJudge: {Text: "Hon. Test Judge"}, KeyHearingDate: {Text: "2027-04-06"}, KeyHearingTime: {Text: "9:00 AM"},
	KeyHearingRoom: {Text: "Department 12"}, KeyReportDue: {Text: "2027-06-14"},
}

func TestIssueCourtDocuments(t *testing.T) {
	lib := loadLib(t)
	sub := submission(lib, "GC-PETITION-PACKET", false)
	docs, err := lib.IssueAll(sub, courtContext, nil)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, d := range docs {
		codes = append(codes, d.Form.Code)
	}
	if strings.Join(codes, ",") != "GC-CITATION,GC-ORDER" {
		t.Fatalf("issued %v, want the citation and the order (no fee order without a fee waiver request)", codes)
	}
	citation, order := docs[0], docs[1]
	for _, want := range []string{"April 6, 2027", "9:00 AM", "Department 12", "Test Clerk", "GC-2027-900001", "Test respondent.name"} {
		if !strings.Contains(citation.SVG, want) {
			t.Errorf("citation is missing %q", want)
		}
	}
	if strings.Contains(citation.SVG, Messages["courtUse"]+": Date issued") {
		t.Error("the citation still shows an empty court-use box for the issue date")
	}
	for _, want := range []string{"Order Appointing Guardian or Conservator", "Test appointee.name", "Hon. Test Judge", "June 14, 2027", "$1,250.00"} {
		if !strings.Contains(order.SVG, want) {
			t.Errorf("order is missing %q", want)
		}
	}
	if order.Values["appointment_type"].List[0] != "guardian_person" {
		t.Error("the order did not take the appointment type from the petition")
	}

	withWaiver, err := lib.IssueAll(submission(lib, "GC-PETITION-PACKET", true), courtContext, nil)
	if err != nil || len(withWaiver) != 3 || withWaiver[2].Form.Code != "FW-ORDER" {
		t.Fatalf("with a fee waiver request, want a fee order too: %v", err)
	}
	civil, err := lib.IssueAll(submission(lib, "CV-COMPLAINT-PACKET", false), courtContext, nil)
	if err != nil || len(civil) != 1 || !strings.Contains(civil[0].SVG, "Test defendant.name") || !strings.Contains(civil[0].SVG, "Test Clerk") {
		t.Fatalf("civil packet should issue the summons with the defendant and clerk: %v", err)
	}
}

func TestIssueNeedsRequiredValues(t *testing.T) {
	lib := loadLib(t)
	_, err := lib.Issue("GC-ORDER", nil, map[string]Value{"respondent.name": {Text: "A"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "cannot be issued without") || !strings.Contains(err.Error(), "Judicial officer") {
		t.Fatalf("want missing-values error naming the judicial officer, got %v", err)
	}
	if _, err := lib.Issue("GC-ORDER", nil, map[string]Value{KeyToday: {Text: "not a date"}}, nil); err == nil {
		t.Fatal("an invalid court value was accepted")
	}
}

// wholePage is the page with every packet opened: index.html, then each
// packet's file in its place.
func wholePage(files map[string][]byte) string {
	var packets strings.Builder
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if strings.HasPrefix(name, "packet-") {
			packets.Write(files[name])
		}
	}
	return strings.Replace(string(files["index.html"]), `<div id="packets"></div>`, `<div id="packets">`+packets.String()+`</div>`, 1)
}

// The page a filer waits for lists the packets and holds none of their
// forms. Each packet's file is named by its content, and carries the
// settings of its own fields.
func TestPacketsAreReadWhenOpened(t *testing.T) {
	lib := loadLib(t)
	for _, orders := range []bool{false, true} {
		files, err := GeneratePage(lib, PageOptions{APIBase: "/workspace", Orders: orders}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		index := string(files["index.html"])
		if strings.Contains(index, `class="packet"`) || strings.Contains(index, "data-field") || len(index) > 150_000 {
			t.Errorf("orders %t: forms are on the first page, %d bytes", orders, len(index))
		}
		packets := 0
		for _, p := range lib.Packets {
			file, ok := files["packet-"+p.Code+".html"]
			if want := (p.Order != nil) == orders; ok != want {
				t.Errorf("orders %t: packet %s has a file %t, want %t", orders, p.Code, ok, want)
			}
			if !ok {
				continue
			}
			packets++
			sum := sha256.Sum256(file)
			if !strings.Contains(index, `"page":"packet-`+p.Code+`.html?v=`+hex.EncodeToString(sum[:])[:10]+`"`) {
				t.Errorf("the page does not name %s by its content", p.Code)
			}
			m := regexp.MustCompile(`(?s)<script class="packet-data" type="application/json">(.*?)</script></section>\n$`).FindSubmatch(file)
			if m == nil || bytes.ContainsAny(m[1], "<>&") {
				t.Fatalf("%s: the settings are missing or not safe inside a script element", p.Code)
			}
			var data struct {
				Forms []struct{ Code, Prefix string }
			}
			if err := json.Unmarshal(m[1], &data); err != nil || len(data.Forms) != len(p.Forms) {
				t.Errorf("%s: settings of %d forms, want %d: %v", p.Code, len(data.Forms), len(p.Forms), err)
			}
			for _, f := range data.Forms {
				if !bytes.Contains(file, []byte(`id="`+f.Prefix+`-form" data-form="`+f.Code+`"`)) {
					t.Errorf("%s: no form %s", p.Code, f.Code)
				}
			}
		}
		if packets == 0 {
			t.Error("no packets")
		}
	}
}

func TestGeneratePage(t *testing.T) {
	lib := loadLib(t)
	files, err := GeneratePage(lib, PageOptions{APIBase: "/workspace", HomeHref: "/", ClerkHref: "../", Logo: BuiltinLogo}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	page := wholePage(files)
	if !strings.Contains(page, `<a class="brand" href="/"><svg`) || !strings.Contains(page, `class="logo-outline"`) {
		t.Error("the filing page should draw the product mark inside the home link")
	}
	ids := map[string]int{}
	var refs []string
	for _, m := range reAttr.FindAllStringSubmatch(page, -1) {
		if m[1] == "id" {
			ids[m[2]]++
		} else {
			refs = append(refs, m[2])
		}
	}
	for id, n := range ids {
		if n > 1 {
			t.Errorf("id %s used %d times on the page", id, n)
		}
	}
	for _, r := range refs {
		if ids[r] == 0 {
			t.Errorf("reference to missing id %s", r)
		}
	}
	for _, p := range lib.Packets {
		if p.Order != nil {
			if strings.Contains(page, `#packet=`+p.Code+`"`) {
				t.Errorf("order packet %s is offered to filers", p.Code)
			}
			continue
		}
		if !strings.Contains(page, `href="#packet=`+p.Code+`"`) || ids["packet-"+p.Code] != 1 {
			t.Errorf("packet %s missing from the page", p.Code)
		}
	}
	for code, f := range lib.Forms {
		if f.IssuedByCourt() && strings.Contains(page, `data-form="`+code+`"`) {
			t.Errorf("court form %s is offered to filers", code)
		}
	}
	m := regexp.MustCompile(`(?s)<script id="forms-config" type="application/json">(.*?)</script>`).FindStringSubmatch(page)
	if m == nil || strings.ContainsAny(m[1], "<>") {
		t.Fatal("config is missing or not safe inside a script element")
	}
	var cfg struct {
		APIBase string
		Packets []struct {
			Code  string
			Forms []struct{ Code, Prefix string }
		}
	}
	filing := 0
	for _, p := range lib.Packets {
		if p.Order == nil {
			filing++
		}
	}
	if err := json.Unmarshal([]byte(m[1]), &cfg); err != nil || cfg.APIBase != "/workspace" || len(cfg.Packets) != filing {
		t.Fatalf("config: %v %+v", err, cfg)
	}
	if _, err := GeneratePage(lib, PageOptions{HomeHref: "javascript:alert(1)"}, nil, nil); err == nil {
		t.Error("a javascript: link was accepted")
	}
	if _, err := GeneratePage(lib, PageOptions{APIBase: "natcms/"}, nil, nil); err == nil {
		t.Error("a bad API base was accepted")
	}
}

func TestFieldHelp(t *testing.T) {
	lib := loadLib(t)
	raw, err := os.ReadFile("../../ui/i18n/es.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog map[string]string
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{Messages["fieldHelp"], Messages["caseHelpFiler"], Messages["caseHelpCourt"], PageMessages["helpClose"]} {
		if catalog[key] == "" {
			t.Errorf("missing Spanish translation for %q", key)
		}
	}
	for _, f := range lib.Forms {
		page := RenderFillable(f, "example", nil)
		for _, fd := range f.AllFields() {
			if n := strings.Count(page, `id="example-help-`+fd.ID+`"`); n != 1 {
				t.Errorf("%s.%s has %d help buttons, want 1", f.Code, fd.ID, n)
			}
			if fd.ID != "case_number" && catalog[fd.Help] == "" {
				t.Errorf("%s.%s is missing Spanish field help", f.Code, fd.ID)
			}
		}
		doc, _ := RenderDocument(f, nil, nil)
		if strings.Contains(doc, "field-help") || strings.Contains(doc, "data-help") {
			t.Errorf("%s official SVG contains interactive help", f.Code)
		}
	}
	text := lib.Forms["GC-PETITION"].Caption.Parties[0].Help
	if !slices.Contains(lib.ExtractTexts(), text) {
		t.Fatal("field help missing from translation extraction")
	}
	msgs, _ := lib.Localize(catalog)
	if page := RenderFillable(lib.Forms["GC-PETITION"], "example", msgs); !strings.Contains(page, esc(catalog[text])) {
		t.Error("translated SVG does not contain Spanish help")
	}
}

func TestLocalize(t *testing.T) {
	lib := loadLib(t)
	texts := lib.ExtractTexts()
	for _, want := range []string{"Petition for Appointment of Guardian or Conservator", "Your full name", "Submit packet", "Page {n} of {m}", "With family"} {
		found := false
		for _, s := range texts {
			found = found || s == want
		}
		if !found {
			t.Errorf("ExtractTexts is missing %q", want)
		}
	}
	msgs, pageMsgs := lib.Localize(map[string]string{"Your full name": "Su nombre completo", "Submit packet": "Enviar paquete", "Page {n} of {m}": "Página {n} de {m}"})
	files, err := GeneratePage(lib, PageOptions{Lang: "es"}, msgs, pageMsgs)
	if err != nil {
		t.Fatal(err)
	}
	page := wholePage(files)
	for _, want := range []string{"Su nombre completo", "Enviar paquete", "Página 1 de", `lang="es"`} {
		if !strings.Contains(page, want) {
			t.Errorf("translated page is missing %q", want)
		}
	}
}

func TestAccountMustBalance(t *testing.T) {
	lib := loadLib(t)
	account := func(begin, receipts, paid, end string) Submission {
		s := submission(lib, "GC-ACCOUNT-PACKET", false)
		v := s.Forms[0].Values
		v["beginning_balance"], v["receipts"], v["disbursements"], v["ending_balance"] = Value{Text: begin}, Value{Text: receipts}, Value{Text: paid}, Value{Text: end}
		return s
	}
	for _, tc := range []struct {
		begin, receipts, paid, end string
		ok                         bool
	}{
		{"10000", "2500.50", "1200.25", "11300.25", true},
		{"$10,000.00", "$2,500.50", "$1,200.25", "$11,300.25", true},
		{"0.10", "0.20", "0", "0.30", true}, // exact in cents, unlike floating point
		{"10000", "2500.50", "1200.25", "11300.26", false},
		{"10000", "2500", "1200", "1", false},
	} {
		_, errs := lib.Check(account(tc.begin, tc.receipts, tc.paid, tc.end))
		balanced := !slices.ContainsFunc(errs, func(e FieldError) bool { return strings.Contains(e.Message, "must equal") })
		if balanced != tc.ok || (tc.ok && len(errs) > 0) {
			t.Errorf("%+v: errors %v", tc, errs)
		}
		if !tc.ok && (len(errs) != 1 || errs[0].Field != "ending_balance") {
			t.Errorf("%+v: the imbalance belongs to the ending balance: %v", tc, errs)
		}
	}
	// An invalid amount has its own error, not an imbalance as well.
	_, errs := lib.Check(account("lots", "1", "1", "1"))
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "amount in dollars") {
		t.Errorf("invalid amount: %v", errs)
	}
}

func TestCents(t *testing.T) {
	for in, want := range map[string]int64{"": 0, "0": 0, "12": 1200, "12.34": 1234, "$1,234,567.89": 123456789, " 5.00 ": 500} {
		if got, ok := Cents(in); !ok || got != want {
			t.Errorf("Cents(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, bad := range []string{"1.5", "abc", "-3", "1,23"} {
		if _, ok := Cents(bad); ok {
			t.Errorf("Cents(%q) accepted", bad)
		}
	}
}

// The judicial officers' order page (ADR 0032) offers only order packets,
// with the signing statement tied to the button and no attachments.
func TestGenerateOrderPage(t *testing.T) {
	lib := loadLib(t)
	files, err := GeneratePage(lib, PageOptions{APIBase: "/workspace", Orders: true}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	page := wholePage(files)
	for _, code := range []string{"GC-ORDER-PACKET", "FW-ORDER-PACKET", "RULING-ORDER-PACKET"} {
		if !strings.Contains(page, `id="packet-`+code+`"`) || !strings.Contains(page, `aria-describedby="sign-note-`+code+`"`) || !strings.Contains(page, `id="sign-note-`+code+`"`) {
			t.Errorf("order packet %s is missing or its signing statement is not tied to the button", code)
		}
	}
	if strings.Contains(page, "packet-GC-PETITION-PACKET") || strings.Contains(page, "attach-input") {
		t.Error("the order page offers filing packets or attachments")
	}
	if !strings.Contains(page, `"orders":true`) || !strings.Contains(page, ">Sign order<") {
		t.Error("the order page's config or button")
	}
}

func TestOrderPackets(t *testing.T) {
	lib := loadLib(t)
	p, ok := lib.Packet("GC-ORDER-PACKET")
	if !ok || p.Order == nil || p.Order.Event != "enter_appointment_order" {
		t.Fatal("GC-ORDER-PACKET is not an order packet")
	}
	in := p.Order.OrderInput(map[string]Value{"powers": {List: []string{"residence", "finances", "real_property"}}}, "2027-03-15", "dv-1")
	order := in["order"].(map[string]any)
	if order["signed"] != true || order["entryDate"] != "2027-03-15" || order["document"] != "dv-1" {
		t.Errorf("order = %v", order)
	}
	if got := fmt.Sprint(in["powers"]); got != "[manage_bank_accounts sell_real_property]" {
		t.Errorf("powers = %s: options map to the case type's codes, and unmapped ones are left out", got)
	}
	if got := fmt.Sprint(in["appointees"]); got != "[appointee]" {
		t.Errorf("appointees = %s", got)
	}
	bad := map[string]func(p *Packet){
		"court form missing":   func(p *Packet) { p.Forms = []PacketForm{{Form: "GC-PETITION"}} },
		"two forms":            func(p *Packet) { p.Forms = append(p.Forms, PacketForm{Form: "FW-ORDER"}) },
		"issues":               func(p *Packet) { p.Issues = []Issue{{Form: "GC-ORDER"}} },
		"filer not the judge":  func(p *Packet) { p.Filer = "filer.name" },
		"unknown answer":       func(p *Packet) { p.Order.Fields[1].Answer = "no_such" },
		"unmapped option":      func(p *Packet) { delete(p.Order.Fields[1].Map, "medical") },
		"answer and list":      func(p *Packet) { p.Order.Fields[0].Answer = "powers" },
		"order field":          func(p *Packet) { p.Order.Fields[0].Field = "order" },
		"older spec":           func(p *Packet) { p.PacketSpec = 4 },
		"fields without event": func(p *Packet) { p.Order.Event = "" },
	}
	for name, edit := range bad {
		lib := loadLib(t)
		p, _ := lib.Packet("GC-ORDER-PACKET")
		edit(p)
		if err := lib.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A court that allows it stamps the ruling above the signature.
func TestStampedOrder(t *testing.T) {
	lib := loadLib(t)
	doc := NewCompleted(lib.Forms["RULING-ORDER"], map[string]Value{"motion_title": {Text: "Motion to continue"}}, "cmd-1")
	sig := func(stamp string) *Signature {
		return &Signature{UserID: "u1", Name: "Celia Navarro", Date: "2027-03-15", Time: "10:02 AM PDT", At: "2027-03-15T17:02:00Z", Stamp: stamp}
	}
	doc.Signature = sig("granted_in_part")
	back, err := ReadCompleted(doc.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if svg, _, err := back.Render(lib, nil); err != nil || !strings.Contains(svg, "GRANTED IN PART") {
		t.Errorf("the stamp is not drawn: %v", err)
	}
	doc.Signature = sig("maybe")
	if _, err := ReadCompleted(doc.Bytes()); err == nil {
		t.Error("an unknown stamp is read")
	}
	files, err := GeneratePage(lib, PageOptions{Orders: true}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if page := wholePage(files); strings.Count(page, `<p class="stamp">`) != 1 || !strings.Contains(page, `<label for="stamp-RULING-ORDER-PACKET">`) {
		t.Error("only the packet that allows a stamp asks for one")
	}
	for name, edit := range map[string]func(o *OrderEntry, p *Packet){
		"older spec":    func(o *OrderEntry, p *Packet) { p.PacketSpec = 8 },
		"unknown stamp": func(o *OrderEntry, p *Packet) { o.Stamps = []string{"maybe"} },
		"twice":         func(o *OrderEntry, p *Packet) { o.Stamps = []string{"denied", "denied"} },
	} {
		lib := loadLib(t)
		p, _ := lib.Packet("RULING-ORDER-PACKET")
		edit(p.Order, p)
		if lib.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A signed order draws its signature block, kept whole after the last section.
func TestSignedDocument(t *testing.T) {
	lib := loadLib(t)
	f := lib.Forms["GC-ORDER"]
	doc := NewCompleted(f, map[string]Value{"respondent_name": {Text: "Marisol Ortega-Vance"}}, "cmd-1")
	doc.Signature = &Signature{UserID: "u1", Name: "Celia Navarro", Date: "2027-03-15", Time: "10:02 AM PDT", At: "2027-03-15T17:02:00Z"}
	back, err := ReadCompleted(doc.Bytes())
	if err != nil || back.Signature == nil || back.Signature.Name != "Celia Navarro" {
		t.Fatalf("signature did not survive the .form document: %v", err)
	}
	svg, _, err := back.Render(lib, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(svg, "/s/ Celia Navarro") || !strings.Contains(svg, "Signed electronically by Celia Navarro on 2027-03-15 at 10:02 AM PDT.") {
		t.Error("the signature block is missing")
	}
	unsigned, _, _ := NewCompleted(f, nil, "cmd-2").Render(lib, nil)
	if strings.Contains(unsigned, "/s/") {
		t.Error("an unsigned document shows a signature")
	}
	doc.Signature.Name = ""
	if _, err := ReadCompleted(doc.Bytes()); err == nil {
		t.Error("a signature without a name was read")
	}
}

func TestFilingRequirements(t *testing.T) {
	lib := loadLib(t)
	civil := Submission{Packet: "CV-COMPLAINT-PACKET"}
	if lib.IssueNeeds(civil, KeyHearingDate) || lib.IssueNeeds(civil, KeyReportDue) || !lib.IssueNeeds(Submission{Packet: "GC-PETITION-PACKET"}, KeyHearingDate) {
		t.Fatal("issuance must use only the dates on applicable forms")
	}
	answer, _ := lib.Packet("CV-ANSWER-PACKET")
	if answer.Files.EventFor("pending") != "file_answer_before_proof" || answer.Files.EventFor("served") != "file_answer" {
		t.Fatal("unexpected event for answer")
	}
	plea, _ := lib.Packet("CA-CR-PLEA-PACKET")
	original := map[string]string{"defendant.name": "Avery Lark", "allegation.charge": "Test allegation"}
	current := map[string]string{"defendant.name": " avery  LARK ", "allegation.charge": "Test allegation"}
	if !plea.Files.Matches(original, current) {
		t.Fatal("case and spacing changed the match")
	}
	delete(original, "allegation.charge")
	if plea.Files.Matches(original, current) {
		t.Fatal("missing opening answer matched")
	}
	plea.PacketSpec = 6
	if err := lib.Validate(); err == nil || !strings.Contains(err.Error(), "packetSpec 7") {
		t.Fatal(err)
	}
}

func TestWaiverAuthorityFields(t *testing.T) {
	for name, change := range map[string]func(p *Packet){
		"older spec":        func(p *Packet) { p.PacketSpec = 7 },
		"unknown applicant": func(p *Packet) { p.Order.Waiver.Applicant = "missing" },
		"no payer":          func(p *Packet) { p.Order.Waiver.PayerKey = "" },
		"text decision":     func(p *Packet) { p.Order.Waiver.Decision = "applicant_name" },
		"text limit":        func(p *Packet) { p.Order.Waiver.Limit = "applicant_name" },
	} {
		lib := loadLib(t)
		p, _ := lib.Packet("FW-ORDER-PACKET")
		change(p)
		if err := lib.Validate(); err == nil || !strings.Contains(err.Error(), "order.waiver") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
