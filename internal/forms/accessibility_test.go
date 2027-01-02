package forms

import (
	"encoding/xml"
	"html"
	"io"
	"regexp"
	"strings"
	"testing"
)

// allText is an SVG document's text as assistive technology reads it.
func allText(t *testing.T, svg string) string {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(svg))
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return strings.Join(strings.Fields(b.String()), " ")
		}
		if err != nil {
			t.Fatal(err)
		}
		switch x := tok.(type) {
		case xml.CharData:
			b.Write(x)
		case xml.EndElement:
			if x.Name.Local == "text" {
				b.WriteByte(' ')
			}
		}
	}
}

// Every form's document says everything on it in words: nothing is cut
// short, wrapped words stay apart, headings are headings, and each option
// says whether it is selected.
func TestDocumentsAreReadable(t *testing.T) {
	lib := loadLib(t)
	for code, f := range lib.Forms {
		values := map[string]Value{}
		for _, fd := range f.AllFields() {
			values[fd.ID] = sample(f, fd)
		}
		svg, pages := RenderDocument(f, values, nil)
		text := allText(t, svg)
		want := []string{f.Title, f.Court, f.Notice, f.Intro}
		for _, s := range f.Sections {
			want = append(want, s.Heading)
			want = append(want, s.Text...)
			for _, fd := range s.Fields {
				want = append(want, fd.Label, fd.Hint)
			}
		}
		for _, w := range want {
			if w = strings.Join(strings.Fields(w), " "); !strings.Contains(text, w) {
				t.Errorf("%s: the document does not read %q", code, w)
			}
		}
		if strings.Contains(text, "…") {
			t.Errorf("%s: text is cut short", code)
		}
		if !strings.Contains(svg, ` lang="en"`) || strings.Count(svg, `role="group" aria-label="Page `) != pages {
			t.Errorf("%s: the document's language or its pages are not named", code)
		}
		if h1, h2 := strings.Count(svg, `aria-level="1"`), strings.Count(svg, `aria-level="2"`); h1 != 1 || h2 != len(f.Sections) {
			t.Errorf("%s: %d title and %d section headings, want 1 and %d", code, h1, h2, len(f.Sections))
		}
		on, off := 0, 0
		for _, fd := range f.AllFields() {
			v := values[fd.ID]
			switch fd.Type {
			case "choice", "checks":
				n := len(v.List)
				if fd.Type == "choice" && !v.empty() {
					n = 1
				}
				on, off = on+n, off+len(fd.Options)-n
			case "check":
				if v.Text == "yes" {
					on++
				} else {
					off++
				}
			}
		}
		if gotOff := strings.Count(svg, ": not selected\""); gotOff != off || strings.Count(svg, ": selected\"") != on {
			t.Errorf("%s: options read %d selected and %d not, want %d and %d", code, strings.Count(svg, ": selected\""), gotOff, on, off)
		}
	}
}

var (
	reControlSlot = regexp.MustCompile(`data-slot="([^"]+)"`)
	reMarkup      = regexp.MustCompile(`<[^>]+>`)
)

// The simple layout has everything the pages have: the same text in full, a
// place for every control and help button, a label for each, and real headings.
func TestSimpleLayoutIsTheWholeForm(t *testing.T) {
	lib := loadLib(t)
	for code, f := range lib.Forms {
		page := RenderFillable(f, "p0-"+code, nil)
		pages, simple, ok := strings.Cut(page, `<div class="simple">`)
		if !ok {
			t.Fatalf("%s has no simple layout", code)
		}
		slots := map[string]int{}
		for _, m := range reControlSlot.FindAllStringSubmatch(simple, -1) {
			slots[m[1]]++
		}
		controls := regexp.MustCompile(`<(?:input|textarea|button)[^>]*? id="([^"]+)"`).FindAllStringSubmatch(pages, -1)
		if len(controls) != len(slots) {
			t.Errorf("%s: %d controls but %d slots", code, len(controls), len(slots))
		}
		for _, c := range controls {
			if slots[c[1]] != 1 {
				t.Errorf("%s: %d slots for %s", code, slots[c[1]], c[1])
			}
		}
		text := html.UnescapeString(reMarkup.ReplaceAllString(simple, ""))
		for _, s := range append([]string{f.Court, f.Notice, f.Intro}, func() (out []string) {
			for _, s := range f.Sections {
				out = append(append(out, s.Heading), s.Text...)
				for _, fd := range s.Fields {
					out = append(out, fd.Hint)
					if fd.Type != "check" || fd.CourtUse {
						out = append(out, fd.Label)
					}
				}
			}
			return out
		}()...) {
			if !strings.Contains(text, s) {
				t.Errorf("%s: the simple layout lacks %q", code, s)
			}
		}
		if n := strings.Count(simple, "<h3>"); n != len(f.Sections) {
			t.Errorf("%s: %d headings for %d sections", code, n, len(f.Sections))
		}
		if strings.Contains(simple, "style=") {
			t.Errorf("%s: inline styles would override a reader's own", code)
		}
	}
}

// A required answer is announced as required whatever its type; the
// asterisk is explained, and hidden from assistive technology.
func TestRequiredAnswersSaySo(t *testing.T) {
	f := &Form{Code: "T", Title: "T", Caption: Caption{Style: "matter", Matter: "M", Parties: []Field{{ID: "a", Label: "A", Type: "text", Required: true}}},
		Sections: []Section{{Heading: "H", Fields: []Field{
			{ID: "many", Label: "Many", Type: "checks", Required: true, Hint: "Choose some", Options: []Option{{Value: "x", Label: "X"}}},
			{ID: "one", Label: "One", Type: "choice", Required: true, Options: []Option{{Value: "x", Label: "X"}}},
			{ID: "yes", Label: "Yes", Type: "check", Required: true},
		}}}}
	page := RenderFillable(f, "p", nil)
	for _, want := range []string{
		`<span id="p-required" hidden>required</span>`,
		Messages["requiredNote"],
		`role="group" aria-labelledby="p-lbl-many" aria-describedby="p-required p-hint-many"`,
		`role="radiogroup" aria-labelledby="p-slbl-one" aria-required="true"`,
		`data-field="yes" aria-required="true"/><span>Yes<span class="req" aria-hidden="true"> *</span>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %s", want)
		}
	}
	f.Caption.Parties[0].Required = false
	f.Sections = nil
	if strings.Contains(RenderFillable(f, "p", nil), "required-note") {
		t.Error("a form that requires nothing explains the asterisk")
	}
}

// Browsers may fill in the filer's own details, and only the filer's.
func TestAutocompleteNamesTheFilersOwnAnswers(t *testing.T) {
	f := &Form{filerKey: "petitioner.name"}
	for shared, want := range map[string]string{
		"petitioner.name": "name", "filer.name": "name", "filer.address": "street-address",
		"filer.phone": "tel", "filer.email": "email", "respondent.name": "off", "respondent.address": "off",
		"petitioner.other": "off", "": "off",
	} {
		if got := autocomplete(f, &Field{Shared: shared}); got != want {
			t.Errorf("%q: autocomplete %q, want %q", shared, got, want)
		}
	}
}
