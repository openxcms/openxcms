package api

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// The court's notices to a user (ADR 0027): kept on the primary by the
// processor, read from the replica, and shown in Messages as the "Court
// notices" conversation. Reading it marks them seen, in the user's
// organization's annotation database. Without one, notices only arrive live.

// courtNoticesConv is the conversation that holds a user's court notices.
const courtNoticesConv = "court-notices"

// noticeWindow is how far back the inbox reaches.
const noticeWindow = 180 * 24 * time.Hour

func (s *Server) noticeRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/conversations", s.handleConversations)
	s.mux.HandleFunc("GET "+b+"/conversations/"+courtNoticesConv, s.handleCourtNotices)
}

type courtNotice struct {
	ID   string
	Text string
	At   time.Time
}

func (s *Server) courtNotices(ctx context.Context, v viewer) ([]courtNotice, error) {
	if v.ID == "" {
		return nil, nil
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT notice_id::text, text, created_at FROM user_notice
		WHERE user_id = as_id($1) AND created_at > now() - $2::interval ORDER BY created_at LIMIT 200`, v.ID, noticeWindow.String())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[courtNotice])
}

// seenNotices lists which of the user's notices they have seen.
func (s *Server) seenNotices(ctx context.Context, v viewer, ns []courtNotice) (map[string]bool, error) {
	seen := map[string]bool{}
	if s.cfg.Annotation == nil || !v.staff() || len(ns) == 0 {
		return seen, nil
	}
	ids := make([]string, len(ns))
	for i, n := range ns {
		ids[i] = n.ID
	}
	rows, err := s.cfg.Annotation.Pool.Query(ctx, `SELECT notice_id::text FROM user_notice_seen WHERE user_id = as_id($1) AND notice_id = ANY($2::text[]::uuid[])`, v.ID, ids)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, id := range list {
		seen[id] = true
	}
	return seen, err
}

// unseenCourtNotices counts the notices the viewer has not seen. A user
// whose organization keeps no seen state here has none counted.
func (s *Server) unseenCourtNotices(ctx context.Context, v viewer) (int, error) {
	if s.cfg.Annotation == nil || !v.staff() {
		return 0, nil
	}
	ns, err := s.courtNotices(ctx, v)
	if err != nil {
		return 0, err
	}
	seen, err := s.seenNotices(ctx, v, ns)
	return len(ns) - len(seen), err
}

type convItem struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Kind   string `json:"kind"`
	Icon   string `json:"icon"`
	Unread int    `json:"unread"`
}

// handleConversations adds the court notices conversation, when the viewer
// has any, after the stand-in's, and the write path's unseen notes to
// "Recent notes".
func (s *Server) handleConversations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	out := []convItem{}
	if !s.fallbackJSON(w, r, &out) {
		return
	}
	ns, err := s.courtNotices(ctx, v)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if len(ns) > 0 {
		unread, err := s.unseenCourtNotices(ctx, v)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		out = append(out, convItem{ID: courtNoticesConv, Label: "Court notices", Kind: "Notices", Icon: "bell", Unread: unread})
	}
	writeJSON(w, http.StatusOK, out)
}

type noticeMessage struct {
	Author     string    `json:"author"`
	Text       string    `json:"text"`
	SentAt     time.Time `json:"sentAt"`
	Mine       bool      `json:"mine"`
	References []any     `json:"references"`
}

// handleCourtNotices shows the viewer's court notices and marks them seen.
func (s *Server) handleCourtNotices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	ns, err := s.courtNotices(ctx, v)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	msgs := []noticeMessage{}
	var ids []string
	for _, n := range ns {
		msgs = append(msgs, noticeMessage{Author: "The court", Text: n.Text, SentAt: n.At, References: []any{}})
		ids = append(ids, n.ID)
	}
	if s.cfg.Annotation != nil && v.staff() && len(ids) > 0 {
		tag, err := s.cfg.Annotation.Pool.Exec(ctx, `INSERT INTO user_notice_seen (notice_id, user_id) SELECT unnest($1::uuid[]), $2 ON CONFLICT DO NOTHING`, ids, v.ID)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		if tag.RowsAffected() > 0 {
			s.hub.pushChange(v.ID, "", "", seenPaths)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"title": "Court notices", "subtitle": "What the court has told you about your filings, newest last", "messages": msgs})
}
