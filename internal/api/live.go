package api

import (
	"context"
	"encoding/json"
	"openxcms/internal/access"
	"openxcms/ui/caselists"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Live updates on the write path (ADR 0019, ADR 0026). The processor
// publishes record.changed and user.notice messages in its outbox and hands
// them to the queue database's delivery table. Each API instance reads what
// was handed off since its last look (woken by openxcms_delivery_ready, with
// a poll as the fallback), waits until the replica has the change, and
// tells the connected users who may read the record now. Delivery is best
// effort: a client reloads what it shows when it reconnects.

// MaxSubscriptions limits the records one connection may subscribe to.
const MaxSubscriptions = 500

// liveOverlap rereads this much before the last look, because handoffs by
// different processors can commit out of order; seen drops the repeats.
const liveOverlap = 5 * time.Second

type change struct {
	ID      int64
	Topic   string
	Payload []byte
	LSN     string
	Done    bool // the command's outcome is recorded (a handoff can come first)
}

// subscribe replaces the records one pane of a client shows:
// {"type":"subscribe","pane":"cases/list","rows":[{"table","row"}]}. It
// reports whether the message was a subscription. Whether the user may
// read a record is checked when it changes, before anything is sent.
func (h *hub) subscribe(c *client, data []byte) bool {
	var msg struct {
		Type string
		Pane string
		Rows []struct{ Table, Row string }
	}
	if json.Unmarshal(data, &msg) != nil || msg.Type != "subscribe" {
		return false
	}
	if msg.Pane == "" || len(msg.Pane) > 100 {
		return true
	}
	var keys []string
	for _, r := range msg.Rows {
		if r.Table == "" || r.Row == "" || len(r.Table) > 40 || len(r.Row) > 100 {
			continue
		}
		keys = append(keys, r.Table+"/"+r.Row)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(c.subs, msg.Pane)
	n := 0
	for _, k := range c.subs {
		n += len(k)
	}
	if room := MaxSubscriptions - n; len(keys) > room {
		keys = keys[:max(room, 0)]
	}
	if len(keys) > 0 {
		c.subs[msg.Pane] = keys
	}
	return true
}

func (c *client) shows(key string) bool {
	for _, keys := range c.subs {
		if slices.Contains(keys, key) {
			return true
		}
	}
	return false
}

// users lists the users with an open socket.
func (h *hub) users() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.conns))
	for u, cs := range h.conns {
		if len(cs) > 0 {
			out = append(out, u)
		}
	}
	return out
}

// pushChange sends a user's sockets the list paths that changed, and to the
// sockets showing the record, recordChanged with the commit LSN.
func (h *hub) pushChange(user, key, lsn string, paths []string) {
	changed, _ := json.Marshal(map[string]any{"type": "changed", "paths": paths})
	table, row, _ := strings.Cut(key, "/")
	ev := map[string]any{"type": "recordChanged", "rows": []map[string]string{{"table": table, "row": row}}}
	if lsn != "" { // annotation writes are not on the primary, so they have none
		ev["lsn"] = lsn
	}
	rec, _ := json.Marshal(ev)
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.conns[user] {
		h.deliver(user, c, changed)
		if key != "" && c.shows(key) {
			h.deliver(user, c, rec)
		}
	}
}

// withdraw tells only the user's sockets that show a record, which the
// user may no longer read, to reload it and the lists around it. A user
// who does not show it hears nothing, so nothing reveals the change.
func (h *hub) withdraw(user, key, lsn string) {
	if key == "" {
		return
	}
	table, row, _ := strings.Cut(key, "/")
	ev := map[string]any{"type": "recordChanged", "rows": []map[string]string{{"table": table, "row": row}}}
	if lsn != "" {
		ev["lsn"] = lsn
	}
	rec, _ := json.Marshal(ev)
	paths := caseListPaths()
	switch table {
	case "task":
		paths = []string{"/api/v1/queues"}
	case "hearing":
		paths = []string{"/api/v1/calendars", "/api/v1/hearing-week"}
	}
	changed, _ := json.Marshal(map[string]any{"type": "changed", "paths": paths})
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.conns[user] {
		if c.shows(key) {
			h.deliver(user, c, rec)
			h.deliver(user, c, changed)
		}
	}
}

// withdrawnKey is the record key the workspace subscribes to for a row.
func withdrawnKey(table, row string) string {
	switch table {
	case "filing":
		return "task/filing-" + row
	case "court_case", "hearing":
		return table + "/" + row
	}
	return ""
}

// deliver queues data for one socket, closing a socket too slow to keep up.
// The caller holds h.mu.
func (h *hub) deliver(user string, c *client, data []byte) {
	select {
	case c.send <- data:
	default:
		c.cancel()
		delete(h.conns[user], c)
	}
}

// liveChanges reads the record changes and notices handed off since the
// last look, and those held back before, and returns the queue database's
// time of this look.
func (s *Server) liveChanges(ctx context.Context, since time.Time, held []int64) ([]change, time.Time, error) {
	var now time.Time
	if err := s.cfg.Queue.Pool.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
		return nil, since, err
	}
	rows, err := s.cfg.Queue.Pool.Query(ctx, `SELECT d.outbox_id, d.topic, d.payload, COALESCE(st.commit_lsn::text, ''), COALESCE(st.state <> 'pending', false)
		FROM delivery d LEFT JOIN command_status st USING (command_id)
		WHERE d.topic IN ('record.changed', 'user.notice') AND (d.handed_off_at > $1 OR d.outbox_id = ANY($2)) ORDER BY d.outbox_id`, since.Add(-liveOverlap), held)
	if err != nil {
		return nil, since, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[change])
	return out, now, err
}

// live pushes handed-off changes until ctx ends. wake is signalled by the
// openxcms_delivery_ready and openxcms_command_done notifications. A change
// handed off before its command's outcome (and commit LSN) is recorded is
// held back until it is, for up to a minute.
func (s *Server) live(ctx context.Context, wake <-chan struct{}) {
	var since time.Time
	if err := s.cfg.Queue.Pool.QueryRow(ctx, `SELECT now()`).Scan(&since); err != nil && ctx.Err() == nil {
		s.cfg.Log.Warn("live updates: no queue database time", "error", err)
		since = time.Now()
	}
	seen := map[int64]time.Time{}
	held := map[int64]time.Time{}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-tick.C:
		}
		if len(s.hub.users()) == 0 {
			// Nobody to tell; still move on, so a later socket is not sent old news.
			_ = s.cfg.Queue.Pool.QueryRow(ctx, `SELECT now()`).Scan(&since)
			continue
		}
		ids := make([]int64, 0, len(held))
		for id := range held {
			ids = append(ids, id)
		}
		changes, now, err := s.liveChanges(ctx, since, ids)
		if err != nil {
			if ctx.Err() == nil {
				s.cfg.Log.Warn("live updates: read failed", "error", err)
			}
			continue
		}
		since = now
		for _, ch := range changes {
			if _, ok := seen[ch.ID]; ok {
				continue
			}
			if !ch.Done {
				if _, ok := held[ch.ID]; !ok {
					held[ch.ID] = now
				}
				continue
			}
			delete(held, ch.ID)
			seen[ch.ID] = now
			s.publishChange(ctx, ch)
		}
		for id, at := range seen {
			if now.Sub(at) > 4*liveOverlap {
				delete(seen, id)
			}
		}
		for id, at := range held {
			if now.Sub(at) > time.Minute {
				delete(held, id)
			}
		}
	}
}

// publishChange tells the connected users a change concerns, after the
// replica has it, and only users who may read the record now.
func (s *Server) publishChange(ctx context.Context, ch change) {
	switch ch.Topic {
	case "user.notice":
		var n struct{ User, Text string }
		if json.Unmarshal(ch.Payload, &n) == nil && n.User != "" && n.Text != "" {
			s.hub.push(n.User, map[string]any{"type": "notice", "text": n.Text})
		}
		return
	}
	var p struct {
		Rows []struct{ Table, Row string }
	}
	if json.Unmarshal(ch.Payload, &p) != nil {
		return
	}
	if ch.LSN != "" {
		if err := s.cfg.Replica.WaitFor(ctx, ch.LSN, s.cfg.ReadWait); err != nil {
			return // best effort: the client rereads on its next load
		}
	}
	for _, r := range p.Rows {
		for _, user := range s.hub.users() {
			v, err := s.viewerByID(ctx, user)
			if err != nil {
				return
			}
			key, paths, ok := s.changeFor(ctx, v, r.Table, r.Row)
			if ok {
				s.hub.pushChange(user, key, ch.LSN, paths)
			} else {
				// A user who may no longer read the record (it was sealed or
				// expunged) and still shows it reloads it, and finds it gone.
				s.hub.withdraw(user, withdrawnKey(r.Table, r.Row), ch.LSN)
			}
		}
	}
}

// changeFor says, for a changed row the viewer may read, the record key the
// workspace subscribes to and the list and detail paths that may show it.
func (s *Server) changeFor(ctx context.Context, v viewer, table, row string) (string, []string, bool) {
	db := s.cfg.Replica.Pool
	switch table {
	case "filing":
		var queue string
		err := db.QueryRow(ctx, `SELECT f.queue FROM filing f WHERE f.filing_id::text = $4 AND `+visibleFilings, append(v.args(), row)...).Scan(&queue)
		if err != nil {
			return "", nil, false
		}
		task := "filing-" + row
		return "task/" + task, []string{"/api/v1/queues", "/api/v1/queues/" + queue + "/tasks", "/api/v1/tasks/" + task}, true
	case "court_case":
		if !s.caseVisible(ctx, v, row) {
			return "", nil, false
		}
		return "court_case/" + row, append(caseListPaths(), "/api/v1/cases/"+row, "/api/v1/cases/"+row+"/history"), true
	case "hearing":
		var caseID, session string
		if db.QueryRow(ctx, `SELECT case_id::text, session_id::text FROM hearing WHERE hearing_id::text = $1`, row).Scan(&caseID, &session) != nil || !s.caseVisible(ctx, v, caseID) {
			return "", nil, false
		}
		return "hearing/" + row, []string{"/api/v1/hearings/" + row, "/api/v1/hearings/" + row + "/history", "/api/v1/calendars", "/api/v1/calendars/" + session + "/settings", "/api/v1/hearing-week"}, true
	case "obligation":
		// The Payments view calls an obligation an account (ADR 0031).
		var caseID string
		if db.QueryRow(ctx, `SELECT case_id::text FROM obligation WHERE obligation_id::text = $1`, row).Scan(&caseID) != nil || !s.caseVisible(ctx, v, caseID) {
			return "", nil, false
		}
		return "account/" + row, []string{"/api/v1/ledgers", "/api/v1/ledgers/" + feesLedger + "/accounts", "/api/v1/accounts/" + row, "/api/v1/cases/" + caseID}, true
	}
	// User Admin's records reach the users whose roles open them (ADR 0057).
	if admin := map[string][2]string{"app_user": {usersView, "users"}, "app_group": {groupsView, "groups"}, "workspace_role": {rolesView, "roles"}}[table]; admin[0] != "" {
		held, err := access.Resolve(ctx, db, v.Roles)
		if err != nil || !held.Role.AllowsView(admin[0]) {
			return "", nil, false
		}
		return "", []string{"/api/v1/admin/" + strings.TrimSuffix(admin[1], "s") + "-lists*", "/api/v1/admin/" + admin[1] + "/" + row}, true
	}
	return "", nil, false
}

func (s *Server) caseVisible(ctx context.Context, v viewer, caseID string) bool {
	var ok bool
	err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT true `+caseFrom+` WHERE c.case_id::text = $4 AND `+visibleCases+` LIMIT 1`, append(v.args(), caseID)...).Scan(&ok)
	return err == nil && ok
}

// caseListPaths are the workspace's case lists a case can appear in.
func caseListPaths() []string {
	out := []string{"/api/v1/case-lists"}
	for _, list := range caselists.Lists {
		out = append(out, "/api/v1/case-lists/"+list.ID+"/cases")
	}
	slices.Sort(out)
	return out
}
