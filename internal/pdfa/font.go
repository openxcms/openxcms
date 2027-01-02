package pdfa

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Font is a TrueType font the writer embeds, subsetted to the glyphs a
// document uses.
type Font struct {
	Name string // PostScript name, such as DejaVuSans
	data []byte
	f    *sfnt.Font
	upem int
	// Metrics in thousandths of an em, for the font descriptor.
	ascent, descent, capHeight int
	bbox                       [4]int
}

// Fonts are the regular and bold faces documents are set in.
type Fonts struct {
	Regular, Bold *Font
}

// DefaultFontDir is where Debian and Ubuntu install DejaVu (fonts-dejavu-core).
const DefaultFontDir = "/usr/share/fonts/truetype/dejavu"

// LoadFonts reads DejaVu Sans and DejaVu Sans Bold from dir.
func LoadFonts(dir string) (*Fonts, error) {
	if dir == "" {
		dir = DefaultFontDir
	}
	r, err := LoadFont(filepath.Join(dir, "DejaVuSans.ttf"))
	if err != nil {
		return nil, err
	}
	b, err := LoadFont(filepath.Join(dir, "DejaVuSans-Bold.ttf"))
	if err != nil {
		return nil, err
	}
	return &Fonts{Regular: r, Bold: b}, nil
}

// LoadFont reads one TrueType font file.
func LoadFont(path string) (*Font, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseFont(data)
}

// ParseFont parses a TrueType font (glyf outlines; CFF fonts are refused).
func ParseFont(data []byte) (*Font, error) {
	if _, err := tableDir(data); err != nil {
		return nil, err
	}
	f, err := sfnt.Parse(data)
	if err != nil {
		return nil, err
	}
	var buf sfnt.Buffer
	name, err := f.Name(&buf, sfnt.NameIDPostScript)
	if err != nil || name == "" {
		return nil, errors.New("pdfa: the font has no PostScript name")
	}
	upem := int(f.UnitsPerEm())
	ft := &Font{Name: name, data: data, f: f, upem: upem}
	ppem := fixed.Int26_6(upem << 6)
	m, err := f.Metrics(&buf, ppem, font.HintingNone)
	if err != nil {
		return nil, err
	}
	ft.ascent = ft.thousandths(int(m.Ascent >> 6))
	ft.descent = -ft.thousandths(int(m.Descent >> 6))
	ft.capHeight = ft.thousandths(int(m.CapHeight >> 6))
	if ft.capHeight <= 0 { // a font that does not say it
		ft.capHeight = ft.ascent
	}
	b, err := f.Bounds(&buf, ppem, font.HintingNone)
	if err != nil {
		return nil, err
	}
	// sfnt bounds are y-down; PDF's are y-up.
	ft.bbox = [4]int{ft.thousandths(int(b.Min.X >> 6)), -ft.thousandths(int(b.Max.Y >> 6)), ft.thousandths(int(b.Max.X >> 6)), -ft.thousandths(int(b.Min.Y >> 6))}
	return ft, nil
}

func (ft *Font) thousandths(units int) int { return units * 1000 / ft.upem }

// glyph returns a rune's glyph index, 0 (.notdef) when the font lacks it.
func (ft *Font) glyph(r rune) uint16 {
	g, err := ft.f.GlyphIndex(nil, r) // it needs no buffer, and one is large
	if err != nil {
		return 0
	}
	return uint16(g)
}

// advance is a glyph's advance width in thousandths of an em.
func (ft *Font) advance(g uint16) int {
	var buf sfnt.Buffer
	a, err := ft.f.GlyphAdvance(&buf, sfnt.GlyphIndex(g), fixed.Int26_6(ft.upem<<6), font.HintingNone)
	if err != nil {
		return 0
	}
	return ft.thousandths(int(a >> 6))
}

// Width is the width of s in points at size.
func (ft *Font) Width(s string, size float64) float64 {
	n := 0
	for _, r := range s {
		n += ft.advance(ft.glyph(r))
	}
	return float64(n) * size / 1000
}

// ---------------------------------------------------------------- subsetting

type tableEntry struct {
	tag            string
	offset, length uint32
}

func tableDir(data []byte) (map[string]tableEntry, error) {
	if len(data) < 12 {
		return nil, errors.New("pdfa: not a font")
	}
	if v := binary.BigEndian.Uint32(data); v != 0x00010000 && v != 0x74727565 {
		return nil, errors.New("pdfa: only TrueType outlines can be embedded")
	}
	n := int(binary.BigEndian.Uint16(data[4:]))
	if len(data) < 12+16*n {
		return nil, errors.New("pdfa: truncated font")
	}
	out := map[string]tableEntry{}
	for i := 0; i < n; i++ {
		e := data[12+16*i:]
		t := tableEntry{tag: string(e[:4]), offset: binary.BigEndian.Uint32(e[8:]), length: binary.BigEndian.Uint32(e[12:])}
		if uint64(t.offset)+uint64(t.length) > uint64(len(data)) {
			return nil, fmt.Errorf("pdfa: font table %s is out of range", t.tag)
		}
		out[t.tag] = t
	}
	for _, need := range []string{"head", "hhea", "hmtx", "maxp", "loca", "glyf"} {
		if _, ok := out[need]; !ok {
			return nil, fmt.Errorf("pdfa: the font has no %s table", need)
		}
	}
	return out, nil
}

// keptTables are the tables a CIDFontType2 program needs (ISO 32000-1
// 9.9), plus the naming and metric tables validators look for. Layout
// tables (GSUB, GPOS, kern) are dropped: the writer positions each glyph.
var keptTables = []string{"OS/2", "cmap", "cvt ", "fpgm", "glyf", "head", "hhea", "hmtx", "loca", "maxp", "name", "post", "prep"}

// Subset returns the font program with every glyph not in used (and not a
// component of a used composite glyph) emptied. Glyph indices do not
// change, so the PDF can keep CIDToGIDMap /Identity.
func (ft *Font) Subset(used map[uint16]bool) ([]byte, error) {
	dir, err := tableDir(ft.data)
	if err != nil {
		return nil, err
	}
	tbl := func(tag string) []byte { t := dir[tag]; return ft.data[t.offset : t.offset+t.length] }
	head := tbl("head")
	long := binary.BigEndian.Uint16(head[50:]) == 1
	numGlyphs := int(binary.BigEndian.Uint16(tbl("maxp")[4:]))
	loca := tbl("loca")
	glyf := tbl("glyf")
	at := func(i int) uint32 {
		if long {
			return binary.BigEndian.Uint32(loca[4*i:])
		}
		return uint32(binary.BigEndian.Uint16(loca[2*i:])) * 2
	}
	if need := (numGlyphs + 1) * map[bool]int{true: 4, false: 2}[long]; len(loca) < need {
		return nil, errors.New("pdfa: truncated loca table")
	}
	keep := map[uint16]bool{0: true}
	var add func(g uint16)
	add = func(g uint16) {
		if int(g) >= numGlyphs || keep[g] && g != 0 {
			return
		}
		keep[g] = true
		s, e := at(int(g)), at(int(g)+1)
		if e <= s || int(e) > len(glyf) {
			return
		}
		data := glyf[s:e]
		if len(data) < 10 || int16(binary.BigEndian.Uint16(data)) >= 0 {
			return
		}
		// A composite glyph: keep each component.
		p := 10
		for p+4 <= len(data) {
			flags := binary.BigEndian.Uint16(data[p:])
			add(binary.BigEndian.Uint16(data[p+2:]))
			p += 4
			if flags&0x0001 != 0 {
				p += 4
			} else {
				p += 2
			}
			switch {
			case flags&0x0008 != 0:
				p += 2
			case flags&0x0040 != 0:
				p += 4
			case flags&0x0080 != 0:
				p += 8
			}
			if flags&0x0020 == 0 {
				break
			}
		}
	}
	for g := range used {
		add(g)
	}
	var newGlyf []byte
	newLoca := make([]byte, 0, 4*(numGlyphs+1))
	for g := 0; g < numGlyphs; g++ {
		newLoca = binary.BigEndian.AppendUint32(newLoca, uint32(len(newGlyf)))
		if keep[uint16(g)] {
			s, e := at(g), at(g+1)
			if e > s && int(e) <= len(glyf) {
				newGlyf = append(newGlyf, glyf[s:e]...)
				for len(newGlyf)%4 != 0 {
					newGlyf = append(newGlyf, 0)
				}
			}
		}
	}
	newLoca = binary.BigEndian.AppendUint32(newLoca, uint32(len(newGlyf)))
	newHead := append([]byte(nil), head...)
	binary.BigEndian.PutUint16(newHead[50:], 1) // long loca offsets
	binary.BigEndian.PutUint32(newHead[8:], 0)  // checkSumAdjustment, set below
	tables := map[string][]byte{"glyf": newGlyf, "loca": newLoca, "head": newHead}
	var tags []string
	for _, t := range keptTables {
		if _, ok := dir[t]; !ok {
			continue
		}
		tags = append(tags, t)
		if _, ok := tables[t]; !ok {
			tables[t] = tbl(t)
		}
	}
	sort.Strings(tags)
	n := len(tags)
	es, sr := 0, 1
	for sr*2 <= n {
		sr *= 2
		es++
	}
	out := binary.BigEndian.AppendUint32(nil, 0x00010000)
	out = binary.BigEndian.AppendUint16(out, uint16(n))
	out = binary.BigEndian.AppendUint16(out, uint16(sr*16))
	out = binary.BigEndian.AppendUint16(out, uint16(es))
	out = binary.BigEndian.AppendUint16(out, uint16(n*16-sr*16))
	offset := uint32(12 + 16*n)
	var body []byte
	headAt := 0
	for _, t := range tags {
		d := tables[t]
		out = append(out, t...)
		out = binary.BigEndian.AppendUint32(out, checksum(d))
		out = binary.BigEndian.AppendUint32(out, offset+uint32(len(body)))
		out = binary.BigEndian.AppendUint32(out, uint32(len(d)))
		if t == "head" {
			headAt = int(offset) + len(body)
		}
		body = append(body, d...)
		for len(body)%4 != 0 {
			body = append(body, 0)
		}
	}
	out = append(out, body...)
	binary.BigEndian.PutUint32(out[headAt+8:], 0xB1B0AFBA-checksum(out))
	return out, nil
}

func checksum(b []byte) uint32 {
	var sum uint32
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		sum += binary.BigEndian.Uint32(w[:])
	}
	return sum
}
