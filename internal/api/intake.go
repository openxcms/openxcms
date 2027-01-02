package api

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/access"
	"openxcms/internal/forms"
	"openxcms/internal/intake"
	"openxcms/internal/objstore"
)

// Filing intake reads on the write path (roadmap step 4): the work queues'
// filings, a filing's task detail, and its documents, from the replica. A
// filing is visible to its filer and to court staff; a confidential one
// only to its filer and to staff with the restricted role (ADR 0024).

func (s *Server) intakeRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/queues", s.handleQueues)
	s.mux.HandleFunc("GET "+b+"/queues/{id}/tasks", s.handleQueueTasks)
	s.mux.HandleFunc("GET "+b+"/tasks/{id}", s.handleTask)
	s.mux.HandleFunc("GET "+b+"/filings/{id}/items/{n}", s.handleFilingItem(false))
	s.mux.HandleFunc("GET "+b+"/filings/{id}/items/{n}/file", s.handleFilingItem(true))
}

// viewer is who reads, with their workspace roles.
type viewer struct {
	ID    string
	Roles []string
}

func (v viewer) staff() bool { return len(v.Roles) > 0 }

func (s *Server) viewer(ctx context.Context, r *http.Request) (viewer, error) {
	return s.viewerByID(ctx, s.cfg.Auth.User(r))
}

// requestRoles is the context key for the roles the gate has already read
// for this request. They live no longer than it, so a right taken away is
// gone at the next request.
type requestRoles struct{}

type gateRoles struct {
	user string
	held access.Held
}

// held is what a user's roles allow, read once per request.
func (s *Server) held(ctx context.Context, user string) (access.Held, error) {
	if known, ok := ctx.Value(requestRoles{}).(gateRoles); ok && known.user == user {
		return known.held, nil
	}
	return access.Of(ctx, s.cfg.Replica.Pool, user)
}

// viewersByID reads the roles of several users at once.
func (s *Server) viewersByID(ctx context.Context, ids []string) ([]viewer, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT u.id, COALESCE(array_agg(r.role) FILTER (WHERE r.role IS NOT NULL), '{}')
		FROM unnest($1::text[]) u(id) LEFT JOIN LATERAL (
			SELECT role FROM user_role WHERE user_id = as_id(u.id)
			UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = as_id(u.id)) r ON true
		GROUP BY u.id ORDER BY u.id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (viewer, error) {
		var v viewer
		err := r.Scan(&v.ID, &v.Roles)
		return v, err
	})
}

func (s *Server) viewerByID(ctx context.Context, id string) (viewer, error) {
	v := viewer{ID: id}
	if v.ID == "" {
		return v, nil
	}
	if known, ok := ctx.Value(requestRoles{}).(gateRoles); ok && known.user == id {
		v.Roles = slices.Clone(known.held.Names)
		return v, nil
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT role FROM user_role WHERE user_id = as_id($1)
		UNION SELECT gr.role FROM group_role gr JOIN user_group ug USING (group_id) WHERE ug.user_id = as_id($1)`, v.ID)
	if err != nil {
		return v, err
	}
	v.Roles, err = pgx.CollectRows(rows, pgx.RowTo[string])
	return v, err
}

// visibleFilings is the SQL condition for filings the viewer ($1, $2 =
// whether they hold the restricted role, $3 = whether they are staff) may
// see: the primary's filing_disclosure rule (ADR 0028).
const visibleFilings = `filing_disclosure(f.filing_id, $1, $2, $3) <> 'hidden'`

func (v viewer) args() []any {
	return []any{v.ID, slices.Contains(v.Roles, intake.RestrictedRole), v.staff()}
}

// seesRestricted: may the viewer see a filing's confidential documents.
func (v viewer) seesRestricted(submittedBy string) bool {
	return v.ID == submittedBy || slices.Contains(v.Roles, intake.RestrictedRole)
}

func (s *Server) readFailed(w http.ResponseWriter, err error) {
	s.cfg.Log.Error("read failed", "error", err)
	fail(w, http.StatusServiceUnavailable, "try again")
}

// handleQueues adds the waiting filings the viewer may see to each queue's
// count (the stand-in's queues in development).
func (s *Server) handleQueues(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	counts := map[string]int{}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT f.queue, count(*) FROM filing f WHERE f.status = 'received' AND `+visibleFilings+` GROUP BY f.queue`, v.args()...)
	if err == nil {
		_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
			var q string
			var n int
			err := r.Scan(&q, &n)
			counts[q] = n
			return struct{}{}, err
		})
	}
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var queues []map[string]any
	data, status, ok := s.fetchFallback(r)
	if status == http.StatusServiceUnavailable {
		fail(w, status, "the data is not available; try again")
		return
	}
	if ok && status == http.StatusOK {
		_ = json.Unmarshal(data, &queues)
	}
	for _, q := range queues {
		id, _ := q["id"].(string)
		n, _ := q["count"].(float64)
		q["count"] = int(n) + counts[id]
		delete(counts, id)
	}
	for id, n := range counts { // queues only the write path has
		queues = append(queues, map[string]any{"id": id, "label": id, "count": n})
	}
	if queues == nil {
		queues = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, queues)
}

// filingRow is a waiting filing as a work-queue task.
type filingRow struct {
	ID, Receipt, Caption, Packet, Status, Queue, SubmittedBy, Filer string
	Confidential                                                    bool
	ReceivedAt                                                      time.Time
	Assignee, ReturnReason                                          string
	Forms, Attachments, VisibleForms                                int
	HasConfidentialForm                                             bool
	Review, Reviewer, Findings, CaseNumber                          string
	Issued                                                          bool
}

const filingColumns = `f.filing_id::text, f.receipt_number, f.caption, f.packet_code, f.status, f.queue, f.submitted_by::text, f.filer_name, f.confidential, f.received_at,
	COALESCE(u.display_name, ''), COALESCE(f.return_reason, ''),
	(SELECT count(*) FROM filing_document d WHERE d.filing_id = f.filing_id AND d.kind = 'form'),
	(SELECT count(*) FROM filing_document d WHERE d.filing_id = f.filing_id AND d.kind = 'attachment'),
	(SELECT count(*) FROM filing_document d WHERE d.filing_id = f.filing_id AND d.kind = 'form' AND (NOT d.confidential OR $2 OR f.submitted_by::text = $1)),
	EXISTS (SELECT 1 FROM filing_document d WHERE d.filing_id = f.filing_id AND d.kind = 'form' AND d.confidential AND ($2 OR f.submitted_by::text = $1)),
	f.review, COALESCE(rv.display_name, ''), COALESCE(f.findings, ''), COALESCE(f.case_number, ''), f.issued_at IS NOT NULL
	FROM filing f LEFT JOIN app_user u ON u.user_id = f.assignee LEFT JOIN app_user rv ON rv.user_id = f.reviewer`

func scanFiling(r pgx.CollectableRow) (filingRow, error) {
	var f filingRow
	err := r.Scan(&f.ID, &f.Receipt, &f.Caption, &f.Packet, &f.Status, &f.Queue, &f.SubmittedBy, &f.Filer, &f.Confidential, &f.ReceivedAt,
		&f.Assignee, &f.ReturnReason, &f.Forms, &f.Attachments, &f.VisibleForms, &f.HasConfidentialForm,
		&f.Review, &f.Reviewer, &f.Findings, &f.CaseNumber, &f.Issued)
	return f, err
}

func (s *Server) packetTitle(code string) string {
	if s.cfg.Forms != nil {
		if p, ok := s.cfg.Forms.Packet(code); ok {
			return p.Title
		}
	}
	return code
}

// row is the task row, in the shape the workspace's queue lists use.
func (s *Server) row(v viewer, f filingRow) map[string]any {
	summary := fmt.Sprintf("Court forms page, %d forms. Receipt %s.", f.VisibleForms, f.Receipt)
	if f.Attachments > 0 {
		noun := "attachments"
		if f.Attachments == 1 {
			noun = "attachment"
		}
		summary = fmt.Sprintf("Court forms page, %d forms and %d %s. Receipt %s.", f.VisibleForms, f.Attachments, noun, f.Receipt)
	}
	status := f.Status
	if status == "received" {
		status = "awaiting_review"
	}
	issue := ""
	switch {
	case f.Issued:
		issue = "issued"
	case f.Status == "received" && v.staff() && (!f.Confidential || slices.Contains(v.Roles, intake.RestrictedRole)):
		issue = "ready"
	}
	number := f.CaseNumber
	if number == "" {
		number = "No case number yet"
	}
	assignment := ""
	if issue == "ready" && slices.Contains(v.Roles, "clerk") && s.cfg.Forms != nil {
		if p, ok := s.cfg.Forms.Packet(f.Packet); ok && p.Opens != nil {
			assignment = "ready"
		}
	}
	return map[string]any{
		"assignmentState": assignment,
		"id":              intakeTaskPrefix + f.ID, "caseCaption": f.Caption, "title": s.packetTitle(f.Packet), "summary": summary,
		"due": f.ReceivedAt.Format(time.DateOnly), "dueGroup": "Due today", "caseNumber": number,
		"isNew": f.Status == "received" && !f.Issued, "overdue": false, "confidential": f.HasConfidentialForm, "status": status,
		"issueState": issue, "reviewState": f.Review,
	}
}

const intakeTaskPrefix = FilingTaskPrefix

// handleQueueTasks lists a queue's waiting filings, newest first, before the
// stand-in's tasks.
func (s *Server) handleQueueTasks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT `+filingColumns+` WHERE f.status = 'received' AND f.queue = $4 AND `+visibleFilings+`
		ORDER BY f.received_at DESC LIMIT 500`, append(v.args(), r.PathValue("id"))...)
	var fs []filingRow
	if err == nil {
		fs, err = pgx.CollectRows(rows, scanFiling)
	}
	if err != nil {
		s.readFailed(w, err)
		return
	}
	ids := make([]uuid.UUID, 0, len(fs))
	for _, f := range fs {
		ids = append(ids, uuid.MustParse(f.ID))
	}
	seen, err := s.seenRows(ctx, v, "task", ids)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	paused, err := s.pausedTasks(ctx, v, ids)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	out := []any{}
	for _, f := range fs {
		row := s.row(v, f)
		paused[f.ID].mark(row)
		if seen[f.ID] {
			row["isNew"] = false // this user has opened it
		}
		out = append(out, row)
	}
	data, status, ok := s.fetchFallback(r)
	switch {
	case status == http.StatusServiceUnavailable && !ok:
		fail(w, status, "the data is not available; try again")
		return
	case ok && status == http.StatusOK:
		var more []any
		_ = json.Unmarshal(data, &more)
		out = append(out, more...)
		slices.SortStableFunc(out, func(a, b any) int { return setAsideLast(a) - setAsideLast(b) })
	case ok && len(out) == 0:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(data)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// filingFor reads a filing the viewer may see, from a filing-<id> task ID.
func (s *Server) filingFor(ctx context.Context, v viewer, raw string) (*filingRow, error) {
	id, err := uuid.Parse(raw)
	if err != nil || v.ID == "" {
		return nil, pgx.ErrNoRows
	}
	f, err := pgx.CollectExactlyOneRow(mustQuery(s.cfg.Replica.Pool.Query(ctx, `SELECT `+filingColumns+` WHERE f.filing_id = $4 AND `+visibleFilings, append(v.args(), id)...)), scanFiling)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func mustQuery(rows pgx.Rows, err error) pgx.Rows {
	if err != nil {
		return errRows{err}
	}
	return rows
}

// handleTask is a filing's task detail; other tasks are the stand-in's.
func (s *Server) handleTask(w http.ResponseWriter, r *http.Request) {
	raw, isFiling := strings.CutPrefix(r.PathValue("id"), intakeTaskPrefix)
	if !isFiling {
		s.notFound(w, r, "no such task")
		return
	}
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	f, err := s.filingFor(ctx, v, raw)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "no such task")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	level, err := s.filingDisclosure(ctx, v, f.ID)
	if err != nil {
		s.readFailed(w, err)
		return
	} else if audited(level) && f.SubmittedBy != v.ID && !s.auditRead(w, r, v, f.ID, "filingId", "task", f.ID, level) {
		return
	}
	d := s.row(v, *f)
	if d["assignmentState"] == "ready" {
		if err := s.assignmentChoices(ctx, v, d); err != nil {
			s.readFailed(w, err)
			return
		}
		var judge string
		err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT COALESCE(u.display_name,'To be assigned') FROM filing f LEFT JOIN app_user u ON u.user_id=f.opening_judge WHERE f.filing_id=$1`, f.ID).Scan(&judge)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		d["presidingJudge"] = judge
	}
	d["caseType"] = s.packetTitle(f.Packet)
	d["statusLabel"] = map[string]string{"received": "Awaiting review", "accepted": "Accepted", "returned": "Returned to the filer"}[f.Status]
	if f.Status == "received" && f.Issued {
		d["statusLabel"] = "Awaiting review · documents issued"
	}
	if f.Status == "returned" {
		d["returnReason"] = f.ReturnReason
	}
	d["reviewLabel"] = map[string]string{"": "Not required", "pending": "Waiting for an examiner",
		"questioned": "Questions sent to the filer", "recommended": "Approval recommended by " + f.Reviewer}[f.Review]
	if f.Findings != "" {
		d["reviewLabel"] = d["reviewLabel"].(string) + ": " + f.Findings
	}
	paused, err := s.pausedTasks(ctx, v, []uuid.UUID{uuid.MustParse(f.ID)})
	if err != nil {
		s.readFailed(w, err)
		return
	}
	paused[f.ID].mark(d)
	d["assignee"] = f.Assignee
	if f.Assignee == "" {
		d["assignee"] = "Unassigned"
	}
	d["receipt"], d["receivedAt"], d["channel"], d["filer"] = f.Receipt, f.ReceivedAt, "Court forms page", f.Filer
	d["fee"] = map[string]any{"amount": 0, "currency": "USD"}
	items, err := s.items(ctx, v, *f)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	d["items"] = items
	if !s.addConcerns(w, r, v, f.ID, level, d) {
		return
	}
	hist, err := s.filingHistory(ctx, *f)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	d["history"] = hist
	if d["notes"], err = s.recordNotes(ctx, v, "task", uuid.MustParse(f.ID)); err != nil {
		s.readFailed(w, err)
		return
	}
	if err := s.markSeen(ctx, v, "task", uuid.MustParse(f.ID), "/api/v1/queues/"+f.Queue+"/tasks"); err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// item is one document of a filing, as the task detail lists it.
type item struct {
	Confidential bool   `json:"confidential,omitempty"`
	Position     int    `json:"position"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	Format       string `json:"format"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	Review       string `json:"review"`
	Document     string `json:"document"`
	FileName     string `json:"fileName"`
	File         string `json:"file"`
	mediaType    string
	storage      string
}

// items are the filing's documents the viewer may see, numbered as shown.
func (s *Server) items(ctx context.Context, v viewer, f filingRow) ([]item, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT d.position, d.kind, d.title, d.confidential, v.file_name, v.media_type, v.byte_size, encode(v.sha256, 'hex'), v.storage_ref, COALESCE(d.issue_label, '')
		FROM filing_document d JOIN document_version v USING (document_version_id) WHERE d.filing_id = $1 ORDER BY d.position`, f.ID)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (item, error) {
		var it item
		err := r.Scan(&it.Position, &it.Kind, &it.Title, &it.Confidential, &it.FileName, &it.mediaType, &it.Size, &it.SHA256, &it.storage, &it.Review)
		return it, err
	})
	if err != nil {
		return nil, err
	}
	out := []item{}
	base := s.cfg.Base + "/api/v1/filings/" + f.ID + "/items/"
	for _, it := range all {
		if it.Confidential && !v.seesRestricted(f.SubmittedBy) {
			continue
		}
		it.Position = len(out) + 1
		it.Format = "PDF"
		if it.mediaType == forms.FormMediaType {
			it.Format = "Form"
		}
		if it.Review == "" {
			it.Review = "Filed"
		}
		n := strconv.Itoa(it.Position)
		it.Document, it.File = base+n, base+n+"/file"
		out = append(out, it)
	}
	return out, nil
}

// filingHistory is what happened to the filing, newest first, from the audit trail.
func (s *Server) filingHistory(ctx context.Context, f filingRow) ([]map[string]any, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT a.at, a.action, COALESCE(u.display_name, 'The filer') FROM audit_entry a LEFT JOIN app_user u ON u.user_id::text = a.actor
		WHERE a.table_name = 'filing' AND a.row_id = $1 ORDER BY a.at DESC, a.audit_id DESC`, f.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var at time.Time
		var action, who string
		if err := r.Scan(&at, &action, &who); err != nil {
			return nil, err
		}
		text := map[string]string{
			"filing.submit":    "Received from the court forms page as " + f.Receipt + ".",
			"filing.assign":    "Assigned to " + who + ".",
			"filing.return":    who + " returned the filing to the filer: " + f.ReturnReason,
			"filing.issue":     who + " issued documents for case " + f.CaseNumber + ".",
			"filing.accept":    who + " accepted the filing (case " + f.CaseNumber + ").",
			"review.recommend": who + " recommended approval: " + f.Findings,
			"review.question":  who + " sent the filer questions.",
		}[action]
		if text == "" {
			text = who + ": " + action
		}
		return map[string]any{"at": at, "text": text}, nil
	})
}

// handleFilingItem draws a filed form as SVG, shows a PDF as received, or
// (file) downloads the stored file. Filings not on the write path are the
// stand-in's.
func (s *Server) handleFilingItem(download bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if _, err := uuid.Parse(r.PathValue("id")); err != nil {
			s.notFound(w, r, "no such document")
			return
		}
		v, err := s.viewer(ctx, r)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		f, err := s.filingFor(ctx, v, r.PathValue("id"))
		var its []item
		if err == nil {
			its, err = s.items(ctx, v, *f)
		}
		n, _ := strconv.Atoi(r.PathValue("n"))
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (n < 1 || n > len(its))) || s.cfg.Objects == nil {
			fail(w, http.StatusNotFound, "no such document")
			return
		} else if err != nil {
			s.readFailed(w, err)
			return
		}
		it := its[n-1]
		// A confidential document, or any document of a sealed or
		// confidential case, is released only after its audited read.
		level, err := s.filingDisclosure(ctx, v, f.ID)
		if err != nil {
			s.readFailed(w, err)
			return
		}
		if it.Confidential && level == levelOpen {
			level = levelConfidential
		}
		if audited(level) && f.SubmittedBy != v.ID && !s.auditRead(w, r, v, f.ID, "filingId", "document", f.ID+"/"+strconv.Itoa(n), level) {
			return
		}
		data, err := s.cfg.Objects.Get(ctx, objstore.Ref(it.storage))
		if err != nil {
			s.readFailed(w, err)
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		if !download && it.mediaType == forms.FormMediaType {
			doc, err := forms.ReadCompleted(data)
			var svg string
			if err == nil && s.cfg.Forms != nil {
				svg, _, err = doc.Render(s.cfg.Forms, nil)
			} else if err == nil {
				err = errors.New("no form library")
			}
			if err != nil {
				fail(w, http.StatusInternalServerError, "the form cannot be drawn")
				return
			}
			h.Set("Content-Type", "image/svg+xml; charset=utf-8")
			// Drawn from filer text: it may never run script.
			h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
			_, _ = w.Write([]byte(svg))
			return
		}
		disposition := "inline"
		if download {
			disposition = "attachment"
			h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
		}
		sum, _ := hex.DecodeString(it.SHA256)
		h.Set("Content-Type", it.mediaType)
		h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": it.FileName}))
		h.Set("Digest", "sha-256="+base64.StdEncoding.EncodeToString(sum))
		_, _ = w.Write(data)
	}
}

// errRows is a failed query as pgx.Rows, so CollectExactlyOneRow reports it.
type errRows struct{ err error }

func (e errRows) Close()                                       {}
func (e errRows) Err() error                                   { return e.err }
func (e errRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (e errRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (e errRows) Next() bool                                   { return false }
func (e errRows) Scan(...any) error                            { return e.err }
func (e errRows) Values() ([]any, error)                       { return nil, e.err }
func (e errRows) RawValues() [][]byte                          { return nil }
func (e errRows) Conn() *pgx.Conn                              { return nil }
