package devserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
)

// MaxRecipients limits the users and groups a flag can name.
const MaxRecipients = 20

// recipient is a user or group a flag is flagged to (user_note_recipient).
type recipient struct {
	Kind string `json:"kind"` // "user" or "group"
	ID   string `json:"id"`
}

// notifies reports whether a note counts as an unread notice for a user:
// every plain note does, and a flag does for its recipients, or for everyone
// when it names none. Caller holds mu.
func (s *Server) notifies(nt note, userID string) bool {
	if !nt.Flag || len(nt.To) == 0 {
		return true
	}
	for _, r := range nt.To {
		switch r.Kind {
		case "user":
			if r.ID == userID {
				return true
			}
		case "group":
			if g := s.group(r.ID); g != nil && s.inGroup(g, userID) {
				return true
			}
		}
	}
	return false
}

// tagOf labels a flag in a thread: "Flagged to everyone" or "Flagged to" and the names.
func (s *Server) tagOf(nt note) string {
	if !nt.Flag {
		return ""
	}
	if len(nt.To) == 0 {
		return "Flagged to everyone"
	}
	var names []string
	for _, r := range nt.To {
		if r.Kind == "user" {
			if u, ok := s.userByID(r.ID); ok {
				names = append(names, u.DisplayName)
			}
		} else if g := s.group(r.ID); g != nil {
			names = append(names, g.Name)
		}
	}
	return "Flagged to " + strings.Join(names, ", ")
}

// recipients checks a flag's recipients: known users and groups, at most
// MaxRecipients, duplicates removed. It returns a rejection reason, or "".
func (s *Server) recipients(raw any) ([]recipient, string) {
	if raw == nil {
		return nil, ""
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, "Recipients must be a list."
	}
	if len(list) > MaxRecipients {
		return nil, fmt.Sprintf("A flag can name at most %d users and groups.", MaxRecipients)
	}
	seen := map[recipient]bool{}
	var out []recipient
	for _, item := range list {
		m, _ := item.(map[string]any)
		r := recipient{}
		r.Kind, _ = m["kind"].(string)
		r.ID, _ = m["id"].(string)
		known := false
		switch r.Kind {
		case "user":
			_, known = s.userByID(r.ID)
		case "group":
			known = s.group(r.ID) != nil
		}
		if !known {
			return nil, "A recipient is not a known user or group."
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out, ""
}

type recipientResult struct {
	Kind      string `json:"kind"`
	KindLabel string `json:"kindLabel"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle"`
	Icon      string `json:"icon"`
}

// handleRecipients finds users (other than the viewer) and groups whose name
// has a word starting with each query word.
func (s *Server) handleRecipients(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	terms := strings.Fields(strings.ToLower(r.URL.Query().Get("q")))
	matches := func(name string) bool {
		words := strings.Fields(strings.ToLower(name))
		for _, t := range terms {
			ok := false
			for _, w := range words {
				ok = ok || strings.HasPrefix(w, t)
			}
			if !ok {
				return false
			}
		}
		return len(terms) > 0
	}
	out := []recipientResult{}
	for _, u := range s.users {
		if u.UserID != me.UserID && matches(u.DisplayName) {
			out = append(out, recipientResult{"user", "User", u.UserID, u.DisplayName, u.RoleTitle, "person"})
		}
	}
	s.mu.Lock()
	for _, g := range s.groups {
		if matches(g.Name) {
			out = append(out, recipientResult{"group", "Group", g.ID, g.Name, fmt.Sprintf("%d members", len(g.Members)), "people"})
		}
	}
	s.mu.Unlock()
	sort.SliceStable(out, func(a, b int) bool { return out[a].Title < out[b].Title })
	writeJSON(w, 200, out)
}

// task is a work item from the preview data's queues.
type task struct {
	ID, Title string
	access    filingAccess
	Item      json.RawMessage // the queue row, used when there is no detail record
}

// taskSet holds the work items. Filings add to it while the server runs, so
// it has its own lock.
type taskSet struct {
	mu      sync.RWMutex
	m       map[string]task
	byQueue map[string][]task // immutable preview rows in display order
}

func (t *taskSet) get(id, viewer string) (task, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	v, ok := t.m[id]
	return v, ok && v.access.permits(viewer)
}

func (t *taskSet) put(v task) {
	t.mu.Lock()
	t.m[v.ID] = v
	t.mu.Unlock()
}

// previewTasks collects the tasks listed in the preview data's queues.
func previewTasks(preview map[string]json.RawMessage) *taskSet {
	out := &taskSet{m: map[string]task{}, byQueue: map[string][]task{}}
	for path, raw := range preview {
		if !strings.HasPrefix(path, "/api/v1/queues/") || !strings.HasSuffix(path, "/tasks") {
			continue
		}
		queue := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/queues/"), "/tasks")
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			continue
		}
		for _, item := range items {
			var t struct {
				ID, CaseCaption, Title string
				Confidential           bool
			}
			if json.Unmarshal(item, &t) == nil && t.ID != "" {
				row := task{ID: t.ID, access: filingAccess{confidential: t.Confidential}, Title: t.CaseCaption + " · " + t.Title, Item: item}
				out.m[t.ID] = row
				out.byQueue[queue] = append(out.byQueue[queue], row)
			}
		}
	}
	return out
}

// handleTask returns a task's detail from the preview data, with its notes
// and flags as "userNotes", and marks them seen.
func (s *Server) handleTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	viewer := me(s, r)
	t, ok := s.tasks.get(id, viewer)
	if !ok {
		fail(w, 404, "no such task")
		return
	}
	var detail map[string]any
	s.mu.Lock()
	fl, isFiling := s.filingByTask[id]
	if isFiling {
		detail = fl.detail(viewer)
		if fl.seesRestricted(viewer) || !slices.ContainsFunc(fl.Items, func(it filingItem) bool { return it.Confidential && it.Kind == "form" }) {
			s.addConcernsLocked(fl, detail)
		}
		if detail["assignmentState"] == "ready" {
			detail["judges"] = s.judgeChoices(viewer)
			detail["presidingJudge"] = fl.PresidingJudge
		}
	}
	s.mu.Unlock()
	if !isFiling {
		raw, ok := s.cfg.Preview["/api/v1/tasks/"+id]
		if !ok {
			raw = t.Item
		}
		if err := json.Unmarshal(raw, &detail); err != nil {
			fail(w, 500, "bad preview data")
			return
		}
	}
	notes, changed := s.notesFor("task", id, viewer, current)
	detail["userNotes"] = notes
	s.mu.Lock()
	if p, ok := s.pausedLocked(viewer, id); ok {
		p.mark(detail)
	}
	s.mu.Unlock()
	writeJSON(w, 200, detail)
	// Opening a task makes it no longer new to this user.
	s.mu.Lock()
	first := !s.opened[viewer][id]
	if first {
		if s.opened[viewer] == nil {
			s.opened[viewer] = map[string]bool{}
		}
		s.opened[viewer][id] = true
	}
	queue := ""
	if fl, ok := s.filingByTask[id]; ok {
		queue = fl.Packet.Queue
	}
	s.mu.Unlock()
	if queue == "" {
		for q, rows := range s.tasks.byQueue {
			for _, row := range rows {
				if row.ID == id {
					queue = q
				}
			}
		}
	}
	if first && queue != "" {
		s.push(viewer, map[string]any{"type": "changed", "paths": []string{"/api/v1/queues/" + queue + "/tasks"}})
	}
	if changed {
		s.push(viewer, map[string]any{"type": "changed", "paths": []string{"/api/v1/notices", "/api/v1/dashboard/messages", "/api/v1/dashboard/flags", "/api/v1/conversations", "/api/v1/conversations/" + notesConv}})
	}
}
