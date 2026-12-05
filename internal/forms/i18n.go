package forms

import "sort"

// ExtractTexts lists every translatable text in the library and the fixed
// messages, sorted, for a translation catalog.
func (l *Library) ExtractTexts() []string {
	set := map[string]bool{}
	l.walkTexts(func(s *string) { set[*s] = true })
	for _, m := range []map[string]string{Messages, PageMessages} {
		for _, v := range m {
			set[v] = true
		}
	}
	delete(set, "")
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// Localize translates the library in place with a catalog keyed by English
// text, and returns the translated form and page messages. Texts missing
// from the catalog stay in English.
func (l *Library) Localize(catalog map[string]string) (msgs, pageMsgs map[string]string) {
	tr := func(s *string) {
		if t, ok := catalog[*s]; ok && t != "" {
			*s = t
		}
	}
	l.walkTexts(tr)
	copyTr := func(in map[string]string) map[string]string {
		out := make(map[string]string, len(in))
		for k, v := range in {
			tr(&v)
			out[k] = v
		}
		return out
	}
	return copyTr(Messages), copyTr(PageMessages)
}

func (l *Library) walkTexts(fn func(*string)) {
	field := func(fd *Field) {
		fn(&fd.Label)
		fn(&fd.Hint)
		fn(&fd.Help)
		for i := range fd.Options {
			fn(&fd.Options[i].Label)
		}
	}
	for _, f := range l.Forms {
		for _, s := range []*string{&f.Title, &f.Court, &f.Intro, &f.Notice, &f.Caption.Matter} {
			fn(s)
		}
		for i := range f.Caption.Parties {
			field(&f.Caption.Parties[i])
		}
		for si := range f.Sections {
			s := &f.Sections[si]
			fn(&s.Heading)
			for ti := range s.Text {
				fn(&s.Text[ti])
			}
			for fi := range s.Fields {
				field(&s.Fields[fi])
			}
		}
	}
	for _, p := range l.Packets {
		fn(&p.Title)
		fn(&p.Description)
	}
}
