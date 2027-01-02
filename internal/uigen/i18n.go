package uigen

import "sort"

// Catalogs are keyed by the English source text, gettext style, so the spec
// stays readable. A translation must keep every {placeholder} unchanged.
// A missing entry falls back to the source text.

// mapTexts applies f to every user-visible string in the spec and in the
// runtime messages, and returns the new messages. Field paths, ids, and
// API paths are not text and are left alone.
func (s *Spec) mapTexts(f func(string) string, messages map[string]string) map[string]string {
	t := func(p *string) {
		if *p != "" {
			*p = f(*p)
		}
	}
	t(&s.App.Title)
	for i := range s.Shell.MenuBar {
		t(&s.Shell.MenuBar[i].Label)
	}
	if sr := s.Shell.Search; sr != nil {
		t(&sr.Placeholder)
		if sr.Lookup != nil {
			l := *sr.Lookup
			t(&l.Empty)
			sr.Lookup = &l
		}
	}
	if u := s.Shell.User; u != nil {
		t(&u.Label)
		if u.DevSwitch != nil {
			d := *u.DevSwitch
			t(&d.Detail)
			u.DevSwitch = &d
		}
	}
	for i := range s.Shell.Rail {
		t(&s.Shell.Rail[i].Label)
	}
	for i := range s.Shell.RailBottom {
		t(&s.Shell.RailBottom[i].Label)
	}
	if sb := s.Shell.StatusBar; sb != nil {
		for i := range sb.Left {
			t(&sb.Left[i].Text)
		}
		for i := range sb.Right {
			t(&sb.Right[i].Text)
		}
	}
	cmds := make(map[string]Command, len(s.Commands))
	for id, c := range s.Commands {
		t(&c.Label)
		t(&c.Confirm)
		if c.Dialog != nil {
			d := *c.Dialog
			t(&d.Title)
			t(&d.Submit)
			d.Fields = append([]DialogField(nil), d.Fields...)
			for i := range d.Fields {
				t(&d.Fields[i].Label)
				t(&d.Fields[i].Placeholder)
				t(&d.Fields[i].Hint)
				opts := append([]ChoiceOption(nil), d.Fields[i].Options...)
				for j := range opts {
					t(&opts[j].Label)
				}
				d.Fields[i].Options = opts
				if o := d.Fields[i].OptionsFrom; o != nil {
					oc := *o
					t(&oc.Empty)
					d.Fields[i].OptionsFrom = &oc
				}
				if l := d.Fields[i].Lookup; l != nil {
					lc := *l
					t(&lc.Empty)
					d.Fields[i].Lookup = &lc
				}
			}
			c.Dialog = &d
		}
		cmds[id] = c
	}
	s.Commands = cmds
	views := make(map[string]View, len(s.Views))
	for id, v := range s.Views {
		if v.Search != nil {
			sr := *v.Search
			t(&sr.Placeholder)
			if sr.Lookup != nil {
				l := *sr.Lookup
				t(&l.Empty)
				sr.Lookup = &l
			}
			v.Search = &sr
		}
		t(&v.Label)
		panes := make([]Pane, len(v.Panes))
		for i, p := range v.Panes {
			t(&p.Label)
			t(&p.Empty)
			if p.Filters != nil {
				filters := *p.Filters
				filters.Fields = append([]FilterField(nil), filters.Fields...)
				for j := range filters.Fields {
					t(&filters.Fields[j].Label)
				}
				p.Filters = &filters
			}
			p.Items = append([]NavEntry(nil), p.Items...)
			for j := range p.Items {
				t(&p.Items[j].Label)
				t(&p.Items[j].Group)
			}
			reps := make([]Report, len(p.Reports))
			for j, rp := range p.Reports {
				t(&rp.Description)
				rp.Stats = append([]Stat(nil), rp.Stats...)
				for k := range rp.Stats {
					t(&rp.Stats[k].Label)
					t(&rp.Stats[k].Value)
					t(&rp.Stats[k].Hint)
				}
				rp.Charts = append([]Chart(nil), rp.Charts...)
				for k := range rp.Charts {
					t(&rp.Charts[k].Title)
					rp.Charts[k].Series = append([]ChartSeries(nil), rp.Charts[k].Series...)
					for m := range rp.Charts[k].Series {
						t(&rp.Charts[k].Series[m].Label)
					}
				}
				t(&rp.Listing.Title)
				t(&rp.Listing.Empty)
				rp.Listing.Columns = append([]Column(nil), rp.Listing.Columns...)
				for k := range rp.Listing.Columns {
					t(&rp.Listing.Columns[k].Label)
					t(&rp.Listing.Columns[k].Value)
				}
				reps[j] = rp
			}
			if p.Reports != nil {
				p.Reports = reps
			}
			if p.Item != nil {
				it := *p.Item
				t(&it.Label)
				p.Item = &it
			}
			if p.Row != nil {
				row := *p.Row
				t(&row.Primary)
				t(&row.Secondary)
				t(&row.Preview)
				t(&row.Meta)
				row.Flags = append([]Flag(nil), row.Flags...)
				for j := range row.Flags {
					t(&row.Flags[j].Label)
				}
				row.Badges = mapBadges(row.Badges, t)
				p.Row = &row
			}
			if p.Header != nil {
				h := *p.Header
				t(&h.Title)
				t(&h.Subtitle)
				h.Chips = mapBadges(h.Chips, t)
				p.Header = &h
			}
			secs := make([]Section, len(p.Sections))
			for j, sec := range p.Sections {
				t(&sec.Title)
				t(&sec.Text)
				t(&sec.Empty)
				t(&sec.Filter)
				sec.Fields = append([]Field(nil), sec.Fields...)
				for k := range sec.Fields {
					t(&sec.Fields[k].Label)
					t(&sec.Fields[k].Value)
				}
				sec.Columns = append([]Column(nil), sec.Columns...)
				for k := range sec.Columns {
					t(&sec.Columns[k].Label)
					t(&sec.Columns[k].Value)
				}
				if sec.Entry != nil {
					e := *sec.Entry
					t(&e.When)
					t(&e.Text)
					t(&e.Author)
					t(&e.Tag)
					sec.Entry = &e
				}
				secs[j] = sec
			}
			p.Sections = secs
			p.Attention = append([]Attention(nil), p.Attention...)
			for j := range p.Attention {
				t(&p.Attention[j].Text)
			}
			if p.History != nil {
				hs := *p.History
				t(&hs.Entry.When)
				t(&hs.Entry.Who)
				t(&hs.Entry.What)
				p.History = &hs
			}
			p.Tiles = append([]Tile(nil), p.Tiles...)
			for j := range p.Tiles {
				t(&p.Tiles[j].Title)
				t(&p.Tiles[j].Empty)
				t(&p.Tiles[j].Item.Primary)
				t(&p.Tiles[j].Item.Secondary)
				t(&p.Tiles[j].Item.Meta)
			}
			if p.Compose != nil {
				cp := *p.Compose
				t(&cp.Placeholder)
				if cp.Attach != nil {
					a := *cp.Attach
					t(&a.Label)
					t(&a.Lookup.Empty)
					cp.Attach = &a
				}
				p.Compose = &cp
			}
			panes[i] = p
		}
		v.Panes = panes
		views[id] = v
	}
	s.Views = views
	out := make(map[string]string, len(messages))
	for k, v := range messages {
		out[k] = f(v)
	}
	return out
}

func mapBadges(in []Badge, t func(*string)) []Badge {
	out := append([]Badge(nil), in...)
	for i := range out {
		t(&out[i].Text)
	}
	return out
}

// Localize translates the spec in place with a catalog and returns the
// translated runtime messages.
func (s *Spec) Localize(catalog map[string]string) map[string]string {
	return s.mapTexts(func(src string) string {
		if tr, ok := catalog[src]; ok && tr != "" {
			return tr
		}
		return src
	}, RuntimeMessages)
}

// ExtractTexts returns every translatable string, sorted, for a new catalog.
func (s *Spec) ExtractTexts() []string {
	seen := map[string]bool{}
	copySpec := *s
	copySpec.mapTexts(func(src string) string { seen[src] = true; return src }, RuntimeMessages)
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
