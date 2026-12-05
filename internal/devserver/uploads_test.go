package devserver

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"

	"openxcms/internal/forms"
)

// fakePDF is a small fictional PDF: what matters here is its header.
func fakePDF(text string) []byte {
	return []byte("%PDF-1.7\n% fictional attachment for tests\n(" + text + ")\n%%EOF\n")
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// upload stages a file as the session's user.
func (ss *session) upload(name string, body []byte) (int, map[string]any) {
	ss.h.t.Helper()
	res, err := ss.client.Post(ss.h.srv.URL+"/workspace/api/v1/uploads?name="+url.QueryEscape(name), "application/pdf", bytes.NewReader(body))
	if err != nil {
		ss.h.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// Attachments are refused unless the court accepts them, and an accepted
// upload answers with the court's digest, for the filer's page to compare.
func TestUploadPolicy(t *testing.T) {
	h := newHarness(t)
	celia, rosa := h.as(celiaID), h.as(rosaID)

	res, err := http.Post(h.srv.URL+"/workspace/api/v1/uploads", "application/pdf", bytes.NewReader(fakePDF("x")))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous upload: HTTP %d", res.StatusCode)
	}
	for what, c := range map[string]struct {
		body   []byte
		status int
		reason string
	}{
		"empty":     {nil, 400, "empty"},
		"not a PDF": {[]byte("<html>a page named .pdf</html>"), 415, "Only PDF"},
		"too large": {append(fakePDF("big"), make([]byte, forms.DefaultAttachmentPolicy.MaxBytes)...), 413, "larger than 25 MB"},
	} {
		status, out := celia.upload("statement.pdf", c.body)
		if status != c.status || !strings.Contains(out["error"].(string), c.reason) {
			t.Errorf("%s: HTTP %d %v", what, status, out)
		}
	}

	pdf := fakePDF("March statement")
	status, out := celia.upload("../../C:\\Users\\x/statement\x07 March.pdf", pdf)
	if status != 201 {
		t.Fatalf("upload: HTTP %d %v", status, out)
	}
	if out["sha256"] != digest(pdf) || out["size"] != float64(len(pdf)) || out["mediaType"] != "application/pdf" || out["name"] != "statement March.pdf" {
		t.Fatalf("upload answer %v", out)
	}
	id := out["uploadId"].(string)
	if code, _, _ := celia.get("/uploads/" + id); code != 200 {
		t.Errorf("the uploader cannot see the upload: HTTP %d", code)
	}
	if code, _, _ := rosa.get("/uploads/" + id); code != 404 {
		t.Errorf("another user sees the upload: HTTP %d", code)
	}
}

// A filing names its uploads with the digests the filer verified. The court
// checks each again at commit, files it as received, and stores each
// completed form as a .form document stamped with the filing's transaction.
func TestFilingWithAttachmentsAndFormDocuments(t *testing.T) {
	h := newHarness(t)
	celia, rosa := h.as(celiaID), h.as(rosaID)
	pdf := fakePDF("Physician's declaration")
	_, out := celia.upload("declaration.pdf", pdf)
	id := out["uploadId"].(string)
	_, rosasOut := rosa.upload("other.pdf", fakePDF("not Celia's"))

	file := func(requestID string, attachments ...map[string]any) map[string]any {
		in := packetInput(t, "GC-PETITION-PACKET", false)
		var list []any
		for _, a := range attachments {
			list = append(list, a)
		}
		in["attachments"] = list
		return celia.run("filing.submit", requestID, nil, in)
	}
	att := func(upload, sha string) map[string]any {
		return map[string]any{"upload": upload, "sha256": sha, "title": "Physician's declaration"}
	}
	expect(t, "wrong digest", file("bad-digest", att(id, digest([]byte("something else")))), "rejected", "does not match the file the court received")
	expect(t, "unknown upload", file("unknown", att("NOPE", digest(pdf))), "rejected", "no longer on the court's server")
	expect(t, "another user's upload", file("theirs", att(rosasOut["uploadId"].(string), rosasOut["sha256"].(string))), "rejected", "no longer on the court's server")
	expect(t, "no description", file("untitled", map[string]any{"upload": id, "sha256": digest(pdf), "title": " "}), "rejected", "needs a description")

	in := packetInput(t, "GC-PETITION-PACKET", false)
	in["attachments"] = []any{att(id, digest(pdf))}
	cmdSchema, err := jsonschema.Compile("../../schemas/command.v1.3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := cmdSchema.Validate(map[string]any{"type": "filing.submit", "requestId": "good", "input": in}); err != nil {
		t.Fatal(err)
	}
	ev := celia.run("filing.submit", "good", nil, in)
	expect(t, "filing", ev, "committed")
	tx := ev["commandId"].(string)
	// The upload is used: it cannot be seen or filed again.
	if code, _, _ := celia.get("/uploads/" + id); code != 404 {
		t.Errorf("a used upload is still staged: HTTP %d", code)
	}
	expect(t, "reuse", file("again", att(id, digest(pdf))), "rejected", "no longer on the court's server")

	var detail struct {
		Summary string
		Items   []struct {
			Kind, Title, Format, Document, File, FileName, SHA256 string
			Size, Pages                                           int
		}
	}
	rosa.do("GET", "/tasks/w-1", nil, &detail)
	var formItem, pdfItem = -1, -1
	for i, it := range detail.Items {
		switch it.Kind {
		case "form":
			if formItem < 0 {
				formItem = i
			}
		case "attachment":
			pdfItem = i
		}
	}
	if formItem != 0 || pdfItem < 0 {
		t.Fatalf("items %+v", detail.Items)
	}
	a := detail.Items[pdfItem]
	if a.Title != "Physician's declaration" || a.Format != "PDF" || a.FileName != "declaration.pdf" || a.SHA256 != digest(pdf) || a.Size != len(pdf) {
		t.Fatalf("attachment item %+v", a)
	}
	var tasks []map[string]any
	rosa.do("GET", "/queues/intake/tasks", nil, &tasks)
	if !strings.Contains(tasks[0]["summary"].(string), "and 1 attachment.") {
		t.Errorf("queue summary %q", tasks[0]["summary"])
	}

	// The attachment, as received: shown inline, and downloaded.
	code, body, hdr := rosa.get(strings.TrimPrefix(a.Document, "/api/v1"))
	if code != 200 || body != string(pdf) || hdr.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(hdr.Get("Content-Disposition"), "inline") {
		t.Fatalf("attachment: HTTP %d %s %v", code, hdr.Get("Content-Type"), hdr.Get("Content-Disposition"))
	}
	code, body, hdr = rosa.get(strings.TrimPrefix(a.File, "/api/v1"))
	if code != 200 || body != string(pdf) || hdr.Get("Content-Disposition") != `attachment; filename=declaration.pdf` || !strings.Contains(hdr.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("attachment download: HTTP %d %v", code, hdr)
	}

	// The petition: stored as a .form, shown as the completed SVG form with
	// the filing's transaction ID on every page.
	f := detail.Items[formItem]
	if f.Format != "Form" || f.FileName != "GC-PETITION.form" || f.Pages < 1 {
		t.Fatalf("form item %+v", f)
	}
	code, body, hdr = rosa.get(strings.TrimPrefix(f.File, "/api/v1"))
	if code != 200 || hdr.Get("Content-Type") != forms.FormMediaType || hdr.Get("Content-Disposition") != `attachment; filename=GC-PETITION.form` || digest([]byte(body)) != f.SHA256 {
		t.Fatalf(".form download: HTTP %d %v", code, hdr)
	}
	formSchema, err := jsonschema.Compile("../../schemas/completed-form.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if err := formSchema.Validate(doc); err != nil {
		t.Fatalf(".form does not match its schema: %v", err)
	}
	if doc["name"] != "GC-PETITION" || doc["transactionId"] != tx || len(doc["values"].(map[string]any)) == 0 {
		t.Fatalf(".form %v", doc)
	}
	code, svg, hdr := rosa.get(strings.TrimPrefix(f.Document, "/api/v1"))
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "image/svg+xml") || strings.Count(svg, "Transaction ID: "+tx) != f.Pages {
		t.Fatalf("form document: HTTP %d, transaction on %d of %d pages", code, strings.Count(svg, "Transaction ID: "+tx), f.Pages)
	}

	// Issued documents name the issuing transaction, not the filing's.
	task := map[string]string{"view": "queues", "list": "w-1"}
	issue := rosa.run("filing.issue", "issue", task, nil)
	expect(t, "issue", issue, "committed")
	rosa.do("GET", "/tasks/w-1", nil, &detail)
	last := detail.Items[len(detail.Items)-1]
	if last.Kind != "issued" || last.Format != "Form" || !strings.HasSuffix(last.FileName, ".form") {
		t.Fatalf("issued item %+v", last)
	}
	_, svg, _ = rosa.get(strings.TrimPrefix(last.Document, "/api/v1"))
	if !strings.Contains(svg, "Transaction ID: "+issue["commandId"].(string)) || strings.Contains(svg, tx) {
		t.Error("an issued document does not name the issuing transaction")
	}

	// Accepted: the attachment is docketed with the forms.
	expect(t, "accept", rosa.run("filing.accept", "accept", task, nil), "committed")
	var c caseDetail
	rosa.do("GET", "/cases/case-f1", nil, &c)
	found := false
	for _, e := range c.Docket {
		found = found || strings.HasPrefix(e.Text, "Attachment: Physician's declaration, filed by")
	}
	if !found {
		t.Errorf("the attachment is not on the docket: %+v", c.Docket)
	}
}
