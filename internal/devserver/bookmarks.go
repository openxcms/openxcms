package devserver

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// Bookmarks mark records a user wants to find again: cases, parties,
// hearings, tasks, and payment accounts. A bookmark is a user note
// (user_note.is_bookmark) with no text, on the bookmarked row. It is the
// user's own: no one else sees it, it is never shown in a notes thread, and
// it is not a notice. Removing a bookmark deletes its note.

// MaxBookmarks limits one user's bookmarks.
const MaxBookmarks = 200

// bookmarkKinds are the tables a bookmark may point at, in the order the
// dashboard groups them, with the group's label.
var bookmarkKinds = []struct{ table, label string }{
	{"court_case", "Case"},
	{"party", "Party"},
	{"hearing", "Hearing"},
	{"task", "Task"},
	{"account", "Account"},
}

func bookmarkKind(table string) int {
	for i, k := range bookmarkKinds {
		if k.table == table {
			return i
		}
	}
	return -1
}

// bookmarkItem is one line of the Bookmarks tile. Table and Row identify the
// record, as the workspace's bookmark toggle names it; Group is its kind.
type bookmarkItem struct {
	tileItem
	Table string `json:"table"`
	Row   string `json:"row"`
	Group string `json:"group"`
}

// setBookmark applies bookmark.set: { table, row, on }. It returns a
// rejection reason, or "" on success.
func (s *Server) setBookmark(actor user, cmd command, noteID string) string {
	table, _ := cmd.Input["table"].(string)
	row, _ := cmd.Input["row"].(string)
	on, isBool := cmd.Input["on"].(bool)
	for k := range cmd.Input {
		if k != "table" && k != "row" && k != "on" {
			return "A bookmark has only a table, a row, and whether it is on."
		}
	}
	if !isBool || bookmarkKind(table) < 0 || row == "" {
		return "A bookmark names a case, party, hearing, task, or account, and whether it is on."
	}
	// Removing a bookmark needs no access: it deletes only the user's own note,
	// even on a record they can no longer see.
	if _, ok := s.rowRef(actor.UserID, table, row); on && (!ok || !s.canRead(actor, rowPath(table, row))) {
		return "You can bookmark only a record you can see."
	}
	s.mu.Lock()
	at, mine := -1, 0
	for i, b := range s.bookmarks {
		if b.UserID == actor.UserID {
			mine++
			if b.Table == table && b.Row == row {
				at = i
			}
		}
	}
	switch {
	case on && at < 0 && mine >= MaxBookmarks:
		s.mu.Unlock()
		return "You can keep at most " + strconv.Itoa(MaxBookmarks) + " bookmarks. Remove one first."
	case on && at < 0:
		s.bookmarks = append(s.bookmarks, note{ID: noteID, Table: table, Row: row, UserID: actor.UserID, At: s.cfg.Now(), Bookmark: true})
	case !on && at >= 0:
		s.bookmarks = append(s.bookmarks[:at], s.bookmarks[at+1:]...)
	}
	s.mu.Unlock()
	// Only the author's workspaces change: bookmarks are no one else's.
	s.push(actor.UserID, map[string]any{"type": "changed", "paths": []string{"/api/v1/bookmarks"}})
	return ""
}

// handleBookmarks lists the viewer's bookmarks, grouped by kind (cases,
// then parties, hearings, tasks, and accounts), by title within a kind.
// Records the viewer can no longer see or open are left out.
func (s *Server) handleBookmarks(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	s.mu.Lock()
	var mine []note
	for _, b := range s.bookmarks {
		if b.UserID == me.UserID {
			mine = append(mine, b)
		}
	}
	s.mu.Unlock()
	out := []bookmarkItem{}
	for _, b := range mine {
		ref, ok := s.rowRef(me.UserID, b.Table, b.Row)
		if !ok || !s.canRead(me, rowPath(b.Table, b.Row)) {
			continue
		}
		out = append(out, bookmarkItem{
			tileItem: tileItem{Kind: ref.Kind, ID: ref.ID, CaseID: ref.CaseID, Title: ref.Title, At: b.At, Icon: ref.Icon},
			Table:    b.Table, Row: b.Row, Group: bookmarkKinds[bookmarkKind(b.Table)].label,
		})
	}
	sort.SliceStable(out, func(a, b int) bool {
		ka, kb := bookmarkKind(out[a].Table), bookmarkKind(out[b].Table)
		if ka != kb {
			return ka < kb
		}
		return strings.ToLower(out[a].Title) < strings.ToLower(out[b].Title)
	})
	writeJSON(w, 200, out)
}

// canRead reports whether the user's roles may read an API path: not one
// that only their hidden views use.
func (s *Server) canRead(u user, path string) bool {
	if a := s.accessOf(u); a != nil {
		for _, re := range a.reads {
			if re.MatchString(path) {
				return false
			}
		}
	}
	return true
}

// previewAccounts collects the payment accounts on the preview data's
// ledgers, titled by payer and case number.
func previewAccounts(preview map[string]json.RawMessage) map[string]string {
	out := map[string]string{}
	for path, raw := range preview {
		if !strings.HasPrefix(path, "/api/v1/ledgers/") || !strings.HasSuffix(path, "/accounts") {
			continue
		}
		var rows []struct{ ID, Payer, CaseNumber string }
		if json.Unmarshal(raw, &rows) != nil {
			continue
		}
		for _, a := range rows {
			if a.ID != "" {
				out[a.ID] = strings.TrimSuffix(a.Payer+" · "+a.CaseNumber, " · ")
			}
		}
	}
	return out
}
