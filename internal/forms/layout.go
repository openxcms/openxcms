package forms

import (
	"strconv"
	"strings"
)

// Page geometry, in points (1/72 inch) on a US Letter page.
const (
	PageW    = 612.0
	PageH    = 792.0
	margin   = 54.0
	contentW = PageW - 2*margin
	topY     = 58.0  // first content line on pages after the first
	bottomY  = 736.0 // content must end above the footer
	colGap   = 14.0
	rowGap   = 8.0

	sizeBody  = 9.5
	sizeLabel = 8.0
	sizeValue = 10.0
	sizeHead  = 10.5
	sizeTitle = 13.0
	sizeSmall = 7.5
	lineBody  = 12.5
	lineValue = 13.0
	lineArea  = 14.0
	inputH    = 17.0
	optionH   = 16.0
)

// Messages are the fixed texts printed on every form. Localize replaces them.
var Messages = map[string]string{
	"page":          "Page {n} of {m}",
	"transaction":   "Transaction ID: {id}",
	"courtUse":      "For court use",
	"continued":     "(continued)",
	"versus":        "v.",
	"fieldHelp":     "About this field: {field}",
	"caseHelpFiler": "Use the case number the court assigned so this form can be linked to the existing case.",
	"caseHelpCourt": "The court uses this number to identify the case and link this form to the court record.",
	"caseNo":        "Case number",
	"edition":       "Form {code}, edition {edition}, revised {revised}",
	"required":      "required",
	"requiredNote":  "An asterisk (*) marks an answer the court requires.",
	"optionOn":      "{option}: selected",
	"optionOff":     "{option}: not selected",
	"signed":        "Signed electronically by {name} on {date} at {time}.",
}

type opKind int

const (
	opText     opKind = iota // a line of text
	opLine                   // a rule
	opRect                   // a box
	opLabel                  // a field label (has an id the control points to)
	opInput                  // a text-like control, or its value in a filed document
	opArea                   // a textarea, or one page's part of its value
	opOption                 // one option of a choice, checks, or check field
	opCourt                  // a court-use box
	opGroup                  // start of a choice or checks group
	opHelp                   // interactive field help in the fillable form
	opGroupEnd               // end of a group
)

type op struct {
	kind       opKind
	x, y, w, h float64
	text       string
	size       float64
	bold       bool
	anchor     string
	class      string
	field      *Field
	option     *Option
	lines      []string // text or a filed value, already wrapped
	lh         float64  // line height of a wrapped text
	level      int      // heading level; 0 for text that is not a heading
	part       int      // which part of a split textarea (0 = first)
}

type page struct{ ops []op }

// layout places a form on pages. With values it lays out a filed document:
// values are drawn in place, and long text grows its field and continues on
// following pages. Without values it lays out the blank, fillable form.
type layout struct {
	f      *Form
	values map[string]Value
	msgs   map[string]string
	pages  []*page
	y      float64
	sig    *Signature // a signed document's signature block
}

func newLayout(f *Form, values map[string]Value, msgs map[string]string) *layout {
	return newSignedLayout(f, values, msgs, nil)
}

func newSignedLayout(f *Form, values map[string]Value, msgs map[string]string, sig *Signature) *layout {
	if msgs == nil {
		msgs = Messages
	}
	l := &layout{f: f, values: values, msgs: msgs, sig: sig}
	l.run()
	return l
}

// signature draws the signature block after the last section, kept whole
// on one page.
func (l *layout) signature() {
	s := l.sig
	msg := l.msgs["signed"]
	if msg == "" {
		msg = Messages["signed"]
	}
	lines := wrap(fill(msg, map[string]string{"name": s.Name, "date": s.Date, "time": s.Time}), sizeSmall, false, contentW-20)
	h := 30 + float64(len(lines))*12
	l.y += 10
	if label := StampLabels[s.Stamp]; label != "" {
		// The ruling, boxed above the signature and on the same page.
		if t := l.msgs["stamp_"+s.Stamp]; t != "" {
			label = t
		}
		l.need(h + 40)
		w := 40 + float64(len([]rune(label)))*12
		l.add(op{kind: opRect, x: margin, y: l.y, w: w, h: 30, class: "frame"})
		l.text(margin+w/2, l.y+21, strings.ToUpper(label), 16, true, "middle", "value")
		l.y += 40
	}
	l.need(h)
	l.add(op{kind: opRect, x: margin, y: l.y, w: contentW, h: h, class: "frame"})
	l.text(margin+10, l.y+20, "/s/ "+s.Name, sizeValue+2, true, "start", "value")
	for i, line := range lines {
		l.text(margin+10, l.y+36+float64(i)*12, line, sizeSmall, false, "start", "meta")
	}
	l.y += h
}

func (l *layout) filled() bool { return l.values != nil }

func (l *layout) add(o op) { p := l.pages[len(l.pages)-1]; p.ops = append(p.ops, o) }

func (l *layout) newPage() {
	l.pages = append(l.pages, &page{})
	l.y = topY
}

// need starts a new page unless h more points fit on this one.
func (l *layout) need(h float64) {
	if l.y+h > bottomY && l.y > topY {
		l.newPage()
	}
}

func (l *layout) text(x, y float64, s string, size float64, bold bool, anchor, class string) {
	l.add(op{kind: opText, x: x, y: y, text: s, size: size, bold: bold, anchor: anchor, class: class})
}

// paragraph draws s wrapped at width w and moves l.y past it. The lines on
// one page are one text element, so a screen reader reads them as one.
func (l *layout) paragraph(x, w float64, s string, size, lh float64, class string) {
	for lines := wrap(s, size, false, w); len(lines) > 0; {
		l.need(lh)
		n := min(len(lines), max(1, int((bottomY-l.y)/lh)))
		l.add(op{kind: opText, x: x, y: l.y + size, lines: lines[:n], lh: lh, size: size, anchor: "start", class: class})
		l.y += float64(n) * lh
		lines = lines[n:]
	}
}

func (l *layout) run() {
	f := l.f
	l.newPage()
	l.y = 40
	l.text(PageW/2, l.y+12, f.Court, 12, true, "middle", "court-name")
	l.y += 26
	l.caption()
	l.y += 14
	title := wrap(f.Title, sizeTitle, true, contentW-40)
	l.add(op{kind: opText, x: PageW / 2, y: l.y + sizeTitle, lines: title, lh: sizeTitle + 4, size: sizeTitle, bold: true, anchor: "middle", class: "title", level: 1})
	l.y += float64(len(title)) * (sizeTitle + 4)
	l.y += 6
	if f.Intro != "" {
		l.paragraph(margin, contentW, f.Intro, sizeBody, lineBody, "body")
		l.y += 6
	}
	for i, s := range f.Sections {
		l.section(i+1, s)
	}
	if l.sig != nil && l.filled() {
		l.signature()
	}
	n := len(l.pages)
	for i, p := range l.pages {
		ed := fill(l.msgs["edition"], map[string]string{"code": f.Code, "edition": strconv.Itoa(f.Edition), "revised": f.Revised})
		p.ops = append(p.ops,
			op{kind: opText, x: margin, y: 30, text: ed, size: sizeSmall, anchor: "start", class: "meta"},
			op{kind: opLine, x: margin, y: bottomY + 10, w: contentW, class: "rule"},
			op{kind: opText, x: margin, y: bottomY + 24, lines: l.noticeLines(), lh: smallLine, size: sizeSmall, anchor: "start", class: "meta"},
			op{kind: opText, x: PageW - margin, y: bottomY + 24, text: fill(l.msgs["page"], map[string]string{"n": strconv.Itoa(i + 1), "m": strconv.Itoa(n)}), size: sizeSmall, anchor: "end", class: "meta"},
		)
	}
}

// smallLine is the line height of wrapped small print.
const smallLine = 9.0

// noticeLines are the footer notice, clear of the page number at its right.
func (l *layout) noticeLines() []string { return wrap(l.f.Notice, sizeSmall, false, contentW-90) }

// caption draws the boxed caption: parties on the left, case number on the right.
func (l *layout) caption() {
	c := l.f.Caption
	top := l.y
	leftW := contentW * 0.62
	lx, rx := margin+10, margin+leftW+10
	lw, rw := leftW-20, contentW-leftW-20
	y := top + 8
	switch c.Style {
	case "matter":
		matter := wrap(c.Matter, sizeBody, false, lw)
		l.add(op{kind: opText, x: lx, y: y + sizeBody, lines: matter, lh: lineBody, size: sizeBody, anchor: "start", class: "body"})
		y += float64(len(matter)) * lineBody
		y += 4
		y += l.fieldAt(lx, y, lw, &c.Parties[0])
	case "versus":
		y += l.fieldAt(lx, y, lw, &c.Parties[0])
		l.text(lx, y+sizeBody+2, l.msgs["versus"], sizeBody, true, "start", "body")
		y += lineBody + 6
		y += l.fieldAt(lx, y, lw, &c.Parties[1])
	}
	ry := top + 8 + l.fieldAt(rx, top+8, rw, l.caseNumber())
	bottom := max(y, ry) + 4
	l.add(op{kind: opRect, x: margin, y: top, w: contentW, h: bottom - top, class: "frame"})
	l.add(op{kind: opLine, x: margin + leftW, y: top, h: bottom - top, class: "rule"})
	l.y = bottom
}

// caseNumber is the caption's case number field, in the form's language.
func (l *layout) caseNumber() *Field {
	cn := l.f.caseNumberField()
	cn.Label = l.msgs["caseNo"]
	cn.Help = l.msgs["caseHelpFiler"]
	if cn.CourtUse {
		cn.Help = l.msgs["caseHelpCourt"]
	}
	return cn
}

func (l *layout) section(n int, s Section) {
	head := strconv.Itoa(n) + ". " + s.Heading
	first := 40.0
	if len(s.Fields) > 0 {
		first = l.fieldHeight(&s.Fields[0], contentW)
	}
	l.need(sizeHead + 8 + min(first, 120))
	l.add(op{kind: opText, x: margin, y: l.y + sizeHead, text: head, size: sizeHead, bold: true, anchor: "start", class: "heading", level: 2})
	l.y += sizeHead + 7
	for _, t := range s.Text {
		l.paragraph(margin, contentW, t, sizeBody, lineBody, "body")
		l.y += 4
	}
	// Fields flow into rows of full, half, or third width.
	var row []*Field
	used := 0.0
	flush := func() {
		if len(row) == 0 {
			return
		}
		h := 0.0
		widths := make([]float64, len(row))
		for i, fd := range row {
			// Full-width rows of half or third fields, with gaps between them.
			widths[i] = contentW*fraction(fd) - colGap*(1-fraction(fd))
			h = max(h, l.fieldHeight(fd, widths[i]))
		}
		if row[0].Type == "textarea" && l.filled() {
			// A filed textarea may run onto later pages; it paginates itself.
			l.need(min(h, 60))
			l.y += l.fieldAt(margin, l.y, contentW, row[0]) + rowGap
			row, used = nil, 0
			return
		}
		l.need(h)
		x := margin
		for i, fd := range row {
			l.fieldAt(x, l.y, widths[i], fd)
			x += widths[i] + colGap
		}
		l.y += h + rowGap
		row, used = nil, 0
	}
	for i := range s.Fields {
		fd := &s.Fields[i]
		fr := fraction(fd)
		if used+fr > 1.0001 {
			flush()
		}
		row = append(row, fd)
		used += fr
	}
	flush()
	l.y += 4
}

func fraction(fd *Field) float64 {
	switch fd.Width {
	case "half":
		return 0.5
	case "third":
		return 1.0 / 3
	}
	return 1
}

// courtBox reports whether a court-use field is drawn as an empty shaded box:
// always on a fillable form, and on an issued document until the court has
// completed it.
func (l *layout) courtBox(fd *Field) bool {
	return fd.CourtUse && (!l.filled() || l.values[fd.ID].empty())
}

// labelLine is the line height of a wrapped label.
const labelLine = 9.5

const fieldHelpSize = 18.0

// labelWidth reserves room at the right of an interactive field's label.
func (l *layout) labelWidth(fd *Field, w float64) float64 {
	if !l.filled() && fd.Help != "" {
		return w - fieldHelpSize - 2
	}
	return w
}

// labelExtra is the space a field needs beyond its one-line label.
func (l *layout) labelExtra(fd *Field, w float64) float64 {
	labelW := l.labelWidth(fd, w)
	wrapSpace := float64(len(wrap(fd.Label, sizeLabel, false, labelW))-1) * labelLine
	if labelW < w {
		// The input starts 11 points below the last label line. Keep it clear
		// of the help button even when the label fits on one line.
		return max(wrapSpace, fieldHelpSize-10)
	}
	return wrapSpace
}

// fieldHeight is the height a field takes at width w.
func (l *layout) fieldHeight(fd *Field, w float64) float64 {
	if !l.courtBox(fd) && fd.Type != "check" {
		return l.labelExtra(fd, w) + l.bodyHeight(fd, w)
	}
	return l.bodyHeight(fd, w)
}

// bodyHeight is a field's height with a one-line label.
func (l *layout) bodyHeight(fd *Field, w float64) float64 {
	hint := 0.0
	if fd.Hint != "" && !l.courtBox(fd) {
		hint = hintHeight(fd, w)
	}
	switch {
	case l.courtBox(fd):
		return courtHeight(l.courtLines(fd, w)) + 4
	case fd.Type == "textarea":
		lines := l.areaLines(fd, w)
		return 11 + float64(len(lines))*lineArea + 6 + hint
	case fd.Type == "choice" || fd.Type == "checks":
		_, h := l.options(fd, 0, 0, w, false)
		return 12 + h + hint
	case fd.Type == "check":
		return optionH + 2 + hint
	}
	lines := 1
	if l.filled() {
		lines = max(1, len(wrap(displayValue(fd, l.values[fd.ID]), sizeValue, false, w-4)))
	}
	return 11 + inputH + float64(lines-1)*lineValue + hint
}

// areaLines are a textarea's lines: blank lines on a fillable form, or the
// wrapped value (at least the field's height) on a filed document.
func (l *layout) areaLines(fd *Field, w float64) []string {
	n := fd.Lines
	if n == 0 {
		n = 3
	}
	var lines []string
	if l.filled() {
		for _, para := range strings.Split(strings.ReplaceAll(l.values[fd.ID].Text, "\r\n", "\n"), "\n") {
			lines = append(lines, wrap(para, sizeValue, false, w-10)...)
		}
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines
}

// fieldAt draws a field with its top-left corner at (x, y) and returns its
// height. A filed textarea that runs past the page continues on the next
// one; it then advances l.y itself and returns 0.
func (l *layout) fieldAt(x, y, w float64, fd *Field) float64 {
	labelW := l.labelWidth(fd, w)
	if labelW < w {
		defer l.add(op{kind: opHelp, x: x + w - fieldHelpSize, y: y, field: fd})
	}
	if l.courtBox(fd) {
		lines := l.courtLines(fd, w)
		h := courtHeight(lines)
		l.add(op{kind: opCourt, x: x, y: y, w: w, h: h, field: fd, lines: lines, lh: smallLine})
		return h + 4
	}
	if fd.Type == "check" {
		l.add(op{kind: opOption, x: x, y: y + 2, w: labelW, h: optionH, field: fd, text: fd.Label})
		return optionH + 2 + l.hint(x, y+optionH+2, w, fd)
	}
	label := func(y float64, suffix string) float64 {
		lines := wrap(fd.Label+suffix, sizeLabel, false, labelW)
		l.add(op{kind: opLabel, x: x, y: y + sizeLabel, w: w, field: fd, lines: lines, size: sizeLabel})
		return float64(len(lines)-1) * labelLine
	}
	if fd.Type == "textarea" && l.filled() {
		lines := l.areaLines(fd, w)
		for part := 0; len(lines) > 0; {
			suffix := ""
			if part > 0 {
				suffix = " " + l.msgs["continued"]
			}
			top := l.y
			extra := label(top, suffix)
			fit := int((bottomY - (top + extra + 11) - 6) / lineArea)
			if fit < 1 {
				// Not even one line fits: drop the label and start on a new page.
				p := l.pages[len(l.pages)-1]
				p.ops = p.ops[:len(p.ops)-1]
				l.newPage()
				continue
			}
			n := min(fit, len(lines))
			bh := float64(n)*lineArea + 6
			l.add(op{kind: opArea, x: x, y: top + extra + 11, w: w, h: bh, field: fd, lines: lines[:n], part: part})
			lines = lines[n:]
			l.y = top + extra + 11 + bh
			if len(lines) > 0 {
				l.newPage()
				part++
			}
		}
		return 0
	}
	label(y, "")
	extra := l.labelExtra(fd, w)
	y += extra
	var h float64
	switch fd.Type {
	case "choice", "checks":
		l.add(op{kind: opGroup, field: fd})
		_, oh := l.options(fd, x, y+12, w, true)
		l.add(op{kind: opGroupEnd, field: fd})
		h = 12 + oh
	case "textarea":
		bh := float64(len(l.areaLines(fd, w)))*lineArea + 6
		l.add(op{kind: opArea, x: x, y: y + 11, w: w, h: bh, field: fd})
		h = 11 + bh
	default:
		var lines []string
		if l.filled() {
			lines = wrap(displayValue(fd, l.values[fd.ID]), sizeValue, false, w-4)
		}
		ih := inputH + float64(max(1, len(lines))-1)*lineValue
		l.add(op{kind: opInput, x: x, y: y + 11, w: w, h: ih, field: fd, lines: lines})
		h = 11 + ih
	}
	return extra + h + l.hint(x, y+h, w, fd)
}

// hint draws a field's hint under it and returns the height it takes.
func (l *layout) hint(x, y, w float64, fd *Field) float64 {
	if fd.Hint == "" {
		return 0
	}
	l.add(op{kind: opText, x: x, y: y + 7, lines: wrap(fd.Hint, sizeSmall, false, w), lh: smallLine, size: sizeSmall, anchor: "start", class: "hint", field: fd})
	return hintHeight(fd, w)
}

// hintHeight is the height of a field's hint at width w.
func hintHeight(fd *Field, w float64) float64 {
	return 1 + float64(len(wrap(fd.Hint, sizeSmall, false, w)))*smallLine
}

// courtLines name an empty court-use box; courtHeight is the box's height,
// which leaves the court room to write.
func (l *layout) courtLines(fd *Field, w float64) []string {
	return wrap(l.msgs["courtUse"]+": "+fd.Label, sizeSmall, false, l.labelWidth(fd, w)-10)
}

func courtHeight(lines []string) float64 { return 30 + float64(max(0, len(lines)-2))*smallLine }

// options places a choice or checks field's options, flowing left to right,
// and returns the width used and the height.
func (l *layout) options(fd *Field, x, y, w float64, draw bool) (float64, float64) {
	cx, cy := 0.0, 0.0
	for i := range fd.Options {
		o := &fd.Options[i]
		ow := 15 + textWidth(o.Label, sizeBody, false) + 16
		if cx > 0 && cx+ow > w {
			cx, cy = 0, cy+optionH
		}
		if draw {
			l.add(op{kind: opOption, x: x + cx, y: y + cy, w: min(ow, w), h: optionH, field: fd, option: o, text: o.Label})
		}
		cx += ow
	}
	return w, cy + optionH
}

// displayValue is a value as printed on a filed document.
func displayValue(fd *Field, v Value) string {
	t := strings.TrimSpace(v.Text)
	switch fd.Type {
	case "date":
		if d, err := parseDate(t); err == nil {
			return d.Format("January 2, 2006")
		}
	case "money":
		return formatMoney(t)
	}
	return t
}

// formatMoney prints an amount as $1,250.00. Text that is not an amount is
// printed as entered.
func formatMoney(t string) string {
	digits := strings.ReplaceAll(strings.TrimPrefix(t, "$"), ",", "")
	whole, cents, hasCents := strings.Cut(digits, ".")
	if whole == "" || strings.Trim(whole, "0123456789") != "" || (hasCents && (len(cents) != 2 || strings.Trim(cents, "0123456789") != "")) {
		return t
	}
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		whole = "0"
	}
	if !hasCents {
		cents = "00"
	}
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return "$" + b.String() + "." + cents
}

// fill replaces {name} slots in a message.
func fill(msg string, args map[string]string) string {
	pairs := make([]string, 0, 2*len(args))
	for k, v := range args {
		pairs = append(pairs, "{"+k+"}", v)
	}
	return strings.NewReplacer(pairs...).Replace(msg) // once: a name such as "{date}" stays a name
}
