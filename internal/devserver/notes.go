package devserver

import (
	"net/http"
	"openxcms/internal/devdata"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// notesConv is the Messages view's "Recent notes" conversation.
const notesConv = "notes"

// note is a user_note row: free text attached to a row of another table.
// A flag is a note with Flag set; To lists the users and groups it is
// flagged to, and an empty To means all users.
type note struct {
	ID, Table, Row, Body, UserID string
	At                           time.Time
	Flag                         bool
	To                           []recipient
	Bookmark                     bool // a bookmark: no text, seen only by its author (bookmarks.go)
}

type threadNote struct {
	Author string    `json:"author"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	Mine   bool      `json:"mine"`
	Tag    string    `json:"tag,omitempty"`
}

func me(s *Server, r *http.Request) string { return s.current(r).UserID }

// unseenNotes counts notes by other users that the viewer has not seen. Caller holds mu.
func (s *Server) unseenNotes(viewer string) int {
	n := 0
	for _, nt := range s.notes {
		if nt.UserID != viewer && !s.noteSeen[viewer+"/"+nt.ID] && s.hasRow(viewer, nt.Table, nt.Row) && s.notifies(nt, viewer) {
			n++
		}
	}
	return n
}

// notesFor returns the notes on one row, oldest first, and marks them seen
// by the viewer. changed reports whether any were newly seen.
func (s *Server) notesFor(table, row, viewer string, through time.Time) (out []threadNote, changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out = []threadNote{}
	for _, nt := range s.notes {
		if nt.Table != table || nt.Row != row || nt.At.After(through) {
			continue
		}
		author, _ := s.userByID(nt.UserID)
		out = append(out, threadNote{author.DisplayName, nt.Body, nt.At, nt.UserID == viewer, s.tagOf(nt)})
		if key := viewer + "/" + nt.ID; !s.noteSeen[key] {
			s.noteSeen[key] = true
			changed = true
		}
	}
	return out, changed
}

func (s *Server) hasRow(viewer, table, row string) bool {
	r := s.recordsFor(viewer)
	switch table {
	case "court_case":
		return s.caseVisible(viewer, row)
	case "party":
		_, ok := r.parties[row]
		return ok
	case "task":
		_, ok := s.tasks.get(row, viewer)
		return ok
	case "hearing":
		_, ok := s.hearings[row]
		return ok
	case "account":
		_, ok := s.accounts[row]
		return ok
	}
	return false
}

func (s *Server) rowRef(viewer, table, row string) (reference, bool) {
	r := s.recordsFor(viewer)
	switch table {
	case "court_case":
		if c, ok := s.cases.get(row, viewer); ok {
			return reference{Kind: "case", KindLabel: "Case", ID: c.ID, Title: c.Number + " · " + c.Caption, CaseID: c.ID, Icon: "folder"}, true
		}
		return r.lookupRef("case", row)
	case "party":
		return r.lookupRef("party", row)
	case "task":
		t, ok := s.tasks.get(row, viewer)
		return reference{Kind: "task", KindLabel: "Task", ID: row, Title: t.Title, Icon: "inbox"}, ok
	case "hearing":
		if hr, ok := s.hearings[row]; ok {
			return reference{Kind: "hearing", KindLabel: "Hearing", ID: row, Title: hr.Title, Icon: "calendar"}, true
		}
		if d, ok := s.sessionHearingDetail(row, viewer); ok { // set in this session
			return reference{Kind: "hearing", KindLabel: "Hearing", ID: row, Title: d["hearingType"].(string) + " · " + d["caseCaption"].(string), Icon: "calendar"}, true
		}
		return reference{}, false
	case "account":
		title, ok := s.accounts[row]
		return reference{Kind: "account", KindLabel: "Account", ID: row, Title: title, Icon: "cash"}, ok
	}
	return reference{}, false
}

// rowPath is the API path whose data includes a row's notes.
func rowPath(table, row string) string {
	switch table {
	case "party":
		return "/api/v1/parties/" + row
	case "task":
		return "/api/v1/tasks/" + row
	case "hearing":
		return "/api/v1/hearings/" + row
	case "account":
		return "/api/v1/accounts/" + row
	}
	return "/api/v1/cases/" + row
}

// handleRecentNotes shows the latest notes on any record and marks them seen.
func (s *Server) handleRecentNotes(w http.ResponseWriter, viewer user) {
	s.mu.Lock()
	var recent []note
	for i := len(s.notes) - 1; i >= 0 && len(recent) < 100; i-- {
		nt := s.notes[i]
		if s.hasRow(viewer.UserID, nt.Table, nt.Row) {
			recent = append(recent, nt)
		}
	}
	msgs := []threadMessage{}
	changed := false
	for i := len(recent) - 1; i >= 0; i-- {
		nt := recent[i]
		author, _ := s.userByID(nt.UserID)
		ref, _ := s.rowRef(viewer.UserID, nt.Table, nt.Row)
		msgs = append(msgs, threadMessage{Author: author.DisplayName, Text: nt.Body, SentAt: nt.At, Mine: nt.UserID == viewer.UserID, References: []reference{ref}, Tag: s.tagOf(nt)})
		if key := viewer.UserID + "/" + nt.ID; !s.noteSeen[key] {
			s.noteSeen[key] = true
			changed = true
		}
	}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"title": "Recent notes", "subtitle": "Notes on cases and parties, newest last", "messages": msgs})
	if changed {
		s.push(viewer.UserID, map[string]any{"type": "changed", "paths": []string{"/api/v1/notices", "/api/v1/dashboard/messages", "/api/v1/dashboard/flags", "/api/v1/conversations"}})
	}
}

// addNote stores a note, or with flag a flag, on the selected case, party, or
// task, and notifies the users who can see that record. It returns a
// rejection reason, or "" on success.
func (s *Server) addNote(author user, cmd command, noteID string, flag bool) string {
	text, _ := cmd.Input["text"].(string)
	text = strings.TrimSpace(text)
	table, _ := cmd.Input["table"].(string)
	row := cmd.Target["list"]
	kind := "Notes"
	if flag {
		kind = "Flags"
	}
	switch {
	case text == "":
		return "The message is empty."
	case utf8.RuneCountInString(text) > MaxMessageRunes:
		return kind + " are limited to " + strconv.Itoa(MaxMessageRunes) + " characters."
	}
	ref, ok := s.rowRef(author.UserID, table, row)
	if !ok || table != "court_case" && table != "party" && table != "task" {
		return kind + " can be added to a known case, party, or task."
	}
	var to []recipient
	if flag {
		var reason string
		if to, reason = s.recipients(cmd.Input["recipients"]); reason != "" {
			return reason
		}
	} else if cmd.Input["recipients"] != nil {
		return "Only flags have recipients."
	}
	s.mu.Lock()
	nt := note{ID: noteID, Table: table, Row: row, Body: text, UserID: author.UserID, At: s.cfg.Now(), Flag: flag, To: to}
	s.notes = append(s.notes, nt)
	if len(s.notes) > MaxMessages {
		s.notes = s.notes[len(s.notes)-MaxMessages:]
	}
	s.noteSeen[author.UserID+"/"+nt.ID] = true
	users := append([]user(nil), s.users...)
	notified := map[string]bool{}
	for _, u := range users {
		notified[u.UserID] = s.notifies(nt, u.UserID)
	}
	s.mu.Unlock()

	what := author.DisplayName + " added a note to " + ref.Title
	if flag {
		what = author.DisplayName + " flagged " + ref.Title + ": " + preview(text)
	}
	paths := []string{"/api/v1/notices", "/api/v1/dashboard/messages", "/api/v1/dashboard/flags", "/api/v1/conversations", "/api/v1/conversations/" + notesConv, rowPath(table, row)}
	for _, u := range users {
		if !s.hasRow(u.UserID, table, row) {
			continue
		}
		s.push(u.UserID, map[string]any{"type": "changed", "paths": paths})
		if u.UserID != author.UserID && notified[u.UserID] {
			s.push(u.UserID, map[string]any{"type": "notice", "text": what})
		}
	}
	return ""
}

func preview(text string) string {
	if utf8.RuneCountInString(text) > 80 {
		return string([]rune(text)[:80]) + "…"
	}
	return text
}

// ----------------------------------------------------------------- parties

type partyList struct {
	id, label, icon string
	keep            func(s *Server, records *records, partyID string) bool
}

var partyLists = []partyList{
	{"recent", "In recent cases", "clock", func(s *Server, records *records, id string) bool {
		cases := records.CasesOf(id)
		return len(cases) > 0 && cases[0] < listLimit
	}},
	{"several", "In more than one case", "people", func(s *Server, records *records, id string) bool { return len(records.CasesOf(id)) > 1 }},
	{"frequent", "In three or more cases", "folder", func(s *Server, records *records, id string) bool { return len(records.CasesOf(id)) >= 3 }},
	{"noted", "With notes", "doc", func(s *Server, records *records, id string) bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, nt := range s.notes {
			if nt.Table == "party" && nt.Row == id {
				return true
			}
		}
		return false
	}},
}

func (s *Server) handlePartyLists(w http.ResponseWriter, r *http.Request) {
	d := s.recordsFor(me(s, r))
	var out []map[string]any
	for _, l := range partyLists {
		n := 0
		for _, p := range d.Parties {
			if l.keep(s, d, p.ID) {
				n++
			}
		}
		out = append(out, map[string]any{"id": l.id, "label": l.label, "icon": l.icon, "count": n})
	}
	writeJSON(w, 200, out)
}

// handlePartyList returns up to listLimit parties, those in the newest cases first.
func (s *Server) handlePartyList(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, l := range partyLists {
		if l.id != id {
			continue
		}
		d := s.recordsFor(me(s, r))
		var ids []string
		for _, p := range d.Parties {
			if len(d.CasesOf(p.ID)) > 0 && l.keep(s, d, p.ID) {
				ids = append(ids, p.ID)
			}
		}
		sort.SliceStable(ids, func(a, b int) bool {
			ca, cb := d.CasesOf(ids[a]), d.CasesOf(ids[b])
			if id == "frequent" && len(ca) != len(cb) {
				return len(ca) > len(cb)
			}
			return ca[0] < cb[0]
		})
		if len(ids) > listLimit {
			ids = ids[:listLimit]
		}
		out := []map[string]any{}
		for _, pid := range ids {
			out = append(out, d.partySummary(pid))
		}
		writeJSON(w, 200, out)
		return
	}
	fail(w, 404, "no such list")
}

func (d *records) partySummary(id string) map[string]any {
	p := d.parties[id]
	cases := d.CasesOf(id)
	return map[string]any{"id": id, "name": p.Name(), "birthYear": p.BirthYear, "caseCount": len(cases), "latestCase": d.Cases[cases[0]].Number}
}

func (s *Server) handleParty(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	d := s.recordsFor(me(s, r))
	if _, ok := d.parties[id]; !ok || len(d.CasesOf(id)) == 0 {
		fail(w, 404, "no such party")
		return
	}
	t, sliced, err := asOf(r)
	if err != nil {
		fail(w, 400, "asOf must be an RFC 3339 instant")
		return
	}
	if !sliced {
		t = current
	}
	out := d.partySummary(id)
	out["address"], out["phone"] = devdata.AddressOf(id, 0), devdata.PhoneOf(id, 0)
	cases := []map[string]any{}
	for _, i := range d.CasesOf(id) {
		c := d.Cases[i]
		if sliced && c.Opened.After(t) {
			continue // not yet a party to it at that time
		}
		role := ""
		for _, p := range c.Parties {
			if p.PartyID == id {
				role = p.Role
			}
		}
		cases = append(cases, map[string]any{"caseId": c.ID, "caseNumber": c.Number, "caption": c.Caption, "role": role, "opened": c.Opened.Format("2006-01-02")})
	}
	out["cases"] = cases
	viewer := me(s, r)
	notes, changed := s.notesFor("party", id, viewer, t)
	out["notes"] = notes
	s.mu.Lock()
	out = s.hist.valuesAt("party", id, out, t)
	out["annotations"] = s.hist.annotationsAt("party", id, t)
	s.mu.Unlock()
	writeJSON(w, 200, out)
	if changed {
		s.push(viewer, map[string]any{"type": "changed", "paths": []string{"/api/v1/notices", "/api/v1/dashboard/messages", "/api/v1/dashboard/flags", "/api/v1/conversations", "/api/v1/conversations/" + notesConv}})
	}
}
