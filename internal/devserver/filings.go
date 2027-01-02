package devserver

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"openxcms/internal/forms"
)

// Limits on filings to a public development server.
const (
	MaxFilings     = 500
	maxFilingBytes = 256 << 10 // a packet of long answers is larger than other commands
	judgeName      = "To be assigned"
	intakeCounty   = "Riverbend" // the court named on the fictional intake forms
	hearingRoom    = "Department 12"
	hearingTime    = "9:00 AM"
)

// filing is a packet submitted on the court forms page. It is a task in its
// packet's work queue until the clerk acts on it.
type filing struct {
	ID, TaskID, Receipt, Caption, Filer, Lang, By string
	Packet                                        *forms.Packet
	Sub                                           forms.Submission
	Received                                      time.Time
	CaseID, CaseNumber, PresidingJudge            string
	access                                        filingAccess
	restrictedWork                                bool
	Items                                         []filingItem
	History                                       []historyEntry
	Issued                                        bool
	Hearing                                       time.Time // the setting named in issued documents
	// State is "" while the filing awaits review, then accepted or returned.
	State, ReturnReason, Assignee string
	// Review is the examiner's review a packet may require before acceptance:
	// "" (not required), pending, questioned, or recommended.
	Review, Reviewer, Findings string
}

// The fixture assigns restricted work to Rosa. The submitting account can
// also see its own filing. Unauthenticated reads have no such authority.
type filingAccess struct {
	confidential bool
	filer        string
}

func (a filingAccess) permits(viewer string) bool {
	return !a.confidential || viewer == rosaID || (viewer != "" && viewer == a.filer)
}

// filingItem is one document of a filing: a filed form, an attachment, or
// a document the court issued. Forms are stored as .form documents and drawn
// as SVG when shown; attachments are stored as received (ADR 0020).
type filingItem struct {
	Confidential bool   `json:"confidential,omitempty"`
	Position     int    `json:"position"`
	Kind         string `json:"kind"` // form, attachment, or issued
	Title        string `json:"title"`
	Format       string `json:"format"` // Form or PDF
	Pages        int    `json:"pages,omitempty"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	Review       string `json:"review"`
	Document     string `json:"document"` // API path of the document as shown: SVG for a form
	FileName     string `json:"fileName"`
	File         string `json:"file"` // API path of the stored file: the .form, or the attachment as received
	mediaType    string
	data         []byte
}

// formItem stores a completed form as a .form document stamped with its
// transaction, and counts the pages it draws.
func (s *Server) formItem(fl *filing, kind string, f *forms.Form, values map[string]forms.Value, txID string) (filingItem, error) {
	doc := forms.NewCompleted(f, values, txID)
	_, pages, err := doc.Render(s.cfg.Forms, nil)
	if err != nil {
		return filingItem{}, err
	}
	return s.storedItem(fl, filingItem{Kind: kind, Title: formTitle(f), Format: "Form", Pages: pages, FileName: doc.FileName(), mediaType: forms.FormMediaType, data: doc.Bytes()}), nil
}

// storedItem numbers an item as the filing's next and records its digest.
func (s *Server) storedItem(fl *filing, item filingItem) filingItem {
	item.Position = len(fl.Items) + 1
	sum := sha256.Sum256(item.data)
	item.Size, item.SHA256 = int64(len(item.data)), hex.EncodeToString(sum[:])
	item.Document = fmt.Sprintf("/api/v1/filings/%s/items/%d", fl.ID, item.Position)
	item.File = item.Document + "/file"
	return item
}

type historyEntry struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

func formTitle(f *forms.Form) string {
	return fmt.Sprintf("%s (%s, edition %d)", f.Title, f.Code, f.Edition)
}

// caseForNumber resolves the court-issued number to an internal case ID in
// the caller's view. Caller holds mu for cases numbered during this session.
func (s *Server) caseForNumber(viewer, number string) (id, canonical string, confidential bool) {
	for _, c := range s.recordsFor(viewer).Cases {
		if strings.EqualFold(number, c.Number) {
			return c.ID, c.Number, c.Confidential
		}
	}
	for _, c := range s.cases.visible(viewer) {
		if strings.EqualFold(number, c.Number) {
			return c.ID, c.Number, c.access.confidential
		}
	}
	// A number issued for a filing not yet accepted: its case opens on acceptance.
	for _, fl := range s.filings {
		if !fl.Packet.ExistingCase && fl.Issued && fl.State == "" && fl.access.permits(viewer) && strings.EqualFold(number, fl.CaseNumber) {
			return fl.CaseID, fl.CaseNumber, fl.access.confidential
		}
	}
	return "", "", false
}

// submitFiling checks a packet and files it. It returns a rejection reason,
// or "" with the filing.
func (s *Server) submitFiling(actor user, cmd command) (*filing, string) {
	lib := s.cfg.Forms
	if lib == nil {
		return nil, "Court forms are not available on this server."
	}
	raw, _ := json.Marshal(cmd.Input)
	var sub forms.Submission
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sub); err != nil {
		return nil, "The filing is not in the expected format."
	}
	packet, errs := lib.Check(sub)
	if len(errs) > 0 {
		msgs := make([]string, 0, 3)
		for i, e := range errs {
			if i == 3 {
				msgs = append(msgs, fmt.Sprintf("and %d more", len(errs)-3))
				break
			}
			msgs = append(msgs, e.Message)
		}
		return nil, strings.Join(msgs, " ")
	}
	shared := lib.SharedValues(sub)
	now := s.cfg.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.filings) >= MaxFilings {
		return nil, "This development server has reached its limit of filings. Restart it to clear them."
	}
	if cmd.txID == "" {
		return nil, "The filing has no transaction ID."
	}
	var caseID, caseNumber string
	access := filingAccess{filer: actor.UserID}
	if packet.ExistingCase {
		caseID, caseNumber, access.confidential = s.caseForNumber(actor.UserID, shared[forms.KeyCaseNumber])
		if caseID == "" {
			return nil, "Choose an existing case you can access."
		}
	}
	// The task's caption and filer may themselves depend on a restricted form.
	publicSubmission := sub
	publicSubmission.Forms = nil
	for _, fv := range sub.Forms {
		if !lib.Forms[fv.Code].Confidential {
			publicSubmission.Forms = append(publicSubmission.Forms, fv)
		}
	}
	if len(publicSubmission.Forms) != len(sub.Forms) {
		public := lib.SharedValues(publicSubmission)
		access.confidential = access.confidential || len(publicSubmission.Forms) == 0 ||
			public[packet.Filer] != shared[packet.Filer] || forms.FillTemplate(packet.Caption, public) != forms.FillTemplate(packet.Caption, shared)
	}
	// The attachments last: claiming them is the commit point.
	uploads, reason := s.uploads.claim(actor.UserID, sub.Attachments, now)
	if reason != "" {
		return nil, reason
	}
	s.filingSeq++
	n := s.filingSeq
	fl := &filing{
		ID: "f" + strconv.Itoa(n), TaskID: "w-" + strconv.Itoa(n),
		Receipt: fmt.Sprintf("WEB-%s-%04d", now.Format("20060102"), n),
		Caption: strings.TrimSpace(forms.FillTemplate(packet.Caption, shared)),
		Filer:   shared[packet.Filer], Lang: sub.Lang, By: actor.UserID,
		Packet: packet, Sub: sub, Received: now, CaseID: caseID, CaseNumber: caseNumber, access: access,
	}
	for _, fv := range sub.Forms {
		f := lib.Forms[fv.Code]
		item, err := s.formItem(fl, "form", f, fv.Values, cmd.txID)
		if err != nil {
			return nil, err.Error()
		}
		item.Confidential, item.Review = f.Confidential || access.confidential, "Not reviewed"
		fl.Items = append(fl.Items, item)
	}
	for i, up := range uploads {
		fl.Items = append(fl.Items, s.storedItem(fl, filingItem{Kind: "attachment", Title: strings.TrimSpace(sub.Attachments[i].Title), Format: "PDF",
			FileName: up.Name, Confidential: access.confidential, Review: "Not reviewed", mediaType: up.MediaType, data: up.data}))
	}
	if packet.ReviewBeforeAccept {
		fl.Review = "pending"
	}
	fl.restrictedWork = access.confidential || len(publicSubmission.Forms) != len(sub.Forms)
	for _, issue := range packet.Issues {
		if lib.Forms[issue.Form].Confidential && issue.Applies(sub) {
			fl.restrictedWork = true
		}
	}
	fl.History = append(fl.History, historyEntry{At: now, Text: fmt.Sprintf("Filed on the court forms page by %s (receipt %s).", fl.Filer, fl.Receipt)})
	s.filings = append(s.filings, fl)
	s.filingByTask[fl.TaskID] = fl
	s.tasks.put(task{ID: fl.TaskID, Title: fl.Caption + " · " + fl.Packet.Title, access: access})
	return fl, ""
}

// issueDocuments generates the court documents a filing calls for, assigning
// a case number the first time. It returns a rejection reason, or "".
func (s *Server) issueDocuments(actor user, cmd command) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	fl, ok := s.filingByTask[cmd.Target["list"]]
	if !ok || !fl.access.permits(actor.UserID) {
		return "Documents can be issued only for filings made on the court forms page."
	}
	if !fl.canIssue(actor.UserID) {
		return "You do not have access to all documents in this filing."
	}
	if fl.Issued {
		return "The documents for this filing were already issued."
	}
	if fl.State != "" {
		return "This filing was already " + fl.State + "."
	}
	return s.issueLocked(actor, fl, cmd.txID)
}

// issueLocked generates a filing's court documents and assigns its case
// number. Nothing changes unless every document can be issued. Caller holds mu.
func (s *Server) issueLocked(actor user, fl *filing, txID string) string {
	now := s.cfg.Now()
	number := fl.CaseNumber
	prefix := fl.Packet.CaseNumberPrefix
	if number == "" {
		number = fmt.Sprintf("%s-%d-%06d", prefix, now.Year(), 900001+s.caseSeq[prefix])
	}
	day := func(t time.Time) forms.Value { return forms.Value{Text: t.Format(time.DateOnly)} }
	var hearing time.Time
	judge := fl.PresidingJudge
	if fl.Packet.ExistingCase {
		if c, ok := s.cases.get(fl.CaseID, actor.UserID); ok {
			judge = c.Judge
		} else if c, ok := s.recordsFor(actor.UserID).cases[fl.CaseID]; ok {
			judge = c.Judge
		}
	}
	if judge == "" || judge == judgeName {
		if fl.Packet.RequireAssignedJudge {
			return "Assign a judicial officer before issuing this packet’s documents."
		}
		judge = judgeName
	}
	context := map[string]forms.Value{
		forms.KeyCaseNumber:  {Text: number},
		forms.KeyToday:       day(now),
		forms.KeyClerk:       {Text: actor.DisplayName},
		forms.KeyJudge:       {Text: judge},
		forms.KeyHearingTime: {Text: hearingTime},
		forms.KeyHearingRoom: {Text: hearingRoom},
	}
	if s.cfg.Forms.IssueNeeds(fl.Sub, forms.KeyHearingDate) {
		hearing = courtDayAfter(now, 21)
		context[forms.KeyHearingDate] = day(hearing)
	}
	if s.cfg.Forms.IssueNeeds(fl.Sub, forms.KeyReportDue) {
		context[forms.KeyReportDue] = day(courtDayAfter(now, 90))
	}
	docs, err := s.cfg.Forms.IssueAll(fl.Sub, context, nil)
	if err != nil {
		return err.Error()
	}
	if fl.CaseNumber == "" {
		s.caseSeq[prefix]++
		fl.CaseNumber = number
		fl.CaseID = "case-" + fl.ID
	}
	for _, d := range docs {
		kind := "Issued"
		if d.Form.IssuedByCourt() {
			kind = "Generated for signature"
		}
		item, err := s.formItem(fl, "issued", d.Form, d.Values, txID)
		if err != nil {
			return err.Error()
		}
		item.Confidential, item.Review = d.Confidential || fl.access.confidential, kind
		fl.Items = append(fl.Items, item)
	}
	fl.Issued = true
	// The citation names this setting; Set hearing on the case uses it.
	if !hearing.IsZero() {
		fl.Hearing = time.Date(hearing.Year(), hearing.Month(), hearing.Day(), 9, 0, 0, 0, hearing.Location())
	}
	fl.History = append(fl.History, historyEntry{At: now, Text: fmt.Sprintf("%s issued documents for case %s.", actor.DisplayName, fl.CaseNumber)})
	return ""
}

// courtDayAfter is n days after t, moved past a weekend.
func courtDayAfter(t time.Time, n int) time.Time {
	d := t.AddDate(0, 0, n)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, 1)
	}
	return d
}

func (fl *filing) seesRestricted(viewer string) bool {
	return (filingAccess{confidential: true, filer: fl.By}).permits(viewer)
}

// canIssue reports whether viewer may issue the court's documents. Seeing a
// filing as its filer is not authority to issue the court's orders on it:
// restricted work goes only to the staff it is assigned to (Rosa).
func (fl *filing) canIssue(viewer string) bool {
	return !fl.restrictedWork || viewer == rosaID
}

// filingRow is the queue row for a filing. Caller holds mu.
func (fl *filing) row(viewer string) map[string]any {
	issue := ""
	if fl.canIssue(viewer) {
		issue = "ready"
	}
	if fl.Issued {
		issue = "issued"
	} else if fl.State != "" {
		issue = ""
	}
	status := "awaiting_review"
	if fl.State != "" {
		status = fl.State
	}
	number := fl.CaseNumber
	if number == "" {
		number = "No case number yet"
	}
	count := 0
	confidential := false
	for _, item := range fl.Items[:len(fl.Sub.Forms)] {
		if !item.Confidential || fl.seesRestricted(viewer) {
			count++
			confidential = confidential || item.Confidential
		}
	}
	summary := fmt.Sprintf("Court forms page, %d forms. Receipt %s.", count, fl.Receipt)
	if n := len(fl.Sub.Attachments); n > 0 {
		summary = fmt.Sprintf("Court forms page, %d forms and %d %s. Receipt %s.", count, n, map[bool]string{true: "attachment", false: "attachments"}[n == 1], fl.Receipt)
	}
	assignment := ""
	if issue == "ready" && fl.Packet.Opens != nil {
		assignment = "ready"
	}
	return map[string]any{
		"assignmentState": assignment,
		"id":              fl.TaskID, "caseCaption": fl.Caption, "title": fl.Packet.Title,
		"summary": summary,
		"due":     fl.Received.Format(time.DateOnly), "dueGroup": "Due today", "caseNumber": number,
		"isNew": !fl.Issued, "overdue": false, "confidential": confidential, "status": status, "issueState": issue, "reviewState": fl.Review,
	}
}

// detail is the task detail for a filing. Caller holds mu.
func (fl *filing) detail(viewer string) map[string]any {
	d := fl.row(viewer)
	d["caseType"] = fl.Packet.Title
	switch {
	case fl.State == "accepted":
		d["statusLabel"] = "Accepted"
	case fl.State == "returned":
		d["statusLabel"] = "Returned to the filer"
		d["returnReason"] = fl.ReturnReason
	case fl.Issued:
		d["statusLabel"] = "Awaiting review · documents issued"
	default:
		d["statusLabel"] = "Awaiting review"
	}
	d["reviewLabel"] = map[string]string{"": "Not required", "pending": "Waiting for an examiner",
		"questioned": "Questions sent to the filer", "recommended": "Approval recommended by " + fl.Reviewer}[fl.Review]
	if fl.Findings != "" {
		d["reviewLabel"] = d["reviewLabel"].(string) + ": " + fl.Findings
	}
	d["assignee"] = fl.Assignee
	if fl.Assignee == "" {
		d["assignee"] = "Unassigned"
	}
	d["receipt"] = fl.Receipt
	d["receivedAt"] = fl.Received
	d["channel"] = "Court forms page"
	d["filer"] = fl.Filer
	d["fee"] = map[string]any{"amount": 0, "currency": "USD"}
	items := make([]filingItem, 0, len(fl.Items))
	for _, item := range fl.Items {
		if !item.Confidential || fl.seesRestricted(viewer) {
			item.Position = len(items) + 1
			items = append(items, item)
		}
	}
	d["items"] = items
	hist := make([]historyEntry, len(fl.History))
	for i, h := range fl.History {
		hist[len(hist)-1-i] = h // newest first
	}
	d["history"] = hist
	return d
}

// handleQueues adds the filings waiting in each queue to the preview counts.
func (s *Server) handleQueues(w http.ResponseWriter, r *http.Request) {
	var queues []map[string]any
	if err := json.Unmarshal(s.cfg.Preview["/api/v1/queues"], &queues); err != nil {
		fail(w, 500, "bad preview data")
		return
	}
	viewer := me(s, r)
	s.mu.Lock()
	for _, q := range queues {
		id, _ := q["id"].(string)
		count, _ := q["count"].(float64)
		for _, row := range s.tasks.byQueue[id] {
			if !row.access.permits(viewer) {
				count--
			}
		}
		for _, fl := range s.filings {
			if id == fl.Packet.Queue && fl.State == "" && fl.access.permits(viewer) {
				count++
			}
		}
		q["count"] = count
	}
	s.mu.Unlock()
	writeJSON(w, 200, queues)
}

// handleQueueTasks lists a queue's filings, newest first, before its preview tasks.
func (s *Server) handleQueueTasks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.queueExists(id) {
		fail(w, 404, "no such queue")
		return
	}
	viewer := me(s, r)
	out, aside := []any{}, []any{}
	s.mu.Lock()
	opened := s.opened[viewer]
	for i := len(s.filings) - 1; i >= 0; i-- {
		fl := s.filings[i]
		if fl.Packet.Queue == id && fl.State == "" && fl.access.permits(viewer) {
			row := fl.row(viewer)
			if opened[fl.TaskID] {
				row["isNew"] = false
			}
			if p, ok := s.pausedLocked(viewer, fl.TaskID); ok {
				p.mark(row)
				aside = append(aside, row)
				continue
			}
			out = append(out, row)
		}
	}
	for _, row := range s.tasks.byQueue[id] {
		if !row.access.permits(viewer) {
			continue
		}
		pause, paused := s.pausedLocked(viewer, row.ID)
		if !opened[row.ID] && !paused {
			out = append(out, row.Item)
			continue
		}
		var m map[string]any // opened by this user: no longer new to them
		if json.Unmarshal(row.Item, &m) != nil {
			out = append(out, row.Item)
			continue
		}
		if opened[row.ID] {
			m["isNew"] = false
		}
		if paused {
			pause.mark(m)
			aside = append(aside, m)
			continue
		}
		out = append(out, m)
	}
	s.mu.Unlock()
	out = append(out, aside...)
	writeJSON(w, 200, out)
}

func (s *Server) queueExists(id string) bool {
	var queues []struct{ ID string }
	_ = json.Unmarshal(s.cfg.Preview["/api/v1/queues"], &queues)
	for _, q := range queues {
		if q.ID == id {
			return true
		}
	}
	return false
}

// filingItemFor finds a filing's item that the viewer may see.
func (s *Server) filingItemFor(r *http.Request) (filingItem, bool) {
	n, err := strconv.Atoi(r.PathValue("n"))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, fl := range s.filings {
		if fl.ID == r.PathValue("id") && err == nil && n >= 1 && n <= len(fl.Items) {
			item := fl.Items[n-1]
			viewer := me(s, r)
			return item, fl.access.permits(viewer) && (!item.Confidential || fl.seesRestricted(viewer))
		}
	}
	return filingItem{}, false
}

// handleFilingItem shows one document of a filing: a form is drawn from its
// .form document as SVG, with its transaction ID on every page; an
// attachment is shown as received.
func (s *Server) handleFilingItem(w http.ResponseWriter, r *http.Request) {
	item, ok := s.filingItemFor(r)
	if !ok {
		fail(w, 404, "no such document")
		return
	}
	if item.mediaType != forms.FormMediaType {
		serveStored(w, item, "inline")
		return
	}
	doc, err := forms.ReadCompleted(item.data)
	var svg string
	if err == nil {
		svg, _, err = doc.Render(s.cfg.Forms, nil)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "the form cannot be drawn: "+err.Error())
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	// The document is drawn from filer text: it may never run script.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	_, _ = w.Write([]byte(svg))
}

// handleFilingFile serves the stored file itself, for download: the .form
// document, or the attachment as received.
func (s *Server) handleFilingFile(w http.ResponseWriter, r *http.Request) {
	item, ok := s.filingItemFor(r)
	if !ok {
		fail(w, 404, "no such document")
		return
	}
	serveStored(w, item, "attachment")
}

func serveStored(w http.ResponseWriter, item filingItem, disposition string) {
	h := w.Header()
	h.Set("Content-Type", item.mediaType)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": item.FileName}))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Digest", "sha-256="+base64.StdEncoding.EncodeToString(mustHex(item.SHA256)))
	// A download never renders here. A PDF shown inline goes to the
	// browser's PDF viewer, which a sandboxed document cannot use; its exact
	// type, nosniff, and the content check at upload keep it a PDF.
	if disposition == "attachment" {
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	}
	_, _ = w.Write(item.data)
}

func mustHex(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}

// pushQueueChange tells every client that a queue's contents changed.
func (s *Server) pushQueueChange(fl *filing, detail bool) {
	paths := []string{"/api/v1/queues", "/api/v1/queues/" + fl.Packet.Queue + "/tasks"}
	if detail {
		paths = append(paths, "/api/v1/tasks/"+fl.TaskID)
	}
	for _, u := range s.users {
		if !fl.access.permits(u.UserID) {
			continue
		}
		s.push(u.UserID, map[string]any{"type": "changed", "paths": paths})
	}
}

// filingFromTask returns the filing behind a task, or nil.
func (s *Server) filingFromTask(task string) *filing {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.filingByTask[task]
}
