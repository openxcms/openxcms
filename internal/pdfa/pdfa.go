// Package pdfa turns the court's SVG documents into PDF/A-2b, the
// archival rendition of an issued or signed document (docs/forms.md, ADR
// 0032). It reads the SVG subset the form renderer writes: pages as
// top-level groups, rectangles, lines, circles, simple paths, and text with
// line tspans, styled by attributes and by class rules in one style
// element. Fonts are embedded and subsetted, colors are sRGB with an sRGB
// output intent, and the XMP metadata names the PDF/A part and conformance.
// The file is tagged for assistive technology from the SVG's own roles:
// headings, paragraphs, and images with their text alternative, in reading
// order; lines and boxes are artifacts.
// The output depends only on the SVG, the fonts, and the metadata given,
// so the same document always gives the same bytes.
package pdfa

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// Meta is the document's metadata.
type Meta struct {
	Title    string
	Author   string // such as the court's name
	Subject  string
	Created  time.Time
	Language string // BCP 47; en-US when empty
}

// ---------------------------------------------------------------- SVG model

type style map[string]string

type node struct {
	name     string
	attr     map[string]string
	children []*node
	text     string // character data, for text and tspan
}

func parseSVG(svg []byte) (*node, error) {
	dec := xml.NewDecoder(bytes.NewReader(svg))
	dec.Strict = true
	var stack []*node
	var root *node
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("pdfa: the SVG is not well formed: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{name: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				n.attr[a.Name.Local] = a.Value
			}
			if len(stack) == 0 {
				if root != nil {
					return nil, errors.New("pdfa: more than one root element")
				}
				root = n
			} else {
				p := stack[len(stack)-1]
				p.children = append(p.children, n)
			}
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				if top.name == "tspan" || top.name == "text" || top.name == "style" || top.name == "title" {
					if top.name == "text" && strings.TrimSpace(string(t)) != "" {
						// Text directly in a text element is its first run.
						top.children = append(top.children, &node{name: "#run", attr: map[string]string{}, text: string(t)})
					} else if top.name != "text" {
						top.text += string(t)
					}
				}
			}
		}
	}
	if root == nil || root.name != "svg" {
		return nil, errors.New("pdfa: the root element is not svg")
	}
	return root, nil
}

var cssRule = regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)

// parseCSS reads the class and element rules of a style element.
func parseCSS(css string) map[string]style {
	rules := map[string]style{}
	for _, m := range cssRule.FindAllStringSubmatch(css, -1) {
		decl := style{}
		for _, d := range strings.Split(m[2], ";") {
			k, v, ok := strings.Cut(d, ":")
			if ok {
				decl[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
		for _, sel := range strings.Split(m[1], ",") {
			sel = strings.TrimSpace(sel)
			if rules[sel] == nil {
				rules[sel] = style{}
			}
			for k, v := range decl {
				rules[sel][k] = v
			}
		}
	}
	return rules
}

// computed is an element's style: element rules, then class rules, then
// its own attributes, over what it inherits.
func computed(n *node, inherited style, rules map[string]style) style {
	s := style{}
	for _, k := range []string{"fill", "font-size", "font-weight", "text-anchor", "font-family"} {
		if v, ok := inherited[k]; ok {
			s[k] = v
		}
	}
	for k, v := range rules[n.name] {
		s[k] = v
	}
	for _, c := range strings.Fields(n.attr["class"]) {
		for k, v := range rules["."+c] {
			s[k] = v
		}
	}
	for _, k := range []string{"fill", "stroke", "stroke-width", "font-size", "font-weight", "text-anchor", "display", "visibility"} {
		if v, ok := n.attr[k]; ok {
			s[k] = v
		}
	}
	return s
}

func number(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "px"), 64)
	return v
}

// color reads #rgb and #rrggbb and a few names; ok is false for none.
func color(s string) (r, g, b float64, ok bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "none", "transparent":
		return 0, 0, 0, false
	case "black":
		return 0, 0, 0, true
	case "white":
		return 1, 1, 1, true
	}
	if !strings.HasPrefix(s, "#") {
		return 0, 0, 0, true
	}
	h := s[1:]
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil || len(h) != 6 {
		return 0, 0, 0, true
	}
	return float64(v>>16&255) / 255, float64(v>>8&255) / 255, float64(v&255) / 255, true
}

var translate = regexp.MustCompile(`^\s*translate\(\s*(-?[\d.]+)(?:[\s,]+(-?[\d.]+))?\s*\)\s*$`)

// ---------------------------------------------------------------- drawing

type page struct {
	w, h    float64
	content bytes.Buffer
	marks   []mark // marked content, by its ID on the page
}

// mark is one tagged run of a page's content: a structure element with its
// standard type and, for an image, its text alternative.
type mark struct{ tag, alt string }

// tagged writes what draw writes as one structure element. Content inside
// an image belongs to the image.
func (w *writer) tagged(p *page, m mark, draw func() error) error {
	if w.inFigure {
		return draw()
	}
	fmt.Fprintf(&p.content, "/%s << /MCID %d >> BDC\n", m.tag, len(p.marks))
	p.marks = append(p.marks, m)
	w.inFigure = m.tag == "Figure"
	err := draw()
	w.inFigure = false
	p.content.WriteString("EMC\n")
	return err
}

// textTag is a text element's standard structure type.
func textTag(n *node) string {
	if n.attr["role"] == "heading" {
		if l, err := strconv.Atoi(n.attr["aria-level"]); err == nil && l >= 1 && l <= 6 {
			return "H" + strconv.Itoa(l)
		}
		return "H1"
	}
	return "P"
}

type writer struct {
	fonts *Fonts
	rules map[string]style
	used  map[*Font]map[uint16]bool
	pages []*page
	title string
	// inFigure is set while an image's content is drawn.
	inFigure bool
}

func f2(v float64) string {
	s := strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
	if s == "-0" {
		return "0"
	}
	return s
}

func (w *writer) font(s style) *Font {
	if fw := s["font-weight"]; fw == "bold" || fw == "bolder" || number(fw) >= 600 {
		return w.fonts.Bold
	}
	return w.fonts.Regular
}

// paint sets the fill and stroke of a shape and returns the painting
// operator, or "" when the shape paints nothing.
func paint(b *bytes.Buffer, s style, defaultFill bool) string {
	fill := s["fill"]
	if fill == "" && defaultFill {
		fill = "#000"
	}
	fr, fg, fb, hasFill := color(fill)
	sr, sg, sb, hasStroke := color(s["stroke"])
	sw := 1.0
	if v, ok := s["stroke-width"]; ok {
		sw = number(v)
	}
	if sw <= 0 {
		hasStroke = false
	}
	if hasFill {
		fmt.Fprintf(b, "%s %s %s rg\n", f2(fr), f2(fg), f2(fb))
	}
	if hasStroke {
		fmt.Fprintf(b, "%s %s %s RG %s w\n", f2(sr), f2(sg), f2(sb), f2(sw))
	}
	switch {
	case hasFill && hasStroke:
		return "B"
	case hasFill:
		return "f"
	case hasStroke:
		return "S"
	}
	return ""
}

func (w *writer) draw(p *page, n *node, inherited style, dx, dy float64) error {
	switch n.name {
	case "g":
		if alt := n.attr["aria-label"]; n.attr["role"] == "img" && alt != "" {
			return w.tagged(p, mark{"Figure", alt}, func() error { return w.drawNode(p, n, inherited, dx, dy) })
		}
	case "text":
		if slices.ContainsFunc(n.children, func(c *node) bool { return strings.TrimSpace(c.text) != "" }) {
			return w.tagged(p, mark{tag: textTag(n)}, func() error { return w.drawNode(p, n, inherited, dx, dy) })
		}
	case "rect", "line", "circle", "path":
		if !w.inFigure {
			p.content.WriteString("/Artifact BMC\n")
			err := w.drawNode(p, n, inherited, dx, dy)
			p.content.WriteString("EMC\n")
			return err
		}
	}
	return w.drawNode(p, n, inherited, dx, dy)
}

func (w *writer) drawNode(p *page, n *node, inherited style, dx, dy float64) error {
	s := computed(n, inherited, w.rules)
	if s["display"] == "none" || s["visibility"] == "hidden" {
		return nil
	}
	b := &p.content
	a := func(k string) float64 { return number(n.attr[k]) }
	switch n.name {
	case "g":
		if t := n.attr["transform"]; t != "" {
			m := translate.FindStringSubmatch(t)
			if m == nil {
				return fmt.Errorf("pdfa: transform %q is not supported", t)
			}
			dx += number(m[1])
			dy += number(m[2])
		}
		for _, c := range n.children {
			if err := w.draw(p, c, s, dx, dy); err != nil {
				return err
			}
		}
	case "rect":
		if strings.Contains(" "+n.attr["class"]+" ", " sheet ") {
			return nil // the paper itself
		}
		b.WriteString("q\n")
		if op := paint(b, s, true); op != "" {
			fmt.Fprintf(b, "%s %s %s %s re %s\n", f2(dx+a("x")), f2(dy+a("y")), f2(a("width")), f2(a("height")), op)
		}
		b.WriteString("Q\n")
	case "line":
		b.WriteString("q\n")
		if op := paint(b, style{"stroke": s["stroke"], "stroke-width": s["stroke-width"]}, false); op != "" {
			fmt.Fprintf(b, "%s %s m %s %s l S\n", f2(dx+a("x1")), f2(dy+a("y1")), f2(dx+a("x2")), f2(dy+a("y2")))
		}
		b.WriteString("Q\n")
	case "circle":
		cx, cy, r := dx+a("cx"), dy+a("cy"), a("r")
		k := 0.5523 * r
		b.WriteString("q\n")
		if op := paint(b, s, true); op != "" {
			fmt.Fprintf(b, "%s %s m %s %s %s %s %s %s c %s %s %s %s %s %s c %s %s %s %s %s %s c %s %s %s %s %s %s c %s\n",
				f2(cx+r), f2(cy),
				f2(cx+r), f2(cy+k), f2(cx+k), f2(cy+r), f2(cx), f2(cy+r),
				f2(cx-k), f2(cy+r), f2(cx-r), f2(cy+k), f2(cx-r), f2(cy),
				f2(cx-r), f2(cy-k), f2(cx-k), f2(cy-r), f2(cx), f2(cy-r),
				f2(cx+k), f2(cy-r), f2(cx+r), f2(cy-k), f2(cx+r), f2(cy), op)
		}
		b.WriteString("Q\n")
	case "path":
		ops, err := pathOps(n.attr["d"], dx, dy)
		if err != nil {
			return err
		}
		b.WriteString("q\n")
		if op := paint(b, s, true); op != "" {
			b.WriteString(ops)
			b.WriteString(op + "\n")
		}
		b.WriteString("Q\n")
	case "text":
		return w.text(p, n, s, dx, dy)
	case "title":
		if w.title == "" {
			w.title = strings.TrimSpace(n.text)
		}
	case "style", "desc", "metadata", "defs":
	default: // an archival copy never leaves out part of the document unsaid
		return fmt.Errorf("pdfa: element %q is not supported", n.name)
	}
	return nil
}

var pathToken = regexp.MustCompile(`[A-Za-z]|-?(?:\d+\.?\d*|\.\d+)`)

// pathOps reads the path commands the renderer uses: move, line,
// horizontal, vertical, and close, absolute and relative.
func pathOps(d string, dx, dy float64) (string, error) {
	toks := pathToken.FindAllString(d, -1)
	var b strings.Builder
	var cmd byte
	var x, y, sx, sy float64
	for i := 0; i < len(toks); {
		t := toks[i]
		if c := t[0]; c >= 'A' && c <= 'z' && (c <= 'Z' || c >= 'a') {
			cmd = c
			i++
			if cmd == 'Z' || cmd == 'z' {
				b.WriteString("h\n")
				x, y = sx, sy
			} else if i >= len(toks) || toks[i][0] >= 'A' {
				return "", fmt.Errorf("pdfa: path %q is cut short", d)
			}
			continue
		}
		first := number(toks[i])
		i++
		switch cmd {
		case 'M', 'm', 'L', 'l':
			if i >= len(toks) || toks[i][0] >= 'A' {
				return "", fmt.Errorf("pdfa: path %q is cut short", d)
			}
			nx, ny := first, number(toks[i])
			i++
			if cmd == 'm' || cmd == 'l' {
				nx, ny = x+nx, y+ny
			}
			x, y = nx, ny
			op := "l"
			if cmd == 'M' || cmd == 'm' {
				op = "m"
				sx, sy = x, y
				// Further pairs after a move are lines.
				if cmd == 'M' {
					cmd = 'L'
				} else {
					cmd = 'l'
				}
			}
			fmt.Fprintf(&b, "%s %s %s\n", f2(dx+x), f2(dy+y), op)
		case 'H', 'h':
			if cmd == 'h' {
				first += x
			}
			x = first
			fmt.Fprintf(&b, "%s %s l\n", f2(dx+x), f2(dy+y))
		case 'V', 'v':
			if cmd == 'v' {
				first += y
			}
			y = first
			fmt.Fprintf(&b, "%s %s l\n", f2(dx+x), f2(dy+y))
		default:
			return "", fmt.Errorf("pdfa: path command %q is not supported", t)
		}
	}
	return b.String(), nil
}

// text draws a text element: its first run at x, y, then each tspan at
// its own x (or after the previous run) and y plus dy.
func (w *writer) text(p *page, n *node, s style, dx, dy float64) error {
	x, y := number(n.attr["x"]), number(n.attr["y"])
	runs := n.children
	b := &p.content
	for i, r := range runs {
		rs := s
		content := r.text
		if r.name == "tspan" {
			rs = computed(r, s, w.rules)
			if v, ok := r.attr["x"]; ok {
				x = number(v)
			}
			if v, ok := r.attr["y"]; ok {
				y = number(v)
			}
			y += number(r.attr["dy"])
		} else if r.name == "title" || r.name == "desc" {
			continue
		} else if r.name != "#run" {
			return fmt.Errorf("pdfa: element %q inside text is not supported", r.name)
		}
		content = strings.Join(strings.Fields(content), " ")
		if content == "" {
			continue
		}
		size := number(rs["font-size"])
		if size <= 0 {
			size = 16
		}
		ft := w.font(rs)
		width := ft.Width(content, size)
		tx := x
		switch rs["text-anchor"] {
		case "middle":
			tx -= width / 2
		case "end":
			tx -= width
		}
		fill := rs["fill"]
		if fill == "" {
			fill = "#000"
		}
		cr, cg, cb, ok := color(fill)
		if !ok {
			x = tx + width
			continue
		}
		if w.used[ft] == nil {
			w.used[ft] = map[uint16]bool{}
		}
		// Keep the space that ends a line, so the words on either side of the
		// break stay apart when the text is read aloud or copied.
		if i < len(runs)-1 && strings.TrimRight(r.text, " \n\t") != r.text {
			content += " "
		}
		var hexText strings.Builder
		for _, ch := range content {
			g := ft.glyph(ch)
			w.used[ft][g] = true
			fmt.Fprintf(&hexText, "%04X", g)
		}
		name := "F1"
		if ft == w.fonts.Bold {
			name = "F2"
		}
		// The page is drawn y-down (see page()), so each text run flips back.
		fmt.Fprintf(b, "BT %s %s %s rg /%s %s Tf 1 0 0 -1 %s %s Tm <%s> Tj ET\n",
			f2(cr), f2(cg), f2(cb), name, f2(size), f2(dx+tx), f2(dy+y), hexText.String())
		x = tx + width
	}
	return nil
}

// ---------------------------------------------------------------- the file

// FromSVG converts a document's SVG to PDF/A-2b. Each top-level group is a
// page as large as the first rectangle in it (the sheet); an SVG with no
// groups is one page as large as its viewBox.
func FromSVG(svg []byte, fonts *Fonts, meta Meta) ([]byte, error) {
	if fonts == nil || fonts.Regular == nil || fonts.Bold == nil {
		return nil, errors.New("pdfa: no fonts")
	}
	root, err := parseSVG(svg)
	if err != nil {
		return nil, err
	}
	w := &writer{fonts: fonts, rules: map[string]style{}, used: map[*Font]map[uint16]bool{}}
	for _, c := range root.children {
		if c.name == "style" {
			for k, v := range parseCSS(c.text) {
				w.rules[k] = v
			}
		}
		if c.name == "title" {
			w.title = strings.TrimSpace(c.text)
		}
	}
	vb := strings.Fields(strings.ReplaceAll(root.attr["viewBox"], ",", " "))
	var vw, vh float64
	if len(vb) == 4 {
		vw, vh = number(vb[2]), number(vb[3])
	} else {
		vw, vh = number(root.attr["width"]), number(root.attr["height"])
	}
	if vw <= 0 || vh <= 0 {
		return nil, errors.New("pdfa: the SVG has no size")
	}
	base := computed(root, style{}, w.rules)
	var groups []*node
	for _, c := range root.children {
		if c.name == "g" {
			groups = append(groups, c)
		}
	}
	newPage := func(pw, ph float64) *page {
		p := &page{w: pw, h: ph}
		// SVG is y-down from the top left; flip once for the page.
		fmt.Fprintf(&p.content, "1 0 0 -1 0 %s cm\n", f2(ph))
		w.pages = append(w.pages, p)
		return p
	}
	if len(groups) == 0 {
		p := newPage(vw, vh)
		for _, c := range root.children {
			if err := w.draw(p, c, base, 0, 0); err != nil {
				return nil, err
			}
		}
	}
	for _, g := range groups {
		pw, ph := vw, vh
		for _, c := range g.children {
			if c.name == "rect" {
				pw, ph = number(c.attr["width"]), number(c.attr["height"])
				break
			}
		}
		if t := g.attr["transform"]; t != "" && !translate.MatchString(t) {
			return nil, fmt.Errorf("pdfa: transform %q is not supported", t)
		}
		p := newPage(pw, ph)
		// The page's own offset is dropped: each group starts at the top of its page.
		inner := &node{name: "g", attr: map[string]string{}, children: g.children}
		for k, v := range g.attr {
			if k != "transform" {
				inner.attr[k] = v
			}
		}
		if err := w.draw(p, inner, base, 0, 0); err != nil {
			return nil, err
		}
	}
	if meta.Title == "" {
		meta.Title = w.title
	}
	return w.file(meta)
}

type pdf struct {
	buf     bytes.Buffer
	offsets []int
}

func (d *pdf) reserve() int {
	d.offsets = append(d.offsets, 0)
	return len(d.offsets)
}

func (d *pdf) object(id int, body string) {
	d.offsets[id-1] = d.buf.Len()
	fmt.Fprintf(&d.buf, "%d 0 obj\n%s\nendobj\n", id, body)
}

func (d *pdf) stream(id int, dict string, data []byte, compress bool) {
	if compress {
		var z bytes.Buffer
		zw, _ := zlib.NewWriterLevel(&z, zlib.DefaultCompression)
		_, _ = zw.Write(data)
		_ = zw.Close()
		data = z.Bytes()
		dict += " /Filter /FlateDecode"
	}
	d.offsets[id-1] = d.buf.Len()
	fmt.Fprintf(&d.buf, "%d 0 obj\n<< %s /Length %d >>\nstream\n", id, dict, len(data))
	d.buf.Write(data)
	d.buf.WriteString("\nendstream\nendobj\n")
}

// pdfString writes a text string as UTF-16BE hex, which any text survives.
func pdfString(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for _, u := range utf16.Encode([]rune(s)) {
		fmt.Fprintf(&b, "%04X", u)
	}
	b.WriteString(">")
	return b.String()
}

func xmlEsc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (w *writer) file(meta Meta) ([]byte, error) {
	if meta.Created.IsZero() {
		return nil, errors.New("pdfa: the document needs its creation time")
	}
	if meta.Language == "" {
		meta.Language = "en-US"
	}
	d := &pdf{}
	d.buf.WriteString("%PDF-1.7\n%\xE2\xE3\xCF\xD3\n")
	catalog, pagesID, metaID, intentID, iccID := d.reserve(), d.reserve(), d.reserve(), d.reserve(), d.reserve()
	fontIDs := map[*Font]int{}
	for _, ft := range []*Font{w.fonts.Regular, w.fonts.Bold} {
		fontIDs[ft] = d.reserve()
	}
	var kids []string
	pageIDs := make([]int, len(w.pages))
	contentIDs := make([]int, len(w.pages))
	for i := range w.pages {
		pageIDs[i], contentIDs[i] = d.reserve(), d.reserve()
		kids = append(kids, fmt.Sprintf("%d 0 R", pageIDs[i]))
	}
	tree := w.structure(d, pageIDs)
	d.object(catalog, fmt.Sprintf("<< /Type /Catalog /MarkInfo << /Marked true >> /StructTreeRoot %d 0 R /Pages %d 0 R /Metadata %d 0 R /OutputIntents [%d 0 R] /Lang %s /ViewerPreferences << /DisplayDocTitle true >> >>",
		tree, pagesID, metaID, intentID, pdfString(meta.Language)))
	d.object(pagesID, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(w.pages)))
	d.stream(metaID, "/Type /Metadata /Subtype /XML", []byte(xmp(meta)), false)
	d.object(intentID, fmt.Sprintf("<< /Type /OutputIntent /S /GTS_PDFA1 /OutputConditionIdentifier (sRGB IEC61966-2.1) /Info (sRGB IEC61966-2.1) /RegistryName (http://www.color.org) /DestOutputProfile %d 0 R >>", iccID))
	d.stream(iccID, "/N 3", sRGB(), true)
	fontRes := []string{}
	for i, ft := range []*Font{w.fonts.Regular, w.fonts.Bold} {
		fontRes = append(fontRes, fmt.Sprintf("/F%d %d 0 R", i+1, fontIDs[ft]))
		if err := w.embed(d, ft, fontIDs[ft]); err != nil {
			return nil, err
		}
	}
	for i, p := range w.pages {
		d.object(pageIDs[i], fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources << /Font << %s >> >> /Contents %d 0 R /StructParents %d /Tabs /S >>",
			pagesID, f2(p.w), f2(p.h), strings.Join(fontRes, " "), contentIDs[i], i))
		d.stream(contentIDs[i], "", p.content.Bytes(), true)
	}
	xref := d.buf.Len()
	fmt.Fprintf(&d.buf, "xref\n0 %d\n0000000000 65535 f \n", len(d.offsets)+1)
	for _, o := range d.offsets {
		fmt.Fprintf(&d.buf, "%010d 00000 n \n", o)
	}
	sum := sha256.Sum256(d.buf.Bytes())
	id := hex.EncodeToString(sum[:16])
	fmt.Fprintf(&d.buf, "trailer\n<< /Size %d /Root %d 0 R /ID [<%s> <%s>] >>\nstartxref\n%d\n%%%%EOF\n", len(d.offsets)+1, catalog, id, id, xref)
	return d.buf.Bytes(), nil
}

// structure writes the structure tree, one element for each mark in reading
// order, and returns the tree root's object number. The parent tree leads
// from a page's marked content back to its elements.
func (w *writer) structure(d *pdf, pageIDs []int) int {
	root, doc, parents := d.reserve(), d.reserve(), d.reserve()
	var all, nums []string
	for i, p := range w.pages {
		var refs []string
		for id, m := range p.marks {
			alt := ""
			if m.alt != "" {
				alt = " /Alt " + pdfString(m.alt)
			}
			e := d.reserve()
			d.object(e, fmt.Sprintf("<< /Type /StructElem /S /%s /P %d 0 R /Pg %d 0 R /K %d%s >>", m.tag, doc, pageIDs[i], id, alt))
			refs = append(refs, fmt.Sprintf("%d 0 R", e))
		}
		all = append(all, refs...)
		nums = append(nums, fmt.Sprintf("%d [%s]", i, strings.Join(refs, " ")))
	}
	d.object(root, fmt.Sprintf("<< /Type /StructTreeRoot /K %d 0 R /ParentTree %d 0 R /ParentTreeNextKey %d >>", doc, parents, len(w.pages)))
	d.object(doc, fmt.Sprintf("<< /Type /StructElem /S /Document /P %d 0 R /K [%s] >>", root, strings.Join(all, " ")))
	d.object(parents, fmt.Sprintf("<< /Nums [%s] >>", strings.Join(nums, " ")))
	return root
}

// embed writes a font as a Type 0 font over a CIDFontType2 with Identity
// encoding, its subsetted program, widths, and a ToUnicode map so text can
// be searched and copied.
func (w *writer) embed(d *pdf, ft *Font, id int) error {
	used := w.used[ft]
	if used == nil {
		used = map[uint16]bool{}
	}
	used[0] = true
	program, err := ft.Subset(used)
	if err != nil {
		return err
	}
	glyphs := make([]int, 0, len(used))
	for g := range used {
		glyphs = append(glyphs, int(g))
	}
	sort.Ints(glyphs)
	// The subset tag: six capitals derived from the glyphs used.
	h := sha256.New()
	for _, g := range glyphs {
		fmt.Fprintf(h, "%d,", g)
	}
	sum := h.Sum(nil)
	tag := make([]byte, 6)
	for i := range tag {
		tag[i] = 'A' + sum[i]%26
	}
	base := string(tag) + "+" + ft.Name
	cid, desc, file, toUni := d.reserve(), d.reserve(), d.reserve(), d.reserve()
	var widths strings.Builder
	for _, g := range glyphs {
		fmt.Fprintf(&widths, "%d [%d] ", g, ft.advance(uint16(g)))
	}
	d.object(id, fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>", base, cid, toUni))
	d.object(cid, fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW 1000 /W [%s] /CIDToGIDMap /Identity >>",
		base, desc, strings.TrimSpace(widths.String())))
	d.object(desc, fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 32 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight %d /StemV 80 /FontFile2 %d 0 R >>",
		base, ft.bbox[0], ft.bbox[1], ft.bbox[2], ft.bbox[3], ft.ascent, ft.descent, ft.capHeight, file))
	d.stream(file, fmt.Sprintf("/Length1 %d", len(program)), program, true)
	d.stream(toUni, "", []byte(toUnicode(ft, used)), true)
	return nil
}

// toUnicode maps each glyph used back to its character.
func toUnicode(ft *Font, used map[uint16]bool) string {
	back := map[uint16]rune{}
	for r := rune(32); r < 0x2FFF; r++ {
		g := ft.glyph(r)
		if g != 0 && used[g] {
			if _, ok := back[g]; !ok {
				back[g] = r
			}
		}
	}
	gs := make([]int, 0, len(back))
	for g := range back {
		gs = append(gs, int(g))
	}
	sort.Ints(gs)
	var b strings.Builder
	b.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for i := 0; i < len(gs); i += 100 {
		end := min(i+100, len(gs))
		fmt.Fprintf(&b, "%d beginbfchar\n", end-i)
		for _, g := range gs[i:end] {
			var u strings.Builder
			for _, c := range utf16.Encode([]rune{back[uint16(g)]}) {
				fmt.Fprintf(&u, "%04X", c)
			}
			fmt.Fprintf(&b, "<%04X> <%s>\n", g, u.String())
		}
		b.WriteString("endbfchar\n")
	}
	b.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return b.String()
}

// xmp is the document's XMP metadata, naming PDF/A-2b.
func xmp(m Meta) string {
	at := m.Created.UTC().Format("2006-01-02T15:04:05Z")
	var b strings.Builder
	b.WriteString("<?xpacket begin=\"\xEF\xBB\xBF\" id=\"W5M0MpCehiHzreSzNTczkc9d\"?>\n")
	b.WriteString(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` + "\n")
	b.WriteString(`<rdf:Description rdf:about="" xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/"><pdfaid:part>2</pdfaid:part><pdfaid:conformance>B</pdfaid:conformance></rdf:Description>` + "\n")
	fmt.Fprintf(&b, `<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:format>application/pdf</dc:format><dc:title><rdf:Alt><rdf:li xml:lang="x-default">%s</rdf:li></rdf:Alt></dc:title>`, xmlEsc(m.Title))
	if m.Author != "" {
		fmt.Fprintf(&b, `<dc:creator><rdf:Seq><rdf:li>%s</rdf:li></rdf:Seq></dc:creator>`, xmlEsc(m.Author))
	}
	if m.Subject != "" {
		fmt.Fprintf(&b, `<dc:description><rdf:Alt><rdf:li xml:lang="x-default">%s</rdf:li></rdf:Alt></dc:description>`, xmlEsc(m.Subject))
	}
	b.WriteString("</rdf:Description>\n")
	fmt.Fprintf(&b, `<rdf:Description rdf:about="" xmlns:xmp="http://ns.adobe.com/xap/1.0/"><xmp:CreateDate>%s</xmp:CreateDate><xmp:ModifyDate>%s</xmp:ModifyDate><xmp:MetadataDate>%s</xmp:MetadataDate><xmp:CreatorTool>OPEN x CMS</xmp:CreatorTool></rdf:Description>`+"\n", at, at, at)
	b.WriteString(`<rdf:Description rdf:about="" xmlns:pdf="http://ns.adobe.com/pdf/1.3/"><pdf:Producer>OPEN x CMS internal/pdfa</pdf:Producer></rdf:Description>` + "\n")
	b.WriteString("</rdf:RDF></x:xmpmeta>\n")
	b.WriteString(strings.Repeat(strings.Repeat(" ", 99)+"\n", 20))
	b.WriteString(`<?xpacket end="w"?>`)
	return b.String()
}

// MediaType is the archival rendition's media type.
const MediaType = "application/pdf"
