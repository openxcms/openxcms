package pdfa

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"testing"
)

func TestPathsCutShort(t *testing.T) {
	for _, d := range []string{"M", "M 1", "M1 2 L", "M1 2 L3", "m1 2 l 3 Z", "M1 2 H", "M1 2 h Z", "M1 2 V", "M1 2 vH3"} {
		if got, err := pathOps(d, 0, 0); err == nil || got != "" || !strings.Contains(err.Error(), "cut short") {
			t.Errorf("%q: %q, %v", d, got, err)
		}
	}
	// Numbers may run together, as SVG allows.
	got, err := pathOps("M.5.5l-1-2h3v-4z", 0, 0)
	if err != nil || strings.Count(got, "\n") != 5 {
		t.Errorf("%q, %v", got, err)
	}
}

// fake builds a font file from its tables, with only what Subset reads.
func fake(tables map[string][]byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, 0x00010000)
	out = binary.BigEndian.AppendUint16(out, uint16(len(tables)))
	out = append(out, make([]byte, 6)...)
	at := 12 + 16*len(tables)
	var body []byte
	for tag, b := range tables {
		out = append(out, tag...)
		out = binary.BigEndian.AppendUint32(out, 0)
		out = binary.BigEndian.AppendUint32(out, uint32(at+len(body)))
		out = binary.BigEndian.AppendUint32(out, uint32(len(b)))
		body = append(body, b...)
	}
	return append(out, body...)
}

func words(v ...uint16) (out []byte) {
	for _, x := range v {
		out = binary.BigEndian.AppendUint16(out, x)
	}
	return out
}

// A font with short offsets and one composite glyph whose components are
// scaled in each way the format has. Every component is kept, every other
// glyph is emptied, and glyph numbers stay the same.
func TestSubsetOfScaledComponents(t *testing.T) {
	simple := func(n uint16) []byte { return words(1, n, n, n, n, n, n) } // one contour, 14 bytes
	composite := words(0xFFFF, 0, 0, 0, 0)
	composite = append(composite, words(0x0020|0x0008, 2, 0, 0x4000)...)               // one scale
	composite = append(composite, words(0x0020|0x0040, 3, 0, 0x4000, 0x4000)...)       // x and y
	composite = append(composite, words(0x0020|0x0080|0x0001, 4, 0, 0, 1, 2, 3, 4)...) // two by two, wide arguments
	composite = append(composite, words(0x0000, 5, 0)...)                              // the last
	composite = append(composite, words(0x0020, 6, 0)...)                              // never reached
	glyphs := [][]byte{simple(0), composite, simple(2), simple(3), simple(4), simple(5), simple(6), nil}
	var glyf []byte
	loca := words(0)
	for _, g := range glyphs {
		glyf = append(glyf, g...)
		loca = append(loca, words(uint16(len(glyf)/2))...)
	}
	head := make([]byte, 54)
	tables := map[string][]byte{"head": head, "hhea": make([]byte, 36), "hmtx": make([]byte, 32), "maxp": words(1, 0, uint16(len(glyphs))), "loca": loca, "glyf": glyf}
	out, err := (&Font{data: fake(tables)}).Subset(map[uint16]bool{1: true, 7: true, 900: true})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := tableDir(out)
	if err != nil {
		t.Fatal(err)
	}
	tbl := func(tag string) []byte { e := dir[tag]; return out[e.offset : e.offset+e.length] }
	newLoca, newGlyf := tbl("loca"), tbl("glyf")
	for i, g := range glyphs {
		s, e := binary.BigEndian.Uint32(newLoca[4*i:]), binary.BigEndian.Uint32(newLoca[4*i+4:])
		if kept := i <= 5; kept && !bytes.HasPrefix(newGlyf[s:e], g) || !kept && s != e {
			t.Errorf("glyph %d: %d bytes", i, e-s)
		}
		if s%4 != 0 {
			t.Errorf("glyph %d is not aligned", i)
		}
	}
	if checksum(out) != 0xB1B0AFBA {
		t.Errorf("the file's checksum is %#x", checksum(out))
	}

	tables["loca"] = loca[:len(loca)-2]
	if _, err := (&Font{data: fake(tables)}).Subset(nil); err == nil || !strings.Contains(err.Error(), "loca") {
		t.Errorf("a cut loca table: %v", err)
	}
	if _, err := (&Font{data: []byte("no font")}).Subset(nil); err == nil {
		t.Error("subset of nothing")
	}
}

func TestFontsWithPartsMissing(t *testing.T) {
	fonts, err := LoadFonts(os.Getenv("OPENXCMS_FONT_DIR"))
	if err != nil {
		t.Skip(err)
	}
	good := fonts.Regular.data
	rename := func(tag, to string) []byte {
		b := bytes.Clone(good)
		for i := range int(binary.BigEndian.Uint16(b[4:])) {
			if e := b[12+16*i:]; string(e[:4]) == tag {
				copy(e, to)
			}
		}
		return b
	}
	for _, tag := range []string{"name", "hmtx", "OS/2", "cmap", "head"} {
		// The last letter moves up by one, which keeps the tables in order.
		ft, err := ParseFont(rename(tag, tag[:3]+string(tag[3]+1)))
		t.Log(tag, ft != nil, err)
		if tag != "OS/2" && err == nil {
			t.Errorf("a font without %s was accepted", tag)
		}
		if ft != nil && ft.capHeight <= 0 {
			t.Errorf("without %s, no cap height", tag)
		}
	}
	if fonts.Regular.advance(65535) != 0 || fonts.Regular.glyph('\U000E0001') != 0 {
		t.Error("a glyph the font lacks has a width")
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/DejaVuSans.ttf", good, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFonts(dir); err == nil {
		t.Error("a missing bold face was not noticed")
	}
}

// A group inside a page moves what it holds by its own distance and its
// parent's, and a title inside a drawing names the document when nothing
// else does.
func TestGroupInsideAGroup(t *testing.T) {
	w := &writer{}
	p := &page{h: 100}
	line := &node{name: "path", attr: map[string]string{"d": "M0 0L1 1", "stroke": "black", "fill": "none"}}
	inner := &node{name: "g", attr: map[string]string{"transform": "translate(3 -4.5)"}, children: []*node{{name: "title", attr: map[string]string{}, text: " Orden ñ "}, line}}
	outer := &node{name: "g", attr: map[string]string{"transform": "translate(10)"}, children: []*node{inner}}
	if err := w.draw(p, outer, style{}, 0, 0); err != nil {
		t.Fatal(err)
	}
	if got := p.content.String(); !strings.Contains(got, "13 -4.5 m\n14 -3.5 l") {
		t.Errorf("%s", got)
	}
	if w.title != "Orden ñ" {
		t.Errorf("%q", w.title)
	}
}
