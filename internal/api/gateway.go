package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// The gateway moves the workspace onto the real API one command family at
// a time (roadmap step 4, ADR 0024). In development, with Config.Fallback
// set, this API answers what the write path covers and passes everything
// else to the stand-in server (cmd/devserver): reads it does not serve,
// commands it does not route, and the stand-in's own events, which it
// relays on the same websocket. Production has no fallback.

func (s *Server) gateway() {
	if s.cfg.Fallback == nil {
		return
	}
	s.proxy = httputil.NewSingleHostReverseProxy(s.cfg.Fallback)
	s.proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		s.cfg.Log.Warn("stand-in server unavailable", "path", r.URL.Path)
		fail(w, http.StatusBadGateway, "the development server is not available")
	}
	s.mux.HandleFunc("/", s.toStandIn) // every route this API does not serve
}

// toStandIn passes a request to the stand-in as the signed-in user.
func (s *Server) toStandIn(w http.ResponseWriter, r *http.Request) {
	who, err := s.standInUser(r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	r = r.Clone(r.Context())
	r.Header.Del(DevUserHeader)
	if who != "" {
		r.Header.Set(DevUserHeader, who)
	}
	if s.signIn != nil {
		if c := s.standInCookie(r); c != "" {
			r.Header.Set("Cookie", c)
		} else {
			r.Header.Del("Cookie")
		}
	}
	s.proxy.ServeHTTP(w, r)
}

// forward passes a command the write path does not handle yet to the
// stand-in, with the body already read.
func (s *Server) forward(w http.ResponseWriter, r *http.Request, body []byte) {
	r2 := r.Clone(r.Context())
	r2.Body = io.NopCloser(bytes.NewReader(body))
	r2.ContentLength = int64(len(body))
	s.toStandIn(w, r2)
}

// notFound answers 404, or asks the stand-in, which may know the record.
func (s *Server) notFound(w http.ResponseWriter, r *http.Request, msg string) {
	if s.proxy != nil {
		s.toStandIn(w, r)
		return
	}
	fail(w, http.StatusNotFound, msg)
}

// fetchFallback reads a JSON answer from the stand-in as the same user,
// for merging with records on the write path. ok is false without one.
func (s *Server) fetchFallback(r *http.Request) (data []byte, status int, ok bool) {
	if s.cfg.Fallback == nil {
		return nil, 0, false
	}
	u := *s.cfg.Fallback
	u.Path = strings.TrimSuffix(u.Path, "/") + r.URL.Path
	u.RawQuery = r.URL.RawQuery
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, 0, false
	}
	if v := s.standInCookie(r); v != "" {
		req.Header.Set("Cookie", v)
	}
	who, err := s.standInUser(r)
	if err != nil {
		s.cfg.Log.Error("user not read for the stand-in", "error", err)
		return nil, http.StatusServiceUnavailable, false
	}
	if who != "" {
		req.Header.Set(DevUserHeader, who)
	}
	if v := r.Header.Get("Accept-Language"); v != "" {
		req.Header.Set("Accept-Language", v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, false
	}
	defer resp.Body.Close()
	data, err = io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return data, resp.StatusCode, err == nil
}

// relay connects to the stand-in's event socket as the same user and
// passes its events to this socket's client, and the client's messages
// (subscriptions) to it. It returns when either side closes.
func (s *Server) relay(ctx context.Context, r *http.Request, c *client, fromClient <-chan []byte) {
	u := *s.cfg.Fallback
	u.Scheme = map[string]string{"https": "wss"}[u.Scheme]
	if u.Scheme == "" {
		u.Scheme = "ws"
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + r.URL.Path
	h := http.Header{}
	if v := s.standInCookie(r); v != "" {
		h.Set("Cookie", v)
	}
	if v, err := s.standInUser(r); err == nil && v != "" {
		h.Set(DevUserHeader, v)
	}
	dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	up, _, err := websocket.Dial(dctx, u.String(), &websocket.DialOptions{HTTPHeader: h})
	cancel()
	if err != nil {
		s.cfg.Log.Warn("stand-in events unavailable")
		return
	}
	defer up.CloseNow()
	up.SetReadLimit(1 << 20)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-fromClient:
				if up.Write(ctx, websocket.MessageText, m) != nil {
					return
				}
			}
		}
	}()
	for {
		_, m, err := up.Read(ctx)
		if err != nil {
			return
		}
		select {
		case c.send <- m:
		default:
			c.cancel() // too slow; the client reconnects
			return
		}
	}
}
