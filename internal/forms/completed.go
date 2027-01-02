package forms

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Completed is the on-disk .form document. Name identifies a form definition
// across languages. Version pins the edition used to interpret the answers.
type Completed struct {
	Name          string           `json:"name"`
	Version       int              `json:"version"`
	Values        map[string]Value `json:"values"`
	TransactionID string           `json:"transactionId"`
	// Signature is a signed document's signature (ADR 0032): who signed,
	// and the court-calendar date and time, as drawn on the document.
	Signature *Signature `json:"signature,omitempty"`
}

// Signature is a judicial officer's electronic signature on a document.
type Signature struct {
	UserID string `json:"userId"`
	Name   string `json:"name"`
	Date   string `json:"date"`            // YYYY-MM-DD, the court's date
	Time   string `json:"time"`            // such as 10:02 AM PDT
	At     string `json:"at"`              // the instant, RFC 3339
	Stamp  string `json:"stamp,omitempty"` // the ruling stamped on the order, such as granted
}

// StampLabels are the rulings a judicial officer may stamp on an order.
var StampLabels = map[string]string{"granted": "Granted", "granted_in_part": "Granted in part", "denied": "Denied"}

func ReadCompleted(data []byte) (Completed, error) {
	var d Completed
	if !json.Valid(data) {
		return d, errors.New("invalid .form JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return d, err
	}
	if d.Name == "" || d.Version < 1 || d.Values == nil || strings.TrimSpace(d.TransactionID) == "" ||
		len(d.TransactionID) > 64 || strings.ContainsFunc(d.TransactionID, unicode.IsControl) {
		return d, errors.New("incomplete .form document")
	}
	if s := d.Signature; s != nil && (strings.TrimSpace(s.Name) == "" || s.UserID == "" || s.Date == "" || s.At == "" || s.Stamp != "" && StampLabels[s.Stamp] == "") {
		return d, errors.New("incomplete signature")
	}
	return d, nil
}

func (d Completed) Render(lib *Library, msgs map[string]string) (string, int, error) {
	f := lib.Forms[d.Name]
	if f == nil || f.Edition != d.Version {
		return "", 0, fmt.Errorf("form %s edition %d is unavailable", d.Name, d.Version)
	}
	svg, pages := renderDocument(f, d.Values, msgs, d.TransactionID, d.Signature)
	return svg, pages, nil
}

// ---------------------------------------------------------------- .form documents (ADR 0020)

// FormMediaType is the media type of a .form document, and FormExt its
// file extension.
const (
	FormMediaType = "application/vnd.opencms.form+json"
	FormExt       = ".form"
)

// NewCompleted is the .form document of one completed form, stamped with
// the ID of the transaction (command) that created it.
func NewCompleted(f *Form, values map[string]Value, transactionID string) Completed {
	kept := make(map[string]Value, len(values))
	for id, v := range values {
		if !v.empty() {
			kept[id] = v
		}
	}
	return Completed{Name: f.Code, Version: f.Edition, Values: kept, TransactionID: transactionID}
}

// Bytes is the document as stored: indented JSON, keys in a fixed order.
func (d Completed) Bytes() []byte {
	b, _ := json.MarshalIndent(d, "", "  ")
	return append(b, '\n')
}

// FileName is the document's file name, such as GC-PETITION.form.
func (d Completed) FileName() string { return d.Name + FormExt }

// ---------------------------------------------------------------- attachments (ADR 0020)

// AttachmentPolicy is what the court accepts as an attachment to a filing.
type AttachmentPolicy struct {
	MediaTypes []string `json:"mediaTypes"`
	MaxBytes   int64    `json:"maxBytes"`
	MaxCount   int      `json:"maxCount"`
}

// DefaultAttachmentPolicy is the pilot's: PDF files of up to 25 MiB, at most
// 20 to a filing.
var DefaultAttachmentPolicy = AttachmentPolicy{MediaTypes: []string{"application/pdf"}, MaxBytes: 25 << 20, MaxCount: 20}

// SniffAttachment returns the media type of an attachment's content, or ""
// if the policy does not accept it. Only the content counts, never the
// file name or the type the browser claimed.
func (p AttachmentPolicy) SniffAttachment(head []byte) string {
	if len(head) > 1024 {
		head = head[:1024]
	}
	if bytes.Contains(head, []byte("%PDF-")) && slices.Contains(p.MediaTypes, "application/pdf") {
		return "application/pdf"
	}
	return ""
}

// Attachment names an upload in a filing: its upload ID, the digest the
// filer's browser computed, and the filer's description of it.
type Attachment struct {
	Upload string `json:"upload"`
	SHA256 string `json:"sha256"`
	Title  string `json:"title"`
}

var reSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// MaxAttachmentTitle limits an attachment's description.
const MaxAttachmentTitle = 200

func checkAttachments(as []Attachment) []FieldError {
	var errs []FieldError
	add := func(format string, args ...any) {
		errs = append(errs, FieldError{Form: "attachments", Message: fmt.Sprintf(format, args...)})
	}
	if len(as) > DefaultAttachmentPolicy.MaxCount {
		add("A filing may have at most %d attachments.", DefaultAttachmentPolicy.MaxCount)
		return errs
	}
	seen := map[string]bool{}
	for i, a := range as {
		title := strings.TrimSpace(a.Title)
		switch {
		case a.Upload == "" || len(a.Upload) > 64 || !reSHA256.MatchString(a.SHA256):
			add("Attachment %d is not a verified upload.", i+1)
		case seen[a.Upload]:
			add("Attachment %d is attached twice.", i+1)
		case title == "":
			add("Attachment %d needs a description.", i+1)
		case utf8.RuneCountInString(title) > MaxAttachmentTitle:
			add("The description of attachment %d is limited to %d characters.", i+1, MaxAttachmentTitle)
		case strings.ContainsFunc(title, unicode.IsControl):
			add("The description of attachment %d has characters that cannot be printed.", i+1)
		}
		seen[a.Upload] = true
	}
	return errs
}

// CleanFileName keeps a file's base name as the filer's browser sent it,
// made safe to show: printable, at most MaxAttachmentTitle characters.
func CleanFileName(name string) string {
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, `\`, "/")))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) { // the latter can hide a file's real ending
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." || name == "/" {
		name = "attachment.pdf"
	}
	if utf8.RuneCountInString(name) > MaxAttachmentTitle {
		name = string([]rune(name)[:MaxAttachmentTitle])
	}
	return name
}

// Texts are the document's answers that are plain text, by field.
func Texts(values map[string]Value) map[string]string {
	out := make(map[string]string, len(values))
	for k, v := range values {
		if v.List == nil {
			out[k] = v.Text
		}
	}
	return out
}
