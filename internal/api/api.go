// Package api is the production API (cmd/api): it authenticates the
// caller, checks the request's shape, appends commands to the queue
// database, stages uploads, pushes command outcomes over the websocket, and
// reads from a replica. It never connects to the primary (ADR 0002).
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"

	"openxcms/internal/forms"
	"openxcms/internal/intake"
	"openxcms/internal/objstore"
	"openxcms/internal/olap"
	"openxcms/internal/plaintext"
	"openxcms/internal/queue"
	"openxcms/internal/reports"
	"openxcms/internal/store"
	"openxcms/internal/tracing"
)

// Authenticator names the signed-in user of a request, or "" if none.
type Authenticator interface {
	User(r *http.Request) string
}

// Config is what the API needs.
type Config struct {
	// Now is the court's clock; nil means time.Now. Development moves it
	// with the processor's (cmd/api -clock-shift), so "this week" agrees.
	Now           func() time.Time
	Queue         *store.Queue
	Replica       *store.Replica
	Reporting     *store.Replica // long reads, without a consistency-token wait (ADR 0037)
	OLAP          *olap.Reader   // optional ClickHouse aggregate reader (ADR 0045)
	ReportMapping *reports.Mapping
	Staging       objstore.Staging
	Auth          Authenticator
	// Base is the path prefix the API is served under, such as /workspace.
	Base string
	// ReadWait bounds how long a read waits for the replica to reach the
	// commit LSN it carries.
	ReadWait time.Duration
	Log      *slog.Logger
	// Fallback, in development only, is the stand-in server (cmd/devserver)
	// that answers what the write path does not cover yet (gateway.go).
	Fallback *url.URL
	// Objects holds document bytes, and Forms draws filed forms.
	Objects objstore.Store
	Forms   *forms.Library
	// Annotation is the court's annotation database (ADR 0018): its
	// staff's notes, flags, annotations, bookmarks, and seen notices.
	Annotation *store.Annotation
	// Judges is the judges' own annotation database (ADR 0065). Without it
	// there is no bench.
	Judges *store.Annotation
	// Public reads the public projection for the public API (ADR 0028), as
	// a role that may read nothing else. Without it the public API reads
	// the projection through the replica pool.
	Public *store.Public
	// SessionRecheck is how often an open socket checks that its session
	// still holds; zero means every 30 seconds.
	SessionRecheck time.Duration
	// EnforceRoles refuses reads that only views hidden from the user's
	// roles make (docs/roles.md). cmd/api sets it. The processor refuses
	// commands (access.Enforce).
	EnforceRoles bool
}

// Server is the API.
type Server struct {
	cfg Config
	mux *http.ServeMux
	hub *hub

	proxy *httputil.ReverseProxy
	// signIn is the API's own sign-in (OIDC), if it has one, and auth the
	// authenticator before per-request caching, for rechecking a socket.
	signIn SignIn
	auth   Authenticator

	mu        sync.Mutex
	conflicts map[string]conflict // outcomes with no queue row: conflicts, and annotation writes
}

type conflict struct {
	owner string
	at    time.Time
	out   Outcome
}

const (
	maxCommandBytes = 256 << 10 // a packet of long answers; other commands are far smaller
	conflictTTL     = time.Hour
)

// New builds the API.
func New(cfg Config) *Server {
	if cfg.Reporting == nil {
		cfg.Reporting = cfg.Replica
	}
	if cfg.ReadWait <= 0 {
		cfg.ReadWait = 2 * time.Second
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.SessionRecheck <= 0 {
		cfg.SessionRecheck = 30 * time.Second
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux(), hub: newHub(), conflicts: map[string]conflict{}, auth: cfg.Auth}
	b := cfg.Base + "/api/v1"
	if si, ok := cfg.Auth.(SignIn); ok {
		s.signIn = si
		s.cfg.Auth = onceAuth{inner: si}
		si.Routes(s.mux, b)
	}
	s.mux.HandleFunc("GET "+b+"/me", s.handleMe)
	if cfg.Fallback != nil && s.signIn == nil {
		s.devUserRoutes(b)
	}
	s.gateway()
	s.mux.HandleFunc("POST "+b+"/commands", s.handleCommand)
	s.mux.HandleFunc("GET "+b+"/commands/{id}", s.handleCommandResult)
	s.mux.HandleFunc("POST "+b+"/uploads", s.handleUpload)
	s.mux.HandleFunc("GET "+b+"/uploads/{id}", s.handleUploadStatus)
	s.mux.HandleFunc("GET "+b+"/filings/{id}", s.handleFiling)
	s.intakeRoutes(b)
	s.caseRoutes(b)
	s.readRoutes(b)
	s.annotationRoutes(b)
	s.noticeRoutes(b)
	s.publicRoutes(b)
	s.moneyRoutes(b)
	s.reportRoutes(b)
	s.userAdminRoutes(b)
	s.benchRoutes(b)
	s.mux.HandleFunc("GET "+b+"/events", s.handleEvents)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !plaintext.Address(r) {
		fail(w, http.StatusBadRequest, "The address holds characters that cannot be read.")
		return
	}
	r, ok := s.gate(w, r)
	if !ok {
		return
	}
	if r, ok = s.mayRead(w, r); !ok {
		return
	}
	s.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// wireCommand is a command as the client sends it (command.v1.5 schema).
type wireCommand struct {
	Type      string            `json:"type"`
	RequestID string            `json:"requestId"`
	Target    map[string]string `json:"target,omitempty"`
	Input     json.RawMessage   `json:"input,omitempty"`
}

// route turns a command into what the queue needs: its partition key and
// the target the processor applies it to. Only command types the processor
// handles are routed; the workspace's other commands stay on the
// development server until the write path covers them.
type route func(me string, c wireCommand) (partitionKey string, target any, err error)

// filingNamespace derives filing IDs: the same user and request ID always
// name the same filing, so a retry is the same command.
var filingNamespace = uuid.MustParse("6f1c3c3e-2d0a-4b8e-9a51-0c6c1f9f2a10")

var routes = map[string]route{
	"filing.submit": func(me string, c wireCommand) (string, any, error) {
		if len(c.Target) != 0 {
			return "", nil, errors.New("filing.submit takes no target")
		}
		id := uuid.NewSHA1(filingNamespace, []byte(me+"\x00"+c.RequestID)).String()
		return id, map[string]string{"filingId": id}, nil
	},
	// Opening a case: the API derives the case ID like a filing ID, and
	// the case ID is the partition key of every command on the case.
	"case.open": func(me string, c wireCommand) (string, any, error) {
		if !reCode.MatchString(c.Target["court"]) || !reCode.MatchString(c.Target["caseType"]) || len(c.Target) != 2 {
			return "", nil, errors.New("case.open targets a court and a case type")
		}
		id := uuid.NewSHA1(caseNamespace, []byte(me+"\x00"+c.RequestID)).String()
		return id, map[string]string{"caseId": id, "court": c.Target["court"], "caseType": c.Target["caseType"]}, nil
	},
	"case.event": func(me string, c wireCommand) (string, any, error) {
		id, err := uuid.Parse(c.Target["caseId"])
		if err != nil || len(c.Target) != 1 {
			return "", nil, errors.New("case.event targets a caseId")
		}
		return id.String(), map[string]string{"caseId": id.String()}, nil
	},
	"task.assign":        filingTask,
	"filing.return":      filingTask,
	"filing.assignJudge": filingTask,
	"case.assignJudge":   onCase,
	"filing.accept":      filingTask,
	"docket.addEntry":    onCase,
	"hearing.set":        onCase,
	"deadline.satisfy":   onCase,
	"deadline.extend":    onCase,
	"deadline.remind":    onCase,
	"case.seal":          onCase,
	"case.unseal":        onCase,
	"case.expunge":       onCase,
	// Counsel's appearances (ADR 0030).
	"appearance.enter":    onCase,
	"appearance.withdraw": onCase,
	// Accounts: enrollment and upkeep (ADR 0030). The API derives a new
	// account's ID like a filing ID; commands on one account share a partition.
	// The workspace also sends what is selected on screen, which these ignore.
	"account.create": func(me string, c wireCommand) (string, any, error) {
		id := uuid.NewSHA1(accountNamespace, []byte(me+"\x00"+c.RequestID)).String()
		return "account:" + id, map[string]string{"userId": id}, nil
	},
	"account.link":      onAccount,
	"account.disable":   onAccount,
	"account.enable":    onAccount,
	"account.update":    onAccount,
	"account.setAccess": onAccount,
	// Groups and the court's own roles (ADR 0057).
	"group.create": func(me string, c wireCommand) (string, any, error) {
		id := uuid.NewSHA1(groupNamespace, []byte(me+"\x00"+c.RequestID)).String()
		return "group:" + id, map[string]string{"groupId": id}, nil
	},
	"group.update":     onGroup,
	"group.setMembers": onGroup,
	"group.delete":     onGroup,
	"role.create": func(me string, c wireCommand) (string, any, error) {
		return "role:new", struct{}{}, nil
	},
	"role.update": onRole,
	"role.delete": onRole,
	// Money, service, and orders (ADR 0031 and ADR 0032). payment.record
	// and fee.waive act on an obligation (see onObligation).
	"fee.assess":       onCase,
	"ledger.reverse":   onCase,
	"service.record":   onCase,
	"order.enter":      onCase,
	"order.sign":       onCaseID,
	"filing.issue":     filingTask,
	"review.recommend": filingTask,
	"review.question":  filingTask,
	// Publications of one case type share a partition, so they are
	// processed in order.
	"caseType.publish": func(me string, c wireCommand) (string, any, error) {
		if !reCode.MatchString(c.Target["court"]) || !reCode.MatchString(c.Target["caseType"]) || len(c.Target) != 2 {
			return "", nil, errors.New("caseType.publish targets a court and a case type")
		}
		return "caseType:" + c.Target["court"] + ":" + c.Target["caseType"], map[string]string{"court": c.Target["court"], "caseType": c.Target["caseType"]}, nil
	},
}

// errElsewhere: the command's record is not on the write path yet. In
// development the stand-in server handles it (see gateway.go); otherwise
// the command is refused.
var errElsewhere = errors.New("this record is not on the write path yet")

// FilingTaskPrefix marks a work-queue task that is a filing on the write
// path: filing-<filing ID>.
const FilingTaskPrefix = "filing-"

// accountNamespace derives account IDs for account.create.
var accountNamespace = uuid.MustParse("8e2f4a61-3b7c-4d95-a0e8-1f6c2d9b7a53")

// onAccount routes a command on an account, target { userId }, or the
// account chosen in the Users view's list.
func onAccount(me string, c wireCommand) (string, any, error) {
	id, err := uuid.Parse(adminTarget(c, "userId"))
	if err != nil {
		return "", nil, errors.New(c.Type + " targets a userId")
	}
	return "account:" + id.String(), map[string]string{"userId": id.String()}, nil
}

// A filing task needs a replica lookup before enqueueing. The target stays
// the filing ID even when its partition key is the existing case ID.
type filingTaskTarget struct {
	FilingID uuid.UUID `json:"filingId"`
}

func filingTask(me string, c wireCommand) (string, any, error) {
	list, ok := strings.CutPrefix(c.Target["list"], FilingTaskPrefix)
	id, err := uuid.Parse(list)
	if !ok || err != nil {
		return "", nil, errElsewhere
	}
	return "", filingTaskTarget{FilingID: id}, nil
}

// onCase routes a clerk command on a case the workspace names as
// target.list: a case on the write path, or a filing's task, meaning the
// case accepting that filing opened.
func onCase(me string, c wireCommand) (string, any, error) {
	list := c.Target["list"]
	if f, ok := strings.CutPrefix(list, FilingTaskPrefix); ok {
		id, err := uuid.Parse(f)
		if err != nil {
			return "", nil, errElsewhere
		}
		list = intake.CaseIDFor(id).String()
	}
	id, err := uuid.Parse(list)
	if err != nil {
		return "", nil, errElsewhere
	}
	return id.String(), map[string]string{"caseId": id.String()}, nil
}

// hearingCommands act on a hearing, which the workspace names as
// target.list in the Hearings view, or on the case's scheduled hearing
// when target.list names the case (ADR 0027).
var hearingCommands = map[string]bool{"hearing.vacate": true, "hearing.continue": true, "hearing.outcome": true}

// errNotRead: the record a command names could not be looked up. The command
// may be right, so the answer is to try again, never that it is invalid.
var errNotRead = errors.New("the record could not be read; try again")

// onHearing routes a hearing command to its case: a hearing on the write
// path (read from the replica, after the client's last write), or a case.
func (s *Server) onHearing(r *http.Request, me string, c wireCommand) (string, any, error) {
	id, err := uuid.Parse(c.Target["list"])
	if err != nil {
		return onCase(me, c)
	}
	ctx := r.Context()
	if lsn := r.Header.Get("X-Consistency-Token"); reLSN.MatchString(lsn) {
		_ = s.cfg.Replica.WaitFor(ctx, lsn, s.cfg.ReadWait)
	}
	var caseID string
	switch err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT case_id::text FROM hearing WHERE hearing_id = $1`, id).Scan(&caseID); {
	case errors.Is(err, pgx.ErrNoRows):
		return onCase(me, c)
	case err != nil:
		s.cfg.Log.Error("hearing lookup failed", "error", err)
		return "", nil, errNotRead
	}
	return caseID, map[string]string{"caseId": caseID, "hearingId": id.String()}, nil
}

// caseNamespace derives case IDs for case.open, as filingNamespace does for filings.
var caseNamespace = uuid.MustParse("0b7d4c52-9e3a-4f61-8c2d-5a9e7b1f3c48")

var reRoleID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,59}$`)

var reCode = regexp.MustCompile(`^[A-Z][A-Z0-9-]{0,63}$`)

var reType = regexp.MustCompile(`^[a-z][A-Za-z]*(\.[a-z][A-Za-z]*)+$`)

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	me := s.cfg.Auth.User(r)
	if me == "" {
		fail(w, http.StatusUnauthorized, "sign in to submit commands")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCommandBytes))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	var c wireCommand
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil || dec.More() {
		fail(w, http.StatusBadRequest, "bad request")
		return
	}
	if !plaintext.JSON(body) {
		fail(w, http.StatusBadRequest, "The text holds characters that cannot be saved.")
		return
	}
	if c.RequestID == "" || len(c.RequestID) > 64 || !reType.MatchString(c.Type) {
		fail(w, http.StatusBadRequest, "type and requestId are required")
		return
	}
	if len(c.Input) > 0 && (c.Input[0] != '{') {
		fail(w, http.StatusBadRequest, "input must be an object")
		return
	}
	if c.Type == "payment.record" && !safePayment(c.Input) {
		fail(w, http.StatusBadRequest, "Invalid payment fields. Use only the payment processor's result.")
		return
	}
	if c.Type == auditReadType {
		fail(w, http.StatusBadRequest, "audit.read is recorded by the API itself")
		return
	}
	if (c.Type == "access.breakGlass" || c.Type == "order.sign") && s.signIn != nil && !s.signIn.Fresh(r) {
		// Break-glass and signing an order need a fresh proof of who is asking.
		s.needSignIn(w, true)
		return
	}
	if annotationCommands[c.Type] && s.cfg.Annotation != nil && s.annotationCommand(w, r, me, c) {
		return
	}
	rt := routes[c.Type]
	var key string
	var target any
	switch {
	case hearingCommands[c.Type]:
		rt = onCase
		key, target, err = s.onHearing(r, me, c)
	case c.Type == "access.breakGlass":
		rt = onCase
		key, target, err = s.onCaseNumber(r, me, c)
	case obligationCommands[c.Type]:
		rt = onCase
		key, target, err = s.onObligation(r, me, c)
	case c.Type == "ledger.reverse":
		// From the Payments view, on an account; or on a case.
		if key, target, err = s.onObligation(r, me, c); errors.Is(err, errElsewhere) {
			key, target, err = rt(me, c)
		}
	case rt == nil:
		err = errElsewhere
	default:
		key, target, err = rt(me, c)
	}
	if errors.Is(err, errElsewhere) && s.proxy != nil {
		s.forward(w, r, body)
		return
	}
	if rt == nil {
		fail(w, http.StatusBadRequest, fmt.Sprintf("%s is not on the write path yet", c.Type))
		return
	}
	if errors.Is(err, errNotRead) {
		w.Header().Set("Retry-After", "1")
		fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if task, ok := target.(filingTaskTarget); ok {
		if !s.consistent(w, r) {
			return
		}
		// Never guess a partition when the replica hasn't replayed submission.
		v, err := s.viewerByID(r.Context(), me)
		if err != nil {
			fail(w, http.StatusServiceUnavailable, "cannot read filing")
			return
		}
		var caseID *uuid.UUID
		if err := s.cfg.Replica.Pool.QueryRow(r.Context(),
			`SELECT f.case_id FROM filing f WHERE f.filing_id = $4 AND `+visibleFilings, append(v.args(), task.FilingID)...).Scan(&caseID); err != nil {
			w.Header().Set("Retry-After", "1")
			fail(w, http.StatusServiceUnavailable, "the filing is not available yet; try again")
			return
		}
		key = intake.TaskPartition(task.FilingID, caseID)
	}
	tb, _ := json.Marshal(target)
	ctx, span := tracing.Tracer().Start(tracing.FromRequest(r), "enqueue "+c.Type)
	defer span.End()
	corr := correlation(r)
	span.SetAttributes(attribute.String("natcms.correlation_id", corr))
	cmd, err := queue.Enqueue(ctx, s.cfg.Queue, queue.Submission{Authority: me, RequestID: c.RequestID, PartitionKey: key,
		CorrelationID: corr, TraceParent: tracing.Parent(ctx), Body: queue.Body{Type: c.Type, Target: tb, Input: c.Input}})
	switch {
	case errors.Is(err, queue.ErrConflict):
		// The original stays as it was; this submission gets an outcome of
		// its own, with no queue row behind it.
		id := uuid.NewString()
		conflicts.Add(1)
		s.mu.Lock()
		s.pruneConflictsLocked()
		s.conflicts[id] = conflict{owner: me, at: time.Now(), out: conflictOutcome(id)}
		s.mu.Unlock()
		writeJSON(w, http.StatusAccepted, map[string]string{"commandId": id})
		s.hub.push(me, conflictOutcome(id))
		return
	case errors.Is(err, queue.ErrInvalid):
		fail(w, http.StatusBadRequest, "bad request")
		return
	case err != nil:
		// Not accepted: the client retries with the same request ID.
		s.cfg.Log.Error("enqueue failed", "correlation", corr, "error", err)
		fail(w, http.StatusServiceUnavailable, "the command was not accepted; try again")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"commandId": cmd.ID.String()})
	// A retry of a command that has already finished gets its outcome now.
	if st, err := queue.GetStatus(r.Context(), s.cfg.Queue, cmd.ID); err == nil && st.State != "pending" {
		s.hub.push(me, outcomeEvent(st))
	}
}

func (s *Server) pruneConflictsLocked() {
	for id, c := range s.conflicts {
		if time.Since(c.at) > conflictTTL {
			delete(s.conflicts, id)
		}
	}
}

func correlation(r *http.Request) string {
	if id := r.Header.Get("X-Correlation-ID"); id != "" && len(id) <= 64 {
		return id
	}
	return uuid.NewString()
}

// Outcome is the commandOutcome event (events.v1.9 schema).
type Outcome struct {
	Type      string `json:"type"`
	CommandID string `json:"commandId"`
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason,omitempty"`
	LSN       string `json:"lsn,omitempty"`
	Receipt   string `json:"receipt,omitempty"`
	Filing    string `json:"filing,omitempty"`
	FilingID  string `json:"filingId,omitempty"`
	// A case command's case, its number once issued, and its revision.
	CaseID     string `json:"caseId,omitempty"`
	CaseNumber string `json:"caseNumber,omitempty"`
	Revision   int    `json:"revision,omitempty"`
	// An account command's account (events.v1.6).
	UserID string `json:"userId,omitempty"`
	// A signed order (events.v1.7, ADR 0032).
	OrderID string `json:"orderId,omitempty"`
	// A User Admin command's group or role (events.v1.9, ADR 0057).
	GroupID string `json:"groupId,omitempty"`
	Role    string `json:"role,omitempty"`
}

func conflictOutcome(id string) Outcome {
	return Outcome{Type: "commandOutcome", CommandID: id, Outcome: "conflict", Reason: "This request ID was already used with different content."}
}

// A lost commit acknowledgment can leave a committed command dead in
// the queue. Only the primary receipt can establish its final outcome.
func outcomeEvent(st queue.Status) Outcome {
	o := Outcome{Type: "commandOutcome", CommandID: st.CommandID.String(), Outcome: st.State, Reason: st.Reason, LSN: st.CommitLSN}
	if st.State == "dead" {
		o.Outcome, o.Reason = "reconciliationPending", "Court staff must verify the outcome. Do not submit a new request."
	}
	var r struct {
		FilingID, Receipt, Caption, CaseID, CaseNumber, UserID, OrderID, GroupID, Role string
		Revision                                                                       int
	}
	if st.State == "committed" && len(st.Result) > 0 && json.Unmarshal(st.Result, &r) == nil {
		o.Receipt, o.Filing, o.FilingID = r.Receipt, r.Caption, r.FilingID
		o.CaseID, o.CaseNumber, o.Revision, o.UserID, o.OrderID = r.CaseID, r.CaseNumber, r.Revision, r.UserID, r.OrderID
		o.GroupID, o.Role = r.GroupID, r.Role
	}
	return o
}

// owner returns a queued command's submitter.
func (s *Server) owner(ctx context.Context, id uuid.UUID) (string, error) {
	var a string
	err := s.cfg.Queue.Pool.QueryRow(ctx, `SELECT authority FROM command WHERE command_id = $1`, id).Scan(&a)
	return a, err
}

// handleCommandResult lets a caller recover its own result if it missed
// the websocket event.
func (s *Server) handleCommandResult(w http.ResponseWriter, r *http.Request) {
	me := s.cfg.Auth.User(r)
	raw := r.PathValue("id")
	s.mu.Lock()
	c, isConflict := s.conflicts[raw]
	s.mu.Unlock()
	if isConflict {
		if me == "" || c.owner != me {
			fail(w, http.StatusNotFound, "no such command")
			return
		}
		writeJSON(w, http.StatusOK, c.out)
		return
	}
	id, err := uuid.Parse(raw)
	if err != nil || me == "" {
		s.notFound(w, r, "no such command")
		return
	}
	owner, err := s.owner(r.Context(), id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.readFailed(w, err) // not "no such command": the sender would take it as lost
		return
	}
	if owner != me {
		s.notFound(w, r, "no such command")
		return
	}
	st, err := queue.GetStatus(r.Context(), s.cfg.Queue, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if st.State == "pending" {
		writeJSON(w, http.StatusAccepted, map[string]string{"commandId": raw})
		return
	}
	writeJSON(w, http.StatusOK, outcomeEvent(st))
}

// upload is the answer to an upload (commands.openapi.yaml #/components/schemas/upload).
type upload struct {
	UploadID  string `json:"uploadId"`
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
}

func asUpload(u objstore.Upload) upload {
	return upload{UploadID: u.ID, Name: u.Name, MediaType: u.MediaType, Size: u.Size, SHA256: u.SHA256}
}

// handleUpload stages one attachment (ADR 0020): its bytes are the body.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	me := s.cfg.Auth.User(r)
	if me == "" {
		fail(w, http.StatusUnauthorized, "sign in to upload files")
		return
	}
	policy := forms.DefaultAttachmentPolicy
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, policy.MaxBytes))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("The file is larger than %d MB.", policy.MaxBytes>>20))
		return
	}
	if len(data) == 0 {
		fail(w, http.StatusBadRequest, "The file is empty.")
		return
	}
	mediaType := policy.SniffAttachment(data)
	if mediaType == "" {
		fail(w, http.StatusUnsupportedMediaType, "Only PDF files can be attached.")
		return
	}
	u, err := s.cfg.Staging.Stage(r.Context(), me, forms.CleanFileName(r.URL.Query().Get("name")), mediaType, data)
	if err != nil {
		s.cfg.Log.Error("staging failed", "error", err)
		fail(w, http.StatusServiceUnavailable, "The file was not received. Try again.")
		return
	}
	writeJSON(w, http.StatusCreated, asUpload(u))
}

func (s *Server) handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	me := s.cfg.Auth.User(r)
	if me == "" {
		fail(w, http.StatusNotFound, "no such upload")
		return
	}
	u, err := s.cfg.Staging.Lookup(r.Context(), me, r.PathValue("id"))
	if errors.Is(err, objstore.ErrNotFound) {
		fail(w, http.StatusNotFound, "no such upload")
		return
	} else if err != nil {
		s.readFailed(w, err) // not "no such upload": the filer would send it again
		return
	}
	writeJSON(w, http.StatusOK, asUpload(u))
}

var reLSN = regexp.MustCompile(`^[0-9A-Fa-f]{1,8}/[0-9A-Fa-f]{1,8}$`)

// consistent waits until the replica has the write a request names by its
// commit LSN (the lsn query parameter), so a user reads their own write.
func (s *Server) consistent(w http.ResponseWriter, r *http.Request) bool {
	lsn := r.URL.Query().Get("lsn")
	if lsn == "" {
		lsn = r.Header.Get("X-Consistency-Token") // the workspace sends its last commit LSN
	}
	if lsn == "" {
		return true
	}
	if !reLSN.MatchString(lsn) {
		fail(w, http.StatusBadRequest, "bad lsn")
		return false
	}
	start := time.Now()
	err := s.cfg.Replica.WaitFor(r.Context(), lsn, s.cfg.ReadWait)
	readWaitNanos.Add(int64(time.Since(start)))
	readWaits.Add(1)
	if err != nil {
		w.Header().Set("Retry-After", "1")
		fail(w, http.StatusServiceUnavailable, "the change is not visible yet; try again")
		return false
	}
	return true
}

// Filing is a filing as its filer or court staff read it (filings.openapi.yaml).
type Filing struct {
	FilingID   string      `json:"filingId"`
	Receipt    string      `json:"receipt"`
	Caption    string      `json:"caption"`
	Filer      string      `json:"filer"`
	Packet     string      `json:"packet"`
	Status     string      `json:"status"`
	Queue      string      `json:"queue"`
	ReceivedAt time.Time   `json:"receivedAt"`
	Documents  []FilingDoc `json:"documents"`
}

// FilingDoc is one of its documents.
type FilingDoc struct {
	Position  int    `json:"position"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	FileName  string `json:"fileName"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
}

// handleFiling reads a filing from the replica. Its filer may read it, and
// so may court staff (users who hold a workspace role); anyone else is told
// it does not exist.
func (s *Server) handleFiling(w http.ResponseWriter, r *http.Request) {
	me := s.cfg.Auth.User(r)
	if me == "" {
		fail(w, http.StatusUnauthorized, "sign in to read filings")
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "no such filing")
		return
	}
	if !s.consistent(w, r) {
		return
	}
	ctx := r.Context()
	v, err := s.viewerByID(ctx, me)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var f Filing
	var level, submittedBy string
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT f.filing_id::text, f.receipt_number, f.caption, f.filer_name, f.packet_code, f.status, f.queue, f.received_at,
		filing_disclosure(f.filing_id, $1, $2, $3), f.submitted_by::text
		FROM filing f WHERE f.filing_id = $4 AND `+visibleFilings, append(v.args(), id)...).
		Scan(&f.FilingID, &f.Receipt, &f.Caption, &f.Filer, &f.Packet, &f.Status, &f.Queue, &f.ReceivedAt, &level, &submittedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "no such filing")
		return
	}
	if err != nil {
		s.cfg.Log.Error("read failed", "error", err)
		fail(w, http.StatusServiceUnavailable, "try again")
		return
	}
	if audited(level) && submittedBy != me && !s.auditRead(w, r, v, f.FilingID, "filingId", "task", f.FilingID, level) {
		return
	}
	// Confidential documents are listed only for their filer and the restricted role.
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT d.position, d.kind, d.title, v.file_name, v.media_type, v.byte_size, encode(v.sha256, 'hex')
		FROM filing_document d JOIN document_version v USING (document_version_id) WHERE d.filing_id = $1 AND (NOT d.confidential OR $2) ORDER BY d.position`,
		id, v.seesRestricted(submittedBy))
	if err == nil {
		f.Documents, err = pgx.CollectRows(rows, pgx.RowToStructByPos[FilingDoc])
	}
	if err != nil {
		s.cfg.Log.Error("read failed", "error", err)
		fail(w, http.StatusServiceUnavailable, "try again")
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// Run follows the queue database's command completions and pushes each
// outcome to its submitter's open sockets, until ctx ends. Polling is the
// fallback for a missed notification: GET /commands/{id}.
func (s *Server) Run(ctx context.Context) error {
	conn, err := s.cfg.Queue.Listen(ctx)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	for _, ch := range []string{"openxcms_command_done", "openxcms_delivery_ready"} {
		if _, err := conn.Exec(ctx, "LISTEN "+ch); err != nil {
			return err
		}
	}
	wake := make(chan struct{}, 1)
	go s.live(ctx, wake)
	if s.cfg.Annotation != nil {
		go s.listenAnnotations(ctx)
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		select { // both a handoff and an outcome can make a change ready to push
		case wake <- struct{}{}:
		default:
		}
		if n.Channel == "openxcms_delivery_ready" {
			continue
		}
		id, err := uuid.Parse(n.Payload)
		if err != nil {
			continue
		}
		var owner, typ string
		if err := s.cfg.Queue.Pool.QueryRow(ctx, `SELECT authority, command_type FROM command WHERE command_id = $1`, id).Scan(&owner, &typ); err != nil ||
			typ == auditReadType || !s.hub.has(owner) {
			continue // an audited read is the API's own record, not the user's command
		}
		if st, err := queue.GetStatus(ctx, s.cfg.Queue, id); err == nil && st.State != "pending" {
			s.hub.push(owner, outcomeEvent(st))
		}
	}
}
