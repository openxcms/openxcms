package api

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/access"
	"openxcms/internal/intake"
	"openxcms/ui/caselists"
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
	// Every connected user's roles, and who may read each record, are read
	// in one query each, however many are connected (ADR 0066).
	viewers, err := s.viewersByID(ctx, s.hub.users())
	if err != nil {
		return
	}
	for _, r := range p.Rows {
		c := s.changeOf(ctx, viewers, r.Table, r.Row)
		for _, v := range viewers {
			if c.readers[v.ID] {
				s.hub.pushChange(v.ID, c.key, ch.LSN, c.paths)
			} else {
				// A user who may no longer read the record (it was sealed or
				// expunged) and still shows it reloads it, and finds it gone.
				s.hub.withdraw(v.ID, withdrawnKey(r.Table, r.Row), ch.LSN)
			}
		}
	}
}

// changed is a changed row as the workspace sees it: the record key it
// subscribes to, the list and detail paths that may show the row, and which
// of the connected users may read it.
type changed struct {
	key     string
	paths   []string
	readers map[string]bool
}

// changeOf describes a changed row for the connected users. A row that is
// not shown anywhere, or that could not be read, has no readers.
func (s *Server) changeOf(ctx context.Context, viewers []viewer, table, row string) changed {
	db := s.cfg.Replica.Pool
	id, _ := uuid.Parse(row) // a workspace role has a name instead; nothing has the zero ID
	switch table {
	case "filing":
		var queue string
		if db.QueryRow(ctx, `SELECT queue FROM filing WHERE filing_id = $1`, id).Scan(&queue) != nil {
			return changed{}
		}
		task := "filing-" + row
		return changed{"task/" + task, []string{"/api/v1/queues", "/api/v1/queues/" + queue + "/tasks", "/api/v1/tasks/" + task}, s.readers(ctx, viewers, "filing_disclosure", id)}
	case "court_case":
		return changed{"court_case/" + row, append(caseListPaths(), "/api/v1/cases/"+row, "/api/v1/cases/"+row+"/history"), s.readers(ctx, viewers, "case_disclosure", id)}
	case "hearing":
		var caseID, session uuid.UUID
		if db.QueryRow(ctx, `SELECT case_id, session_id FROM hearing WHERE hearing_id = $1`, id).Scan(&caseID, &session) != nil {
			return changed{}
		}
		return changed{"hearing/" + row, []string{"/api/v1/hearings/" + row, "/api/v1/hearings/" + row + "/history", "/api/v1/calendars", "/api/v1/calendars/" + session.String() + "/settings", "/api/v1/hearing-week"}, s.readers(ctx, viewers, "case_disclosure", caseID)}
	case "obligation":
		// The Payments view calls an obligation an account (ADR 0031).
		var caseID uuid.UUID
		if db.QueryRow(ctx, `SELECT case_id FROM obligation WHERE obligation_id = $1`, id).Scan(&caseID) != nil {
			return changed{}
		}
		return changed{"account/" + row, []string{"/api/v1/ledgers", "/api/v1/ledgers/" + feesLedger + "/accounts", "/api/v1/accounts/" + row, "/api/v1/cases/" + caseID.String()}, s.readers(ctx, viewers, "case_disclosure", caseID)}
	}
	// User Admin's records reach the users whose roles open them (ADR 0057).
	if admin := map[string][2]string{"app_user": {usersView, "users"}, "app_group": {groupsView, "groups"}, "workspace_role": {rolesView, "roles"}}[table]; admin[0] != "" {
		c := changed{"", []string{"/api/v1/admin/" + strings.TrimSuffix(admin[1], "s") + "-lists*", "/api/v1/admin/" + admin[1] + "/" + row}, map[string]bool{}}
		for _, v := range viewers {
			if held, err := access.Resolve(ctx, db, v.Roles); err == nil && held.Role.AllowsView(admin[0]) {
				c.readers[v.ID] = true
			}
		}
		return c
	}
	return changed{}
}

// readers says which viewers a disclosure rule lets read a case or filing.
func (s *Server) readers(ctx context.Context, viewers []viewer, rule string, id uuid.UUID) map[string]bool {
	ids, restricted, staff := make([]string, len(viewers)), make([]bool, len(viewers)), make([]bool, len(viewers))
	for i, v := range viewers {
		ids[i], restricted[i], staff[i] = v.ID, slices.Contains(v.Roles, intake.RestrictedRole), v.staff()
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT u.id FROM unnest($1::text[], $2::boolean[], $3::boolean[]) u(id, restricted, staff)
		WHERE `+rule+`($4, u.id, u.restricted, u.staff) <> 'hidden'`, ids, restricted, staff, id)
	if err != nil {
		return nil
	}
	may, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, u := range may {
		out[u] = true
	}
	return out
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
