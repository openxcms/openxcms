// Package uigen reads a UI specification (docs/ui-specification.md) and
// generates the SVG-in-HTML front end from it.
package uigen

import (
	"bytes"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Spec is one UI specification file (*.ui.yaml), format version 1.
type Spec struct {
	UISpec   int                `yaml:"uiSpec" json:"uiSpec"`
	App      App                `yaml:"app" json:"app"`
	Theme    string             `yaml:"theme" json:"theme"`
	Tokens   map[string]string  `yaml:"tokens" json:"tokens,omitempty"`
	Shell    Shell              `yaml:"shell" json:"shell"`
	Commands map[string]Command `yaml:"commands" json:"commands"`
	Views    map[string]View    `yaml:"views" json:"views"`
}

// App identifies the application and the court settings used for formatting.
type App struct {
	ID          string `yaml:"id" json:"id"`
	ProductName string `yaml:"productName" json:"productName"`
	Title       string `yaml:"title" json:"title"`
	Lang        string `yaml:"lang" json:"lang"`
	TimeZone    string `yaml:"timeZone" json:"timeZone"`
	Currency    string `yaml:"currency" json:"currency"`
	// HomeHref, if set, makes the logo and product name a link to this address.
	HomeHref string `yaml:"homeHref" json:"homeHref,omitempty"`
	// Logo, if set, is an image under assets/ drawn as the 24×24 product mark
	// in place of the built-in one, for example "assets/logo.png".
	Logo string `yaml:"logo" json:"logo,omitempty"`
}

// Shell is the frame around every view: menu bar, icon rail, and status bar.
type Shell struct {
	MenuBar    []Menu     `yaml:"menuBar" json:"menuBar"`
	Search     *Search    `yaml:"search" json:"search,omitempty"`
	User       *User      `yaml:"user" json:"user,omitempty"`
	Rail       []RailItem `yaml:"rail" json:"rail"`
	RailBottom []RailItem `yaml:"railBottom" json:"railBottom,omitempty"`
	// Bookmarks are the user's own marks on records: the Bookmark command
	// toggles the record of a detail pane with a bookmark, and the list feeds
	// a dashboard tile.
	Bookmarks *Bookmarks `yaml:"bookmarks" json:"bookmarks,omitempty"`
	StatusBar *StatusBar `yaml:"statusBar" json:"statusBar,omitempty"`
}

// Menu is one text menu in the menu bar.
type Menu struct {
	ID    string     `yaml:"id" json:"id"`
	Label string     `yaml:"label" json:"label"`
	Items []MenuItem `yaml:"items" json:"items"`
}

// MenuItem is a command reference or a separator.
type MenuItem struct {
	Command   string `yaml:"command" json:"command,omitempty"`
	Separator bool   `yaml:"separator" json:"separator,omitempty"`
}

// Search is the search box in the menu bar. With a lookup it shows results
// on every keypress; choosing one opens it with Open.
type Search struct {
	Placeholder string  `yaml:"placeholder" json:"placeholder"`
	Command     string  `yaml:"command" json:"command,omitempty"`
	Lookup      *Lookup `yaml:"lookup" json:"lookup,omitempty"`
	Open        []Open  `yaml:"open" json:"open,omitempty"`
}

// Lookup is an instant search: Source contains {query} and returns an array
// of results, drawn with the templates below.
type Lookup struct {
	Source   string `yaml:"source" json:"source"`
	Title    string `yaml:"title" json:"title"`
	Subtitle string `yaml:"subtitle" json:"subtitle,omitempty"`
	Kind     string `yaml:"kind" json:"kind,omitempty"`
	Icon     string `yaml:"icon" json:"icon,omitempty"`
	Empty    string `yaml:"empty" json:"empty,omitempty"`
}

// Open shows an item in a view: it selects the item, identified by ID (a
// template), in the given pane, which loads the panes to its right. Where a
// list of Open is allowed, the first whose When matches the item is used.
type Open struct {
	When *Match `yaml:"when" json:"when,omitempty"`
	View string `yaml:"view" json:"view"`
	Pane string `yaml:"pane" json:"pane"`
	ID   string `yaml:"id" json:"id"`
}

// Match is true when the item's Field equals Equals.
type Match struct {
	Field  string `yaml:"field" json:"field"`
	Equals string `yaml:"equals" json:"equals"`
}

// User is the signed-in user's avatar at the right of the menu bar.
type User struct {
	Source   string `yaml:"source" json:"source"`
	Label    string `yaml:"label" json:"label"`
	Initials string `yaml:"initials" json:"initials"`
	// Avatar is a template for the image URL. Initials show when it is empty or fails to load.
	Avatar string `yaml:"avatar" json:"avatar,omitempty"`
	// DevSwitch lets a developer switch users by clicking the avatar. It is
	// generated only in development builds (OPENXCMS_ENV=DEV).
	DevSwitch *DevSwitch `yaml:"devSwitch" json:"devSwitch,omitempty"`
}

// DevSwitch lists development users and signs in as one of them.
type DevSwitch struct {
	Source  string `yaml:"source" json:"source"`   // GET: the users to choose from
	Session string `yaml:"session" json:"session"` // POST {userId}: sign in as that user
	ID      string `yaml:"id" json:"id"`           // template for a user's id
	Detail  string `yaml:"detail" json:"detail,omitempty"`
}

// RailItem is one icon in the left rail. It opens a view or runs a command.
type RailItem struct {
	ID      string     `yaml:"id" json:"id"`
	Icon    string     `yaml:"icon" json:"icon"`
	Label   string     `yaml:"label" json:"label"`
	View    string     `yaml:"view" json:"view,omitempty"`
	Command string     `yaml:"command" json:"command,omitempty"`
	Badge   *RailBadge `yaml:"badge" json:"badge,omitempty"`
}

// RailBadge shows a count, such as unread notices, on a rail icon. It reloads
// when the server reports its source changed.
type RailBadge struct {
	Source string `yaml:"source" json:"source"`
	Value  string `yaml:"value" json:"value"`
}

// StatusBar is the strip at the bottom of the window.
type StatusBar struct {
	Source string       `yaml:"source" json:"source,omitempty"`
	Left   []StatusItem `yaml:"left" json:"left,omitempty"`
	Right  []StatusItem `yaml:"right" json:"right,omitempty"`
}

// StatusItem is one text item in the status bar.
type StatusItem struct {
	Icon string `yaml:"icon" json:"icon,omitempty"`
	Text string `yaml:"text" json:"text"`
	Tone string `yaml:"tone" json:"tone,omitempty"`
}

// FormLink opens a packet of the court forms page (cmd/formgen): href is
// the forms page, packet a packet code, and values the shared answers to
// fill in (by shared key, such as case.number), each a template bound to
// the item selected in the enabledWhen pane.
type FormLink struct {
	Href   string            `yaml:"href" json:"href"`
	Packet string            `yaml:"packet" json:"packet,omitempty"`
	Values map[string]string `yaml:"values" json:"values,omitempty"`
}

// Command is something a user can do. Exactly one of View, Action, or API is set.
type Command struct {
	Label    string `yaml:"label" json:"label"`
	Icon     string `yaml:"icon" json:"icon,omitempty"`
	Shortcut string `yaml:"shortcut" json:"shortcut,omitempty"`
	View     string `yaml:"view" json:"view,omitempty"`
	Action   string `yaml:"action" json:"action,omitempty"`
	API      string `yaml:"api" json:"api,omitempty"`
	// Href opens a page in a new tab, such as the court forms page. It is a
	// relative path, a site path, or an https:// address.
	Href string `yaml:"href" json:"href,omitempty"`
	// Form opens a court packet on the forms page in a new tab, with
	// answers filled in from the selected record, such as an account
	// filed into the selected case.
	Form    *FormLink `yaml:"form" json:"form,omitempty"`
	Confirm string    `yaml:"confirm" json:"confirm,omitempty"`
	// Quiet commands show no "sent" or "done" toasts, only failures.
	Quiet       bool       `yaml:"quiet" json:"quiet,omitempty"`
	EnabledWhen *Condition `yaml:"enabledWhen" json:"enabledWhen,omitempty"`
	// Input holds fixed values sent with the command, such as table: task.
	Input map[string]string `yaml:"input" json:"input,omitempty"`
	// Annotate makes an api command open a form of the detail pane's fields;
	// it sends the changed ones as input "changes": [{ column, value }].
	Annotate bool `yaml:"annotate" json:"annotate,omitempty"`
	// Dialog asks for input before an api command is sent.
	Dialog *Dialog `yaml:"dialog" json:"dialog,omitempty"`
	// Effect says what kind of record an api command creates, deletes, or
	// edits, so that roles can allow it (see Roles and docs/roles.md).
	Effect *Effect `yaml:"effect" json:"effect,omitempty"`
	// Each sends the api command once for every row of a list pane that
	// meets the condition, such as each hearing still scheduled on a
	// calendar. Every one is a command of its own, with its own outcome.
	Each *Condition `yaml:"each" json:"each,omitempty"`
}

// Effect is what a command does to records: create or delete a record of an
// object type, or edit some of its fields.
type Effect struct {
	Object string   `yaml:"object" json:"object"`
	Action string   `yaml:"action" json:"action"` // create, delete, or edit
	Fields []string `yaml:"fields" json:"fields,omitempty"`
}

// Dialog is a small form shown before a command is sent. Its field values
// are added to the command input under each field's name.
type Dialog struct {
	Title  string        `yaml:"title" json:"title"`
	Submit string        `yaml:"submit" json:"submit"`
	Fields []DialogField `yaml:"fields" json:"fields"`
}

// DialogField is one input in a Dialog. A textarea sends text; a recipients
// field sends a list of the chosen lookup results, as { kind, id }.
type DialogField struct {
	Name        string         `yaml:"name" json:"name"`
	Type        string         `yaml:"type" json:"type"` // text, textarea, recipients, date, choice, checks, or hidden
	Label       string         `yaml:"label" json:"label"`
	Placeholder string         `yaml:"placeholder" json:"placeholder,omitempty"`
	Hint        string         `yaml:"hint" json:"hint,omitempty"`
	Required    bool           `yaml:"required" json:"required,omitempty"`
	Lookup      *Lookup        `yaml:"lookup" json:"lookup,omitempty"`
	Options     []ChoiceOption `yaml:"options" json:"options,omitempty"`         // a choice's fixed options
	OptionsFrom *OptionsFrom   `yaml:"optionsFrom" json:"optionsFrom,omitempty"` // or its options from a shown record
	// ValueFrom starts a text, textarea, or hidden field with a value of a
	// record, for a form that changes it. The field is then always sent, so
	// it can be emptied.
	ValueFrom *ValueFrom `yaml:"valueFrom" json:"valueFrom,omitempty"`
}

// ValueFrom names a value of the record a detail pane of the view shows, or
// of the API path source. The record is read again when the dialog opens.
type ValueFrom struct {
	Pane   string `yaml:"pane" json:"pane,omitempty"`
	Source string `yaml:"source" json:"source,omitempty"`
	Field  string `yaml:"field" json:"field"`
}

// ChoiceOption is one fixed option of a choice field: the value sent, and
// its label.
type ChoiceOption struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label" json:"label"`
}

// OptionsFrom draws a choice field's options from the record a pane of the
// current view shows: one option per element of its rows array, such as
// the open deadlines of the selected case.
type OptionsFrom struct {
	Pane string `yaml:"pane" json:"pane,omitempty"` // a detail pane of the view
	// Source is an API path to read instead of a pane, for a form that is
	// about no selected record.
	Source string `yaml:"source" json:"source,omitempty"`
	Rows   string `yaml:"rows" json:"rows"`   // field path to an array in its record
	Value  string `yaml:"value" json:"value"` // template for the value sent
	Label  string `yaml:"label" json:"label"` // template for the option's label
	Empty  string `yaml:"empty" json:"empty"` // shown when there are none
	// Selected is a row field that is true for what the record has now, and
	// Group one that heads the rows of a checks field.
	Selected string `yaml:"selected" json:"selected,omitempty"`
	Group    string `yaml:"group" json:"group,omitempty"`
}

// Condition enables a command only when a pane has a selection that matches.
type Condition struct {
	Pane   string   `yaml:"pane" json:"pane"`
	Field  string   `yaml:"field" json:"field,omitempty"`
	In     []string `yaml:"in" json:"in,omitempty"`
	Truthy bool     `yaml:"truthy" json:"truthy,omitempty"`
	// Permission also requires the signed-in user to hold this right
	// (the "permissions" list of the user source).
	Permission string `yaml:"permission" json:"permission,omitempty"`
}

// View is one screen opened from the rail: a bar above a row of panes. The
// bar holds the view's search box, its command buttons, or both; a view with
// neither has no bar.
type View struct {
	Label      string   `yaml:"label" json:"label"`
	CommandBar []string `yaml:"commandBar" json:"commandBar"`
	// Search is a search box for the view's own kind of record, such as
	// cases in Cases. It works as the menu bar's search, with a lookup and
	// where to open a result.
	Search *Search `yaml:"search" json:"search,omitempty"`
	Panes  []Pane  `yaml:"panes" json:"panes"`
}

// Pane is one column of a view. Type is nav, list, calendar, detail,
// tiles, or report.
type Pane struct {
	ID       string       `yaml:"id" json:"id"`
	Type     string       `yaml:"type" json:"type"`
	Label    string       `yaml:"label" json:"label"`
	Width    int          `yaml:"width" json:"width,omitempty"`
	Source   string       `yaml:"source" json:"source"`
	GroupBy  string       `yaml:"groupBy" json:"groupBy,omitempty"`
	Empty    string       `yaml:"empty" json:"empty,omitempty"`
	Item     *NavItem     `yaml:"item" json:"item,omitempty"`
	Filters  *ListFilters `yaml:"filters" json:"filters,omitempty"`
	Row      *Row         `yaml:"row" json:"row,omitempty"`
	Header   *Header      `yaml:"header" json:"header,omitempty"`
	Actions  []string     `yaml:"actions" json:"actions,omitempty"`
	Sections []Section    `yaml:"sections" json:"sections,omitempty"`
	Compose  *Compose     `yaml:"compose" json:"compose,omitempty"`
	// History lists a detail record's changes; choosing one shows the record
	// as it was then (the source is reloaded with ?asOf=<instant>).
	History *History `yaml:"history" json:"history,omitempty"`
	// Annotations shows annotated values in place of field values, and lets
	// an annotate command change them.
	Annotations *Annotations `yaml:"annotations" json:"annotations,omitempty"`
	// Tiles are the cards of a tiles (dashboard) pane.
	Tiles []Tile `yaml:"tiles" json:"tiles,omitempty"`
	// Bookmark names the record the view's Bookmark command marks (see
	// Shell.Bookmarks).
	Bookmark *PaneBookmark `yaml:"bookmark" json:"bookmark,omitempty"`
	// Object names the record type a detail or list pane shows, such as
	// court_case, so that roles' field rules apply to it.
	Object string `yaml:"object" json:"object,omitempty"`
	// Calendar lays a calendar pane's items out on a week grid.
	Calendar *CalendarGrid `yaml:"calendar" json:"calendar,omitempty"`
	// Items are a nav pane's entries given in the spec, in place of a
	// source, such as the reports a Reports view lists.
	Items []NavEntry `yaml:"items" json:"items,omitempty"`
	// Reports are a report pane's reports, one for each item of the nav
	// pane before it, by id. The source answers the selected report.
	Reports []Report `yaml:"reports" json:"reports,omitempty"`
	// Skip is a list row's field; the nextItem action passes over rows where
	// it is true, such as tasks the user set aside.
	Skip string `yaml:"skip" json:"skip,omitempty"`
	// SectionBar shows a detail pane's sections above it, as buttons that
	// lead to each one, with how many rows it has.
	SectionBar bool `yaml:"sectionBar" json:"sectionBar,omitempty"`
	// Attention lists what to act on first, above a detail pane's sections.
	Attention []Attention `yaml:"attention" json:"attention,omitempty"`
}

// Attention is one kind of line at the top of a record: one for each
// element of Rows, such as the overdue deadlines, or one for the record
// itself when the field When is true. Text is bound against that element or
// the record, and Open leads to the related record.
type Attention struct {
	Rows string `yaml:"rows" json:"rows,omitempty"`
	When string `yaml:"when" json:"when,omitempty"`
	Text string `yaml:"text" json:"text"`
	Icon string `yaml:"icon" json:"icon"`
	Tone string `yaml:"tone" json:"tone,omitempty"`
	Open []Open `yaml:"open" json:"open,omitempty"`
}

// NavEntry is one entry of a nav pane with fixed items. Group is the
// heading it is listed under, with the pane's groupBy: group.
type NavEntry struct {
	ID    string `yaml:"id" json:"id"`
	Label string `yaml:"label" json:"label"`
	Group string `yaml:"group" json:"group,omitempty"`
	Icon  string `yaml:"icon" json:"icon,omitempty"`
}

// Report is one report of a report pane (ADR 0042). Each report can be
// viewed as a dashboard, its stats and charts, or as a listing, a table of
// its rows; the user switches between them, and may download the listing.
// Its title is the nav entry's label.
type Report struct {
	ID          string  `yaml:"id" json:"id"`
	Description string  `yaml:"description" json:"description"`
	Stats       []Stat  `yaml:"stats" json:"stats"`
	Charts      []Chart `yaml:"charts" json:"charts,omitempty"`
	// Listing is a table section: its title, the field path of its rows,
	// and its columns, which may open the record a row names.
	Listing Section `yaml:"listing" json:"listing"`
}

// Stat is one figure of a report's dashboard, such as "Active cases". Its
// value is a template, such as "{stats.rate|percent}"; an empty value is
// shown as a dash.
type Stat struct {
	Label string `yaml:"label" json:"label"`
	Value string `yaml:"value" json:"value"`
	Hint  string `yaml:"hint" json:"hint,omitempty"` // a short line under the figure
	Tone  string `yaml:"tone" json:"tone,omitempty"`
}

// Chart is a bar chart of a report's dashboard. Bars run across, one per
// point, with its label and value; columns stand up, one per point, as a
// time series does. Items is the field path of the points; Value the field
// of each point's value, or Series several values, each drawn in its own
// color with a legend.
type Chart struct {
	Title  string        `yaml:"title" json:"title"`
	Type   string        `yaml:"type" json:"type"` // bars or columns
	Items  string        `yaml:"items" json:"items"`
	Label  string        `yaml:"label" json:"label"`
	Value  string        `yaml:"value" json:"value,omitempty"`
	Series []ChartSeries `yaml:"series" json:"series,omitempty"`
	// Format formats each value: number (the default) or percent.
	Format string `yaml:"format" json:"format,omitempty"`
}

// ChartSeries is one value of each point of a chart with several.
type ChartSeries struct {
	Label string `yaml:"label" json:"label"`
	Value string `yaml:"value" json:"value"`
}

// CalendarGrid is a calendar pane: a week of days by hours, with each item
// placed at its start. The source answers { week, items } for the week
// given as ?week=YYYY-MM-DD (its first day), or for the current week
// without it. Items are chosen like a list's rows, by their id.
type CalendarGrid struct {
	Start     string `yaml:"start" json:"start"`           // field path to each item's start instant
	Color     string `yaml:"color" json:"color,omitempty"` // field path to what an item's color stands for, such as its type
	Days      int    `yaml:"days" json:"days"`             // days shown from the week's first, 1 to 7
	FirstHour int    `yaml:"firstHour" json:"firstHour"`   // the first hour row, 0 to 23
	LastHour  int    `yaml:"lastHour" json:"lastHour"`     // the hour the grid ends, after firstHour
	Minutes   int    `yaml:"minutes" json:"minutes"`       // how long an item is drawn, in minutes
}

// History is a detail pane's change list.
type History struct {
	Source string       `yaml:"source" json:"source"`
	Entry  HistoryEntry `yaml:"entry" json:"entry"`
}

// HistoryEntry draws one change: when, who made it, and what changed.
type HistoryEntry struct {
	When string `yaml:"when" json:"when"`
	Who  string `yaml:"who" json:"who"`
	What string `yaml:"what" json:"what"`
	At   string `yaml:"at" json:"at"` // field path of the change's instant, sent as asOf
}

// Annotations says where a detail record's annotations are and which table
// they are stored against. The data at Field maps a field path to
// { value, by, at, recorded }.
type Annotations struct {
	Field string `yaml:"field" json:"field"`
	Table string `yaml:"table" json:"table"`
}

// Bookmarks is the user's bookmark list (Source, an array of
// { table, row, ... }) and the api command that sets one (Command), sent
// with { table, row, on }.
type Bookmarks struct {
	Source  string `yaml:"source" json:"source"`
	Command string `yaml:"command" json:"command"`
}

// PaneBookmark says what record the view's Bookmark command marks: the
// table it is stored against and the record's id, a template naming an
// earlier pane's selection such as "{list.selected.id}".
type PaneBookmark struct {
	Table string `yaml:"table" json:"table"`
	ID    string `yaml:"id" json:"id"`
}

// Tile is one card of a dashboard: a short list from its own source.
type Tile struct {
	ID     string `yaml:"id" json:"id"`
	Title  string `yaml:"title" json:"title"`
	Icon   string `yaml:"icon" json:"icon,omitempty"`
	View   string `yaml:"view" json:"view,omitempty"` // the title opens this view
	Source string `yaml:"source" json:"source"`
	Limit  int    `yaml:"limit" json:"limit,omitempty"`
	Empty  string `yaml:"empty" json:"empty,omitempty"`
	// GroupBy names a field of each item; items are shown under a heading
	// for each value, indented, in the order the source gives them.
	GroupBy string   `yaml:"groupBy" json:"groupBy,omitempty"`
	Item    TileItem `yaml:"item" json:"item"`
	Open    []Open   `yaml:"open" json:"open,omitempty"`
	// Commands makes the tile a card of buttons for everyday processes, such
	// as New filing, in place of a list: a tile has a source and item, or
	// commands. Each command must work without a selected record (it opens
	// a view, runs a built-in action, or opens a page). Buttons for commands
	// the user's roles do not allow are left out, and so is a tile with none.
	Commands []string `yaml:"commands" json:"commands,omitempty"`
}

// TileItem binds one line of a tile.
type TileItem struct {
	Primary   string `yaml:"primary" json:"primary"`
	Secondary string `yaml:"secondary" json:"secondary,omitempty"`
	Meta      string `yaml:"meta" json:"meta,omitempty"`
	Icon      string `yaml:"icon" json:"icon,omitempty"`
	Bold      string `yaml:"bold" json:"bold,omitempty"`
}

// Compose is a text box at the bottom of a detail pane. Enter sends its text
// as the command's input field "text".
type Compose struct {
	Placeholder string            `yaml:"placeholder" json:"placeholder"`
	Command     string            `yaml:"command" json:"command"`
	Attach      *Attach           `yaml:"attach" json:"attach,omitempty"`
	Input       map[string]string `yaml:"input" json:"input,omitempty"` // fixed values sent with the text, such as table: court_case
}

// Attach adds a (+) button that looks up items to send with the text as
// references (the command input's "references" array).
type Attach struct {
	Label  string `yaml:"label" json:"label"`
	Lookup Lookup `yaml:"lookup" json:"lookup"`
}

// ListFilters narrows the navigation counts and the following list.
type ListFilters struct {
	OptionsSource string        `yaml:"optionsSource" json:"optionsSource"`
	Fields        []FilterField `yaml:"fields" json:"fields"`
}

type FilterField struct {
	Name  string `yaml:"name" json:"name"` // query parameter
	Label string `yaml:"label" json:"label"`
	Field string `yaml:"field" json:"field"` // record field and options key
	Type  string `yaml:"type" json:"type"`   // from, to, or select
}

// NavItem binds a folder-style navigation entry to its data.
type NavItem struct {
	ID    string `yaml:"id" json:"id"`
	Label string `yaml:"label" json:"label"`
	Count string `yaml:"count" json:"count,omitempty"`
	Icon  string `yaml:"icon" json:"icon,omitempty"`
}

// Row binds one list row (Outlook message-list style) to its data.
type Row struct {
	Primary   string  `yaml:"primary" json:"primary"`
	Secondary string  `yaml:"secondary" json:"secondary,omitempty"`
	Preview   string  `yaml:"preview" json:"preview,omitempty"`
	Meta      string  `yaml:"meta" json:"meta,omitempty"`
	Bold      string  `yaml:"bold" json:"bold,omitempty"`
	Flags     []Flag  `yaml:"flags" json:"flags,omitempty"`
	Badges    []Badge `yaml:"badges" json:"badges,omitempty"`
}

// Flag is a small icon shown on a row when a field is truthy.
type Flag struct {
	When  string `yaml:"when" json:"when"`
	Icon  string `yaml:"icon" json:"icon"`
	Tone  string `yaml:"tone" json:"tone,omitempty"`
	Label string `yaml:"label" json:"label"`
}

// Badge is a short text pill, shown when When is empty or truthy.
type Badge struct {
	Text string `yaml:"text" json:"text"`
	Tone string `yaml:"tone" json:"tone,omitempty"`
	When string `yaml:"when" json:"when,omitempty"`
}

// Header is the top of a detail (reading) pane.
type Header struct {
	Title    string  `yaml:"title" json:"title"`
	Subtitle string  `yaml:"subtitle" json:"subtitle,omitempty"`
	Chips    []Badge `yaml:"chips" json:"chips,omitempty"`
}

// Section is one block of a detail pane: fields, table, timeline, or text.
type Section struct {
	Type    string   `yaml:"type" json:"type"`
	Title   string   `yaml:"title" json:"title"`
	Fields  []Field  `yaml:"fields" json:"fields,omitempty"`
	Rows    string   `yaml:"rows" json:"rows,omitempty"`
	Columns []Column `yaml:"columns" json:"columns,omitempty"`
	Items   string   `yaml:"items" json:"items,omitempty"`
	Entry   *Entry   `yaml:"entry" json:"entry,omitempty"`
	Text    string   `yaml:"text" json:"text,omitempty"`
	Empty   string   `yaml:"empty" json:"empty,omitempty"` // shown when a thread has no entries
	// HideEmpty leaves out a table, timeline, or thread without rows, such
	// as the charges of a case that is not criminal.
	HideEmpty bool `yaml:"hideEmpty" json:"hideEmpty,omitempty"`
	// Filter names a box that narrows a table's rows by their text, beside
	// a button for the newest rows first, which the browser remembers.
	Filter string `yaml:"filter" json:"filter,omitempty"`
}

// Field is one label and value in a fields section. With Open, the value
// is a link to the related record, such as a hearing's case.
type Field struct {
	Label string `yaml:"label" json:"label"`
	Value string `yaml:"value" json:"value"`
	Open  []Open `yaml:"open" json:"open,omitempty"`
}

// Column is one column of a table section.
type Column struct {
	Label string `yaml:"label" json:"label"`
	Value string `yaml:"value" json:"value"`
	Width int    `yaml:"width" json:"width,omitempty"`
	Align string `yaml:"align" json:"align,omitempty"`
	// Href makes the cell a link that opens in a new tab, such as a filed
	// document. The bound value must be an API path (/api/...).
	Href string `yaml:"href" json:"href,omitempty"`
	// Open makes the cell a link to the related record, bound against the
	// row: a party's case opens in Cases. Where the target's id binds to
	// nothing, the cell is plain text.
	Open []Open `yaml:"open" json:"open,omitempty"`
}

// Entry binds one timeline or thread entry. Author and Mine are for threads:
// Mine is a field path; when truthy the message is drawn as the viewer's own.
type Entry struct {
	When   string `yaml:"when" json:"when"`
	Text   string `yaml:"text" json:"text"`
	Author string `yaml:"author" json:"author,omitempty"`
	Mine   string `yaml:"mine" json:"mine,omitempty"`
	Refs   *Refs  `yaml:"refs" json:"refs,omitempty"`
	// Tag marks an entry, such as a flag, next to its author and time.
	Tag string `yaml:"tag" json:"tag,omitempty"`
}

// Refs draws the references attached to a thread message as chips that open them.
type Refs struct {
	Items string `yaml:"items" json:"items"` // field path to an array
	Label string `yaml:"label" json:"label"` // template for each chip
	Icon  string `yaml:"icon" json:"icon,omitempty"`
	Open  []Open `yaml:"open" json:"open,omitempty"`
}

// Load reads and strictly decodes a spec file. Unknown keys are errors.
func Load(path string) (*Spec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse strictly decodes a spec from YAML.
func Parse(data []byte) (*Spec, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var s Spec
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("parse spec: %w", err)
	}
	return &s, nil
}
