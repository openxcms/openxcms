package casework

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"openxcms/internal/calendar"
	"openxcms/internal/ledger"
	"openxcms/internal/processor"
)

// Money on a case (roadmap step 7, ADR 0031): fees assessed from the fee
// schedule, waivers by order, payments with their allocations, and
// reversals. Each command posts balanced ledger transactions through
// internal/ledger in the command's transaction. Money commands are not
// case events: they leave the case's state and revision alone, and the
// ledger, with its authority on every transaction, is their record.

// moneyTarget is the target of a command on an obligation.
type moneyTarget struct {
	CaseID       uuid.UUID `json:"caseId"`
	ObligationID string    `json:"obligationId"`
}

// obligationOf reads an obligation of the case.
func obligationOf(ctx context.Context, tx pgx.Tx, caseID uuid.UUID, id string) (desc, payer, authority string, err error) {
	if _, perr := uuid.Parse(id); perr != nil {
		return "", "", "", pgx.ErrNoRows
	}
	err = tx.QueryRow(ctx, `SELECT description, payer_name, authority FROM obligation WHERE obligation_id = $1 AND case_id = $2`, id, caseID).Scan(&desc, &payer, &authority)
	return
}

// courtDay is the court calendar's date for the command.
func courtDay(sc *staffCase, env *processor.Env) (calendar.Date, string, error) {
	d, err := sc.court.Calendar.Today(env.Now)
	if err != nil {
		why, err := uncovered(err)
		return d, why, err
	}
	return d, "", nil
}

// assess (fee.assess, input { fee, payerName, payerKey }) books a fee from
// the schedule against a payer on the case.
func (w *worker) assess(ctx context.Context, env *processor.Env) (any, string, error) {
	var in struct {
		Fee       string `json:"fee"`
		PayerName string `json:"payerName"`
		PayerKey  string `json:"payerKey"`
	}
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The request could not be read.")
	}
	sc, why, err := w.caseFor(ctx, env, "assess fees", "staff")
	if sc == nil {
		return nil, why, err
	}
	if w.cfg.Fees == nil {
		return reject("The court has no fee schedule.")
	}
	day, why, err := courtDay(sc, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	fee, ok := w.cfg.Fees.Lookup(strings.TrimSpace(in.Fee), day)
	if !ok {
		return reject("There is no fee %q in the schedule on %s.", in.Fee, day)
	}
	name := strings.TrimSpace(in.PayerName)
	if key := strings.TrimSpace(in.PayerKey); key != "" {
		if err := env.Tx.QueryRow(ctx, `SELECT n.full_name FROM case_participation p JOIN party_name_current n ON n.party_id = p.party_id AND n.name_type = 'legal'
			WHERE p.case_id = $1 AND p.participant_key = $2 AND p.until_at IS NULL AND n.valid_during @> $3::date LIMIT 1`, sc.id, key, day.String()).Scan(&name); errors.Is(err, pgx.ErrNoRows) {
			return reject("Choose a participant in this case to pay the fee.")
		} else if err != nil {
			return nil, "", err
		}
	}
	if name == "" || len([]rune(name)) > 300 {
		return reject("Name who owes the fee.")
	}
	id, err := assessFee(ctx, env, sc.id, day, fee, name, strings.TrimSpace(in.PayerKey), nil)
	if err != nil {
		return nil, "", err
	}
	return map[string]any{"caseId": sc.id, "obligationId": id, "amount": fee.Money()}, "", w.moneyChanged(ctx, env, sc.id, id)
}

// assessFee creates an obligation and books its fee. An obligation's ID
// is derived from the command, so a redelivered command is the same one.
func assessFee(ctx context.Context, env *processor.Env, caseID uuid.UUID, day calendar.Date, fee *ledger.Fee, payer, payerKey string, filingID *uuid.UUID) (string, error) {
	id := uuid.NewSHA1(env.Command.ID, []byte("obligation\x00"+fee.Code)).String()
	m := fee.Money()
	if _, err := env.Tx.Exec(ctx, `INSERT INTO obligation (obligation_id, case_id, fee_code, description, payer_key, payer_name, currency, authority, filing_id, created_at, command_id)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11)`,
		id, caseID, fee.Code, fee.Description, payerKey, payer, m.Currency, fee.Authority, filingID, env.Now, env.Command.ID); err != nil {
		return "", err
	}
	t := ledger.Transaction{ID: uuid.NewSHA1(env.Command.ID, []byte("assess\x00"+id)).String(), Kind: ledger.KindAssessment, CaseID: caseID.String(),
		Obligation: id, Authority: fee.Authority, PostedOn: day, Lines: ledger.Assess(id, m)}
	if err := ledger.Post(ctx, env.Tx, t, env.Command.Authority, env.Command.ID.String(), env.Now); err != nil {
		return "", err
	}
	return id, env.Audit(ctx, "fee.assess", "obligation", id)
}

// assessFilingFees books the fees the schedule sets for an accepted
// packet, payable by its filer. A fee waiver request in the packet does
// not stop the fee: the waiver order, when granted, reduces it.
func (w *worker) assessFilingFees(ctx context.Context, env *processor.Env, caseID, filingID uuid.UUID, packet string, shared map[string]string, today calendar.Date) error {
	if w.cfg.Fees == nil {
		return nil
	}
	for _, fee := range w.cfg.Fees.ForPacket(packet, today) {
		payer := strings.TrimSpace(shared[fee.PayerName])
		if payer == "" {
			payer = "Filer"
		}
		key := fee.PayerKey
		if key != "" {
			var ok bool
			if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM case_participation WHERE case_id = $1 AND participant_key = $2)`, caseID, key).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				key = ""
			}
		}
		id, err := assessFee(ctx, env, caseID, today, fee, payer, key, &filingID)
		if err != nil {
			return err
		}
		if err := env.RecordChanged(ctx, "obligation", id); err != nil {
			return err
		}
	}
	return nil
}

// waive (fee.waive, target { caseId, obligationId }, input { orderDocument,
// amount }) reduces an obligation by a recorded adjustment that references
// the order granting the waiver: an order entered on this case. Without an
// amount the whole balance is waived.
func (w *worker) waive(ctx context.Context, env *processor.Env) (any, string, error) {
	var t moneyTarget
	_ = json.Unmarshal(env.Command.Body.Target, &t)
	var in struct {
		OrderDocument string `json:"orderDocument"`
		Amount        string `json:"amount"`
	}
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The request could not be read.")
	}
	sc, why, err := w.caseFor(ctx, env, "waive fees", "staff")
	if sc == nil {
		return nil, why, err
	}
	desc, _, _, err := obligationOf(ctx, env.Tx, sc.id, t.ObligationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("Choose a fee on this case.")
	} else if err != nil {
		return nil, "", err
	}
	order, err := uuid.Parse(strings.TrimSpace(in.OrderDocument))
	if err != nil {
		return reject("Name the order that waives the fee.")
	}
	var title string
	var remaining *int64
	// The case row is locked throughout. Charge both renditions against
	// the same cap and store the signed source document as authority.
	err = env.Tx.QueryRow(ctx, `SELECT w.title,w.document_version_id,w.remaining
		FROM available_waiver w JOIN waiver_scope s USING (order_id)
		WHERE w.case_id=$1 AND (w.document_version_id=$2 OR w.archival_version_id=$2)
		AND s.obligation_id=$3`, sc.id, order, t.ObligationID).Scan(&title, &order, &remaining)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("The waiver needs an order entered on this case granting relief for this fee.")
	} else if err != nil {
		return nil, "", err
	}
	bal, err := ledger.Balance(ctx, env.Tx, t.ObligationID)
	if err != nil {
		return nil, "", err
	}
	if bal.Amount <= 0 {
		return reject("Nothing is owed on %s.", desc)
	}
	m := bal
	if remaining != nil && *remaining <= 0 {
		return reject("The waiver limit has been used.")
	}
	if remaining != nil {
		m.Amount = min(m.Amount, *remaining)
	}
	if strings.TrimSpace(in.Amount) != "" {
		if m, err = ledger.ParseAmount(in.Amount, bal.Currency); err != nil {
			return reject("The amount is not valid: %v.", err)
		}
		if remaining != nil && m.Amount > *remaining {
			return reject("The amount exceeds the remaining waiver limit.")
		}
		if m.Amount > bal.Amount {
			return reject("Only %s is owed on %s.", bal, desc)
		}
	}
	day, why, err := courtDay(sc, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	tr := ledger.Transaction{ID: uuid.NewSHA1(env.Command.ID, []byte("waive")).String(), Kind: ledger.KindWaiver, CaseID: sc.id.String(),
		Obligation: t.ObligationID, Authority: title, OrderDocument: order.String(), PostedOn: day, Lines: ledger.Waive(t.ObligationID, m)}
	if err := ledger.Post(ctx, env.Tx, tr, env.Command.Authority, env.Command.ID.String(), env.Now); err != nil {
		return nil, "", err
	}
	if err := env.Audit(ctx, "fee.waive", "obligation", t.ObligationID); err != nil {
		return nil, "", err
	}
	return map[string]any{"obligationId": t.ObligationID, "waived": m, "balanceDue": ledger.Money{Amount: bal.Amount - m.Amount, Currency: m.Currency}}, "", w.moneyChanged(ctx, env, sc.id, t.ObligationID)
}

var reLast4 = regexp.MustCompile(`^[0-9]{4}$`)

// recordPayment (payment.record, target { caseId, obligationId }, input
// { amount, method, payerName, checkNumber, processor,
// processorTransactionId, cardToken, cardLast4 }) books a payment with a
// receipt number and applies it to the obligation; what is left over stays
// unapplied, for the payer. A card payment comes from the processor's
// hosted page: its transaction ID is unique, so a replayed callback cannot
// make a second receipt.
func (w *worker) recordPayment(ctx context.Context, env *processor.Env) (any, string, error) {
	var t moneyTarget
	_ = json.Unmarshal(env.Command.Body.Target, &t)
	var in struct {
		Amount                 string `json:"amount"`
		Method                 string `json:"method"`
		PayerName              string `json:"payerName"`
		CheckNumber            string `json:"checkNumber"`
		Processor              string `json:"processor"`
		ProcessorTransactionID string `json:"processorTransactionId"`
		CardToken              string `json:"cardToken"`
		CardLast4              string `json:"cardLast4"`
	}
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The request could not be read.")
	}
	sc, why, err := w.caseFor(ctx, env, "record payments", "staff")
	if sc == nil {
		return nil, why, err
	}
	desc, payer, _, err := obligationOf(ctx, env.Tx, sc.id, t.ObligationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("Choose a fee on this case.")
	} else if err != nil {
		return nil, "", err
	}
	bal, err := ledger.Balance(ctx, env.Tx, t.ObligationID)
	if err != nil {
		return nil, "", err
	}
	m, err := ledger.ParseAmount(in.Amount, bal.Currency)
	if err != nil {
		return reject("The amount is not valid: %v.", err)
	}
	if n := strings.TrimSpace(in.PayerName); n != "" {
		payer = n
	}
	if len([]rune(payer)) > 300 {
		return reject("The payer's name is too long.")
	}
	in.Method = strings.TrimSpace(in.Method)
	if in.Method == "" {
		in.Method = "cash"
	}
	switch in.Method {
	case "cash", "money_order":
		if in.CheckNumber != "" || in.CardToken != "" || in.CardLast4 != "" {
			return reject("Only checks have a check number, and only cards a token.")
		}
	case "check":
		if in.CheckNumber == "" || in.CardToken != "" || in.CardLast4 != "" {
			return reject("Enter the check number.")
		}
	case "card":
		// Card data never enters the system: only the processor's result.
		if in.Processor == "" || in.ProcessorTransactionID == "" || !reLast4.MatchString(in.CardLast4) {
			return reject("A card payment needs the processor's transaction ID and the card's last four digits.")
		}
	default:
		return reject("Choose cash, check, money order, or card.")
	}
	if in.Processor != "" {
		var receipt string
		err := env.Tx.QueryRow(ctx, `SELECT receipt_number FROM payment WHERE processor = $1 AND processor_transaction_id = $2`, in.Processor, in.ProcessorTransactionID).Scan(&receipt)
		if err == nil {
			return reject("The processor's transaction %s is already receipt %s.", in.ProcessorTransactionID, receipt)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, "", err
		}
	}
	day, why, err := courtDay(sc, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	receipt, err := ledger.NextReceipt(ctx, env.Tx, sc.court.ID.String(), day.Year)
	if err != nil {
		return nil, "", err
	}
	pay := uuid.NewSHA1(env.Command.ID, []byte("payment")).String()
	if _, err := env.Tx.Exec(ctx, `INSERT INTO payment (payment_id, case_id, payer_name, method, amount, currency, processor, processor_transaction_id, card_token, card_last4, check_number, receipt_number, received_at, command_id)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), NULLIF($8, ''), NULLIF($9, ''), NULLIF($10, ''), NULLIF($11, ''), $12, $13, $14)`,
		pay, sc.id, payer, in.Method, m.Amount, m.Currency, in.Processor, in.ProcessorTransactionID, in.CardToken, in.CardLast4, in.CheckNumber, receipt, env.Now, env.Command.ID); err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23514" {
			return reject("The payment details are not valid.")
		}
		return nil, "", err
	}
	authority := "Receipt " + receipt
	if err := ledger.Post(ctx, env.Tx, ledger.Transaction{ID: uuid.NewSHA1(env.Command.ID, []byte("receive")).String(), Kind: ledger.KindPayment,
		CaseID: sc.id.String(), Payment: pay, Authority: authority, PostedOn: day, Lines: ledger.Receive(pay, m)}, env.Command.Authority, env.Command.ID.String(), env.Now); err != nil {
		return nil, "", err
	}
	applied := min(m.Amount, max(bal.Amount, 0))
	if applied > 0 {
		a := ledger.Money{Amount: applied, Currency: m.Currency}
		if err := ledger.Post(ctx, env.Tx, ledger.Transaction{ID: uuid.NewSHA1(env.Command.ID, []byte("allocate")).String(), Kind: ledger.KindAllocation,
			CaseID: sc.id.String(), Obligation: t.ObligationID, Payment: pay, Authority: authority, Memo: desc, PostedOn: day,
			Lines: ledger.Allocate(pay, t.ObligationID, a)}, env.Command.Authority, env.Command.ID.String(), env.Now); err != nil {
			return nil, "", err
		}
	}
	if err := env.Audit(ctx, "payment.record", "payment", pay); err != nil {
		return nil, "", err
	}
	res := map[string]any{"paymentId": pay, "receipt": receipt, "applied": ledger.Money{Amount: applied, Currency: m.Currency},
		"unapplied": ledger.Money{Amount: m.Amount - applied, Currency: m.Currency}, "balanceDue": ledger.Money{Amount: bal.Amount - applied, Currency: m.Currency}}
	return res, "", w.moneyChanged(ctx, env, sc.id, t.ObligationID)
}

// reverse (ledger.reverse, target { caseId }, input { transactionId,
// reason }) negates a posted transaction with a new one. Reversing a
// payment, such as a returned check, first reverses what it paid.
func (w *worker) reverse(ctx context.Context, env *processor.Env) (any, string, error) {
	var in struct {
		TransactionID string `json:"transactionId"`
		Reason        string `json:"reason"`
	}
	if err := decode(env.Command.Body.Input, &in); err != nil {
		return reject("The request could not be read.")
	}
	sc, why, err := w.caseFor(ctx, env, "reverse ledger transactions", "staff")
	if sc == nil {
		return nil, why, err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if len([]rune(in.Reason)) < 5 || len([]rune(in.Reason)) > 300 {
		return reject("State why the transaction is reversed.")
	}
	if _, err := uuid.Parse(in.TransactionID); err != nil {
		return reject("Choose a transaction on this case.")
	}
	var kind, obligation, payment string
	var reversed bool
	err = env.Tx.QueryRow(ctx, `SELECT kind, COALESCE(obligation_id::text, ''), COALESCE(payment_id::text, ''),
		EXISTS (SELECT 1 FROM ledger_transaction r WHERE r.reverses = t.transaction_id)
		FROM ledger_transaction t WHERE transaction_id = $1 AND case_id = $2`, in.TransactionID, sc.id).Scan(&kind, &obligation, &payment, &reversed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return reject("Choose a transaction on this case.")
	case err != nil:
		return nil, "", err
	case kind == ledger.KindReversal:
		return reject("A reversal is not reversed; post the transaction again instead.")
	case reversed:
		return reject("That transaction is already reversed.")
	}
	day, why, err := courtDay(sc, env)
	if why != "" || err != nil {
		return nil, why, err
	}
	if kind == ledger.KindAssessment {
		var applied bool
		if err := env.Tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT FROM ledger_transaction t WHERE obligation_id = $1 AND kind IN ('allocation','waiver')
			AND NOT EXISTS (SELECT FROM ledger_transaction r WHERE r.reverses = t.transaction_id)
		)`, obligation).Scan(&applied); err != nil {
			return nil, "", err
		}
		if applied {
			return reject("Reverse all allocations and waivers on this fee before reversing its assessment.")
		}
	}
	targets := []string{in.TransactionID}
	if kind == ledger.KindPayment {
		rows, err := env.Tx.Query(ctx, `SELECT transaction_id::text FROM ledger_transaction t WHERE payment_id = $1 AND kind = 'allocation'
			AND NOT EXISTS (SELECT 1 FROM ledger_transaction r WHERE r.reverses = t.transaction_id) ORDER BY posted_at`, payment)
		if err != nil {
			return nil, "", err
		}
		allocs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, "", err
		}
		targets = append(allocs, targets...)
	}
	var ids []string
	for _, target := range targets {
		lines, err := ledger.Lines(ctx, env.Tx, target)
		if err != nil {
			return nil, "", err
		}
		var tk, tobl, tpay string
		if err := env.Tx.QueryRow(ctx, `SELECT kind, COALESCE(obligation_id::text, ''), COALESCE(payment_id::text, '') FROM ledger_transaction WHERE transaction_id = $1`, target).Scan(&tk, &tobl, &tpay); err != nil {
			return nil, "", err
		}
		id := uuid.NewSHA1(env.Command.ID, []byte("reverse\x00"+target)).String()
		if err := ledger.Post(ctx, env.Tx, ledger.Transaction{ID: id, Kind: ledger.KindReversal, CaseID: sc.id.String(), Obligation: tobl, Payment: tpay,
			Authority: "Reversal of a " + tk, Reverses: target, Memo: in.Reason, PostedOn: day, Lines: ledger.Negate(lines)}, env.Command.Authority, env.Command.ID.String(), env.Now); err != nil {
			return nil, "", err
		}
		ids = append(ids, id)
		if tobl != "" {
			if err := env.RecordChanged(ctx, "obligation", tobl); err != nil {
				return nil, "", err
			}
		}
	}
	if err := env.Audit(ctx, "ledger.reverse", "ledger_transaction", in.TransactionID); err != nil {
		return nil, "", err
	}
	return map[string]any{"reversals": ids}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

// moneyChanged tells open screens that an obligation and its case changed.
func (w *worker) moneyChanged(ctx context.Context, env *processor.Env, caseID uuid.UUID, obligation string) error {
	if err := env.RecordChanged(ctx, "obligation", obligation); err != nil {
		return err
	}
	return env.RecordChanged(ctx, "court_case", caseID.String())
}
