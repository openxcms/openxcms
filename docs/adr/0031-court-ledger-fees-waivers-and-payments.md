# ADR 0031: The court ledger: fees, waivers, and payments on the write path

- Status: Accepted, rule 9 superseded by [ADR 0043](0043-payment-and-waiver-authority.md)
- Date: 2026-12-04

## Context

Roadmap step 7 asks for `internal/ledger`: a double-entry ledger in integer minor units, with fees, waivers, payments, and allocations ([financial](../financial.md)). The guardianship pilot needs the first paper fee on a petition, fee waivers granted by order, and payments at the counter. Until now the Payments view showed only the development server's fixtures. Domain rule 5 ("Reconcile money by obligation") and the rules in [financial](../financial.md) apply: amounts are integers, every movement is balanced, nothing is edited, and a payment processor's callback replayed twice makes one receipt.

## Decision

### The ledger

1. **Five account codes, with a sub-ledger key** (`ledger_account`, migration `0019_money_notices_orders.sql`):
   - `receivable`, per obligation: what a payer owes on one fee;
   - `cash.undeposited`: money taken in and not yet deposited;
   - `unapplied`, per payment: money received and not yet applied;
   - `revenue.fees`: fees earned;
   - `waived.fees`: fees waived by order.
2. **A transaction is balanced lines** (`ledger_transaction`, `ledger_entry`). A debit is positive and a credit negative. The lines of a transaction sum to zero in each currency. `ledger.Transaction.Check` tests this in Go, and a deferred constraint trigger (`ledger_balanced`) tests it again in the database at commit.
3. **Five kinds of transaction:**
   - `assessment`: debit receivable, credit revenue;
   - `waiver`: debit waived, credit receivable;
   - `payment`: debit cash, credit unapplied;
   - `allocation`: debit unapplied, credit receivable;
   - `reversal`: the negation of another transaction (`reverses`), at most one per transaction.
   
   Every transaction names its authority: the fee schedule's citation, the waiver order, or the receipt.
4. **Append-only.** Triggers refuse UPDATE and DELETE on `obligation`, `payment`, `ledger_transaction`, and `ledger_entry`, and `scripts/dev-db.sh` revokes those rights from the processor's role. A correction is a reversal. Balances are views (`obligation_balance`, `payment_unapplied`), never stored numbers.
5. **Money is `ledger.Money`**, integer minor units with an ISO 4217 code. `ledger.ParseAmount` reads decimal strings such as "435.00" exactly, without floating point. The pilot takes USD only.

### Fees

6. **Fees come from a fee schedule**, a versioned YAML file (`definitions/fee-schedule.yaml`, fictional). Each fee has a code, description, amount, authority, effective dates, and optionally the packets that incur it and the shared key that names the payer. Real schedules belong in each state's configuration pack (ADR 0010). The processor loads the schedule at start (`-fees`).
7. **Accepting a filing assesses its packet's fees** in the same transaction, against the filer, on the court calendar's date. A fee waiver request in the packet does not stop the assessment: the waiver order reduces it later. `fee.assess` { fee, payerKey?, payerName? } books other fees, such as a certified copy.
8. **An obligation is one fee owed by one payer on one case.** Its ID is derived from the command, so a redelivered command books the same obligation.

### Waivers, payments, and reversals

9. **`fee.waive` { orderDocument, amount? } needs an order.** The document must be an order entered on the case (`court_order.entered_event_id`, ADR 0032) or a document on its docket. Without an amount the whole balance is waived.
10. **`payment.record` takes cash, check, money order, or card.** It issues a receipt number (`R-YYYY-NNNNNN`, from `case_number_series` with series `RECEIPT`) and applies the payment to the obligation. Anything over the balance stays unapplied, for the payer. The outcome carries the receipt (events 1.7).
11. **Card data never enters.** A card payment carries only the processor's result: processor, transaction ID, token, and last four digits. Database checks refuse card fields on other methods, and the processor refuses input that looks like a card number. `UNIQUE (processor, processor_transaction_id)` makes a replayed callback a rejection that names the existing receipt.
12. **`ledger.reverse` { transactionId, reason }** posts the negation of a transaction. Reversing a payment, such as a returned check, first reverses its allocations, so the obligation owes again. A transaction is reversed at most once, and a reversal cannot itself be reversed.
13. **Money commands are not case events.** They leave the case's state and revision alone. The ledger, with the command ID and authority on every transaction, and the audit entry are their record. They do push live updates for the account and the case.

### Reads and routing

14. **The API routes `payment.record`, `fee.waive`, and `ledger.reverse` on an obligation** (target `{ list: <obligationId> }`, as the Payments view sends it) to the obligation's case partition. `ledger.reverse` also takes a case. An ID the write path does not know goes to the development stand-in, which refuses money commands on its fixtures.
15. **The Payments view reads the write path's obligations** in the fees ledger (`GET /api/v1/ledgers`, `/ledgers/fees/accounts`, `/accounts/{id}`, [money API](../../schemas/money.openapi.yaml)). It shows them to court staff only, on cases they may see. An account shows its transactions in posting order (`ledger_transaction.seq`), with the payments it may reverse and the orders a waiver may cite. The case detail lists the case's fees.

## Consequences

- The pilot's money is on the court record, balanced and immutable, from the database outward.
- **Not built:**
  - daily reconciliation with the processor and bank deposits;
  - deposits (moving cash.undeposited to a bank account);
  - refunds and applying unapplied money to another obligation;
  - the payment processor integration and its hosted page;
  - trust funds, restitution, and bail.
  
  The account codes and sub-ledger key leave room for them.
- A fee waiver needs the order entered first. A court that waives fees at filing, before an order, needs a different rule in its configuration pack.
