package api

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// hub holds the open event sockets, by user.
type hub struct {
	mu    sync.Mutex
	conns map[string]map[*client]struct{}
}

type client struct {
	send   chan []byte
	cancel context.CancelFunc
	subs   map[string][]string // pane → record keys (table/row) it shows; under hub.mu
}

func newHub() *hub { return &hub{conns: map[string]map[*client]struct{}{}} }

func (h *hub) has(user string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns[user]) > 0
}

// push sends an event to a user's sockets. A socket too slow to keep up is
// closed; the client reconnects and recovers results with GET /commands/{id}.
func (h *hub) push(user string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.conns[user] {
		h.deliver(user, c, data)
	}
}

// handleEvents keeps a websocket open and sends the user's events.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	me := s.cfg.Auth.User(r)
	if me == "" {
		fail(w, http.StatusUnauthorized, "sign in for events")
		return
	}
	conn, err := websocket.Accept(w, r, nil) // same origin only
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	c := &client{send: make(chan []byte, 64), cancel: cancel, subs: map[string][]string{}}
	// Subscriptions to records (ADR 0019) are kept here, for records on the
	// write path, and also passed to the stand-in, if there is one, for its own.
	conn.SetReadLimit(64 << 10)
	fromClient := make(chan []byte, 16)
	go func() {
		defer cancel()
		for {
			_, m, err := conn.Read(ctx)
			if err != nil {
				return
			}
			s.hub.subscribe(c, m)
			if s.cfg.Fallback == nil {
				continue
			}
			select {
			case fromClient <- m:
			default:
			}
		}
	}()
	if s.cfg.Fallback != nil {
		go s.relay(ctx, r, c, fromClient)
	}
	h := s.hub
	h.mu.Lock()
	if h.conns[me] == nil {
		h.conns[me] = map[*client]struct{}{}
	}
	h.conns[me][c] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.conns[me], c)
		h.mu.Unlock()
	}()
	// A socket lasts only as long as its session: it closes when the user
	// signs out, the session expires, or the account is disabled.
	recheck := time.NewTicker(s.cfg.SessionRecheck)
	defer recheck.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-recheck.C:
			if s.auth.User(r) != me {
				_ = conn.Close(websocket.StatusPolicyViolation, "session ended")
				return
			}
		case msg := <-c.send:
			wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Write(wctx, websocket.MessageText, msg)
			wcancel()
			if err != nil {
				return
			}
		}
	}
}
