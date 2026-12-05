package forms

import (
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"
)

func esc(s string) string { return html.EscapeString(s) }

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// textAttrs returns the attributes of a text element.
func textAttrs(o op) string {
	a := fmt.Sprintf(` x="%s" y="%s" font-size="%s"`, num(o.x), num(o.y), num(o.size))
	if o.bold {
		a += ` font-weight="bold"`
	}
	if o.anchor != "" && o.anchor != "start" {
		a += ` text-anchor="` + o.anchor + `"`
	}
	if o.class != "" {
		a += ` class="` + o.class + `"`
	}
	return a
}

// RenderFillable returns the blank form as inline SVG pages, with native HTML
// controls placed over the SVG in foreignObject. The prefix makes element
// ids unique when several forms share one page.
func RenderFillable(f *Form, prefix string, msgs map[string]string) string {
	l := newLayout(f, nil, msgs)
	ids := func(kind, id string) string { return prefix + "-" + kind + id }
	var b strings.Builder
	n := len(l.pages)
	for pi, p := range l.pages {
		fmt.Fprintf(&b, `<svg class="paper" viewBox="0 0 %s %s" role="group" aria-label="%s">`+"\n",
			num(PageW), num(PageH), esc(f.Code+", "+fill(l.msgs["page"], map[string]string{"n": strconv.Itoa(pi + 1), "m": strconv.Itoa(n)})))
		fmt.Fprintf(&b, `<rect class="sheet" width="%s" height="%s"/>`+"\n", num(PageW), num(PageH))
		for _, o := range p.ops {
			fd := o.field
			switch o.kind {
			case opText:
				id := ""
				if o.class == "hint" && fd != nil {
					id = ` id="` + ids("hint-", fd.ID) + `"`
				}
				fmt.Fprintf(&b, "<text%s%s>%s</text>\n", id, textAttrs(o), esc(o.text))
			case opLine, opRect:
				b.WriteString(shape(o))
			case opLabel:
				req := ""
				if fd.Required {
					req = `<tspan class="req" aria-hidden="true"> *</tspan>`
				}
				fmt.Fprintf(&b, `<text id="%s" class="label" x="%s" y="%s" font-size="%s">%s%s</text>`+"\n",
					ids("lbl-", fd.ID), num(o.x), num(o.y), num(o.size), labelSpans(o), req)
			case opInput:
				fmt.Fprintf(&b, `<line class="fill-rule" x1="%s" x2="%s" y1="%s" y2="%s"/>`, num(o.x), num(o.x+o.w), num(o.y+o.h), num(o.y+o.h))
				fmt.Fprintf(&b, `<foreignObject x="%s" y="%s" width="%s" height="%s"><input xmlns="http://www.w3.org/1999/xhtml" %s %s/></foreignObject>`+"\n",
					num(o.x), num(o.y-1), num(o.w), num(o.h+2), inputType(fd), controlAttrs(fd, prefix, ids))
			case opArea:
				fmt.Fprintf(&b, `<rect class="area" x="%s" y="%s" width="%s" height="%s"/>`, num(o.x), num(o.y), num(o.w), num(o.h))
				rows := fd.Lines
				if rows == 0 {
					rows = 3
				}
				fmt.Fprintf(&b, `<foreignObject x="%s" y="%s" width="%s" height="%s"><textarea xmlns="http://www.w3.org/1999/xhtml" rows="%d" %s></textarea></foreignObject>`+"\n",
					num(o.x), num(o.y), num(o.w), num(o.h), rows, controlAttrs(fd, prefix, ids))
			case opGroup:
				role := "group"
				if fd.Type == "choice" {
					role = "radiogroup"
				}
				// ARIA allows aria-required on a radiogroup but not on a group;
				// a required checks field says so in its visible label.
				req := ""
				if fd.Required && role == "radiogroup" {
					req = ` aria-required="true"`
				}
				fmt.Fprintf(&b, `<g role="%s" id="%s" aria-labelledby="%s"%s%s data-group="%s">`+"\n", role, ids("", fd.ID), ids("lbl-", fd.ID), describedBy(fd, ids), req, esc(fd.ID))
			case opGroupEnd:
				b.WriteString("</g>\n")
			case opOption:
				kind, value, id, label := "checkbox", "yes", ids("", fd.ID), ""
				if o.option != nil {
					value = o.option.Value
					id = ids("", fd.ID+"--"+o.option.Value)
					if fd.Type == "choice" {
						kind = "radio"
					}
				} else {
					req := ""
					if fd.Required {
						req = ` aria-required="true"`
					}
					label = describedBy(fd, ids) + req
				}
				fmt.Fprintf(&b, `<foreignObject x="%s" y="%s" width="%s" height="%s"><label xmlns="http://www.w3.org/1999/xhtml" class="opt"><input type="%s" id="%s" name="%s" value="%s" data-field="%s"%s%s/><span>%s</span></label></foreignObject>`+"\n",
					num(o.x-2), num(o.y-1), num(o.w+2), num(o.h+2), kind, id, ids("", fd.ID), esc(value), esc(fd.ID), sharedAttr(fd), label, esc(o.text))
			case opHelp:
				name := fill(l.msgs["fieldHelp"], map[string]string{"field": fd.Label})
				fmt.Fprintf(&b, `<foreignObject class="field-help-slot" x="%s" y="%s" width="%s" height="%s"><button xmlns="http://www.w3.org/1999/xhtml" type="button" id="%s" class="field-help" aria-haspopup="dialog" aria-label="%s" data-label="%s" data-help="%s"><span aria-hidden="true">i</span></button></foreignObject>`+"\n",
					num(o.x), num(o.y), num(fieldHelpSize), num(fieldHelpSize), ids("help-", fd.ID), esc(name), esc(fd.Label), esc(fd.Help))
			case opCourt:
				fmt.Fprintf(&b, `<rect class="court" x="%s" y="%s" width="%s" height="%s"/><text class="court-label" x="%s" y="%s" font-size="%s">%s</text>`+"\n",
					num(o.x), num(o.y), num(o.w), num(o.h), num(o.x+5), num(o.y+10), num(sizeSmall), esc(o.text))
			}
		}
		b.WriteString("</svg>\n")
	}
	return b.String()
}

// labelSpans draws a wrapped label's lines as tspans.
func labelSpans(o op) string {
	var b strings.Builder
	for i, line := range o.lines {
		if i == 0 {
			b.WriteString(esc(line))
			continue
		}
		fmt.Fprintf(&b, `<tspan x="%s" dy="%s">%s</tspan>`, num(o.x), num(labelLine), esc(line))
	}
	return b.String()
}

func shape(o op) string {
	if o.kind == opRect {
		return fmt.Sprintf(`<rect class="%s" x="%s" y="%s" width="%s" height="%s"/>`+"\n", o.class, num(o.x), num(o.y), num(o.w), num(o.h))
	}
	x2, y2 := o.x+o.w, o.y+o.h
	return fmt.Sprintf(`<line class="%s" x1="%s" y1="%s" x2="%s" y2="%s"/>`+"\n", o.class, num(o.x), num(o.y), num(x2), num(y2))
}

func inputType(fd *Field) string {
	switch fd.Type {
	case "date":
		return `type="date"`
	case "number":
		return `type="text" inputmode="numeric"`
	case "money":
		return `type="text" inputmode="decimal"`
	case "email":
		return `type="email" autocomplete="email"`
	case "tel":
		return `type="tel" autocomplete="tel"`
	}
	return `type="text"`
}

func sharedAttr(fd *Field) string {
	if fd.Shared == "" {
		return ""
	}
	return ` data-shared="` + esc(fd.Shared) + `"`
}

func describedBy(fd *Field, ids func(string, string) string) string {
	if fd.Hint == "" {
		return ""
	}
	return ` aria-describedby="` + ids("hint-", fd.ID) + `"`
}

// controlAttrs are the attributes of a text-like control.
func controlAttrs(fd *Field, prefix string, ids func(string, string) string) string {
	a := fmt.Sprintf(`id="%s" name="%s" data-field="%s" data-type="%s" aria-labelledby="%s" maxlength="%d" autocomplete="off"%s%s`,
		ids("", fd.ID), ids("", fd.ID), esc(fd.ID), fd.Type, ids("lbl-", fd.ID), fd.MaxLen(), sharedAttr(fd), describedBy(fd, ids))
	if fd.Required {
		a += ` required="" aria-required="true"`
	}
	if strings.Contains(inputType(fd), "autocomplete") {
		a = strings.Replace(a, ` autocomplete="off"`, "", 1)
	}
	return a
}

// DocumentStyle is the filed document's embedded stylesheet.
const DocumentStyle = `text{font-family:` + FontFamily + `;fill:#111}` +
	`.sheet{fill:#fff;stroke:#bbb;stroke-width:.5}.frame,.area{fill:none;stroke:#222;stroke-width:.7}` +
	`.rule,.fill-rule{stroke:#222;stroke-width:.6}.court{fill:#ececec;stroke:#999;stroke-width:.5}` +
	`.court-label,.meta,.hint{fill:#555}.value{fill:#0b2a6f}.box{fill:#fff;stroke:#222;stroke-width:.8}.mark{stroke:#0b2a6f;stroke-width:1.6;fill:none}.dot{fill:#0b2a6f}`

// pageGap separates the pages of a filed document.
const pageGap = 18.0

// RenderDocument draws the filed document: the form with the values in
// place, paginated, as one standalone SVG. It returns the SVG and its page count.
func RenderDocument(f *Form, values map[string]Value, msgs map[string]string) (string, int) {
	return renderDocument(f, values, msgs, "", nil)
}

func renderDocument(f *Form, values map[string]Value, msgs map[string]string, transactionID string, sig *Signature) (string, int) {
	if values == nil {
		values = map[string]Value{}
	}
	l := newSignedLayout(f, values, msgs, sig)
	n := len(l.pages)
	totalH := float64(n)*PageH + float64(n-1)*pageGap
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s" width="%s" height="%s" role="document">`+"\n", num(PageW), num(totalH), num(PageW), num(totalH))
	fmt.Fprintf(&b, "<title>%s</title>\n<style>%s</style>\n", esc(f.Title+" ("+f.Code+", edition "+strconv.Itoa(f.Edition)+")"), DocumentStyle)
	for pi, p := range l.pages {
		fmt.Fprintf(&b, `<g transform="translate(0 %s)">`+"\n", num(float64(pi)*(PageH+pageGap)))
		fmt.Fprintf(&b, `<rect class="sheet" width="%s" height="%s"/>`+"\n", num(PageW), num(PageH))
		for _, o := range p.ops {
			fd := o.field
			switch o.kind {
			case opText:
				fmt.Fprintf(&b, "<text%s>%s</text>\n", textAttrs(o), esc(o.text))
			case opLine, opRect:
				b.WriteString(shape(o))
			case opLabel:
				fmt.Fprintf(&b, `<text class="label" x="%s" y="%s" font-size="%s">%s</text>`+"\n", num(o.x), num(o.y), num(o.size), labelSpans(o))
			case opInput:
				fmt.Fprintf(&b, `<line class="fill-rule" x1="%s" x2="%s" y1="%s" y2="%s"/>`+"\n", num(o.x), num(o.x+o.w), num(o.y+o.h), num(o.y+o.h))
				for i, line := range o.lines {
					fmt.Fprintf(&b, `<text class="value" x="%s" y="%s" font-size="%s">%s</text>`+"\n", num(o.x+2), num(o.y+12+float64(i)*lineValue), num(sizeValue), esc(line))
				}
			case opArea:
				fmt.Fprintf(&b, `<rect class="area" x="%s" y="%s" width="%s" height="%s"/>`+"\n", num(o.x), num(o.y), num(o.w), num(o.h))
				for i, line := range o.lines {
					fmt.Fprintf(&b, `<text class="value" x="%s" y="%s" font-size="%s">%s</text>`+"\n", num(o.x+5), num(o.y+13+float64(i)*lineArea), num(sizeValue), esc(line))
				}
			case opOption:
				checked := false
				v := values[fd.ID]
				if o.option == nil {
					checked = strings.TrimSpace(v.Text) == "yes"
				} else if fd.Type == "choice" {
					checked = strings.TrimSpace(v.Text) == o.option.Value
				} else {
					checked = slices.Contains(v.List, o.option.Value)
				}
				bx, by := o.x, o.y+3
				if fd.Type == "choice" {
					fmt.Fprintf(&b, `<circle class="box" cx="%s" cy="%s" r="4.5"/>`, num(bx+4.5), num(by+4.5))
					if checked {
						fmt.Fprintf(&b, `<circle class="dot" cx="%s" cy="%s" r="2.4"/>`, num(bx+4.5), num(by+4.5))
					}
				} else {
					fmt.Fprintf(&b, `<rect class="box" x="%s" y="%s" width="9" height="9"/>`, num(bx), num(by))
					if checked {
						fmt.Fprintf(&b, `<path class="mark" d="M%s %sl7 7M%s %sl-7 7"/>`, num(bx+1), num(by+1), num(bx+8), num(by+1))
					}
				}
				fmt.Fprintf(&b, `<text x="%s" y="%s" font-size="%s">%s</text>`+"\n", num(bx+14), num(by+8), num(sizeBody), esc(o.text))
			case opCourt:
				fmt.Fprintf(&b, `<rect class="court" x="%s" y="%s" width="%s" height="%s"/><text class="court-label" x="%s" y="%s" font-size="%s">%s</text>`+"\n",
					num(o.x), num(o.y), num(o.w), num(o.h), num(o.x+5), num(o.y+10), num(sizeSmall), esc(o.text))
			}
		}
		if transactionID != "" {
			label := fill(l.msgs["transaction"], map[string]string{"id": transactionID})
			fmt.Fprintf(&b, "<text%s>%s</text>\n", textAttrs(op{x: margin, y: bottomY + 37, size: sizeSmall, class: "meta"}), esc(label))
		}
		b.WriteString("</g>\n")
	}
	b.WriteString("</svg>\n")
	return b.String(), n
}
