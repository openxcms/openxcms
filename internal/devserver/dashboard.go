package devserver

import (
	"net/http"
	"time"
)

// dashboardLimit is how many lines each dashboard tile shows.
const dashboardLimit = 6

// tileItem is one line of a dashboard tile. Kind, ID, and CaseID say what it opens.
type tileItem struct {
	Kind   string    `json:"kind,omitempty"`
	ID     string    `json:"id,omitempty"`
	CaseID string    `json:"caseId,omitempty"`
	Conv   string    `json:"conv,omitempty"`
	Title  string    `json:"title"`
	Text   string    `json:"text,omitempty"`
	What   string    `json:"what,omitempty"`
	Author string    `json:"author,omitempty"`
	By     string    `json:"by,omitempty"`
	User   string    `json:"user,omitempty"`
	At     time.Time `json:"at"`
	Icon   string    `json:"icon"`
	Unread bool      `json:"unread,omitempty"`
	Unseen bool      `json:"unseen,omitempty"`
}

// recordItem describes a record for a dashboard line. Caller holds mu.
func (s *Server) recordItem(viewer, table, row string) (tileItem, bool) {
	if table == "hearing" {
		hr, ok := s.hearings[row]
		return tileItem{Kind: "hearing", ID: row, Title: hr.Title, Icon: "calendar"}, ok
	}
	ref, ok := s.rowRef(viewer, table, row)
	if !ok {
		return tileItem{}, false
	}
	return tileItem{Kind: ref.Kind, ID: ref.ID, CaseID: ref.CaseID, Title: ref.Title, Icon: ref.Icon}, true
}

// handleDashboardMessages lists the latest messages in the viewer's conversations.
func (s *Server) handleDashboardMessages(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	s.mu.Lock()
	out := []tileItem{}
	for i := len(s.messages) - 1; i >= 0 && len(out) < dashboardLimit; i-- {
		m := s.messages[i]
		if !s.visible(m, me.UserID) {
			continue
		}
		conv := convOf(m, me.UserID)
		title, _, _ := s.describe(conv, me.UserID)
		author, _ := s.userByID(m.From)
		icon := "person"
		if m.ToGroup != "" {
			icon = "people"
		}
		out = append(out, tileItem{Conv: conv, Title: title, Author: author.DisplayName, Text: preview(m.Body), At: m.Sent, Icon: icon,
			Unread: m.From != me.UserID && m.Sent.After(s.read[me.UserID+"/"+conv])})
	}
	s.mu.Unlock()
	writeJSON(w, 200, out)
}

// handleDashboardFlags lists the latest flags raised to the viewer (or to everyone).
func (s *Server) handleDashboardFlags(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	s.mu.Lock()
	out := []tileItem{}
	for i := len(s.notes) - 1; i >= 0 && len(out) < dashboardLimit; i-- {
		nt := s.notes[i]
		if !nt.Flag || !s.notifies(nt, me.UserID) {
			continue
		}
		item, ok := s.recordItem(me.UserID, nt.Table, nt.Row)
		if !ok {
			continue
		}
		author, _ := s.userByID(nt.UserID)
		item.Text, item.By, item.At, item.Icon = preview(nt.Body), author.DisplayName, nt.At, "flag"
		item.Unseen = nt.UserID != me.UserID && !s.noteSeen[me.UserID+"/"+nt.ID]
		out = append(out, item)
	}
	s.mu.Unlock()
	writeJSON(w, 200, out)
}

// handleDashboardChanges lists the latest changes the viewer may see; with
// annotationsOnly, only annotations.
func (s *Server) handleDashboardChanges(annotationsOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		me := s.current(r)
		s.mu.Lock()
		out := []tileItem{}
		for i := len(s.hist.all) - 1; i >= 0 && len(out) < dashboardLimit; i-- {
			c := s.hist.all[i]
			if annotationsOnly && !c.Annotation || !s.canViewField(me, c.Table, c.Column) {
				continue
			}
			item, ok := s.recordItem(me.UserID, c.Table, c.Row)
			if !ok {
				continue
			}
			item.What, item.User, item.At = c.What, c.User, c.At
			out = append(out, item)
		}
		s.mu.Unlock()
		writeJSON(w, 200, out)
	}
}
