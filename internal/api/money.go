package api

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"openxcms/internal/forms"
	"openxcms/internal/ledger"
	"openxcms/internal/objstore"
)

// Money, notices, and orders on the write path (roadmap step 7, ADR 0031
// and ADR 0032): the Payments view's ledgers and accounts (obligations),
// what a case owes, the notices it sent and their service, its signed
// orders, the court's draft of an order for the judge, and a case's
// documents with their archival PDF/A renditions.

// feesLedger is the Payments view's ledger of fees and costs.
const feesLedger = "fees"

func (s *Server) moneyRoutes(b string) {
	s.mux.HandleFunc("GET "+b+"/ledgers", s.handleLedgers)
	s.mux.HandleFunc("GET "+b+"/ledgers/{id}/accounts", s.handleLedgerAccounts)
	s.mux.HandleFunc("GET "+b+"/accounts/{id}", s.handleAccount)
	s.mux.HandleFunc("GET "+b+"/cases/{id}/order-draft", s.handleOrderDraft)
	s.mux.HandleFunc("GET "+b+"/cases/{id}/documents/{doc}", s.handleCaseDocument)
}

// Reject unexpected fields and apparent card numbers before any forwarding
// or queue insert. The processor repeats business checks at commit time.
var paymentDigits = regexp.MustCompile(`[0-9]([[:space:]-]*[0-9]){11}`)
var lastFour = regexp.MustCompile(`^[0-9]{4}$`)

func safePayment(raw json.RawMessage) bool {
	var fields map[string]*string
	if json.Unmarshal(raw, &fields) != nil || fields["amount"] == nil || *fields["amount"] == "" {
		return false
	}
	for key, field := range fields {
		if field == nil {
			return false
		}
		value := *field
		switch key {
		case "amount", "method", "payerName", "checkNumber", "processor", "processorTransactionId", "cardToken":
		case "cardLast4":
			if value != "" && !lastFour.MatchString(value) {
				return false
			}
		default:
			return false
		}
		if paymentDigits.MatchString(value) {
			return false
		}
	}
	return true
}

// obligationCommands act on an obligation, which the Payments view names
// as target.list.
var obligationCommands = map[string]bool{"payment.record": true, "fee.waive": true}

// onObligation routes a command on an obligation to its case. One the
// write path does not know is the stand-in's.
func (s *Server) onObligation(r *http.Request, me string, c wireCommand) (string, any, error) {
	id, err := uuid.Parse(c.Target["list"])
	if err != nil {
		return "", nil, errElsewhere
	}
	ctx := r.Context()
	if lsn := r.Header.Get("X-Consistency-Token"); reLSN.MatchString(lsn) {
		_ = s.cfg.Replica.WaitFor(ctx, lsn, s.cfg.ReadWait)
	}
	var caseID string
	switch err := s.cfg.Replica.Pool.QueryRow(ctx, `SELECT case_id::text FROM obligation WHERE obligation_id = $1`, id).Scan(&caseID); {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil, errElsewhere
	case err != nil:
		s.cfg.Log.Error("obligation lookup failed", "error", err)
		return "", nil, errNotRead
	}
	return caseID, map[string]string{"caseId": caseID, "obligationId": id.String()}, nil
}

// onCaseID routes a command whose target names its case directly, such as
// order.sign from the order page.
func onCaseID(me string, c wireCommand) (string, any, error) {
	id, err := uuid.Parse(c.Target["caseId"])
	if err != nil || len(c.Target) != 1 {
		return "", nil, errors.New(c.Type + " targets a caseId")
	}
	return id.String(), map[string]string{"caseId": id.String()}, nil
}

// account is an obligation as the Payments view shows it.
type account struct {
	ID          string       `json:"id"`
	CaseID      string       `json:"caseId"`
	Payer       string       `json:"payer"`
	CaseNumber  string       `json:"caseNumber"`
	Description string       `json:"description"`
	Fee         string       `json:"fee"`
	Authority   string       `json:"authority"`
	BalanceDue  ledger.Money `json:"balanceDue"`
	Assessed    string       `json:"assessed"`
}

const accountColumns = `o.obligation_id::text, o.case_id::text, o.payer_name, COALESCE((SELECT n.number FROM case_number n WHERE n.case_id = o.case_id ORDER BY n.issued_at LIMIT 1), ''),
	o.description, o.fee_code, o.authority, b.balance_due, o.currency, o.created_at`

func scanAccount(r pgx.CollectableRow) (account, error) {
	var a account
	var at time.Time
	err := r.Scan(&a.ID, &a.CaseID, &a.Payer, &a.CaseNumber, &a.Description, &a.Fee, &a.Authority, &a.BalanceDue.Amount, &a.BalanceDue.Currency, &at)
	a.Assessed = at.Format(time.DateOnly)
	return a, err
}

// accounts lists the obligations on cases the viewer may see.
func (s *Server) accounts(ctx context.Context, v viewer, where string, args ...any) ([]account, error) {
	q := `SELECT ` + accountColumns + ` FROM obligation o JOIN obligation_balance b USING (obligation_id) JOIN court_case c ON c.case_id = o.case_id
		WHERE ` + visibleCases + where + ` ORDER BY o.created_at DESC, o.obligation_id`
	rows, err := s.cfg.Replica.Pool.Query(ctx, q, append(v.args(), args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanAccount)
}

// handleLedgers adds the write path's accounts to the fees ledger.
func (s *Server) handleLedgers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if !v.staff() {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	accts, err := s.accounts(ctx, v, "")
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var ledgers []map[string]any
	data, status, ok := s.fetchFallback(r)
	if status == http.StatusServiceUnavailable && !ok {
		fail(w, status, "the data is not available; try again")
		return
	}
	if ok && status == http.StatusOK {
		_ = json.Unmarshal(data, &ledgers)
	}
	found := false
	for _, l := range ledgers {
		if l["id"] == feesLedger {
			n, _ := l["count"].(float64)
			l["count"] = int(n) + len(accts)
			found = true
		}
	}
	if !found {
		ledgers = append([]map[string]any{{"id": feesLedger, "label": "Fees and costs", "count": len(accts), "icon": "cash"}}, ledgers...)
	}
	writeJSON(w, http.StatusOK, ledgers)
}

func (s *Server) handleLedgerAccounts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if r.PathValue("id") != feesLedger {
		s.notFound(w, r, "no such ledger")
		return
	}
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	out := []any{}
	if v.staff() {
		accts, err := s.accounts(ctx, v, "")
		if err != nil {
			s.readFailed(w, err)
			return
		}
		for _, a := range accts {
			out = append(out, a)
		}
	}
	data, status, ok := s.fetchFallback(r)
	if status == http.StatusServiceUnavailable && !ok {
		fail(w, status, "the data is not available; try again")
		return
	}
	if ok && status == http.StatusOK {
		var more []any
		_ = json.Unmarshal(data, &more)
		out = append(out, more...)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleAccount is one obligation with its ledger: every transaction that
// touched it, and the payments applied, newest last.
func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r, "no such account")
		return
	}
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	var accts []account
	if v.staff() {
		if accts, err = s.accounts(ctx, v, ` AND o.obligation_id = $4`, id); err != nil {
			s.readFailed(w, err)
			return
		}
	}
	if len(accts) == 0 {
		s.notFound(w, r, "no such account")
		return
	}
	a := accts[0]
	txns, err := s.accountLedger(ctx, id)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	// What the clerk may act on: payments not yet reversed, and the orders
	// entered on the case that a waiver may cite.
	reversible := []map[string]any{}
	for _, t := range txns {
		if t["kind"] == "allocation" && t["reversed"] == false {
			reversible = append(reversible, t)
		}
	}
	entered, err := s.caseOrders(ctx, v, uuid.MustParse(a.CaseID), a.ID)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": a.ID, "caseId": a.CaseID, "payer": a.Payer, "caseNumber": a.CaseNumber, "description": a.Description,
		"fee": a.Fee, "authority": a.Authority, "balanceDue": a.BalanceDue, "assessed": a.Assessed, "transactions": txns,
		"reversible": reversible, "orders": entered})
}

var txnText = map[string]string{
	"assessment": "Fee assessed", "waiver": "Fee waived by order", "payment": "Payment received", "allocation": "Payment applied", "reversal": "Reversed",
}

// accountLedger lists the transactions that moved an obligation's
// receivable, as the amount owed changed: positive raises it.
func (s *Server) accountLedger(ctx context.Context, id uuid.UUID) ([]map[string]any, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT t.transaction_id::text, t.kind, t.posted_on, t.authority, COALESCE(t.memo, ''), e.amount, e.currency,
		COALESCE(p.receipt_number, ''), COALESCE(p.method, ''), COALESCE(p.card_last4, ''), COALESCE(p.check_number, ''),
		EXISTS (SELECT 1 FROM ledger_transaction r WHERE r.reverses = t.transaction_id),
		COALESCE((SELECT pt.transaction_id::text FROM ledger_transaction pt WHERE pt.payment_id = t.payment_id AND pt.kind = 'payment'), '')
		FROM ledger_entry e JOIN ledger_transaction t USING (transaction_id) LEFT JOIN payment p ON p.payment_id = t.payment_id
		WHERE e.obligation_id = $1 AND e.account_code = 'receivable' ORDER BY t.seq`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var tid, kind, authority, memo, currency, receipt, method, last4, check string
		var on time.Time
		var amount int64
		var reversed bool
		var paymentTxn string
		if err := r.Scan(&tid, &kind, &on, &authority, &memo, &amount, &currency, &receipt, &method, &last4, &check, &reversed, &paymentTxn); err != nil {
			return nil, err
		}
		text := txnText[kind]
		switch {
		case receipt != "":
			text += ", receipt " + receipt
			if method == "card" {
				text += ", card ending " + last4
			} else if method == "check" {
				text += ", check " + check
			} else {
				text += ", " + strings.ReplaceAll(method, "_", " ")
			}
		case kind != "reversal":
			text += ": " + authority
		}
		if memo != "" && kind == "reversal" {
			text += ": " + memo
		}
		if reversed {
			text += " (reversed)"
		}
		return map[string]any{"id": tid, "kind": kind, "date": on.Format(time.DateOnly), "text": text, "amount": ledger.Money{Amount: amount, Currency: currency}, "reversed": reversed,
			"receipt": receipt, "payment": paymentTxn}, nil
	})
}

// caseMoney, caseOrders, and caseNotices are the case detail's sections.
func (s *Server) caseMoney(ctx context.Context, v viewer, id uuid.UUID) ([]account, error) {
	if !v.staff() {
		return []account{}, nil
	}
	return s.accounts(ctx, v, ` AND o.case_id = $4`, id)
}

func (s *Server) caseOrders(ctx context.Context, v viewer, id uuid.UUID, obligation string) ([]map[string]any, error) {
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT o.order_id::text, o.title, o.confidential, o.signature, o.signed_at, o.entered_at, o.document_version_id::text, o.archival_version_id::text,
			LEAST(w.remaining, b.balance_due)
		FROM court_order o
		LEFT JOIN waiver_scope s ON s.order_id = o.order_id AND s.obligation_id = NULLIF($2::text, '')::uuid
		LEFT JOIN available_waiver w ON w.order_id = s.order_id
		LEFT JOIN obligation_balance b ON b.obligation_id = s.obligation_id
		WHERE o.case_id = $1 AND ($2 = '' OR (w.order_id IS NOT NULL AND LEAST(w.remaining, b.balance_due) > 0)) ORDER BY o.signed_at`, id, obligation)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var oid, title, sig, doc, archival string
		var confidential bool
		var signed time.Time
		var entered *time.Time
		var available *int64
		if err := r.Scan(&oid, &title, &confidential, &sig, &signed, &entered, &doc, &archival, &available); err != nil {
			return struct{}{}, err
		}
		if confidential && !v.staff() {
			return struct{}{}, nil
		}
		status := "Signed, waiting for entry"
		if entered != nil {
			status = "Entered " + entered.Format(time.DateOnly)
		}
		base := "/api/v1/cases/" + id.String() + "/documents/"
		order := map[string]any{"id": oid, "title": title, "signature": sig, "signed": signed.Format(time.RFC3339), "entered": entered != nil,
			"status": status, "document": doc, "archival": archival, "href": base + doc, "pdfHref": base + archival}
		if available != nil {
			order["availableAmount"] = ledger.Money{Amount: *available, Currency: "USD"}
		}
		out = append(out, order)
		return struct{}{}, nil
	})
	return out, err
}

var methodText = map[string]string{"electronic": "Electronic service", "mail": "Mail", "none": "No address of record", "personal": "Personal service", "substituted": "Substituted service"}

func (s *Server) caseNotices(ctx context.Context, v viewer, id uuid.UUID) ([]map[string]any, error) {
	if !v.staff() {
		return []map[string]any{}, nil
	}
	rows, err := s.cfg.Replica.Pool.Query(ctx, `SELECT n.notice_id::text, n.purpose, n.recipient_name, n.role, n.method, n.created_at, sr.served_on, COALESCE(sr.served_by, '')
		FROM party_notice n LEFT JOIN service_record sr ON sr.notice_id = n.notice_id WHERE n.case_id = $1
		UNION ALL
		SELECT sr.service_id::text, 'proof_of_service', COALESCE(pn.full_name, sr.participant_key), '', sr.method, sr.recorded_at, sr.served_on, sr.served_by
		FROM service_record sr LEFT JOIN party_name_current pn ON pn.party_id = sr.party_id AND pn.name_type = 'legal' AND upper_inf(pn.valid_during)
		WHERE sr.case_id = $1 AND sr.notice_id IS NULL
		ORDER BY 6, 1`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var nid, purpose, name, role, method, by string
		var at time.Time
		var served *time.Time
		if err := r.Scan(&nid, &purpose, &name, &role, &method, &at, &served, &by); err != nil {
			return nil, err
		}
		status := "Not served"
		switch {
		case served != nil:
			status = "Served " + served.Format(time.DateOnly) + " by " + by
		case method == "mail":
			status = "Sent to the mail house"
		case method == "none":
			status = "Needs an address"
		}
		who := name
		if role != "" {
			who += " (" + strings.ReplaceAll(role, "_", " ") + ")"
		}
		return map[string]any{"id": nid, "purpose": strings.ReplaceAll(purpose, "_", " "), "recipient": who, "method": methodText[method],
			"sent": at.Format(time.DateOnly), "served": served != nil, "status": status}, nil
	})
}

// handleOrderDraft gives a judicial officer the court's draft of an order
// for a case: the document the court issued with the case's filing, by
// field id. The court fills in the case number, the judge, and the date
// again when the order is signed.
func (s *Server) handleOrderDraft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || s.cfg.Forms == nil {
		fail(w, http.StatusNotFound, "no such case")
		return
	}
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	p, ok := s.cfg.Forms.Packet(r.URL.Query().Get("packet"))
	if !ok || p.Order == nil {
		fail(w, http.StatusNotFound, "no such order packet")
		return
	}
	level, err := s.caseDisclosure(ctx, v, id.String())
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if level == "hidden" || !v.staff() {
		fail(w, http.StatusNotFound, "no such case")
		return
	}
	if audited(level) && !s.auditRead(w, r, v, id.String(), "caseId", "orderDraft", id.String(), level) {
		return
	}
	form := p.Forms[0].Form
	values := map[string]any{}
	var storage string
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT v.storage_ref FROM filing_document d JOIN filing f USING (filing_id) JOIN document_version v USING (document_version_id)
		WHERE f.case_id = $1 AND d.kind = 'issued' AND d.form_code = $2 ORDER BY f.received_at DESC, d.position DESC LIMIT 1`, id, form).Scan(&storage)
	if err == nil && s.cfg.Objects != nil {
		data, err := s.cfg.Objects.Get(ctx, objstore.Ref(storage))
		if err != nil && !errors.Is(err, objstore.ErrNotFound) {
			s.readFailed(w, err) // not an empty draft, which would drop what was already filled in
			return
		}
		if err == nil {
			if doc, err := forms.ReadCompleted(data); err == nil && doc.Name == form {
				for k, val := range doc.Values {
					if val.List != nil {
						values[k] = val.List
					} else {
						values[k] = val.Text
					}
				}
			}
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.readFailed(w, err)
		return
	}
	var number string
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT number FROM case_number WHERE case_id = $1 ORDER BY issued_at LIMIT 1`, id).Scan(&number)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.readFailed(w, err)
		return
	}
	var judge string
	err = s.cfg.Replica.Pool.QueryRow(ctx, `SELECT u.display_name FROM judicial_assignment a JOIN app_user u ON u.user_id=a.judge_id WHERE a.case_id=$1 AND a.until_at IS NULL`, id).Scan(&judge)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.readFailed(w, err)
		return
	}
	if judge == "" {
		judge = "To be assigned"
	}
	if f := s.cfg.Forms.Forms[form]; f != nil {
		for _, fd := range f.AllFields() {
			switch fd.Shared {
			case forms.KeyCaseNumber:
				values[fd.ID] = number
			case forms.KeyJudge:
				values[fd.ID] = judge
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"caseId": id, "packet": p.Code, "form": form, "values": values})
}

// handleCaseDocument serves a document of a case: one on its docket, a
// signed order, or an archival rendition of either, as the court keeps it.
// A .form document is drawn as SVG; an archival rendition is its PDF/A.
func (s *Server) handleCaseDocument(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err1 := uuid.Parse(r.PathValue("id"))
	doc, err2 := uuid.Parse(r.PathValue("doc"))
	if err1 != nil || err2 != nil || s.cfg.Objects == nil {
		fail(w, http.StatusNotFound, "no such document")
		return
	}
	if !s.consistent(w, r) {
		return
	}
	v, err := s.viewer(ctx, r)
	if err != nil {
		s.readFailed(w, err)
		return
	}
	level, err := s.caseDisclosure(ctx, v, id.String())
	if err != nil {
		s.readFailed(w, err)
		return
	}
	if level == "hidden" {
		fail(w, http.StatusNotFound, "no such document")
		return
	}
	// The document, or the version it renders, must be the case's: on its
	// docket (not a confidential filed document, unless the viewer may see
	// those), or a signed order (a confidential one for staff only).
	var mediaType, storage, fileName, sum string
	var confidential bool
	err = s.cfg.Replica.Pool.QueryRow(ctx, `WITH d AS (SELECT document_version_id, COALESCE(source_version_id, document_version_id) AS base, media_type, storage_ref, file_name, encode(sha256, 'hex') AS sum
			FROM document_version WHERE document_version_id = $2)
		SELECT d.media_type, d.storage_ref, d.file_name, d.sum, COALESCE(o.confidential, false) OR EXISTS (SELECT 1 FROM filing_document fd WHERE fd.document_version_id = d.base AND fd.confidential)
		FROM d LEFT JOIN court_order o ON o.case_id = $1 AND d.base IN (o.document_version_id)
		WHERE o.order_id IS NOT NULL OR EXISTS (SELECT 1 FROM docket_entry_document de WHERE de.case_id = $1 AND de.document_version_id = d.base)`, id, doc).
		Scan(&mediaType, &storage, &fileName, &sum, &confidential)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && confidential && !v.staff()) {
		fail(w, http.StatusNotFound, "no such document")
		return
	} else if err != nil {
		s.readFailed(w, err)
		return
	}
	if confidential && level == levelOpen {
		level = levelConfidential
	}
	if audited(level) && !s.auditRead(w, r, v, id.String(), "caseId", "document", doc.String(), level) {
		return
	}
	data, err := s.cfg.Objects.Get(ctx, objstore.Ref(storage))
	if err != nil {
		s.readFailed(w, err)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	if mediaType == forms.FormMediaType && s.cfg.Forms != nil && r.URL.Query().Get("download") == "" {
		d, err := forms.ReadCompleted(data)
		var svg string
		if err == nil {
			svg, _, err = d.Render(s.cfg.Forms, nil)
		}
		if err != nil {
			fail(w, http.StatusInternalServerError, "the document cannot be drawn")
			return
		}
		h.Set("Content-Type", "image/svg+xml; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
		_, _ = w.Write([]byte(svg))
		return
	}
	raw, _ := hex.DecodeString(sum)
	h.Set("Content-Type", mediaType)
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	disposition := "inline"
	if r.URL.Query().Get("download") != "" {
		disposition = "attachment"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": fileName}))
	h.Set("Digest", "sha-256="+base64.StdEncoding.EncodeToString(raw))
	_, _ = w.Write(data)
}

// pendingOrders are the signed orders a clerk may enter.
func pendingOrders(orders []map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, o := range orders {
		if o["entered"] == false {
			out = append(out, o)
		}
	}
	return out
}
