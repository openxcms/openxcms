# Money

Courts collect fees and fines, and they also hold and pay out money for other people: restitution to victims, bail and bonds, deposits, and funds held in trust. Domain rule 5 ("Reconcile money by obligation") applies to all of it.

## Rules

- **Amounts are integers** in minor units (cents) with an ISO 4217 currency code. Never use floating point.
- **Ledger:** every movement of money is a balanced ledger transaction (double entry) referencing its authority. Balances are computed from the ledger, not stored as editable numbers.
- **Immutability:** corrections, refunds, and reversals are new transactions referencing the original. Nothing is edited or deleted.
- **Idempotency:** a payment processor callback replayed twice cannot create two receipts. The processor's transaction ID is unique per processor.

## Card payments and PCI DSS

Card numbers never reach this system. Payments use the processor's hosted payment page or client-side tokenization, and the system stores only the token, last four digits, and the processor's transaction ID. This keeps most of the system out of PCI DSS scope. The payment integration's scope must still be assessed with the pilot court's processor.

## Money the court holds for others

| Kind | What the system tracks |
| --- | --- |
| Restitution | Order, victims and amounts, payments received from the defendant, disbursements to each victim, and undeliverable funds. |
| Bail and bonds | Who posted, amount, conditions, forfeiture or exoneration, refund, and to whom. |
| Deposits and trust funds | Purpose, depositor, beneficiary, and the order releasing them. |
| Unclaimed funds | Funds that cannot be delivered, tracked until escheatment under state law. |

Disbursements require an authorizing order or rule, an approval step, and a separate person to release them where court policy requires separation of duties.

## Reconciliation

- Daily reconciliation compares settled processor payments and bank deposits with ledger receipts. Differences open reconciliation tasks.
- Unapplied balances are tracked per payer until applied or refunded.
- Fee waivers reduce an obligation by a recorded adjustment referencing the waiver order.

## Pilot scope

The guardianship pilot needs filing fees, fee waivers, and payments. Restitution and bail come with criminal, but the ledger is designed for them from the start.

## What is built

[ADR 0031](adr/0031-court-ledger-fees-waivers-and-payments.md) puts the pilot's money on the write path.

- **Ledger.** `internal/ledger` holds balanced transactions of signed lines: a debit is positive. The accounts are `receivable` per obligation, `cash.undeposited`, `unapplied` per payment, `revenue.fees`, and `waived.fees`. A deferred trigger checks the balance at commit, and triggers refuse UPDATE and DELETE on every ledger table. Balances are the views `obligation_balance` and `payment_unapplied`.
- **Fees.** Fees come from the fee schedule (`definitions/fee-schedule.yaml`, fictional; real ones live in configuration packs). Accepting a petition assesses its first paper fee against the filer. `fee.assess` books other fees.
- **Waivers.** Under [ADR 0043](adr/0043-payment-and-waiver-authority.md), an entered grant covers only the obligations selected at signing. Both renditions share any partial award. A denial, a docket attachment or an older order without a recorded grant cannot authorize an adjustment.
- **Payments.** `payment.record` takes cash, check, money order, or card (the processor's result only), issues a receipt `R-YYYY-NNNNNN`, and applies the payment. Before enqueueing, the API rejects unexpected payment fields and apparent card numbers. Any excess stays unapplied for the payer. A processor transaction ID makes one receipt, however often it is replayed.
- **Reversals.** `ledger.reverse` negates a transaction. Reversing a payment first reverses its allocations, as for a returned check. Before reversing an assessment, reverse every allocation and waiver against that fee.
- **In the workspace.** The Payments view lists the write path's accounts in the fees ledger, with each account's ledger and the Record payment, Waive fee, and Reverse payment dialogs. A case's detail lists its fees.

**Still to come:** reconciliation with the processor and bank, deposits, refunds, applying unapplied money elsewhere, the processor integration, and money held for others.
