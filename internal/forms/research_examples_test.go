package forms

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

func TestResearchCompletedFormExamples(t *testing.T) {
	root := "../../docs/research/legal-forms"
	pages, err := filepath.Glob(filepath.Join(root, "*", "*", "page-001.svg"))
	if err != nil || len(pages) == 0 {
		t.Fatalf("find research SVG forms: found %d, error %v", len(pages), err)
	}
	examples, err := filepath.Glob(filepath.Join(root, "examples", "*", "*.form"))
	if err != nil || len(examples) != len(pages) {
		t.Fatalf("find research examples: found %d for %d forms, error %v", len(examples), len(pages), err)
	}
	lib := loadLib(t)
	schema, err := jsonschema.Compile("../../schemas/completed-form.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range pages {
		formDir := filepath.Dir(page)
		code := filepath.Base(formDir)
		t.Run(code, func(t *testing.T) {
			group := filepath.Base(filepath.Dir(formDir))
			data, err := os.ReadFile(filepath.Join(root, "examples", group, code+".form"))
			if err != nil {
				t.Fatal(err)
			}
			var raw any
			if err := json.Unmarshal(data, &raw); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(raw); err != nil {
				t.Fatal(err)
			}
			doc, err := ReadCompleted(data)
			if err != nil {
				t.Fatal(err)
			}
			if doc.Name != code || doc.Version != 1 || doc.TransactionID != "EXAMPLE-"+strings.ToUpper(code) {
				t.Errorf("unexpected example identity: %q edition %d, transaction %q", doc.Name, doc.Version, doc.TransactionID)
			}
			if len(doc.Values) < 2 {
				t.Error("example needs case information and form-specific answers")
			}
			// Each research form has a demo definition (ADR 0034) with the
			// same name and edition, whose fields hold the example's answers.
			f := lib.Forms[doc.Name]
			if f == nil || f.Edition != doc.Version {
				t.Fatalf("no definition of %s edition %d in definitions/forms", doc.Name, doc.Version)
			}
			if !strings.Contains(f.Notice, "Not the official form") || !strings.Contains(f.Court, "(fictional)") {
				t.Errorf("%s must say it is not the official form and name a fictional court", f.Code)
			}
			for id, v := range doc.Values {
				fd, ok := f.Field(id)
				if !ok {
					t.Errorf("%s has no field %q", f.Code, id)
					continue
				}
				plain := *fd
				plain.CourtUse = false // the example shows the court's part completed
				if msg := checkValue(&plain, v); msg != "" {
					t.Errorf("%s.%s: %s", f.Code, id, msg)
				}
			}
			svg, pages, err := doc.Render(lib, nil)
			if err != nil || pages < 1 || !strings.Contains(svg, "Transaction ID: "+doc.TransactionID) {
				t.Fatalf("render: %d pages, error %v", pages, err)
			}
			for id, v := range doc.Values {
				// Dates and amounts are formatted when drawn; short text is drawn as given.
				if fd, _ := f.Field(id); fd.Type == "text" && len(v.Text) < 40 && !strings.Contains(svg, esc(v.Text)) {
					t.Errorf("drawn form is missing the answer %q", v.Text)
				}
			}
		})
	}
}

// Every filing packet, including the research renditions' (ADR 0034),
// issues its court documents from a valid filing, with the court's
// values and the filer's shared answers drawn in.
func TestEveryPacketIssuesItsDocuments(t *testing.T) {
	lib := loadLib(t)
	for _, p := range lib.Packets {
		if p.Order != nil || len(p.Issues) == 0 {
			continue
		}
		docs, err := lib.IssueAll(submission(lib, p.Code, true), courtContext, nil)
		if err != nil {
			t.Errorf("%s: %v", p.Code, err)
			continue
		}
		if len(docs) != len(p.Issues) {
			t.Errorf("%s: issued %d documents, want %d", p.Code, len(docs), len(p.Issues))
		}
		for _, d := range docs {
			for _, fd := range d.Form.AllFields() {
				// The court completes court-use fields and its own forms; a filer's
				// answer (such as the case number of an open case) stands.
				courtPart := fd.CourtUse || d.Form.IssuedByCourt()
				if want, ok := courtContext[fd.Shared]; ok && courtPart && d.Values[fd.ID].Text != want.Text {
					t.Errorf("%s: %s.%s = %q, want the court's %q", p.Code, d.Form.Code, fd.ID, d.Values[fd.ID].Text, want.Text)
				}
			}
		}
	}
}
