// Package devserver is a development stand-in for the OPEN x CMS API.
//
// It serves the same HTTP and WebSocket contract the generated UI uses
// (docs/ui-specification.md), from memory: generated cases and parties
// (internal/devdata), development users, groups, and messages, and the UI's
// preview data for everything else. It is not the production architecture:
// there is no queue, processor, primary, or replica. It must only run when
// OPENXCMS_ENV=DEV.
package devserver

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"openxcms/internal/plaintext"
	"openxcms/ui/caselists"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"openxcms/internal/devdata"
	"openxcms/internal/forms"
	"openxcms/internal/uigen"
)

// Limits that keep a public development server from growing without bound.
const (
	MaxMessageRunes = 4000
	MaxMessages     = 10000
	maxBody         = 64 << 10
	listLimit       = 200
	searchLimit     = 12
	sessionCookie   = "natcms_dev_user"
)

// Config configures a Server.
type Config struct {
	Base       string                     // path prefix, such as "/workspace"; empty for the site root
	Preview    map[string]json.RawMessage // preview data keyed by API path; supplies users and other views
	Web        string                     // optional directory of the generated UI to serve at Base/
	Data       *devdata.Data              // generated cases and parties
	Now        func() time.Time           // clock, for tests
	FormFinder http.Handler               // optional fictional form recommendations
	Forms      *forms.Library             // court forms; filings are accepted when set
	// Roles and the UI spec they apply to: each user's role limits the
	// commands they may send and the paths they may read. Nil allows all.
	Roles *uigen.Roles
	Spec  *uigen.Spec

	derived *derived // what an earlier server worked out from the same Data and Preview; tests only
}

type user struct {
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"`
	Initials    string `json:"initials"`
	RoleTitle   string `json:"roleTitle"`
	AvatarURL   string `json:"avatarUrl"`
	// Role is the user's own workspace role (Config.Roles), such as clerk or
	// judge. Roles adds those held through groups; RoleLabel names them all.
	Role      string   `json:"role,omitempty"`
	Roles     []string `json:"roles,omitempty"`
	RoleLabel string   `json:"roleLabel,omitempty"`
	// Permissions are the user's rights, such as "annotate": their own and
	// those their role grants.
	Permissions []string `json:"permissions,omitempty"`
	// RoleDefinitions are the roles held that the court made in User Admin,
	// as the API passes them on (devUserHeader).
	RoleDefinitions map[string]uigen.Role `json:"roleDefinitions,omitempty"`
	fromAPI         bool
}

type group struct {
	ID, Name, Description string
	Members               []string
	// Roles are workspace roles every member holds through the group.
	Roles []string
}

type message struct {
	ID, From, ToUser, ToGroup, Body string
	Sent                            time.Time
	Refs                            []reference
}

// reference is a case or party attached to a message. Titles come from the
// server's own records, never from the client.
type reference struct {
	Kind      string `json:"kind"`
	KindLabel string `json:"kindLabel"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	CaseID    string `json:"caseId"`
	Icon      string `json:"icon"`
}

// MaxReferences limits the references on one message.
const MaxReferences = 5

type client struct {
	send   chan []byte
	cancel context.CancelFunc
	// subs are the records each of the client's panes shows ("table/row"),
	// guarded by Server.mu (ADR 0019).
	subs map[string][]string
}

// Server holds the generated fixture and its session-local state.
type Server struct {
	cfg                       Config
	mu                        sync.Mutex
	users                     []user
	groups                    []*group
	messages                  []message
	notes                     []note
	noteSeen                  map[string]bool      // user/note → seen
	read                      map[string]time.Time // user/conversation → read through
	conns                     map[string]map[*client]struct{}
	hist                      *history           // changes to records, including annotations
	hearings                  map[string]hearing // hearings from the preview data
	accounts                  map[string]string  // payment accounts from the preview data: id → title
	bookmarks                 []note             // each user's bookmarks (user notes marked as bookmarks)
	allRecords, sharedRecords *records
	public                    *devdata.Public // the public portal's projection

	// Filings from the court forms page (guarded by mu).
	filings      []*filing
	access       *accessCache // combined roles; nil without Config.Roles
	filingByTask map[string]*filing
	reminded     map[string]time.Time       // case → when its overdue deadline was last reminded of
	cleared      map[string]clearedConcern  // "task/concern" → why it was cleared
	pauses       map[string]taskPause       // "user/task" → until when that user set it aside
	opened       map[string]map[string]bool // viewer → task ids they have opened: no longer new to them
	filingSeq    int
	uploads      *uploadSet // attachments staged before their filing (ADR 0020)
	tasks        *taskSet
	caseSeq      map[string]int // case number series by prefix
	cases        *caseSet       // cases opened, docket entries and hearings added in this session

	// Serialize acceptance, domain effects and result publication for retries.
	commandMu sync.Mutex
	requests  map[string]receipt
	outcomes  map[string]commandResult
}

type records struct {
	*devdata.Data
	index   *devdata.Index
	cases   map[string]devdata.Case
	parties map[string]devdata.Party
}

func newRecords(data *devdata.Data) *records {
	r := &records{Data: data, index: devdata.NewIndex(data), cases: map[string]devdata.Case{}, parties: map[string]devdata.Party{}}
	for _, c := range data.Cases {
		r.cases[c.ID] = c
	}
	for _, p := range data.Parties {
		r.parties[p.ID] = p
	}
	return r
}

// In the generated fixture, Rosa is assigned the confidential cases. Other
// development accounts see parties through their nonconfidential cases.
func (s *Server) recordsFor(viewer string) *records {
	if viewer == rosaID {
		return s.allRecords
	}
	return s.sharedRecords
}

// New builds a server. Development users come from the preview data's /api/v1/dev/users.
func New(cfg Config) (*Server, error) {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Data == nil {
		return nil, errors.New("devserver: no generated data")
	}
	s := &Server{
		cfg: cfg, groups: seedGroups(), messages: seedMessages(),
		requests: map[string]receipt{}, outcomes: map[string]commandResult{},
		read: map[string]time.Time{}, noteSeen: map[string]bool{}, conns: map[string]map[*client]struct{}{},
		filingByTask: map[string]*filing{}, opened: map[string]map[string]bool{}, pauses: map[string]taskPause{}, cleared: map[string]clearedConcern{}, reminded: map[string]time.Time{}, caseSeq: map[string]int{}, cases: newCaseSet(), uploads: newUploadSet(),
	}
	if err := json.Unmarshal(cfg.Preview["/api/v1/dev/users"], &s.users); err != nil || len(s.users) == 0 {
		return nil, fmt.Errorf("devserver: preview data needs /api/v1/dev/users: %v", err)
	}
	if err := s.setupRoles(); err != nil {
		return nil, err
	}
	s.tasks = previewTasks(cfg.Preview)
	s.hearings = previewHearings(cfg.Preview)
	s.accounts = previewAccounts(cfg.Preview)
	d := cfg.derived
	if d == nil {
		d = derive(cfg.Data, s.hearings)
	}
	s.allRecords, s.sharedRecords, s.public, s.hist = d.all, d.shared, d.public, d.history.clone()
	return s, nil
}

// derived is what a server works out from its generated data. A server only
// reads it, apart from the history, of which each has its own copy, so the
// tests give many servers the same one.
type derived struct {
	all, shared *records
	public      *devdata.Public
	history     *history
}

func derive(data *devdata.Data, hearings map[string]hearing) *derived {
	return &derived{newRecords(data), newRecords(data.WithoutConfidential()), data.Public(devdata.DefaultPublicPolicy), buildHistory(data, hearings)}
}

// Handler returns the HTTP handler for the API, and the UI when Config.Web is set.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	api := s.cfg.Base + "/api/v1/"
	mux.HandleFunc("GET "+api+"me", s.handleMe)
	mux.HandleFunc("GET "+api+"dev/users", s.handleUsers)
	mux.HandleFunc("POST "+api+"dev/session", s.handleSession)
	mux.HandleFunc("POST "+api+"auth/signout", s.handleSignOut)
	// A development session does not end by itself, so there is no warning to give.
	noEnd := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }
	mux.HandleFunc("GET "+api+"auth/session", noEnd)
	mux.HandleFunc("POST "+api+"auth/session", noEnd)
	mux.HandleFunc("GET "+api+"conversations", s.handleConversations)
	mux.HandleFunc("GET "+api+"conversations/{id}", s.handleConversation)
	mux.HandleFunc("GET "+api+"search", s.handleSearch)
	mux.HandleFunc("GET "+api+"case-lists", s.handleCaseLists)
	mux.HandleFunc("GET "+api+"case-filter-options", s.handleCaseFilterOptions)
	// Record reads leave out the fields the caller's roles cannot view.
	mux.HandleFunc("GET "+api+"case-lists/{id}/cases", s.redacted("court_case", s.handleCaseList))
	mux.HandleFunc("GET "+api+"cases/{id}", s.redacted("court_case", s.handleCase))
	mux.HandleFunc("GET "+api+"cases/{id}/documents", s.handleCaseDocuments)
	mux.HandleFunc("GET "+api+"deadline-lists", s.handleDeadlineLists)
	mux.HandleFunc("GET "+api+"deadline-lists/{id}/cases", s.redacted("court_case", s.handleDeadlineList))
	mux.HandleFunc("GET "+api+"party-lists", s.handlePartyLists)
	mux.HandleFunc("GET "+api+"party-lists/{id}/parties", s.redacted("party", s.handlePartyList))
	mux.HandleFunc("GET "+api+"parties/{id}", s.redacted("party", s.handleParty))
	mux.HandleFunc("GET "+api+"notices", s.handleNotices)
	mux.HandleFunc("GET "+api+"recipients", s.handleRecipients)
	mux.HandleFunc("GET "+api+"cases/{id}/history", s.handleHistory("court_case"))
	mux.HandleFunc("GET "+api+"parties/{id}/history", s.handleHistory("party"))
	mux.HandleFunc("GET "+api+"hearings/{id}", s.redacted("hearing", s.handleHearing))
	mux.HandleFunc("GET "+api+"calendars", s.handleCalendars)
	mux.HandleFunc("GET "+api+"calendar-filter-options", s.handleCalendarFilterOptions)
	mux.HandleFunc("GET "+api+"calendars/{id}/settings", s.redacted("hearing", s.handleCalendarSettings))
	mux.HandleFunc("GET "+api+"hearings/{id}/history", s.handleHistory("hearing"))
	mux.HandleFunc("GET "+api+"hearing-week", s.handleHearingWeek)
	mux.HandleFunc("GET "+api+"reports/{id}", s.handleReport)
	mux.HandleFunc("GET "+api+"dev/report-facts", s.handleReportFacts)
	mux.HandleFunc("GET "+api+"table-rows", s.handleTableRows)
	mux.HandleFunc("GET "+api+"dashboard/messages", s.handleDashboardMessages)
	mux.HandleFunc("GET "+api+"dashboard/flags", s.handleDashboardFlags)
	mux.HandleFunc("GET "+api+"dashboard/changes", s.handleDashboardChanges(false))
	mux.HandleFunc("GET "+api+"dashboard/annotations", s.handleDashboardChanges(true))
	mux.HandleFunc("GET "+api+"bookmarks", s.handleBookmarks)
	mux.HandleFunc("GET "+api+"tasks/{id}", s.handleTask)
	mux.HandleFunc("GET "+api+"queues", s.handleQueues)
	mux.HandleFunc("GET "+api+"queues/{id}/tasks", s.handleQueueTasks)
	mux.HandleFunc("GET "+api+"filings/{id}/items/{n}", s.handleFilingItem)
	mux.HandleFunc("GET "+api+"filings/{id}/items/{n}/file", s.handleFilingFile)
	mux.HandleFunc("POST "+api+"uploads", s.handleUpload)
	mux.HandleFunc("GET "+api+"uploads/{id}", s.handleUploadStatus)
	mux.HandleFunc("POST "+api+"commands", s.handleCommand)
	mux.HandleFunc("GET "+api+"commands/{id}", s.handleCommandResult)
	mux.HandleFunc("GET "+api+"events", s.handleEvents)
	mux.HandleFunc("GET "+api, s.handlePreview)
	if s.cfg.Web != "" {
		mux.Handle("GET "+s.cfg.Base+"/", http.StripPrefix(s.cfg.Base, http.FileServer(http.Dir(s.cfg.Web))))
	}
	// The public portal's reads have no session: they bypass the roles.
	public := s.publicHandler()
	staff := s.enforceReads(mux)
	prefix := s.cfg.Base + "/api/v1/public/"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, prefix) {
			public.ServeHTTP(w, r)
			return
		}
		staff.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, reason string) {
	writeJSON(w, status, map[string]string{"error": reason})
}

// devUserHeader carries the user as the API reads them from the database
// (api.DevUserHeader), so changes in User Admin apply here too. The API drops
// a caller's own. Like the session cookie, it proves nothing by itself: this
// server is for development and listens only on the loopback address.
const devUserHeader = "X-Openxcms-Dev-User"

// current returns a development identity only for a user the API names or a
// recognized session cookie.
func (s *Server) current(r *http.Request) user {
	if h := r.Header.Get(devUserHeader); h != "" {
		u := user{}
		if json.Unmarshal([]byte(h), &u) == nil && u.UserID != "" {
			u.fromAPI = true
			return u
		}
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		for _, u := range s.users {
			if u.UserID == c.Value {
				return u
			}
		}
	}
	return user{}
}

func (s *Server) userByID(id string) (user, bool) {
	for _, u := range s.users {
		if u.UserID == id {
			return u, true
		}
	}
	return user{}, false
}

// The demo signs a new browser into its default account on entry.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := s.current(r)
	if u.UserID == "" {
		u = s.users[0]
		s.setSession(w, r, u.UserID)
	}
	writeJSON(w, 200, u)
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.users) }

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID string `json:"userId"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		fail(w, 400, "bad request")
		return
	}
	if _, ok := s.userByID(req.UserID); !ok {
		fail(w, 404, "no such user")
		return
	}
	s.setSession(w, r, req.UserID)
	writeJSON(w, 200, map[string]string{"userId": req.UserID})
}

// handleSignOut ends the development session, as the real API's sign-out
// does (ADR 0029); the demo then signs the browser into its default user.
func (s *Server) handleSignOut(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: s.cfg.Base + "/", MaxAge: -1, HttpOnly: true,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
	writeJSON(w, 200, map[string]string{"signedOut": "true"})
}

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, id string) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: id, Path: s.cfg.Base + "/", HttpOnly: true,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
}

// ------------------------------------------------------------------ messaging

// A conversation id is "g-<group id>" or "u-<other user id>", from the viewer's side.
func convOf(m message, viewer string) string {
	switch {
	case m.ToGroup != "":
		return "g-" + m.ToGroup
	case m.From == viewer:
		return "u-" + m.ToUser
	default:
		return "u-" + m.From
	}
}

func (s *Server) inGroup(g *group, userID string) bool {
	for _, m := range g.Members {
		if m == userID {
			return true
		}
	}
	return false
}

func (s *Server) group(id string) *group {
	for _, g := range s.groups {
		if g.ID == id {
			return g
		}
	}
	return nil
}

// visible reports whether a message belongs to the viewer's conversations.
func (s *Server) visible(m message, viewer string) bool {
	if m.ToGroup != "" {
		g := s.group(m.ToGroup)
		return g != nil && s.inGroup(g, viewer)
	}
	return m.From == viewer || m.ToUser == viewer
}

type convItem struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Kind   string `json:"kind"`
	Icon   string `json:"icon"`
	Unread int    `json:"unread"`
}

func (s *Server) handleConversations(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	unread := s.unreadByConv(me.UserID)
	var out []convItem
	for _, g := range s.groups {
		if s.inGroup(g, me.UserID) {
			out = append(out, convItem{"g-" + g.ID, g.Name, "Groups", "people", unread["g-"+g.ID]})
		}
	}
	for _, u := range s.users {
		if u.UserID != me.UserID {
			out = append(out, convItem{"u-" + u.UserID, u.DisplayName, "People", "person", unread["u-"+u.UserID]})
		}
	}
	out = append(out, convItem{notesConv, "Recent notes", "Notes", "doc", s.unseenNotes(me.UserID)})
	writeJSON(w, 200, out)
}

// unreadByConv counts unread messages per conversation. Caller holds mu.
func (s *Server) unreadByConv(viewer string) map[string]int {
	unread := map[string]int{}
	for _, m := range s.messages {
		if m.From != viewer && s.visible(m, viewer) {
			if c := convOf(m, viewer); m.Sent.After(s.read[viewer+"/"+c]) {
				unread[c]++
			}
		}
	}
	return unread
}

// handleNotices returns the viewer's unread notices: unread messages plus unseen notes.
func (s *Server) handleNotices(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	s.mu.Lock()
	n := s.unseenNotes(me.UserID)
	for _, c := range s.unreadByConv(me.UserID) {
		n += c
	}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]int{"count": n})
}

type threadMessage struct {
	Author     string      `json:"author"`
	Text       string      `json:"text"`
	SentAt     time.Time   `json:"sentAt"`
	Mine       bool        `json:"mine"`
	References []reference `json:"references"`
	Tag        string      `json:"tag,omitempty"` // "Flagged to …" on flags
}

// handleConversation returns a thread and marks it read for the viewer.
// (The real API will mark reads with a command; this stand-in does it on read.)
func (s *Server) handleConversation(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	id := r.PathValue("id")
	if id == notesConv {
		s.handleRecentNotes(w, me)
		return
	}
	s.mu.Lock()
	title, subtitle, ok := s.describe(id, me.UserID)
	if !ok {
		s.mu.Unlock()
		fail(w, 404, "no such conversation")
		return
	}
	msgs := []threadMessage{}
	var newest time.Time
	for _, m := range s.messages {
		if s.visible(m, me.UserID) && convOf(m, me.UserID) == id {
			author, _ := s.userByID(m.From)
			refs := []reference{}
			for _, attached := range m.Refs {
				if ref, ok := s.recordsFor(me.UserID).lookupRef(attached.Kind, attached.ID); ok {
					refs = append(refs, ref)
				}
			}
			msgs = append(msgs, threadMessage{Author: author.DisplayName, Text: m.Body, SentAt: m.Sent, Mine: m.From == me.UserID, References: refs})
			if m.Sent.After(newest) {
				newest = m.Sent
			}
		}
	}
	key := me.UserID + "/" + id
	changed := newest.After(s.read[key])
	if changed {
		s.read[key] = newest
	}
	s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"title": title, "subtitle": subtitle, "messages": msgs})
	if changed {
		s.push(me.UserID, map[string]any{"type": "changed", "paths": []string{"/api/v1/conversations", "/api/v1/notices", "/api/v1/dashboard/messages", "/api/v1/dashboard/flags"}})
	}
}

// describe names a conversation from the viewer's side. Caller holds mu.
func (s *Server) describe(id, viewer string) (title, subtitle string, ok bool) {
	switch {
	case strings.HasPrefix(id, "g-"):
		g := s.group(strings.TrimPrefix(id, "g-"))
		if g == nil || !s.inGroup(g, viewer) {
			return "", "", false
		}
		var names []string
		for _, m := range g.Members {
			u, _ := s.userByID(m)
			names = append(names, u.DisplayName)
		}
		return g.Name, strings.Join(names, ", "), true
	case strings.HasPrefix(id, "u-"):
		u, found := s.userByID(strings.TrimPrefix(id, "u-"))
		if !found || u.UserID == viewer {
			return "", "", false
		}
		return u.DisplayName, u.RoleTitle, true
	}
	return "", "", false
}

type command struct {
	Type      string            `json:"type"`
	RequestID string            `json:"requestId"`
	Target    map[string]string `json:"target"`
	Input     map[string]any    `json:"input"`
	// txID is the command ID assigned on acceptance: the transaction that
	// documents the command creates name on every page (ADR 0020).
	txID string
}

type receipt struct {
	fingerprint           [sha256.Size]byte
	commandID, conflictID string
}

type commandResult struct {
	Owner     string `json:"-"`
	Type      string `json:"type"`
	CommandID string `json:"commandId"`
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason,omitempty"`
	// Receipt and Filing describe a committed filing.submit.
	Receipt string `json:"receipt,omitempty"`
	Filing  string `json:"filing,omitempty"`
}

// A caller can recover its own result if it missed the WebSocket notification.
func (s *Server) handleCommandResult(w http.ResponseWriter, r *http.Request) {
	s.commandMu.Lock()
	result, ok := s.outcomes[r.PathValue("id")]
	s.commandMu.Unlock()
	if !ok || result.Owner != s.current(r).UserID {
		fail(w, http.StatusNotFound, "no such command")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	if me.UserID == "" {
		fail(w, http.StatusUnauthorized, "a development session is required")
		return
	}
	var cmd command
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFilingBytes))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cmd); err != nil {
		fail(w, 400, "bad request")
		return
	}
	// Only a filing of court forms may be larger than other commands.
	if len(body) > maxBody && cmd.Type != "filing.submit" {
		fail(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	if cmd.RequestID == "" || len(cmd.RequestID) > 64 || cmd.Type == "" {
		fail(w, 400, "type and requestId are required")
		return
	}
	result := s.applyCommand(me, cmd)
	writeJSON(w, http.StatusAccepted, map[string]string{"commandId": result.CommandID})
	s.push(me.UserID, result)
}

// The development server retains receipts and outcomes for the lifetime of its
// in-memory records. Retrying a rejected command also returns the original result.
func (s *Server) applyCommand(actor user, cmd command) commandResult {
	content, _ := json.Marshal(cmd) // decoded JSON values; map keys are sorted
	fingerprint := sha256.Sum256(content)
	key := actor.UserID + "/" + cmd.RequestID
	s.commandMu.Lock()
	defer s.commandMu.Unlock()
	original, exists := s.requests[key]
	if exists {
		if original.fingerprint == fingerprint {
			return s.outcomes[original.commandID]
		}
		if original.conflictID != "" {
			return s.outcomes[original.conflictID]
		}
	}
	result := commandResult{Owner: actor.UserID, Type: "commandOutcome", CommandID: rand.Text(), Outcome: "committed"}
	cmd.txID = result.CommandID
	if exists {
		original.conflictID = result.CommandID
		s.requests[key] = original
		result.Outcome = "conflict"
		result.Reason = "This request ID was already used with different content."
	} else {
		// The role's commands are checked at commit time, like any authority.
		if result.Reason = s.roleDenies(actor, cmd.Type); result.Reason == "" {
			switch cmd.Type {
			case "hearing.outcome", "deadline.satisfy", "deadline.extend":
				// The court record keeps these (internal/casework); fixture
				// cases have none to change.
				result.Reason = "Example cases do not keep hearing outcomes or deadlines. Use a case accepted from the court forms page."
			case "case.seal", "case.unseal", "case.expunge", "access.breakGlass":
				// Sealing and break-glass act on the court record (ADR 0028).
				result.Reason = "Example cases cannot be sealed, unsealed, expunged, or opened with break-glass access. Use a case accepted from the court forms page."
			case "payment.record", "fee.waive", "ledger.reverse", "fee.assess", "order.enter", "order.sign", "service.record":
				// Money, orders, and service are on the court's ledger and
				// record (ADR 0031, ADR 0032); fixture cases have neither.
				result.Reason = "Example cases and accounts do not keep a ledger, orders, or service. Use a case accepted from the court forms page."
			case "message.send":
				result.Reason = s.sendMessage(actor, cmd)
			case "note.add":
				result.Reason = s.addNote(actor, cmd, result.CommandID, false)
			case "note.flag":
				result.Reason = s.addNote(actor, cmd, result.CommandID, true)
			case "annotation.set":
				result.Reason = s.annotate(actor, cmd)
			case "task.pause", "task.resume":
				result.Reason = s.pauseTask(actor, cmd)
			case "concern.clear":
				result.Reason = s.clearConcern(actor, cmd)
			case "bookmark.set":
				result.Reason = s.setBookmark(actor, cmd, result.CommandID)
			case "filing.submit":
				var fl *filing
				if fl, result.Reason = s.submitFiling(actor, cmd); fl != nil {
					result.Receipt, result.Filing = fl.Receipt, fl.Caption
					s.pushQueueChange(fl, false)
				}
			case "filing.assignJudge", "case.assignJudge":
				if result.Reason = s.assignJudge(actor, cmd); result.Reason == "" {
					if cmd.Type == "case.assignJudge" {
						s.pushCaseChange(cmd.Target["list"], true)
					} else {
						s.pushQueueChange(s.filingFromTask(cmd.Target["list"]), true)
					}
				}
			case "filing.issue":
				if result.Reason = s.issueDocuments(actor, cmd); result.Reason == "" {
					s.pushQueueChange(s.filingByTask[cmd.Target["list"]], true)
				}
			case "filing.accept":
				var caseID string
				if caseID, result.Reason = s.acceptFiling(actor, cmd); caseID != "" {
					s.pushQueueChange(s.filingFromTask(cmd.Target["list"]), true)
					s.pushCaseChange(caseID, true)
				}
			case "filing.return":
				if result.Reason = s.returnFiling(actor, cmd); result.Reason == "" {
					if fl := s.filingFromTask(cmd.Target["list"]); fl != nil {
						s.pushQueueChange(fl, true)
					}
				}
			case "task.assign":
				if result.Reason = s.assignFiling(actor, cmd); result.Reason == "" {
					if fl := s.filingFromTask(cmd.Target["list"]); fl != nil {
						s.pushQueueChange(fl, true)
					}
				}
			case "review.recommend", "review.question":
				if result.Reason = s.reviewFiling(actor, cmd, cmd.Type == "review.recommend"); result.Reason == "" {
					s.pushQueueChange(s.filingFromTask(cmd.Target["list"]), true)
				}
			case "deadline.remind":
				if result.Reason = s.remindExample(actor, cmd); result.Reason == "" {
					s.pushCaseChange(cmd.Target["list"], false)
				}
			case "docket.addEntry":
				var caseID string
				if caseID, result.Reason = s.addDocketEntry(actor, cmd); caseID != "" {
					s.pushCaseChange(caseID, false)
				}
			case "hearing.set":
				var caseID string
				if caseID, result.Reason = s.setHearing(actor, cmd); caseID != "" {
					s.pushCaseChange(caseID, false, "/api/v1/hearing-week")
				}
			}
		}
		if result.Reason != "" {
			result.Outcome = "rejected"
		}
		s.requests[key] = receipt{fingerprint: fingerprint, commandID: result.CommandID}
	}
	s.outcomes[result.CommandID] = result
	return result
}

// sendMessage stores a message and notifies everyone in the conversation.
// It returns a rejection reason, or "" on success.
func (s *Server) sendMessage(me user, cmd command) string {
	text, _ := cmd.Input["text"].(string)
	text = strings.TrimSpace(text)
	if text == "" {
		return "The message is empty."
	}
	if utf8.RuneCountInString(text) > MaxMessageRunes {
		return fmt.Sprintf("Messages are limited to %d characters.", MaxMessageRunes)
	}
	refs, reason := s.recordsFor(me.UserID).references(cmd.Input["references"])
	if reason != "" {
		return reason
	}
	conv := cmd.Target["conversations"]
	s.mu.Lock()
	if _, _, ok := s.describe(conv, me.UserID); !ok {
		s.mu.Unlock()
		return "You cannot send to that conversation."
	}
	m := message{ID: cmd.RequestID, From: me.UserID, Body: text, Sent: s.cfg.Now(), Refs: refs}
	var recipients []string
	if strings.HasPrefix(conv, "g-") {
		m.ToGroup = strings.TrimPrefix(conv, "g-")
		recipients = append(recipients, s.group(m.ToGroup).Members...)
	} else {
		m.ToUser = strings.TrimPrefix(conv, "u-")
		recipients = []string{me.UserID, m.ToUser}
	}
	s.messages = append(s.messages, m)
	if len(s.messages) > MaxMessages {
		s.messages = s.messages[len(s.messages)-MaxMessages:]
	}
	s.read[me.UserID+"/"+conv] = m.Sent // your own message is read
	s.mu.Unlock()

	preview := text
	if utf8.RuneCountInString(preview) > 80 {
		preview = string([]rune(preview)[:80]) + "…"
	}
	for _, uid := range recipients {
		c := convOf(m, uid)
		s.push(uid, map[string]any{"type": "changed", "paths": []string{"/api/v1/conversations", "/api/v1/conversations/" + c, "/api/v1/notices", "/api/v1/dashboard/messages", "/api/v1/dashboard/flags"}})
		if uid != me.UserID {
			s.push(uid, map[string]any{"type": "notice", "text": me.DisplayName + ": " + preview})
		}
	}
	return ""
}

// references checks the references sent with a message against the generated
// data and rebuilds them from it. It returns a rejection reason, or "".
func (r *records) references(raw any) ([]reference, string) {
	if raw == nil {
		return nil, ""
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, "References must be a list."
	}
	if len(list) > MaxReferences {
		return nil, fmt.Sprintf("A message can have at most %d references.", MaxReferences)
	}
	var out []reference
	for _, item := range list {
		m, _ := item.(map[string]any)
		kind, _ := m["kind"].(string)
		id, _ := m["id"].(string)
		ref, ok := r.lookupRef(kind, id)
		if !ok {
			return nil, "A reference is not a known case or party."
		}
		out = append(out, ref)
	}
	return out, ""
}

func (r *records) lookupRef(kind, id string) (reference, bool) {
	switch kind {
	case "case":
		c, ok := r.cases[id]
		if !ok {
			return reference{}, false
		}
		return reference{Kind: "case", KindLabel: "Case", ID: c.ID, Title: c.Number + " · " + c.Caption, CaseID: c.ID, Icon: "folder"}, true
	case "party":
		p, ok := r.parties[id]
		cases := r.CasesOf(id)
		if !ok || len(cases) == 0 {
			return reference{}, false
		}
		return reference{Kind: "party", KindLabel: "Party", ID: id, Title: p.Name(), CaseID: r.Cases[cases[0]].ID, Icon: "person"}, true
	}
	return reference{}, false
}

// ---------------------------------------------------------------- events

// handleEvents keeps a WebSocket open and sends the signed-in user's events.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	me := s.current(r)
	conn, err := websocket.Accept(w, r, nil) // same-origin only
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	c := &client{send: make(chan []byte, 64), cancel: cancel, subs: map[string][]string{}}
	// The client sends only subscriptions: the records each pane shows.
	conn.SetReadLimit(64 << 10)
	go func() {
		defer cancel()
		for {
			typ, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			if typ == websocket.MessageText {
				s.subscribe(me, c, data)
			}
		}
	}()
	s.mu.Lock()
	if s.conns[me.UserID] == nil {
		s.conns[me.UserID] = map[*client]struct{}{}
	}
	s.conns[me.UserID][c] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns[me.UserID], c)
		s.mu.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-c.send:
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

// push sends an event to every open socket of a user. A full buffer closes the socket so
// the client reconnects, refreshes its view and reconciles outstanding results.
func (s *Server) push(userID string, v any) {
	if m, ok := v.(map[string]any); ok && m["type"] == "changed" {
		if paths, ok := m["paths"].([]string); ok {
			s.pushChanged(userID, paths)
			return
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns[userID] {
		s.deliver(userID, c, data)
	}
}

// deliver queues data on one client, dropping a client too slow to keep up.
// The caller holds s.mu.
func (s *Server) deliver(userID string, c *client, data []byte) {
	select {
	case c.send <- data:
	default:
		delete(s.conns[userID], c)
		c.cancel()
	}
}

// ------------------------------------------------------------ record subscriptions (ADR 0019)

// MaxSubscriptions limits the records one connection may subscribe to.
const MaxSubscriptions = 500

// recordPath matches the API path of one record: /api/v1/cases/{id} and the
// like, whose changes go only to connections showing that record.
var recordPath = regexp.MustCompile(`^/api/v1/(cases|parties|hearings|tasks|accounts)/([^/]+)$`)

var recordTables = map[string]string{"cases": "court_case", "parties": "party", "hearings": "hearing", "tasks": "task", "accounts": "account"}

// subscribe replaces the records one pane of a client shows:
// {"type":"subscribe","pane":"cases/list","rows":[{"table","row"}]}. Only
// records the user may see now are kept, up to MaxSubscriptions in all.
func (s *Server) subscribe(me user, c *client, data []byte) {
	var msg struct {
		Type string
		Pane string
		Rows []struct{ Table, Row string }
	}
	if json.Unmarshal(data, &msg) != nil || msg.Type != "subscribe" || msg.Pane == "" || len(msg.Pane) > 100 {
		return
	}
	var keys []string
	for _, r := range msg.Rows {
		if bookmarkKind(r.Table) < 0 || r.Row == "" || len(keys) >= MaxSubscriptions {
			continue
		}
		if _, ok := s.rowRef(me.UserID, r.Table, r.Row); ok && s.canRead(me, rowPath(r.Table, r.Row)) {
			keys = append(keys, r.Table+"/"+r.Row)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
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
}

// pushChanged tells a user's connections what changed. A record's own path
// goes only to connections that show the record, as recordChanged; other
// paths (lists, tiles, history, badges) go to all of them, as changed.
func (s *Server) pushChanged(userID string, paths []string) {
	var others, records []string
	for _, p := range paths {
		if m := recordPath.FindStringSubmatch(p); m != nil {
			records = append(records, recordTables[m[1]]+"/"+m[2])
		} else {
			others = append(others, p)
		}
	}
	var changed []byte
	if len(others) > 0 {
		changed, _ = json.Marshal(map[string]any{"type": "changed", "paths": others})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns[userID] {
		if changed != nil {
			s.deliver(userID, c, changed)
		}
		var rows []map[string]string
		for _, k := range records {
			if c.shows(k) {
				table, row, _ := strings.Cut(k, "/")
				rows = append(rows, map[string]string{"table": table, "row": row})
			}
		}
		if len(rows) > 0 {
			data, _ := json.Marshal(map[string]any{"type": "recordChanged", "rows": rows})
			s.deliver(userID, c, data)
		}
	}
}

// shows reports whether any pane of the client shows the record key.
func (c *client) shows(key string) bool {
	for _, keys := range c.subs {
		if slices.Contains(keys, key) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------ cases and search

type searchResult struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	KindLabel string `json:"kindLabel"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle"`
	Icon      string `json:"icon"`
	CaseID    string `json:"caseId"`
}

// handleSearch answers the search boxes. Without kind it searches cases and
// parties (the menu bar). With kind it searches only that kind of record,
// for a view's own search box: case, party, hearing, task, or account.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := plaintext.Cut(r.URL.Query().Get("q"), 200)
	kind := r.URL.Query().Get("kind")
	switch kind {
	case "", "case", "party":
	case "hearing", "task", "account":
		writeJSON(w, 200, s.searchRecords(s.current(r), kind, q))
		return
	default:
		fail(w, 400, "kind is case, party, hearing, task, or account")
		return
	}
	out := []searchResult{}
	if kind != "party" {
		out = append(out, s.searchSessionCases(me(s, r), q)...)
	}
	if len(out) > searchLimit {
		out = out[:searchLimit]
	}
	limit := searchLimit - len(out)
	if kind != "" {
		limit = searchLimit * 20 // then keep only the kind asked for
	}
	for _, h := range s.recordsFor(me(s, r)).index.Search(q, limit) {
		if kind != "" && h.Kind != kind {
			continue
		}
		if len(out) >= searchLimit {
			break
		}
		res := searchResult{Kind: h.Kind, ID: h.ID, Title: h.Title, Subtitle: h.Subtitle, CaseID: h.CaseID, KindLabel: "Case", Icon: "folder"}
		if h.Kind == "party" {
			res.KindLabel, res.Icon = "Party", "person"
		}
		out = append(out, res)
	}
	if kind != "case" && len(out) < searchLimit {
		out = append(out, s.searchAddresses(s.current(r), q)...)
	}
	writeJSON(w, 200, out)
}

// searchRecords searches the hearings, tasks, or payment accounts the user
// may see, by every word of their title and case, ordered by title.
func (s *Server) searchRecords(viewer user, kind, q string) []searchResult {
	out := []searchResult{}
	add := func(id, title, subtitle string, text ...string) {
		ref, ok := s.rowRef(viewer.UserID, kind, id)
		if !ok || !s.canRead(viewer, rowPath(kind, id)) {
			return
		}
		if title == "" {
			title = ref.Title
		}
		if matches(q, append(text, title)...) {
			out = append(out, searchResult{Kind: kind, ID: id, KindLabel: ref.KindLabel, Title: title, Subtitle: subtitle, Icon: ref.Icon})
		}
	}
	join := func(parts ...string) string {
		var keep []string
		for _, p := range parts {
			if p != "" {
				keep = append(keep, p)
			}
		}
		return strings.Join(keep, " · ")
	}
	str := func(m map[string]any, k string) string { v, _ := m[k].(string); return v }
	switch kind {
	case "hearing":
		for id, h := range s.hearings {
			when := ""
			if !h.Start.IsZero() {
				when = h.Start.Format(time.DateOnly)
			}
			add(id, h.Title, join(str(h.Values, "caseNumber"), when), str(h.Values, "caseNumber"), str(h.Values, "caseCaption"), str(h.Values, "department"))
		}
	case "task":
		s.tasks.mu.RLock()
		tasks := make([]task, 0, len(s.tasks.m))
		for _, t := range s.tasks.m {
			tasks = append(tasks, t)
		}
		s.tasks.mu.RUnlock()
		for _, t := range tasks {
			var row map[string]any
			_ = json.Unmarshal(t.Item, &row)
			add(t.ID, t.Title, join(str(row, "caseNumber"), str(row, "caseCaption")), str(row, "caseNumber"), str(row, "caseCaption"))
		}
	case "account":
		for id := range s.accounts {
			add(id, "", "", id)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return strings.ToLower(out[a].Title) < strings.ToLower(out[b].Title) })
	if len(out) > searchLimit {
		out = out[:searchLimit]
	}
	return out
}

func (s *Server) handleCaseLists(w http.ResponseWriter, r *http.Request) {
	f, ok := s.caseFilters(w, r)
	if !ok {
		return
	}
	counts := make([]int, len(caselists.Lists))
	for c, filed := range s.listCases(me(s, r)) {
		if f.matches(c, filed) {
			for i, l := range caselists.Lists {
				if l.Includes(c.Practice, c.Confidential) {
					counts[i]++
				}
			}
		}
	}
	var out []map[string]any
	for i, l := range caselists.Lists {
		out = append(out, map[string]any{"id": l.ID, "label": l.Label, "group": l.Group, "icon": l.Icon, "count": counts[i]})
	}
	writeJSON(w, 200, out)
}

// handleCaseList returns the newest cases in a list, up to listLimit.
func (s *Server) handleCaseList(w http.ResponseWriter, r *http.Request) {
	f, ok := s.caseFilters(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	for _, l := range caselists.Lists {
		if l.ID != id {
			continue
		}
		out := []map[string]any{}
		for c, filed := range s.listCases(me(s, r)) {
			if l.Includes(c.Practice, c.Confidential) && f.matches(c, filed) {
				row := map[string]any{"id": c.ID, "caption": c.Caption, "caseNumber": c.Number, "stateLabel": c.State,
					"opened": c.Opened.Format(time.DateOnly), "confidential": c.Confidential}
				markStanding(c, row)
				if _, ok := s.cases.get(c.ID, me(s, r)); ok {
					row["assignmentState"] = "ready"
				}
				out = append(out, row)
				if len(out) == listLimit {
					break
				}
			}
		}
		writeJSON(w, 200, out)
		return
	}
	fail(w, 404, "no such list")
}

func (s *Server) handleCase(w http.ResponseWriter, r *http.Request) {
	records := s.recordsFor(me(s, r))
	c, ok := records.cases[r.PathValue("id")]
	opened, isOpened := s.cases.get(r.PathValue("id"), me(s, r))
	if !ok && !isOpened {
		s.handlePreview(w, r) // the fictional cases in the preview data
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
	viewer := me(s, r)
	if isOpened {
		c.ID = opened.ID
	}
	notes, changed := s.notesFor("court_case", c.ID, viewer, t)
	if changed {
		defer s.push(viewer, map[string]any{"type": "changed", "paths": []string{"/api/v1/notices", "/api/v1/dashboard/messages", "/api/v1/dashboard/flags", "/api/v1/conversations", "/api/v1/conversations/" + notesConv}})
	}
	if isOpened {
		out := s.sessionCaseDetail(opened, viewer, t)
		out["judges"] = s.judgeChoices(viewer)
		out["notes"] = notes
		s.mu.Lock()
		out = s.hist.valuesAt("court_case", c.ID, out, t)
		out["annotations"] = s.hist.annotationsAt("court_case", c.ID, t)
		s.mu.Unlock()
		writeJSON(w, 200, out)
		return
	}
	parties := []map[string]any{}
	for _, p := range c.Parties {
		parties = append(parties, map[string]any{"partyId": p.PartyID, "name": records.parties[p.PartyID].Name(), "role": p.Role, "cases": len(records.CasesOf(p.PartyID))})
	}
	docket := []map[string]any{}
	for _, d := range c.Docket {
		if sliced && d.Entered.After(t) {
			continue // not yet entered at that time
		}
		docket = append(docket, map[string]any{"number": d.Number, "entered": d.Entered.Format("2006-01-02"), "text": d.Text})
	}
	sort.Slice(docket, func(a, b int) bool { return docket[a]["number"].(int) < docket[b]["number"].(int) })
	docket = append(docket, s.cases.docketRows(c.ID, viewer, s.generatedDocketLen(c.ID), t)...)
	out := map[string]any{
		"caption": c.Caption, "caseNumber": c.Number, "caseType": c.TypeLabel, "definitionVersion": 1,
		"stateLabel": c.State, "opened": c.Opened.Format("2006-01-02"), "judge": c.Judge,
		"filed": c.Opened.Format(time.DateOnly), "county": c.County,
		"confidential": c.Confidential, "parties": parties, "docket": docket, "notes": notes,
		"hearings": s.cases.hearingRows(c.ID, t),
	}
	if !sliced {
		s.overview(records, c, out)
	}
	s.mu.Lock()
	out = s.hist.valuesAt("court_case", c.ID, out, t)
	out["annotations"] = s.hist.annotationsAt("court_case", c.ID, t)
	s.mu.Unlock()
	writeJSON(w, 200, out)
}

// handlePreview serves any other API path from the preview data.
// handleCaseDocuments lists what a case holds to read, as the API does for
// cases on the write path: the documents filed in this session that the
// viewer may see. Generated and preview cases have a docket only.
func (s *Server) handleCaseDocuments(w http.ResponseWriter, r *http.Request) {
	id, viewer := r.PathValue("id"), me(s, r)
	out := map[string]any{"caseId": id}
	docket := []map[string]any{}
	if c, ok := s.recordsFor(viewer).cases[id]; ok {
		out["caseNumber"], out["caption"] = c.Number, c.Caption
		for _, d := range c.Docket {
			docket = append(docket, map[string]any{"number": d.Number, "entered": d.Entered.Format(time.DateOnly)})
		}
		docket = append(docket, s.cases.docketRows(id, viewer, s.generatedDocketLen(id), current)...)
	} else if c, ok := s.cases.get(id, viewer); ok {
		out["caseNumber"], out["caption"] = c.Number, c.Caption
		docket = s.cases.docketRows(id, viewer, 0, current)
	} else if raw, ok := s.cfg.Preview["/api/v1/cases/"+id]; ok {
		var p struct {
			CaseNumber, Caption string
			Docket              []map[string]any
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			fail(w, 500, "the preview case cannot be read")
			return
		}
		out["caseNumber"], out["caption"], docket = p.CaseNumber, p.Caption, p.Docket
	} else {
		fail(w, 404, "no such case")
		return
	}
	last, entered := 0, ""
	for _, d := range docket {
		n, _ := d["number"].(int)
		if f, ok := d["number"].(float64); ok {
			n = int(f)
		}
		if n >= last {
			last = n
			entered, _ = d["entered"].(string)
		}
	}
	out["lastEntry"], out["lastEntered"] = last, entered
	documents := []map[string]any{}
	s.mu.Lock()
	for _, fl := range s.filings {
		if fl.CaseID != id || fl.State != "accepted" || !fl.access.permits(viewer) {
			continue
		}
		for _, item := range fl.Items {
			if item.Confidential && !fl.seesRestricted(viewer) {
				continue
			}
			kind := "filing"
			if item.mediaType == forms.FormMediaType {
				kind = "form"
			}
			documents = append(documents, map[string]any{"id": fmt.Sprintf("%s-%d", fl.ID, item.Position), "title": item.Title, "kind": kind,
				"date": fl.Received.Format(time.DateOnly), "mediaType": item.mediaType, "confidential": item.Confidential, "href": item.Document})
		}
	}
	s.mu.Unlock()
	slices.Reverse(documents)
	out["documents"] = documents
	writeJSON(w, 200, out)
}

func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, s.cfg.Base)
	if data, ok := s.cfg.Preview[path]; ok {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
		return
	}
	fail(w, 404, "not found: "+strconv.Quote(path))
}
