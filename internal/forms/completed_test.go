package forms

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

const txID = "0f8e2d1c-6b7a-4e3b-9c55-1a2b3c4d5e6f"

// A completed form is stored as a .form document: JSON with the form's name
// and version, every answer, and the transaction ID. It conforms to its
// schema, reads back the same, and draws as the filled form with the
// transaction ID at the foot of every page.
func TestCompletedFormRoundTrip(t *testing.T) {
	lib := loadLib(t)
	sub := submission(lib, "GC-PETITION-PACKET", false)
	fv := sub.Forms[0]
	f := lib.Forms[fv.Code]
	fv.Values["unused_blank"] = Value{Text: "  "} // empty answers are not kept
	doc := NewCompleted(f, fv.Values, txID)
	data := doc.Bytes()
	if doc.FileName() != f.Code+".form" {
		t.Errorf("file name %q", doc.FileName())
	}

	schema, err := jsonschema.Compile("../../schemas/completed-form.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(v); err != nil {
		t.Fatalf(".form does not match its schema: %v\n%s", err, data)
	}
	var raw map[string]any
	_ = json.Unmarshal(data, &raw)
	if raw["name"] != f.Code || raw["version"] != float64(f.Edition) || raw["transactionId"] != txID {
		t.Fatalf("header %v", raw)
	}
	if _, kept := raw["values"].(map[string]any)["unused_blank"]; kept {
		t.Error("an empty answer was stored")
	}

	back, err := ReadCompleted(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Values) != len(fv.Values)-1 || back.TransactionID != txID {
		t.Fatalf("read back %d values, transaction %q", len(back.Values), back.TransactionID)
	}
	svg, pages, err := back.Render(lib, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(svg, "Transaction ID: "+txID); n != pages || pages < 1 {
		t.Errorf("transaction ID on %d of %d pages", n, pages)
	}
	plain, _ := RenderDocument(f, fv.Values, nil)
	if strings.Contains(plain, "Transaction ID") {
		t.Error("a blank document without a transaction names one")
	}
	drawn := 0
	for _, fd := range f.AllFields() {
		if val := back.Values[fd.ID]; fd.Type == "text" && val.Text != "" {
			for _, word := range strings.Fields(val.Text) { // a narrow field wraps
				if !strings.Contains(svg, esc(word)) {
					t.Errorf("answer %q to %s is not drawn", val.Text, fd.ID)
				}
			}
			drawn++
		}
	}
	if drawn == 0 {
		t.Error("no text answer was checked")
	}
}

func TestCompletedFormRefusals(t *testing.T) {
	lib := loadLib(t)
	for name, doc := range map[string]string{
		"not JSON":          `{`,
		"unknown key":       `{"name":"GC-PETITION","version":2,"values":{},"transactionId":"x","extra":1}`,
		"no transaction":    `{"name":"GC-PETITION","version":2,"values":{}}`,
		"blank transaction": `{"name":"GC-PETITION","version":2,"values":{},"transactionId":"  "}`,
		"control character": `{"name":"GC-PETITION","version":2,"values":{},"transactionId":"a\u0007b"}`,
		"no version":        `{"name":"GC-PETITION","values":{},"transactionId":"x"}`,
		"no values":         `{"name":"GC-PETITION","version":2,"transactionId":"x"}`,
	} {
		if _, err := ReadCompleted([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// An edition no longer defined cannot be drawn.
	d, err := ReadCompleted([]byte(`{"name":"GC-PETITION","version":99,"values":{},"transactionId":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Render(lib, nil); err == nil {
		t.Error("an undefined edition was drawn")
	}
	// The transaction ID is text on the page, never markup.
	d = Completed{Name: "GC-PETITION", Version: lib.Forms["GC-PETITION"].Edition, Values: map[string]Value{}, TransactionID: `<script>x</script>`}
	svg, _, err := d.Render(lib, nil)
	if err != nil || strings.Contains(svg, "<script>") || !strings.Contains(svg, "&lt;script&gt;") {
		t.Errorf("transaction ID not escaped: %v", err)
	}
}

func TestAttachmentChecks(t *testing.T) {
	lib := loadLib(t)
	sha := strings.Repeat("ab", 32)
	ok := Attachment{Upload: "U1", SHA256: sha, Title: "Bank statement, March"}
	check := func(as ...Attachment) []FieldError {
		s := submission(lib, "GC-PETITION-PACKET", false)
		s.Attachments = as
		_, errs := lib.Check(s)
		return errs
	}
	if errs := check(ok); len(errs) != 0 {
		t.Fatalf("a good attachment was refused: %v", errs)
	}
	for want, as := range map[string][]Attachment{
		"not a verified upload":             {{Upload: "U1", SHA256: "abc", Title: "x"}},
		"is attached twice":                 {ok, ok},
		"needs a description":               {{Upload: "U1", SHA256: sha, Title: "   "}},
		"limited to 200 characters":         {{Upload: "U1", SHA256: sha, Title: strings.Repeat("a", 201)}},
		"characters that cannot be printed": {{Upload: "U1", SHA256: sha, Title: "a\x00b"}},
	} {
		errs := check(as...)
		if len(errs) != 1 || !strings.Contains(errs[0].Message, want) {
			t.Errorf("want %q, got %v", want, errs)
		}
	}
	many := make([]Attachment, DefaultAttachmentPolicy.MaxCount+1)
	for i := range many {
		many[i] = Attachment{Upload: "U" + itoa(i), SHA256: sha, Title: "x"}
	}
	if errs := check(many...); len(errs) != 1 || !strings.Contains(errs[0].Message, "at most 20") {
		t.Errorf("too many: %v", errs)
	}
}

func TestSniffAttachment(t *testing.T) {
	p := DefaultAttachmentPolicy
	for content, want := range map[string]string{
		"%PDF-1.7\n%âãÏÓ\n":                 "application/pdf",
		"\xef\xbb\xbf%PDF-1.4\n":            "application/pdf", // a byte-order mark before the header
		"<html><body>not a pdf":             "",
		"PK\x03\x04 a zip":                  "",
		strings.Repeat(" ", 1100) + "%PDF-": "", // the header must come early
	} {
		if got := p.SniffAttachment([]byte(content)); got != want {
			t.Errorf("%.20q: got %q, want %q", content, got, want)
		}
	}
}

// The filing page offers attachments in every packet, with a labeled file
// input, the court's policy in its configuration, and the texts it needs.
func TestPageOffersAttachments(t *testing.T) {
	lib := loadLib(t)
	files, err := GeneratePage(lib, PageOptions{APIBase: "/workspace"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	page := string(files["index.html"])
	for _, p := range lib.Packets {
		if p.Order != nil {
			continue // signed in the workspace, never filed
		}
		id := "attach-" + p.Code
		for _, want := range []string{`id="` + id + `"`, `href="#` + id + `"`, `<label for="` + id + `-input">Add PDF files</label>`,
			`id="` + id + `-input" class="attach-input" accept="application/pdf,.pdf" multiple`} {
			if !strings.Contains(page, want) {
				t.Errorf("%s: page is missing %s", p.Code, want)
			}
		}
	}
	if !strings.Contains(page, "up to 25 MB each and 20 in all") {
		t.Error("the page does not state the attachment policy")
	}
	if !strings.Contains(page, `"attachments":{"mediaTypes":["application/pdf"],"maxBytes":26214400,"maxCount":20}`) {
		t.Error("the page's configuration lacks the attachment policy")
	}
	js := string(files["forms.js"])
	for key := range PageMessages {
		if strings.HasPrefix(key, "attach") && !strings.Contains(js, "'"+key+"'") && !strings.Contains(page, PageMessages[key][:10]) {
			t.Errorf("message %s is never used", key)
		}
	}
}
