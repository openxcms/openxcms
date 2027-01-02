package forms

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestCentsBeyondCounting(t *testing.T) {
	for _, s := range []string{strings.Repeat("9", 20), "$" + strings.Repeat("9", 40) + ".99"} {
		if n, ok := Cents(s); ok || n != 0 {
			t.Errorf("%s became %d", s, n)
		}
	}
}

func TestCourtFieldsLeftAlone(t *testing.T) {
	if why := checkValue(&Field{Label: "Apodo", Type: "text"}, Value{}); why != "" {
		t.Errorf("an optional field must be filled in: %s", why)
	}
	fd := &Field{Label: "Número de caso", Type: "text", CourtUse: true, Required: true}
	if why := checkValue(fd, Value{}); why != "" {
		t.Errorf("the filer must fill in the court's field: %s", why)
	}
	if why := checkValue(fd, Value{Text: "1"}); why != "Número de caso is for court use only." {
		t.Error(why)
	}
}

// Answers for a form the court no longer has are left aside.
func TestAnswersForAnUnknownForm(t *testing.T) {
	lib := loadLib(t)
	var code string
	for _, p := range lib.Packets {
		if len(p.Issues) > 0 {
			code = p.Code
			break
		}
	}
	s := submission(lib, code, false)
	before, _ := lib.SharedAnswers(s)
	docs, err := lib.IssueAll(s, courtContext, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Forms = append(s.Forms, FormValues{Code: "NO-SUCH", Values: map[string]Value{"a": {Text: "x"}}})
	after, _ := lib.SharedAnswers(s)
	again, err := lib.IssueAll(s, courtContext, nil)
	if err != nil || len(again) != len(docs) || len(after) != len(before) {
		t.Errorf("%d documents and %d answers became %d and %d (%v)", len(docs), len(before), len(again), len(after), err)
	}
}

// A catalog that lacks a message falls back to English, and never prints an
// empty statement on a signed document.
func TestCatalogsWithGaps(t *testing.T) {
	lib := loadLib(t)
	var checked *Form
	for _, code := range slices.Sorted(maps.Keys(lib.Forms)) {
		f := lib.Forms[code]
		for _, fd := range f.AllFields() {
			if fd.Type == "check" && !fd.CourtUse {
				checked = f
			}
		}
	}
	if checked == nil {
		t.Fatal("no form with a check box")
	}
	msgs := maps.Clone(Messages)
	msgs["stamp_granted"] = "Concedido"
	for _, gap := range []string{"signed", "optionOn", "optionOff"} {
		delete(msgs, gap)
	}
	svg, _ := renderDocument(checked, map[string]Value{}, msgs, "", &Signature{Name: "Hon. Ñandú", Date: "2027-03-16", Time: "10:02 AM", Stamp: "granted"})
	if !strings.Contains(svg, "CONCEDIDO") || strings.Contains(svg, `aria-label=""`) {
		t.Error("the stamp is not translated, or a check box has no name")
	}
	want, _ := renderDocument(checked, map[string]Value{}, Messages, "", nil)
	i := strings.Index(want, `role="img" aria-label="`)
	if i < 0 || !strings.Contains(svg, want[i:i+40]) {
		t.Error("a check box does not fall back to English")
	}
	if !strings.Contains(allText(t, svg), "Hon. Ñandú") {
		t.Error("no signature")
	}
}

// A long answer that starts on the last line of a page moves to the next
// page together with its label.
func TestLongAnswerAtTheFootOfAPage(t *testing.T) {
	fd := &Field{ID: "why", Label: "Why", Type: "textarea", Lines: 3}
	l := &layout{f: &Form{}, values: map[string]Value{"why": {Text: "Because of the ñandú."}}, msgs: Messages}
	l.newPage()
	pages := len(l.pages)
	l.y = bottomY - 4
	l.fieldAt(margin, l.y, contentW, fd)
	if len(l.pages) != pages+1 {
		t.Fatalf("%d pages, want %d", len(l.pages), pages+1)
	}
	for _, o := range l.pages[pages-1].ops {
		if o.field == fd && o.kind == opLabel {
			t.Error("the label was left behind")
		}
	}
	labels := 0
	for _, o := range l.pages[pages].ops {
		if o.field == fd && (o.kind == opLabel || o.kind == opArea) {
			labels++
		}
	}
	if labels != 2 {
		t.Errorf("the next page has %d parts, want the label and the answer", labels)
	}
}

func TestPageWithTheCourtsOwnLogo(t *testing.T) {
	files, err := GeneratePage(loadLib(t), PageOptions{APIBase: "/workspace", Logo: `/seal.svg?a=1&b=2`}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(files["index.html"]), `<img src="/seal.svg?a=1&amp;b=2" alt="" width="24" height="24">`) {
		t.Error("no logo, or an unescaped one")
	}
}
