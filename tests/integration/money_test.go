package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openxcms/internal/delivery"
	"openxcms/internal/forms"
)

// Roadmap step 7 through the real path (ADR 0031 and ADR 0032): accepting
// a petition assesses its filing fee and records the participants'
// addresses; the clerk takes payments, reverses a bounced check, and
// waives what a signed and entered fee waiver order covers; the judge signs
// the appointment order from the court's draft, with an archival PDF/A
// copy; the clerk enters it, which runs the case type's event and serves
// notice on counsel electronically and on others by mail, confirmed by the
// delivery worker; and the clerk records personal service of the citation.
func TestMoneyNoticesAndOrders(t *testing.T) {
	if testFonts == nil {
		t.Skip("DejaVu fonts are not installed (set OPENXCMS_FONT_DIR)")
	}
	wp := newWritePath(t)
	wp.courtSetup(t)
	// The court's clock, moved by the test while the processor runs.
	var clock atomic.Value
	clock.Store(pacific("2027-03-01 09:00"))
	wp.proc.Now = func() time.Time { return clock.Load().(time.Time) }
	base := startAPI(t, wp)
	judge := wp.client(t, base, celia)
	clerk := wp.client(t, base, rosaU)
	manager := wp.client(t, base, configManager)
	caseID, filingID := accessCase(t, wp, judge, clerk, manager)
	wp.waitReplica(t, "")
	r := wp.replica.Pool

	// Accepting the petition assessed the first paper fee against the
	// petitioner, and recorded each participant's mailing address.
	var detail map[string]any
	if s := clerk.do("GET", "/cases/"+caseID, "", nil, &detail); s != 200 {
		t.Fatalf("case: %d", s)
	}
	fees, _ := detail["fees"].([]any)
	if len(fees) != 1 {
		t.Fatalf("fees after acceptance: %v", detail["fees"])
	}
	fee := fees[0].(map[string]any)
	obligation := fee["id"].(string)
	if fee["fee"] != "GC-FIRST-PAPER" || fee["balanceDue"].(map[string]any)["amount"] != float64(43500) || !strings.HasPrefix(fee["payer"].(string), "Test ") {
		t.Errorf("first paper fee: %v", fee)
	}
	if n := wp.count(t, r, `SELECT count(*) FROM party_address_current a JOIN case_participation p USING (party_id) WHERE p.case_id = $1 AND a.address LIKE 'Test %'`, caseID); n != 3 {
		t.Errorf("%d addresses of record, want 3", n)
	}
	if n := wp.count(t, r, `SELECT count(*) FROM obligation WHERE filing_id = $1`, filingID); n != 1 {
		t.Errorf("%d obligations from the filing", n)
	}
	// Each issued document has an archival PDF/A copy.
	if n := wp.count(t, r, `SELECT count(*) FROM filing_document d JOIN document_version a ON a.source_version_id = d.document_version_id AND a.rendition = 'archival' AND a.media_type = 'application/pdf'
		WHERE d.filing_id = $1 AND d.kind = 'issued'`, filingID); n < 2 {
		t.Errorf("%d archival copies of issued documents", n)
	}

	pay := func(req string, input map[string]any) map[string]any {
		_, id := clerk.command(map[string]any{"type": "payment.record", "requestId": req, "target": map[string]string{"list": obligation}, "input": input})
		return clerk.outcome(id)
	}
	balance := func() int64 {
		var n int64
		if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT balance_due FROM obligation_balance WHERE obligation_id = $1`, obligation).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// A check for part of the fee: a receipt, applied in full.
	ev := pay("pay-1", map[string]any{"amount": "100.00", "method": "check", "checkNumber": "1042"})
	if ev["outcome"] != "committed" || ev["receipt"] != "R-2027-000001" {
		t.Fatalf("check: %v", ev)
	}
	if b := balance(); b != 33500 {
		t.Errorf("balance after the check: %d", b)
	}
	// Card data never enters: a card payment carries the processor's result.
	if ev := pay("pay-c0", map[string]any{"amount": "50.00", "method": "card", "processor": "examplepay"}); ev["outcome"] != "rejected" {
		t.Errorf("a card payment without the processor's transaction: %v", ev)
	}
	if code, _ := clerk.command(map[string]any{"type": "payment.record", "requestId": "pay-c1", "target": map[string]string{"list": obligation},
		"input": map[string]any{"amount": "50.00", "method": "card", "cardNumber": "4111111111111111"}}); code != 400 {
		t.Fatalf("card number returned HTTP %d", code)
	}
	if wp.count(t, wp.queue.Pool, "SELECT count(*) FROM command WHERE request_id='pay-c1'") != 0 {
		t.Fatal("card data persisted in the queue")
	}
	var assessment string
	if err := wp.primary.Pool.QueryRow(wp.ctx, "SELECT transaction_id::text FROM ledger_transaction WHERE obligation_id=$1 AND kind='assessment'", obligation).Scan(&assessment); err != nil {
		t.Fatal(err)
	}
	_, revID := clerk.command(map[string]any{"type": "ledger.reverse", "requestId": "rev-assessment", "target": map[string]string{"list": caseID}, "input": map[string]string{"transactionId": assessment, "reason": "Fictional correction"}})
	if clerk.outcome(revID)["outcome"] != "rejected" || balance() != 33500 {
		t.Fatal("reversed a partially paid assessment")
	}
	card := map[string]any{"amount": "50.00", "method": "card", "processor": "examplepay", "processorTransactionId": "ch_fict_001", "cardToken": "tok_fict", "cardLast4": "4242"}
	if ev := pay("pay-c2", card); ev["outcome"] != "committed" || ev["receipt"] != "R-2027-000002" {
		t.Fatalf("card: %v", ev)
	}
	// The processor's callback replayed under another request makes no second receipt.
	if ev := pay("pay-c3", card); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "already receipt R-2027-000002") {
		t.Errorf("replayed card payment: %v", ev)
	}
	if b := balance(); b != 28500 {
		t.Errorf("balance after the card: %d", b)
	}
	// The check bounces: reversing the payment reverses what it paid.
	var checkTxn string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT t.transaction_id::text FROM ledger_transaction t JOIN payment p USING (payment_id) WHERE p.receipt_number = 'R-2027-000001' AND t.kind = 'payment'`).Scan(&checkTxn); err != nil {
		t.Fatal(err)
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "ledger.reverse", "requestId": "rev-1", "target": map[string]string{"list": caseID},
		"input": map[string]string{"transactionId": checkTxn, "reason": "Check 1042 returned unpaid"}})
	if b := balance(); b != 38500 {
		t.Errorf("balance after the returned check: %d", b)
	}
	if _, id := clerk.command(map[string]any{"type": "ledger.reverse", "requestId": "rev-2", "target": map[string]string{"list": caseID},
		"input": map[string]string{"transactionId": checkTxn, "reason": "Again, by mistake"}}); clerk.outcome(id)["outcome"] != "rejected" {
		t.Error("a transaction was reversed twice")
	}
	// The ledger is immutable and balanced, in the database itself.
	if _, err := wp.primary.Pool.Exec(wp.ctx, `UPDATE ledger_entry SET amount = amount + 1`); err == nil {
		t.Error("a ledger entry was changed")
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM (SELECT transaction_id FROM ledger_entry GROUP BY transaction_id, currency HAVING sum(amount) <> 0) u WHERE $1::text IS NOT NULL`, ""); n != 0 {
		t.Errorf("%d unbalanced transactions", n)
	}
	// An overpayment leaves money unapplied, for the payer.
	if ev := pay("pay-2", map[string]any{"amount": "400.00", "method": "cash", "payerName": "Test filer_name"}); ev["outcome"] != "committed" {
		t.Fatalf("cash: %v", ev)
	}
	if b := balance(); b != 0 {
		t.Errorf("balance after the cash: %d", b)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT unapplied FROM payment_unapplied u JOIN payment p USING (payment_id) WHERE p.case_id::text = $1 AND p.method = 'cash'`, caseID); n != 1500 {
		t.Errorf("unapplied: %d, want 1500", n)
	}

	// A fee waiver needs an order entered on the case.
	_, id := clerk.command(map[string]any{"type": "fee.assess", "requestId": "fee-2", "target": map[string]string{"list": caseID},
		"input": map[string]string{"fee": "CERTIFIED-COPY", "payerKey": "petitioner"}})
	copyFee := clerk.outcome(id)
	if copyFee["outcome"] != "committed" {
		t.Fatalf("assess: %v", copyFee)
	}
	var copyObligation string
	if err := wp.primary.Pool.QueryRow(wp.ctx, `SELECT obligation_id::text FROM obligation WHERE case_id = $1 AND fee_code = 'CERTIFIED-COPY'`, caseID).Scan(&copyObligation); err != nil {
		t.Fatal(err)
	}
	waive := func(req, doc string) map[string]any {
		_, id := clerk.command(map[string]any{"type": "fee.waive", "requestId": req, "target": map[string]string{"list": copyObligation}, "input": map[string]string{"orderDocument": doc}})
		return clerk.outcome(id)
	}
	if ev := waive("w-0", filingID); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "order entered on this case") {
		t.Errorf("a waiver without an order: %v", ev)
	}

	// The judge signs the fee waiver order; signing needs a judicial officer.
	sign := func(c *apiClient, req, packet string, values map[string]forms.Value) map[string]any {
		p, _ := wp.lib.Packet(packet)
		f := wp.lib.Forms[p.Forms[0].Form]
		_, id := c.command(map[string]any{"type": "order.sign", "requestId": req, "target": map[string]string{"caseId": caseID},
			"input": map[string]any{"packet": packet, "lang": "en", "forms": []forms.FormValues{{Code: f.Code, Edition: f.Edition, Values: values}}}})
		return c.outcome(id)
	}
	// A stamp is only for a packet that lists it, and then it is required.
	ruling := map[string]forms.Value{"moving_party": {Text: "Fictional petitioner"}, "motion_title": {Text: "Motion to continue"}, "proposed_order": {Text: "Fictional: the hearing is continued."},
		"judge": {Text: "Someone Else"}, "ordered_on": {Text: "2027-01-01"}}
	stamped := func(req, packet, stamp string, values map[string]forms.Value) map[string]any {
		p, _ := wp.lib.Packet(packet)
		f := wp.lib.Forms[p.Forms[0].Form]
		_, id := judge.command(map[string]any{"type": "order.sign", "requestId": req, "target": map[string]string{"caseId": caseID},
			"input": map[string]any{"packet": packet, "lang": "en", "stamp": stamp, "forms": []forms.FormValues{{Code: f.Code, Edition: f.Edition, Values: values}}}})
		return judge.outcome(id)
	}
	if ev := sign(judge, "st-0", "RULING-ORDER-PACKET", ruling); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "ruling") {
		t.Errorf("signed without a ruling: %v", ev)
	}
	if ev := stamped("st-1", "RULING-ORDER-PACKET", "denied", ruling); ev["outcome"] != "committed" || ev["filing"] != "Order on a Motion: Denied" {
		t.Errorf("stamped: %v", ev)
	} else { // entered, it waits for no one
		mustCommit(t, wp, clerk, map[string]any{"type": "order.enter", "requestId": "e-st", "target": map[string]string{"list": caseID}, "input": map[string]any{"orderId": ev["orderId"]}})
	}
	fw := map[string]forms.Value{"applicant_name": {Text: fee["payer"].(string)}, "decision": {Text: "granted"}, "judge": {Text: "Someone Else"}, "ordered_on": {Text: "2027-01-01"}}
	if ev := sign(clerk, "s-0", "FW-ORDER-PACKET", fw); ev["outcome"] != "rejected" {
		t.Errorf("the clerk signed an order: %v", ev)
	}
	if ev := stamped("st-2", "FW-ORDER-PACKET", "granted", fw); ev["outcome"] != "rejected" || !strings.Contains(ev["reason"].(string), "takes no stamp") {
		t.Errorf("a stamp on an order that takes none: %v", ev)
	}
	signed := sign(judge, "s-1", "FW-ORDER-PACKET", fw)
	if signed["outcome"] != "committed" || signed["caseNumber"] != "GC-CONS-ESTATE-2027-000001" {
		t.Fatalf("sign: %v", signed)
	}
	wp.waitReplica(t, signed["lsn"].(string))
	clerk.do("GET", "/cases/"+caseID, "", nil, &detail)
	pending, _ := detail["pendingOrders"].([]any)
	if len(pending) != 1 {
		t.Fatalf("pending orders: %v", detail["pendingOrders"])
	}
	fwOrder := pending[0].(map[string]any)
	// The court's values replace what the form said, and the signature is drawn.
	var svg []byte
	if s := clerk.raw("GET", fwOrder["href"].(string)[len("/api/v1"):], &svg); s != 200 || !bytes.Contains(svg, []byte("/s/ Celia")) || bytes.Contains(svg, []byte("Someone Else")) || !bytes.Contains(svg, []byte("GC-CONS-ESTATE-2027-0000")) {
		t.Errorf("signed order: %d signature %v, form's judge %v, number %v", s, bytes.Contains(svg, []byte("/s/ Celia")), bytes.Contains(svg, []byte("Someone Else")), bytes.Contains(svg, []byte("GC-CONS-ESTATE-2027-0000")))
	}
	var pdf []byte
	if s := clerk.raw("GET", fwOrder["pdfHref"].(string)[len("/api/v1"):], &pdf); s != 200 || !bytes.HasPrefix(pdf, []byte("%PDF-1.7")) || !bytes.Contains(pdf, []byte("<pdfaid:part>2</pdfaid:part>")) {
		t.Errorf("archival copy: %d %.40q", s, pdf)
	}
	if ev := waive("w-1", fwOrder["document"].(string)); ev["outcome"] != "rejected" {
		t.Errorf("a waiver on an order not yet entered: %v", ev)
	}
	entered := mustCommit(t, wp, clerk, map[string]any{"type": "order.enter", "requestId": "e-1", "target": map[string]string{"list": caseID}, "input": map[string]string{"orderId": fwOrder["id"].(string)}})
	if n := wp.count(t, r, `SELECT count(*) FROM docket_entry WHERE case_id = $1 AND text = 'Order entered (confidential).'`, caseID); n != 1 {
		t.Errorf("the confidential order's docket entry: %d (%v)", n, entered)
	}
	if ev := waive("w-2", fwOrder["document"].(string)); ev["outcome"] != "committed" {
		t.Fatalf("waive: %v", ev)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT balance_due FROM obligation_balance WHERE obligation_id::text = $1`, copyObligation); n != 0 {
		t.Errorf("certified copy balance after the waiver: %d", n)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM ledger_transaction WHERE kind = 'waiver' AND obligation_id::text = $1 AND order_document IS NOT NULL`, copyObligation); n != 1 {
		t.Error("the waiver does not reference its order")
	}

	// Counsel appears for the petitioner, so the petitioner is served through counsel.
	mustCommit(t, wp, clerk, map[string]any{"type": "appearance.enter", "requestId": "ap-1", "target": map[string]string{"list": caseID},
		"input": map[string]string{"userId": marcus, "participantKey": "petitioner"}})

	// The judge signs the appointment order from the court's draft.
	var draft struct{ Values map[string]any }
	if s := judge.do("GET", "/cases/"+caseID+"/order-draft?packet=GC-ORDER-PACKET", "", nil, &draft); s != 200 || draft.Values["respondent_name"] == nil || draft.Values["judge"] != "To be assigned" {
		t.Fatalf("order draft: %d %v", s, draft.Values)
	}
	values := map[string]forms.Value{}
	for k, v := range draft.Values {
		switch x := v.(type) {
		case string:
			values[k] = forms.Value{Text: x}
		case []any:
			var list []string
			for _, e := range x {
				list = append(list, e.(string))
			}
			values[k] = forms.Value{List: list}
		}
	}
	delete(values, "case_number")
	values["appointment_type"] = forms.Value{List: []string{"conservator_estate"}}
	values["powers"] = forms.Value{List: []string{"finances", "medical"}}
	values["retained_rights"] = forms.Value{Text: strings.Repeat("The respondent keeps the right to vote and to choose where to live. ", 30)}
	clock.Store(pacific("2027-03-15 10:02"))
	gc := sign(judge, "s-2", "GC-ORDER-PACKET", values)
	if gc["outcome"] != "committed" || gc["orderId"] == nil || gc["filing"] == nil {
		t.Fatalf("sign the appointment: %v", gc)
	}
	wp.waitReplica(t, gc["lsn"].(string))
	clerk.do("GET", "/cases/"+caseID, "", nil, &detail)
	pending, _ = detail["pendingOrders"].([]any)
	if len(pending) != 1 {
		t.Fatalf("pending: %v", pending)
	}
	order := pending[0].(map[string]any)
	if s := clerk.raw("GET", order["pdfHref"].(string)[len("/api/v1"):], &pdf); s != 200 || bytes.Count(pdf, []byte("/Type /Page ")) < 2 {
		t.Errorf("the long order's archival copy should continue onto a second page: %d", s)
	}
	mustCommit(t, wp, clerk, map[string]any{"type": "order.enter", "requestId": "e-2", "target": map[string]string{"list": caseID}, "input": map[string]string{"orderId": order["id"].(string)}})
	if ev := mustCommitRawOutcome(clerk, map[string]any{"type": "order.enter", "requestId": "e-3", "target": map[string]string{"list": caseID}, "input": map[string]string{"orderId": order["id"].(string)}}); ev["outcome"] != "rejected" {
		t.Errorf("an order entered twice: %v", ev)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM court_case WHERE case_id = $1 AND state = 'under_supervision'`:                                                       1,
		`SELECT count(*) FROM gc_appointment WHERE case_id = $1 AND powers = ARRAY['manage_bank_accounts']`:                                        1,
		`SELECT count(*) FROM deadline WHERE case_id = $1 AND rule = 'annual_accounting_due' AND due = '2028-03-15'`:                               1,
		`SELECT count(*) FROM docket_entry_document de JOIN court_order o ON o.document_version_id = de.document_version_id WHERE de.case_id = $1`: 2,
		// Counsel is served electronically for the petitioner; the others by mail.
		`SELECT count(*) FROM party_notice n JOIN service_record s USING (notice_id) WHERE n.case_id = $1 AND n.method = 'electronic' AND n.role = 'counsel'`: 1,
		`SELECT count(*) FROM party_notice WHERE case_id = $1 AND method = 'mail' AND role = 'proposed_conservator' AND address LIKE 'Test %'`:                1,
		`SELECT count(*) FROM party_notice WHERE case_id = $1 AND method = 'mail' AND role = 'petitioner'`:                                                    0,
		`SELECT count(*) FROM user_notice WHERE user_id::text = $1 AND text LIKE 'Notice in case GC-CONS-ESTATE-2027-000001:%'`:                               1,
	} {
		arg := caseID
		if strings.Contains(q, "user_notice") {
			arg = marcus
		}
		if n := wp.count(t, wp.primary.Pool, q, arg); n != want {
			t.Errorf("%s: %d, want %d", q, n, want)
		}
	}

	// The delivery worker mails the notice and confirms its service, once.
	var payload json.RawMessage
	var outbox int64
	if err := wp.queue.Pool.QueryRow(wp.ctx, `SELECT outbox_id, payload FROM delivery WHERE topic = $1 ORDER BY outbox_id LIMIT 1`, delivery.MailTopic).Scan(&outbox, &payload); err != nil {
		t.Fatalf("no mailed notice was handed off: %v", err)
	}
	mail := delivery.MailSender{Queue: wp.queue, Today: func() string { return "2027-03-16" }}
	for range 2 {
		if err := mail.Send(context.Background(), delivery.Message{OutboxID: outbox, Topic: delivery.MailTopic, Payload: payload}); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for wp.count(t, wp.queue.Pool, `SELECT count(*) FROM command c JOIN command_status s USING (command_id) WHERE c.authority = $1 AND s.state = 'pending'`, "service:mail") > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := wp.count(t, wp.primary.Pool, `SELECT count(*) FROM service_record WHERE case_id = $1 AND method = 'mail' AND served_on = '2027-03-16' AND served_by = 'Court mail service'`, caseID); n != 1 {
		var state, reason string
		_ = wp.queue.Pool.QueryRow(wp.ctx, `SELECT s.state, COALESCE(s.reason, '') || COALESCE(s.last_error, '') FROM command c JOIN command_status s USING (command_id) WHERE c.command_type = 'service.record' AND c.authority = 'service:mail'`).Scan(&state, &reason)
		t.Errorf("%d mail confirmations, want 1 (%s: %s)", n, state, reason)
	}
	// Nobody but the mail service confirms a mailing.
	if ev := mustCommitRawOutcome(clerk, map[string]any{"type": "service.record", "requestId": "sv-0", "target": map[string]string{"list": caseID},
		"input": map[string]string{"noticeId": outboxNotice(t, payload)}}); ev["outcome"] != "rejected" {
		t.Errorf("the clerk confirmed a mailing: %v", ev)
	}

	// The clerk records personal service of the citation from a proof of service.
	sv := mustCommit(t, wp, clerk, map[string]any{"type": "service.record", "requestId": "sv-1", "target": map[string]string{"list": caseID},
		"input": map[string]string{"participantKey": "respondent", "method": "personal", "servedOn": "2027-03-10", "servedBy": "Fictional Process Service"}})
	if n := wp.count(t, r, `SELECT count(*) FROM docket_entry WHERE case_id = $1 AND text LIKE 'Proof of service: Papers served on Test % personally on 2027-03-10 by Fictional Process Service.'`, caseID); n != 1 {
		t.Errorf("proof of service docket entry: %v", sv)
	}
	if ev := mustCommitRawOutcome(clerk, map[string]any{"type": "service.record", "requestId": "sv-2", "target": map[string]string{"list": caseID},
		"input": map[string]string{"participantKey": "respondent", "method": "personal", "servedOn": "2099-01-01", "servedBy": "X"}}); ev["outcome"] != "rejected" {
		t.Errorf("service in the future: %v", ev)
	}
	wp.waitReplica(t, "")
	clerk.do("GET", "/cases/"+caseID, "", nil, &detail)
	notices, _ := detail["notices"].([]any)
	if len(notices) != 3 { // counsel for the petitioner, the appointee by mail, the citation's proof of service
		t.Errorf("notices on the case: %v", notices)
	}

	// The Payments view lists the write path's accounts with their ledgers.
	var accounts []map[string]any
	if s := clerk.do("GET", "/ledgers/fees/accounts", "", nil, &accounts); s != http.StatusOK || len(accounts) != 2 {
		t.Fatalf("accounts: %d %v", s, accounts)
	}
	var acct struct {
		Payer        string
		Transactions []map[string]any
	}
	if s := clerk.do("GET", "/accounts/"+obligation, "", nil, &acct); s != http.StatusOK || len(acct.Transactions) < 5 {
		t.Fatalf("account: %d %v", s, acct)
	}
	text := ""
	for _, tr := range acct.Transactions {
		text += tr["text"].(string) + "\n"
	}
	if !strings.HasPrefix(text, "Fee assessed") {
		t.Errorf("the ledger starts with the assessment:\n%s", text)
	}
	for _, want := range []string{"Fee assessed: Fictional Government Code", "receipt R-2027-000002, card ending 4242", "(reversed)", "Reversed, receipt R-2027-000001, check 1042: Check 1042 returned unpaid"} {
		if !strings.Contains(text, want) {
			t.Errorf("ledger is missing %q:\n%s", want, text)
		}
	}
	// A filer who is not staff sees no ledger.
	if s := wp.client(t, base, marcus).do("GET", "/accounts/"+obligation, "", nil, nil); s == http.StatusOK {
		t.Error("an attorney read the court's ledger")
	}
}

// mustCommitRawOutcome sends a command and returns its outcome, whatever it is.
func mustCommitRawOutcome(c *apiClient, cmd map[string]any) map[string]any {
	_, id := c.command(cmd)
	return c.outcome(id)
}

func outboxNotice(t *testing.T, payload json.RawMessage) string {
	var p struct{ NoticeID string }
	if err := json.Unmarshal(payload, &p); err != nil {
		t.Fatal(err)
	}
	return p.NoticeID
}

func TestWaiverRequiresSignedAuthority(t *testing.T) {
	if testFonts == nil {
		t.Skip("DejaVu fonts required")
	}
	wp := newWritePath(t)
	wp.courtSetup(t)
	wp.proc.Now = func() time.Time { return pacific("2027-03-01 09:00") }
	base := startAPI(t, wp)
	judge, clerk := wp.client(t, base, celia), wp.client(t, base, rosaU)
	caseID, _ := accessCase(t, wp, judge, clerk, wp.client(t, base, configManager))
	wp.waitReplica(t, "")
	var fee, payer string
	if err := wp.replica.Pool.QueryRow(wp.ctx, "SELECT obligation_id::text,payer_name FROM obligation WHERE case_id=$1", caseID).Scan(&fee, &payer); err != nil {
		t.Fatal(err)
	}
	packet, _ := wp.lib.Packet("FW-ORDER-PACKET")
	form := wp.lib.Forms[packet.Forms[0].Form]
	enter := func(decision, limit string) (string, string) {
		t.Helper()
		values := map[string]forms.Value{"judge": {Text: "Test judge"}, "ordered_on": {Text: "2027-03-01"}, "applicant_name": {Text: payer}, "decision": {Text: decision}}
		if limit != "" {
			values["waiver_limit"] = forms.Value{Text: limit}
		}
		sign := mustCommit(t, wp, judge, map[string]any{"type": "order.sign", "requestId": "sign-" + decision, "target": map[string]string{"caseId": caseID},
			"input": map[string]any{"packet": packet.Code, "lang": "en", "forms": []forms.FormValues{{Code: form.Code, Edition: form.Edition, Values: values}}}})
		mustCommit(t, wp, clerk, map[string]any{"type": "order.enter", "requestId": "enter-" + decision, "target": map[string]string{"list": caseID}, "input": map[string]any{"orderId": sign["orderId"]}})
		var doc, pdf string
		if err := wp.replica.Pool.QueryRow(wp.ctx, "SELECT document_version_id::text,archival_version_id::text FROM court_order WHERE order_id=$1", sign["orderId"]).Scan(&doc, &pdf); err != nil {
			t.Fatal(err)
		}
		return doc, pdf
	}
	waive := func(req, doc, amount, want string) {
		t.Helper()
		_, id := clerk.command(map[string]any{"type": "fee.waive", "requestId": req, "target": map[string]string{"list": fee}, "input": map[string]string{"orderDocument": doc, "amount": amount}})
		if ev := clerk.outcome(id); ev["outcome"] != want {
			t.Fatalf("%s: %v", req, ev)
		}
	}
	denied, _ := enter("denied", "")
	waive("denial", denied, "", "rejected")
	doc, pdf := enter("granted_partly", "50.00")
	original := fee
	mustCommit(t, wp, clerk, map[string]any{"type": "fee.assess", "requestId": "later-fee", "target": map[string]string{"list": caseID},
		"input": map[string]string{"fee": "CERTIFIED-COPY", "payerKey": "petitioner"}})
	if err := wp.replica.Pool.QueryRow(wp.ctx, "SELECT obligation_id::text FROM obligation WHERE case_id=$1 AND fee_code='CERTIFIED-COPY'", caseID).Scan(&fee); err != nil {
		t.Fatal(err)
	}
	waive("new-fee", doc, "1", "rejected")
	fee = original
	waive("too-high", doc, "51", "rejected")
	waive("first", pdf, "30", "committed")
	wp.waitReplica(t, "")
	var account struct {
		Orders []struct{ AvailableAmount struct{ Amount int64 } }
	}
	if s := clerk.do("GET", "/accounts/"+fee, "", nil, &account); s != 200 || len(account.Orders) != 1 || account.Orders[0].AvailableAmount.Amount != 2000 {
		t.Fatalf("expected only the partial grant with $20 remaining, got HTTP %d %+v", s, account)
	}
	waive("over-limit", doc, "21", "rejected")
	waive("rest", doc, "", "committed")
	waive("spent", pdf, "1", "rejected")
	wp.waitReplica(t, "")
	if s := clerk.do("GET", "/accounts/"+fee, "", nil, &account); s != 200 || len(account.Orders) != 0 {
		t.Fatalf("spent grant still offered, got HTTP %d %+v", s, account)
	}
	if n := wp.count(t, wp.replica.Pool, "SELECT balance_due FROM obligation_balance WHERE obligation_id=$1", fee); n != 38500 {
		t.Errorf("balance %d", n)
	}
}
