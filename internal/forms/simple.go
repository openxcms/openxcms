package forms

import (
	"fmt"
	"strconv"
	"strings"
)

// renderSimple returns the form as one column of ordinary HTML that wraps to
// any width and text size (ADR 0061). The controls themselves stay in the
// SVG pages; each data-slot names the control, or the field help button,
// that the page's script moves here while the simple layout is in use.
func renderSimple(l *layout, ids func(kind, id string) string) string {
	f := l.f
	var b strings.Builder
	p := func(class, text string) {
		if text != "" {
			fmt.Fprintf(&b, `<p class="%s">%s</p>`+"\n", class, esc(text))
		}
	}
	slot := func(id string) string { return `<div data-slot="` + id + `"></div>` }
	field := func(fd *Field) {
		help := ""
		if fd.Help != "" {
			help = slot(ids("help-", fd.ID))
		}
		if fd.CourtUse {
			fmt.Fprintf(&b, `<div class="s-field s-court"><p>%s</p>%s</div>`+"\n", esc(l.msgs["courtUse"]+": "+fd.Label), help)
			return
		}
		req := ""
		if fd.Required {
			req = reqMark
		}
		lbl := ids("slbl-", fd.ID)
		switch fd.Type {
		case "check":
			fmt.Fprintf(&b, `<div class="s-field"><div class="s-head">%s%s</div>`, slot(optionID(fd, nil, ids)), help)
		case "choice", "checks":
			fmt.Fprintf(&b, `<div class="s-field" id="%s" %s><div class="s-head"><span id="%s">%s%s</span>%s</div>`,
				ids("sgrp-", fd.ID), groupAttrs(fd, lbl, ids), lbl, esc(fd.Label), req, help)
			for i := range fd.Options {
				b.WriteString(slot(optionID(fd, &fd.Options[i], ids)))
			}
		default:
			fmt.Fprintf(&b, `<div class="s-field"><div class="s-head"><label id="%s" for="%s">%s%s</label>%s</div>%s`,
				lbl, ids("", fd.ID), esc(fd.Label), req, help, slot(ids("", fd.ID)))
		}
		p("s-hint", fd.Hint)
		b.WriteString("</div>\n")
	}

	b.WriteString(`<div class="simple">` + "\n")
	p("s-meta", fill(l.msgs["edition"], map[string]string{"code": f.Code, "edition": strconv.Itoa(f.Edition), "revised": f.Revised}))
	p("s-court-name", f.Court)
	if f.Caption.Style == "matter" {
		p("s-text", f.Caption.Matter)
	}
	for i := range f.Caption.Parties {
		if i == 1 && f.Caption.Style == "versus" {
			p("s-text", l.msgs["versus"])
		}
		field(&f.Caption.Parties[i])
	}
	field(l.caseNumber())
	p("s-text", f.Intro)
	for i := range f.Sections {
		s := &f.Sections[i]
		fmt.Fprintf(&b, "<h3>%d. %s</h3>\n", i+1, esc(s.Heading))
		for _, t := range s.Text {
			p("s-text", t)
		}
		for fi := range s.Fields {
			field(&s.Fields[fi])
		}
	}
	p("s-meta", f.Notice)
	b.WriteString("</div>\n")
	return b.String()
}
