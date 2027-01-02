package pdfa_test

import (
	"bytes"
	"compress/zlib"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font/sfnt"

	"openxcms/internal/forms"
	"openxcms/internal/pdfa"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func fonts(t *testing.T) *pdfa.Fonts {
	t.Helper()
	dir := os.Getenv("OPENXCMS_FONT_DIR")
	f, err := pdfa.LoadFonts(dir)
	if err != nil {
		t.Skipf("DejaVu fonts are not installed (set OPENXCMS_FONT_DIR): %v", err)
	}
	return f
}

var created = time.Date(2027, 3, 15, 21, 0, 0, 0, time.UTC)

// object is one parsed PDF object: its dictionary and its decoded stream.
type object struct {
	dict   string
	stream []byte
}

var reObj = regexp.MustCompile(`(?s)(\d+) 0 obj\n(.*?)\nendobj\n`)

// parse checks the cross-reference table and returns the objects by number.
func parse(t *testing.T, data []byte) map[int]object {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-1.7\n%\xE2\xE3\xCF\xD3\n")) || !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		t.Fatal("not a PDF 1.7 file with a binary marker")
	}
	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindSubmatch(data)
	if m == nil {
		t.Fatal("no startxref")
	}
	at, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(data[at:], []byte("xref\n0 ")) {
		t.Fatal("startxref does not point at the xref table")
	}
	lines := strings.Split(string(data[at:]), "\n")
	n, _ := strconv.Atoi(strings.Fields(lines[1])[1])
	objs := map[int]object{}
	for i := 1; i < n; i++ {
		off, _ := strconv.Atoi(lines[2+i][:10])
		if !bytes.HasPrefix(data[off:], []byte(strconv.Itoa(i)+" 0 obj\n")) {
			t.Fatalf("xref entry %d points at the wrong place", i)
		}
		mm := reObj.FindSubmatch(data[off:])
		body := string(mm[2])
		o := object{dict: body}
		if d, s, ok := strings.Cut(body, "\nstream\n"); ok {
			o.dict = d
			s = strings.TrimSuffix(s, "\nendstream")
			raw := []byte(s)
			if strings.Contains(d, "/FlateDecode") {
				zr, err := zlib.NewReader(bytes.NewReader(raw))
				if err != nil {
					t.Fatalf("object %d: %v", i, err)
				}
				raw, _ = io.ReadAll(zr)
			}
			o.stream = raw
		}
		objs[i] = o
	}
	return objs
}

// text extracts the page text: each Tj's glyphs through the ToUnicode maps.
func text(t *testing.T, objs map[int]object) string {
	back := map[string]string{}
	for _, o := range objs {
		if bytes.Contains(o.stream, []byte("beginbfchar")) {
			for _, m := range regexp.MustCompile(`<([0-9A-F]{4})> <([0-9A-F]+)>`).FindAllSubmatch(o.stream, -1) {
				v, _ := strconv.ParseUint(string(m[2]), 16, 32)
				back[string(m[1])] = string(rune(v))
			}
		}
	}
	var b strings.Builder
	for _, o := range objs {
		if !bytes.Contains(o.stream, []byte(" Tj ET")) {
			continue
		}
		for _, m := range regexp.MustCompile(`<([0-9A-F]+)> Tj`).FindAllSubmatch(o.stream, -1) {
			for i := 0; i+4 <= len(m[1]); i += 4 {
				b.WriteString(back[string(m[1][i:i+4])])
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func TestSmallSVG(t *testing.T) {
	f := fonts(t)
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100"><title>Fictional notice</title>
<style>text{fill:#111}.box{fill:none;stroke:#222;stroke-width:.8}</style>
<rect class="box" x="10" y="10" width="20" height="20"/><path d="M1 1l7 7M8 1l-7 7" stroke="#000"/>
<circle cx="50" cy="50" r="4"/><line x1="0" y1="90" x2="200" y2="90" stroke="#000"/>
<text x="10" y="60" font-size="10" font-weight="bold">Señora Ruiz<tspan x="10" dy="12">second line</tspan></text>
<text x="190" y="80" font-size="8" text-anchor="end">Page 1 of 1</text></svg>`
	data, err := pdfa.FromSVG([]byte(svg), f, pdfa.Meta{Created: created})
	if err != nil {
		t.Fatal(err)
	}
	objs := parse(t, data)
	got := text(t, objs)
	for _, want := range []string{"Señora Ruiz", "second line", "Page 1 of 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("text %q missing from %q", want, got)
		}
	}
	if !bytes.Contains(data, []byte("<dc:title><rdf:Alt><rdf:li xml:lang=\"x-default\">Fictional notice</rdf:li>")) {
		t.Error("the SVG title is the document title")
	}
	again, _ := pdfa.FromSVG([]byte(svg), f, pdfa.Meta{Created: created})
	if !bytes.Equal(data, again) {
		t.Error("the same SVG gave different bytes")
	}
}

func TestArchivalRequirements(t *testing.T) {
	f := fonts(t)
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	form := lib.Forms["GC-ORDER"]
	long := strings.Repeat("The respondent keeps the right to vote, to marry, and to choose friends. ", 40)
	svg, pages := forms.RenderDocument(form, map[string]forms.Value{
		"respondent_name": {Text: "Marisol Ortega-Vance"}, "appointee_name": {Text: "Dana Whitfield"},
		"retained_rights": {Text: long}, "appointment_type": {List: []string{"conservator_estate"}},
	}, nil)
	if pages < 2 {
		t.Fatalf("long retained rights should continue onto another page, got %d pages", pages)
	}
	data, err := pdfa.FromSVG([]byte(svg), f, pdfa.Meta{Created: created, Author: "Superior Court of Riverbend County (fictional)"})
	if err != nil {
		t.Fatal(err)
	}
	objs := parse(t, data)
	var catalog, intent, meta, pageCount int
	var fontFiles [][]byte
	for i, o := range objs {
		switch {
		case strings.Contains(o.dict, "/Type /Catalog"):
			catalog = i
		case strings.Contains(o.dict, "/Type /OutputIntent"):
			intent = i
		case strings.Contains(o.dict, "/Subtype /XML"):
			meta = i
			if strings.Contains(o.dict, "/Filter") {
				t.Error("the XMP metadata must not be compressed")
			}
		case strings.Contains(o.dict, "/Type /Page "):
			pageCount++
			if !strings.Contains(o.dict, "/MediaBox [0 0 612 792]") {
				t.Errorf("page is not US Letter: %s", o.dict)
			}
		case strings.Contains(o.dict, "/Length1"):
			fontFiles = append(fontFiles, o.stream)
		case strings.Contains(o.dict, "/Subtype /Type0"):
			if !strings.Contains(o.dict, "/ToUnicode") {
				t.Error("a font has no ToUnicode map")
			}
		}
	}
	if catalog == 0 || intent == 0 || meta == 0 {
		t.Fatalf("catalog %d, output intent %d, metadata %d", catalog, intent, meta)
	}
	if !strings.Contains(objs[intent].dict, "/S /GTS_PDFA1") || !strings.Contains(objs[catalog].dict, "/OutputIntents") {
		t.Error("no PDF/A output intent")
	}
	x := string(objs[meta].stream)
	if !strings.Contains(x, "<pdfaid:part>2</pdfaid:part>") || !strings.Contains(x, "<pdfaid:conformance>B</pdfaid:conformance>") || !strings.Contains(x, "2027-03-15T21:00:00Z") {
		t.Errorf("XMP does not name PDF/A-2b: %s", x)
	}
	if pageCount != pages {
		t.Errorf("%d PDF pages for %d SVG pages", pageCount, pages)
	}
	if len(fontFiles) != 2 {
		t.Fatalf("%d embedded font programs, want 2", len(fontFiles))
	}
	for _, ff := range fontFiles {
		sf, err := sfnt.Parse(ff)
		if err != nil {
			t.Fatalf("an embedded font does not parse: %v", err)
		}
		var buf sfnt.Buffer
		g, _ := sf.GlyphIndex(&buf, 'Z')
		if sf.NumGlyphs() < 1000 || g == 0 {
			t.Error("subsetting must keep glyph indices")
		}
		if len(ff) > 200_000 {
			t.Errorf("the subset is %d bytes; it should hold only the glyphs used", len(ff))
		}
	}
	got := text(t, objs)
	for _, want := range []string{"Order Appointing Guardian or Conservator", "Marisol Ortega-Vance", "Dana Whitfield", "choose friends"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing from the PDF text", want)
		}
	}
}

// The archival copy is tagged: every piece of content is an artifact or in
// the structure tree, headings are headings, and each option says in words
// whether it was selected.
func TestTaggedForAssistiveTechnology(t *testing.T) {
	f := fonts(t)
	lib, err := forms.Load("../../definitions/forms")
	if err != nil {
		t.Fatal(err)
	}
	form := lib.Forms["GC-ORDER"]
	svg, pages := forms.RenderDocument(form, map[string]forms.Value{
		"respondent_name":  {Text: "Marisol Ortega-Vance"},
		"retained_rights":  {Text: strings.Repeat("The respondent keeps the right to vote. ", 80)},
		"appointment_type": {List: []string{"conservator_estate"}},
	}, nil)
	data, err := pdfa.FromSVG([]byte(svg), f, pdfa.Meta{Created: created})
	if err != nil {
		t.Fatal(err)
	}
	objs := parse(t, data)
	count := map[string]int{}
	var catalog, all string
	marks, contents := 0, 0
	for _, o := range objs {
		all += o.dict + "\n"
		if strings.Contains(o.dict, "/Type /Catalog") {
			catalog = o.dict
		}
		if m := regexp.MustCompile(`/Type /StructElem /S /(\w+)`).FindStringSubmatch(o.dict); m != nil {
			count[m[1]]++
		}
		if !bytes.Contains(o.stream, []byte(" Tj ET")) {
			continue
		}
		contents++
		// Marked content never nests, and nothing is drawn outside it.
		open := false
		for i, line := range strings.Split(strings.TrimSpace(string(o.stream)), "\n") {
			switch {
			case strings.HasSuffix(line, " BDC") || strings.HasSuffix(line, " BMC"):
				if open {
					t.Fatalf("line %d: nested marked content", i)
				}
				open = true
				if strings.Contains(line, "/MCID") {
					marks++
				}
			case line == "EMC":
				if !open {
					t.Fatalf("line %d: EMC without marked content", i)
				}
				open = false
			case !open && i > 0:
				t.Fatalf("line %d draws outside the tags: %s", i, line)
			}
		}
		if open {
			t.Fatal("marked content is not closed")
		}
	}
	if contents != pages {
		t.Errorf("%d content streams for %d pages", contents, pages)
	}
	if !strings.Contains(catalog, "/MarkInfo << /Marked true >>") || !strings.Contains(catalog, "/StructTreeRoot") || !strings.Contains(catalog, "/Lang ") {
		t.Errorf("the catalog does not declare a tagged file: %s", catalog)
	}
	options := 0
	for _, fd := range form.AllFields() {
		if options += len(fd.Options); fd.Type == "check" {
			options++
		}
	}
	if count["Document"] != 1 || count["H1"] != 1 || count["H2"] != len(form.Sections) || count["P"] == 0 || count["Figure"] != options {
		t.Errorf("structure %v, want 1 H1, %d H2, %d Figure", count, len(form.Sections), options)
	}
	if n := count["H1"] + count["H2"] + count["P"] + count["Figure"]; n != marks {
		t.Errorf("%d structure elements for %d marks", n, marks)
	}
	if n := strings.Count(all, "/Alt <FEFF"); n != options {
		t.Errorf("%d text alternatives for %d options", n, options)
	}
}

func TestRefusesWhatItCannotDraw(t *testing.T) {
	f := fonts(t)
	for name, svg := range map[string]string{
		"not svg":   `<html/>`,
		"malformed": `<svg viewBox="0 0 10 10"><rect></svg>`,
		"rotate":    `<svg viewBox="0 0 10 10"><g transform="rotate(45)"><rect width="10" height="10"/></g></svg>`,
		"curve":     `<svg viewBox="0 0 10 10"><path d="M0 0C1 1 2 2 3 3"/></svg>`,
		"no size":   `<svg><rect width="1" height="1"/></svg>`,
	} {
		if _, err := pdfa.FromSVG([]byte(svg), f, pdfa.Meta{Created: created}); err == nil {
			t.Errorf("%s: converted", name)
		}
	}
	if _, err := pdfa.FromSVG([]byte(`<svg viewBox="0 0 10 10"/>`), f, pdfa.Meta{}); err == nil {
		t.Error("a document without a creation time converted")
	}
}
