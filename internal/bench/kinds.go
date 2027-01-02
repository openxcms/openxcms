package bench

import (
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"openxcms/internal/calendar"
)

// Who may see a kind of record beside the judge.
const (
	choose = "choose" // private unless the judge shares the record
	open   = "open"   // everyone the judge let in
	never  = "never"  // nobody else
)

// Field is one value of a kind of record.
type Field struct {
	Name string `json:"name"`
	// Type: line, text, date, time, integer, fraction, boolean, choice,
	// case, document, hearing, person, url, or record.
	Type     string   `json:"type"`
	Options  []string `json:"options,omitempty"`
	Required bool     `json:"required,omitempty"`
	Default  any      `json:"default,omitempty"`
	// Judge fields are the judge's alone to change; Once fields never change.
	Judge bool `json:"judge,omitempty"`
	Once  bool `json:"once,omitempty"`
}

// Kind is one kind of record on a bench. The checks, the SQL, and the
// page's forms all come from it.
type Kind struct {
	Name   string  `json:"name"`
	Table  string  `json:"-"`
	Share  string  `json:"share"`
	Fields []Field `json:"fields"`
	Sort   string  `json:"-"`
}

func (k *Kind) has(name string) bool {
	return slices.ContainsFunc(k.Fields, func(f Field) bool { return f.Name == name })
}

func f(name, typ string) Field { return Field{Name: name, Type: typ} }
func pick(name, options string) Field {
	return Field{Name: name, Type: "choice", Options: strings.Fields(options)}
}
func (f Field) must() Field    { f.Required = true; return f }
func (f Field) or(v any) Field { f.Default = v; return f }
func (f Field) judge() Field   { f.Judge = true; return f }
func (f Field) once() Field    { f.Once = true; return f }

// Kinds are every kind of record the generic endpoints keep. Calendar marks,
// order drafts, and grants have endpoints of their own beside or instead.
var Kinds = []*Kind{
	{Name: "note", Table: "judge_note", Share: choose, Sort: "created_at DESC", Fields: []Field{
		f("caseId", "case").must().once(), pick("kind", "note bookmark highlight").or("note").must().once(), f("hearingId", "hearing").once(), f("document", "document").once(),
		f("documentTitle", "line").once(), f("page", "integer"), f("x", "fraction").once(), f("y", "fraction").once(), f("w", "fraction").once(), f("h", "fraction").once(),
		pick("color", "yellow green blue pink"), f("body", "text")}},
	{Name: "folder", Table: "judge_folder", Share: choose, Sort: "place, name", Fields: []Field{f("name", "line").must(), f("place", "integer").or(0)}},
	{Name: "folderItem", Table: "judge_folder_item", Share: choose, Sort: "created_at", Fields: []Field{
		f("folderId", "record").must().once(), f("caseId", "case").must().once(), f("document", "document").once(), f("documentTitle", "line").once()}},
	{Name: "work", Table: "judge_work", Share: choose, Sort: "status DESC, due_on NULLS LAST, created_at", Fields: []Field{
		f("title", "line").must(), f("kind", "line").or("Other").must(), pick("priority", "low normal high urgent").or("normal").must(), pick("status", "open done").or("open").must(),
		f("caseId", "case"), f("document", "document").once(), f("documentTitle", "line").once(), f("dueOn", "date"), f("pausedUntil", "date"), f("assignedTo", "person"), f("detail", "text")}},
	{Name: "advisement", Table: "judge_advisement", Share: choose, Sort: "taken_on", Fields: []Field{
		f("caseId", "case").must().once(), f("matter", "line").must(), f("takenOn", "date").must(), f("days", "integer").or(60).must(), f("waitingFor", "line"),
		f("reason", "text"), f("expectedOn", "date"), f("decidedOn", "date"), f("decision", "line")}},
	{Name: "watch", Table: "judge_watch", Share: never, Sort: "created_at", Fields: []Field{f("caseId", "case").must().once(), f("seenEntry", "integer").or(0)}},
	{Name: "phrase", Table: "judge_phrase", Share: choose, Sort: "category NULLS FIRST, name", Fields: []Field{f("name", "line").must(), f("category", "line"), f("body", "text").must()}},
	{Name: "link", Table: "judge_link", Share: choose, Sort: "name", Fields: []Field{f("name", "line").must(), f("url", "url").must()}},
	{Name: "recusal", Table: "judge_recusal", Share: never, Sort: "name", Fields: []Field{f("name", "line").must(), f("reason", "text")}},
	{Name: "block", Table: "judge_block", Share: open, Sort: "starts_on, start_time", Fields: []Field{
		f("title", "line").must(), pick("kind", "chambers hearings trial away other").or("chambers").must(), f("startsOn", "date").must(), f("startTime", "time").must(), f("endTime", "time").must(),
		pick("repeats", "none weekly biweekly").or("none").must(), f("untilOn", "date"), f("capacity", "integer"), f("note", "text")}},
	{Name: "draft", Table: "judge_draft", Share: open, Sort: "created_at", Fields: []Field{
		f("caseId", "case").must().once(), f("packet", "line").must().once(), f("title", "line").must(), f("forms", "forms").must(), f("stamp", "line"), f("lang", "line"),
		pick("status", "preparing ready returned signed").or("preparing").must(), f("reason", "text"), f("commandId", "line").judge()}},
	{Name: "grant", Table: "judge_grant", Share: never, Sort: "created_at", Fields: []Field{f("userId", "person").must().once(), f("mayChange", "boolean").or(false), f("untilOn", "date")}},
}

func kindOf(name string) *Kind {
	for _, k := range Kinds {
		if k.Name == name {
			return k
		}
	}
	return nil
}

func column(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func camel(col string) string {
	parts := strings.Split(col, "_")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

var (
	reCase     = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)
	reDocument = regexp.MustCompile(`^/api/v1/(cases/[A-Za-z0-9_.-]{1,80}/documents|filings/[A-Za-z0-9_.-]{1,80}/items)/[A-Za-z0-9-]{1,60}$`)
	reTime     = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
)

// value checks one value a person sent and returns what the column takes.
// An empty value clears the field.
func (f Field) value(raw any) (any, bool) {
	s, isText := raw.(string)
	s = strings.TrimSpace(s)
	if raw == nil || (isText && s == "") {
		return nil, !f.Required
	}
	limit := 300
	switch f.Type {
	case "boolean":
		b, ok := raw.(bool)
		return b, ok
	case "integer":
		n, ok := raw.(json.Number)
		if !ok {
			return nil, false
		}
		i, err := n.Int64()
		return i, err == nil && i >= 0 && i <= math.MaxInt32
	case "fraction":
		n, ok := raw.(json.Number)
		if !ok {
			return nil, false
		}
		v, err := n.Float64()
		return v, err == nil && v >= 0 && v <= 1
	case "forms":
		list, ok := raw.([]any)
		if !ok || len(list) == 0 || len(list) > 10 {
			return nil, false
		}
		b, err := json.Marshal(list)
		return string(b), err == nil
	}
	if !isText || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return nil, false
	}
	switch f.Type {
	case "text":
		limit = 8000
	case "date":
		_, err := calendar.ParseDate(s)
		return s, err == nil
	case "time":
		return s, reTime.MatchString(s)
	case "choice":
		return s, slices.Contains(f.Options, s)
	case "case", "hearing":
		return s, reCase.MatchString(s)
	case "document":
		return s, reDocument.MatchString(s)
	case "person", "record":
		id, err := uuid.Parse(s)
		return id.String(), err == nil
	case "url":
		u, err := url.Parse(s)
		return s, err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && len(s) <= 1000 && !strings.ContainsAny(s, " \t\r\n")
	}
	return s, utf8.RuneCountInString(s) <= limit
}

// Occurs reports whether a repeating block falls on a day.
func Occurs(starts, day calendar.Date, repeats string, until *calendar.Date) bool {
	n := starts.DaysUntil(day)
	if n < 0 || (until != nil && until.Before(day)) {
		return false
	}
	switch repeats {
	case "weekly":
		return n%7 == 0
	case "biweekly":
		return n%14 == 0
	}
	return n == 0
}

// Hours of a day as a block names them, to compare with a hearing's start.
func clock(t time.Time) string { return t.Format("15:04") }
