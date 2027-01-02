package uigen

import (
	"strings"
	"testing"
)

// The first pane of a type in the clerk's spec, and the first section.
func paneOf(t *testing.T, s *Spec, typ string, has func(*Pane) bool) *Pane {
	t.Helper()
	for _, id := range sortedKeys(s.Views) {
		v := s.Views[id]
		for i := range v.Panes {
			if p := &v.Panes[i]; p.Type == typ && (has == nil || has(p)) {
				return p
			}
		}
	}
	t.Fatalf("no %s pane", typ)
	return nil
}

func sectionOf(t *testing.T, s *Spec, typ string) *Section {
	t.Helper()
	p := paneOf(t, s, "detail", func(p *Pane) bool {
		for _, x := range p.Sections {
			if x.Type == typ {
				return true
			}
		}
		return false
	})
	for i := range p.Sections {
		if p.Sections[i].Type == typ {
			return &p.Sections[i]
		}
	}
	return nil
}

// change edits the first command that has what is asked for.
func change(t *testing.T, s *Spec, has func(Command) bool, edit func(*Command)) {
	t.Helper()
	for _, id := range sortedKeys(s.Commands) {
		if c := s.Commands[id]; has(c) {
			edit(&c)
			s.Commands[id] = c
			return
		}
	}
	t.Fatal("no such command")
}

// fieldOf edits the first dialog field of a type.
func fieldOf(t *testing.T, s *Spec, typ string, edit func(*DialogField)) {
	change(t, s, func(c Command) bool {
		if c.Dialog != nil {
			for _, f := range c.Dialog.Fields {
				if f.Type == typ {
					return true
				}
			}
		}
		return false
	}, func(c *Command) {
		for i := range c.Dialog.Fields {
			if c.Dialog.Fields[i].Type == typ {
				edit(&c.Dialog.Fields[i])
				return
			}
		}
	})
}

// Whoever writes a spec is told exactly what is wrong, one mistake at a time.
func TestEverySpecMistakeIsNamed(t *testing.T) {
	api := func(c Command) bool { return c.API != "" && c.Dialog != nil }
	edit := func(has func(Command) bool, e func(*Command)) func(*testing.T, *Spec) {
		return func(t *testing.T, s *Spec) { change(t, s, has, e) }
	}
	field := func(typ string, e func(*DialogField)) func(*testing.T, *Spec) {
		return func(t *testing.T, s *Spec) { fieldOf(t, s, typ, e) }
	}
	pane := func(typ string, e func(*Pane)) func(*testing.T, *Spec) {
		return func(t *testing.T, s *Spec) { e(paneOf(t, s, typ, nil)) }
	}
	section := func(typ string, e func(*Section)) func(*testing.T, *Spec) {
		return func(t *testing.T, s *Spec) { e(sectionOf(t, s, typ)) }
	}
	add := func(id string, c Command) func(*testing.T, *Spec) {
		return func(t *testing.T, s *Spec) { s.Commands[id] = c }
	}
	view := func(e func(*View)) func(*testing.T, *Spec) {
		return func(t *testing.T, s *Spec) { v := s.Views["cases"]; e(&v); s.Views["cases"] = v }
	}
	spec := func(e func(*Spec)) func(*testing.T, *Spec) { return func(_ *testing.T, s *Spec) { e(s) } }

	for _, tc := range []struct {
		name string
		edit func(*testing.T, *Spec)
		want string
	}{
		{"a later format", spec(func(s *Spec) { s.UISpec = 2 }), "uiSpec: must be 1, got 2"},
		{"an ID with a dash", spec(func(s *Spec) { s.App.ID = "clerk-ui" }), `app.id: must be a lowerCamel identifier, got "clerk-ui"`},
		{"a title of spaces", spec(func(s *Spec) { s.App.Title = " \t" }), "app.title: is required"},
		{"a home without encryption", spec(func(s *Spec) { s.App.HomeHref = "http://x.example" }), "app.homeHref: must be a site path"},
		{"a currency in small letters", spec(func(s *Spec) { s.App.Currency = "usd" }), `app.currency: must be an ISO 4217 code such as USD, got "usd"`},
		{"a color nobody uses", spec(func(s *Spec) { s.Tokens = map[string]string{"mauve": "#aabbcc"} }), "tokens.mauve: is not a theme token"},
		{"a color by name", spec(func(s *Spec) {
			for k := range DarkTokens {
				s.Tokens = map[string]string{k: "red"}
				break
			}
		}), `must be a #rrggbb color, got "red"`},

		{"no menus", spec(func(s *Spec) { s.Shell.MenuBar = nil }), "shell.menuBar: needs at least one menu"},
		{"a menu's ID with a space", spec(func(s *Spec) { s.Shell.MenuBar[0].ID = "my menu" }), "shell.menuBar[0].id: must be a lowerCamel"},
		{"two menus of one ID", spec(func(s *Spec) { s.Shell.MenuBar[1].ID = s.Shell.MenuBar[0].ID }), "shell.menuBar[1].id: duplicate menu id"},
		{"a menu without a label", spec(func(s *Spec) { s.Shell.MenuBar[0].Label = "" }), "shell.menuBar[0].label: is required"},
		{"an empty menu", spec(func(s *Spec) { s.Shell.MenuBar[0].Items = nil }), "shell.menuBar[0].items: needs at least one item"},
		{"a line that is a command", spec(func(s *Spec) { s.Shell.MenuBar[0].Items[0] = MenuItem{Command: "app.refresh", Separator: true} }), "either a command or a separator"},
		{"an item that is nothing", spec(func(s *Spec) { s.Shell.MenuBar[0].Items[0] = MenuItem{} }), "needs a command or separator: true"},
		{"a search that does nothing", spec(func(s *Spec) { s.Shell.Search = &Search{Placeholder: "x"} }), "shell.search: needs a command, a lookup, or both"},
		{"a search by an unknown command", spec(func(s *Spec) { s.Shell.Search.Command = "find.all" }), `unknown command "find.all"`},
		{"a search that opens nothing", spec(func(s *Spec) { s.Shell.Search.Open = nil }), "shell.search.open: is required with a lookup"},
		{"a lookup without a title", spec(func(s *Spec) { s.Shell.Search.Lookup.Title = "" }), "shell.search.lookup.title: is required"},
		{"a result opened without its ID", spec(func(s *Spec) { s.Shell.Search.Open[0].ID = "" }), ".id: is required"},
		{"no rail", spec(func(s *Spec) { s.Shell.Rail = nil }), "shell.rail: needs at least one item"},
		{"a rail ID in capitals", spec(func(s *Spec) { s.Shell.Rail[0].ID = "Home" }), "shell.rail[0].id: must be a lowerCamel"},
		{"two rail items of one ID", spec(func(s *Spec) { s.Shell.Rail[1].ID = s.Shell.Rail[0].ID }), "duplicate rail id"},
		{"a rail icon without words", spec(func(s *Spec) { s.Shell.Rail[0].Label = "" }), "shell.rail[0].label: is required (it is the accessible name"},
		{"a rail item to two places", spec(func(s *Spec) { s.Shell.Rail[0].Command = "app.refresh" }), "needs exactly one of view or command"},
		{"a rail item to nowhere", spec(func(s *Spec) { s.Shell.Rail[0].View = "attic" }), `shell.rail[0].view: unknown view "attic"`},

		{"a command's ID in one word", add("refresh", Command{Label: "x", Action: "refresh"}), "commands.refresh: command ids are dotted"},
		{"a command without a label", add("x.y", Command{Action: "refresh"}), "commands.x.y.label: is required"},
		{"an effect of no command", add("x.y", Command{Label: "x", Action: "refresh", Effect: &Effect{Object: "party", Action: "create"}}), "only api commands have an effect"},
		{"an effect on a thing in capitals", add("x.y", Command{Label: "x", API: "x.y", Effect: &Effect{Object: "CourtCase", Action: "create"}}), `effect.object: must be an object type such as court_case, got "CourtCase"`},
		{"a command to no view", add("x.y", Command{Label: "x", View: "attic"}), `commands.x.y.view: unknown view "attic"`},
		{"an action nobody built", add("x.y", Command{Label: "x", Action: "teleport"}), `unknown built-in action "teleport"`},
		{"a type that is not one", add("x.y", Command{Label: "x", API: "DROP TABLE"}), `commands.x.y.api: must be a command type`},
		{"a shortcut in words", add("x.y", Command{Label: "x", Action: "refresh", Shortcut: "Control-R"}), "must look like Ctrl+N"},
		{"a shortcut twice", func(t *testing.T, s *Spec) {
			change(t, s, func(c Command) bool { return c.Shortcut != "" }, func(c *Command) {
				s.Commands["zz.y"] = Command{Label: "x", Action: "refresh", Shortcut: c.Shortcut}
			})
		}, "is already used by"},
		{"an input with a dash", add("x.y", Command{Label: "x", API: "x.y", Input: map[string]string{"case-id": "1"}}), "commands.x.y.input.case-id: must be a lowerCamel name"},
		{"rows and a condition", add("x.y", Command{Label: "x", API: "x.y", Confirm: "Sure?", Each: &Condition{Pane: "hearingList"}, EnabledWhen: &Condition{Pane: "hearingList"}}), "takes the place of enabledWhen"},
		{"rows of no pane", add("x.y", Command{Label: "x", API: "x.y", Confirm: "Sure?", Each: &Condition{Pane: "attic"}}), `commands.x.y.each.pane: no view has a pane "attic"`},
		{"a value without its field", edit(func(c Command) bool { return c.EnabledWhen != nil && c.EnabledWhen.Pane != "" }, func(c *Command) { c.EnabledWhen = &Condition{Pane: c.EnabledWhen.Pane, Truthy: true} }), "in and truthy need a field"},
		{"two conditions on one field", edit(func(c Command) bool { return c.EnabledWhen != nil && c.EnabledWhen.Pane != "" }, func(c *Command) {
			c.EnabledWhen = &Condition{Pane: c.EnabledWhen.Pane, Field: "a", Truthy: true, In: []string{"b"}}
		}), "use either in or truthy"},

		{"a question before a dialog", edit(api, func(c *Command) { c.Confirm = "Sure?" }), "use either confirm or dialog"},
		{"a dialog without fields", edit(api, func(c *Command) { c.Dialog.Fields = nil }), "dialog.fields: needs at least one field"},
		{"a field without words", field("textarea", func(f *DialogField) { f.Label = "" }), "is required (it is the field's accessible name)"},
		{"a day filled from a record", field("date", func(f *DialogField) { f.ValueFrom = &ValueFrom{Pane: "x", Field: "y"} }), "is only for text, textarea, and hidden fields"},
		{"a value from two places", field("textarea", func(f *DialogField) { f.ValueFrom = &ValueFrom{Pane: "x", Source: "/api/x", Field: "y"} }), "needs field, and either pane or source"},
		{"a choice of nothing", field("choice", func(f *DialogField) { f.Options, f.OptionsFrom = nil, nil }), "needs either options or optionsFrom"},
		{"an option without a value", field("choice", func(f *DialogField) { f.OptionsFrom, f.Options = nil, []ChoiceOption{{Label: "x"}} }), ".options[0]: needs a value and a label"},
		{"groups in a choice", field("choice", func(f *DialogField) {
			f.Options, f.OptionsFrom = nil, &OptionsFrom{Source: "/api/x", Rows: "a", Value: "{b}", Label: "{c}", Empty: "none", Group: "{d}"}
		}), "optionsFrom.group: is only for checks"},
		{"boxes without options", field("checks", func(f *DialogField) { f.OptionsFrom = nil }), "optionsFrom: is required for a checks field"},
		{"a hidden field without a value", field("hidden", func(f *DialogField) { f.ValueFrom = nil }), "valueFrom: is required for a hidden field"},
		{"people without a search", field("recipients", func(f *DialogField) { f.Lookup = nil }), "lookup: is required for a recipients field"},

		{"no views", spec(func(s *Spec) { s.Views = nil }), "views: needs at least one view"},
		{"a view's ID with a dash", func(_ *testing.T, s *Spec) { s.Views["my-view"] = s.Views["cases"] }, "views.my-view: view ids are lowerCamel"},
		{"a view without a label", view(func(v *View) { v.Label = "" }), "views.cases.label: is required"},
		{"a view without panes", view(func(v *View) { v.Panes = nil }), "views.cases.panes: needs at least one pane"},
		{"a view's search without words", view(func(v *View) { v.Search = &Search{Command: "app.refresh"} }), "search.placeholder: is required: it is also"},
		{"a view's search without a lookup", view(func(v *View) { v.Search = &Search{Placeholder: "x"} }), "views.cases.search.lookup: is required"},
		{"a view's search that opens nothing", view(func(v *View) { v.Search = &Search{Placeholder: "x"} }), "views.cases.search.open: is required"},
		{"a pane's ID with a dash", view(func(v *View) { v.Panes[0].ID = "a-b" }), "views.cases.panes[0].id: must be a lowerCamel"},
		{"two panes of one ID", view(func(v *View) { v.Panes[1].ID = v.Panes[0].ID }), "duplicate pane id"},
		{"a pane without a label", view(func(v *View) { v.Panes[0].Label = "" }), "is required (it is the pane's accessible name)"},
		{"a pane of another type", view(func(v *View) { v.Panes[1].Type = "grid" }), `must be nav, list, calendar, detail, tiles, or report, got "grid"`},
		{"an address of another site", pane("list", func(p *Pane) { p.Source = "https://x.example/api/" }), "must start with /api/"},
		{"a placeholder in one word", pane("list", func(p *Pane) { p.Source = "/api/v1/{id}" }), "placeholder {id} must look like {pane.selected.field}"},
		{"braces left open", pane("list", func(p *Pane) { p.Row.Primary = "{title" }), `unbalanced braces in "{title"`},
		{"a field with a space", pane("list", func(p *Pane) { p.Row.Primary = "{the title}" }), `bad field path "the title"`},
		{"a tone nobody mixed", pane("list", func(p *Pane) { p.Row.Badges = []Badge{{Text: "x", Tone: "mauve"}} }), `unknown tone "mauve"`},
		{"a mark without text", pane("list", func(p *Pane) { p.Row.Badges = []Badge{{}} }), "row.badges[0].text: is required"},
		{"a flag nobody can hear", pane("list", func(p *Pane) { p.Row.Flags = []Flag{{When: "a", Icon: "alert"}} }), "is required (screen readers announce it)"},
		{"a list without rows", pane("list", func(p *Pane) { p.Row = nil }), "row.primary: is required for a list pane"},
		{"an item in a list", pane("list", func(p *Pane) { p.Item = &NavItem{} }), "only nav panes have an item"},
		{"entries in a list", pane("list", func(p *Pane) { p.Items = []NavEntry{{}} }), "only nav panes have items"},
		{"a calendar in a list", pane("list", func(p *Pane) { p.Calendar = &CalendarGrid{} }), "only calendar panes have a calendar"},
		{"tiles in a list", pane("list", func(p *Pane) { p.Tiles = []Tile{{}} }), "only tiles panes have tiles"},
		{"reports in a list", pane("list", func(p *Pane) { p.Reports = []Report{{}} }), "only report panes have reports"},
		{"a heading in a list", pane("list", func(p *Pane) { p.Header = &Header{} }), "only detail panes have header"},
		{"history in a list", pane("list", func(p *Pane) { p.Annotations = &Annotations{Field: "a", Table: "party"} }), "only detail panes have history or annotations"},
		{"a menu without items", pane("nav", func(p *Pane) { p.Item = nil }), "item: is required for a nav pane"},
		{"a menu item without its label", pane("nav", func(p *Pane) { p.Item.Label = "" }), "item: needs id and label"},
		{"a menu with a row", pane("nav", func(p *Pane) { p.Row = &Row{Primary: "x"} }), "only list and calendar panes have a row"},
		{"a menu that skips", pane("nav", func(p *Pane) { p.Skip = "x" }), "only list panes have a row to skip"},

		{"a calendar without its grid", pane("calendar", func(p *Pane) { p.Calendar = nil }), "calendar: is required for a calendar pane"},
		{"a week of eight days", pane("calendar", func(p *Pane) { p.Calendar.Days = 8 }), "calendar.days: must be 1 to 7, got 8"},
		{"a day that ends before it begins", pane("calendar", func(p *Pane) { p.Calendar.FirstHour = 18 }), "firstHour must come before lastHour"},
		{"hearings of a minute", pane("calendar", func(p *Pane) { p.Calendar.Minutes = 1 }), "calendar.minutes: must be 5 to 480, got 1"},
		{"a week with a question", pane("calendar", func(p *Pane) { p.Source += "?a=b" }), "takes its week as ?week="},
		{"a calendar of nothing", pane("calendar", func(p *Pane) { p.Row = nil }), "is required for a calendar pane"},
		{"a mark on a calendar", pane("calendar", func(p *Pane) { p.Row.Meta = "x" }), "has only primary and secondary"},

		{"a record without a title", pane("detail", func(p *Pane) { p.Header.Title = "" }), "header.title: is required for a detail pane"},
		{"notes about a table in capitals", pane("detail", func(p *Pane) { p.Annotations = &Annotations{Field: "id", Table: "Party"} }), `annotations.table: must be a table name such as court_case, got "Party"`},
		{"a history that says nothing", pane("detail", func(p *Pane) { p.History = &History{Source: "/api/x", Entry: HistoryEntry{At: "at"}} }), "history.entry.what: is required"},
		{"a warning about two things", pane("detail", func(p *Pane) { p.Attention = []Attention{{Rows: "a", When: "b", Text: "x", Icon: "alert"}} }), "attention[0]: needs rows or when, not both"},
		{"a warning without words", pane("detail", func(p *Pane) { p.Attention = []Attention{{Rows: "a", Icon: "alert"}} }), "attention[0].text: is required"},
		{"a message box without words", func(t *testing.T, s *Spec) {
			paneOf(t, s, "detail", func(p *Pane) bool { return p.Compose != nil }).Compose.Placeholder = ""
		}, "compose.placeholder: is required"},
		{"a message that fixes its own text", func(t *testing.T, s *Spec) {
			paneOf(t, s, "detail", func(p *Pane) bool { return p.Compose != nil }).Compose.Input = map[string]string{"text": "x"}
		}, "compose.input.text: must be a lowerCamel name other than"},

		{"a section without a title", section("fields", func(x *Section) { x.Title = "" }), "title: is required"},
		{"facts that hide", section("fields", func(x *Section) { x.HideEmpty = true }), "hideEmpty: is for a table, timeline, or thread"},
		{"facts with a filter", section("fields", func(x *Section) { x.Filter = "a" }), "filter: is for a table"},
		{"a fact without a label", section("fields", func(x *Section) { x.Fields[0].Label = "" }), "fields[0].label: is required"},
		{"a section of another type", section("fields", func(x *Section) { x.Type = "chart" }), `must be fields, table, timeline, thread, or text, got "chart"`},
		{"a table without columns", section("table", func(x *Section) { x.Columns = nil }), "columns: needs at least one column"},
		{"a column too narrow to read", section("table", func(x *Section) {
			x.Columns = []Column{{Label: "a", Value: "{a}"}, {Label: "b", Value: "{b}", Width: 23}}
		}), "columns[1].width: must be between 24 and 400, got 23"},
		{"a column that leans left", section("table", func(x *Section) { x.Columns = []Column{{Label: "a", Value: "{a}", Align: "left"}} }), `columns[0].align: must be start or end, got "left"`},
		{"two columns that fill the rest", section("table", func(x *Section) { x.Columns = []Column{{Label: "a", Value: "{a}"}, {Label: "b", Value: "{b}"}} }), "exactly one column must omit width so it fills the rest, got 2"},
		{"a docket that says nothing", section("timeline", func(x *Section) { x.Entry = nil }), "entry: is required for a timeline, with text"},
		{"a docket with an author", section("timeline", func(x *Section) { x.Entry.Author = "{who}" }), "author, mine, refs, and tag are for thread sections"},
		{"a text without text", section("fields", func(x *Section) { *x = Section{Type: "text", Title: "x"} }), "text: is required"},

		{"tiles without a tile", pane("tiles", func(p *Pane) { p.Tiles = nil }), "a tiles pane needs at least one tile"},
		{"a tile without a title", pane("tiles", func(p *Pane) { p.Tiles[0].Title = "" }), "tiles[0].title: is required"},
		{"a tile of 21 rows", func(t *testing.T, s *Spec) { tileOf(t, s).Limit = 21 }, "limit: must be between 1 and 20, got 21"},
		{"a tile whose rows say nothing", func(t *testing.T, s *Spec) { tileOf(t, s).Item.Primary = "" }, "item.primary: is required"},

		{"no reports", pane("report", func(p *Pane) { p.Reports = nil }), "reports: needs at least one report"},
		{"a report twice", pane("report", func(p *Pane) { p.Reports[1].ID = p.Reports[0].ID }), "duplicate report"},
		{"a report nobody explained", pane("report", func(p *Pane) { p.Reports[0].Description = "" }), "is required (it says what the report counts)"},
		{"a figure without its label", pane("report", func(p *Pane) { p.Reports[0].Stats[0].Label = "" }), "stats[0]: needs a label and a value"},
		{"a chart without a title", pane("report", func(p *Pane) { chartOf(p).Title = "" }), "is required (it names the chart)"},
		{"bars without labels", pane("report", func(p *Pane) { chartOf(p).Label = "" }), ".label: is required"},
		{"four series", pane("report", func(p *Pane) { c := chartOf(p); c.Value, c.Series = "", make([]ChartSeries, 4) }), "draws at most 3 series, got 4"},
		{"a series without a name", pane("report", func(p *Pane) {
			c := chartOf(p)
			c.Value, c.Series = "", []ChartSeries{{Value: "a"}, {Label: "b", Value: "b"}}
		}), "is required (the legend shows it)"},
		{"figures in dollars", pane("report", func(p *Pane) { chartOf(p).Format = "money" }), `format: must be number or percent, got "money"`},

		{"filters beside no list", view(func(v *View) { v.Panes[1].Filters = &ListFilters{OptionsSource: "/api/x"} }), "requires a nav pane followed by a list pane"},
		{"filters without a field", view(func(v *View) { v.Panes[0].Filters = &ListFilters{OptionsSource: "/api/x"} }), "filters.fields: requires at least one field"},
		{"a filter by magic", view(func(v *View) {
			v.Panes[0].Filters = &ListFilters{OptionsSource: "/api/x", Fields: []FilterField{{Name: "a", Label: "A", Field: "a", Type: "like"}}}
		}), "requires a label and type from, to, or select"},
		{"a fixed list's entry without a label", view(func(v *View) { v.Panes[0].Items = []NavEntry{{ID: "a"}} }), "items[0].label: is required"},
		{"a fixed list's entry twice", view(func(v *View) { v.Panes[0].Items = []NavEntry{{ID: "a", Label: "A"}, {ID: "a", Label: "B"}} }), "items[1].id: requires a unique lowerCamel identifier"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadExample(t)
			tc.edit(t, s)
			err := Validate(s)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func tileOf(t *testing.T, s *Spec) *Tile {
	t.Helper()
	p := paneOf(t, s, "tiles", nil)
	for i := range p.Tiles {
		if p.Tiles[i].Source != "" {
			return &p.Tiles[i]
		}
	}
	t.Fatal("no tile with rows")
	return nil
}

func chartOf(p *Pane) *Chart {
	for i := range p.Reports {
		if len(p.Reports[i].Charts) > 0 {
			return &p.Reports[i].Charts[0]
		}
	}
	return nil
}
