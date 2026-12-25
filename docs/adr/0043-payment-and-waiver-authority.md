# 0043. Check payment input before queuing and record the scope of a signed waiver

- Status: Accepted
- Date: 2026-12-21
- Supersedes rule 9 of [ADR 0031](0031-court-ledger-fees-waivers-and-payments.md) and refines rules 11 and 12.

## Context

The queue retains submitted commands. A processor rejection comes too late to keep a card number out of the log. A docket document can deny relief or grant only part of the amount requested. A payment or waiver also changes what the court can reverse.

## Decision

The API checks payment fields before queueing or forwarding a request. It accepts only the fields in [command 1.5](../../schemas/command.v1.5.schema.json), rejects apparent card numbers, and checks any supplied last four digits. The processor still validates the payment at commit. The hosted processor must issue opaque identifiers compatible with these checks.

A waiver packet identifies the signed decision, applicant, payer key and limit fields. The example packet covers existing USD obligations for the petitioner whose recorded payer name matches the trimmed applicant name exactly. When signing a grant, the processor freezes those obligation IDs. It refuses a grant with no matching fees. A partial grant needs a positive limit in cents. A denial confers no authority.

The clerk can apply a grant only after entry. Under the case lock the processor checks the obligation and remaining authority. The signed source and archival copy share one cap across all covered fees. An omitted amount means the lesser of the outstanding balance and remaining authority. Reversing a waiver restores the corresponding authority. Reverse any outstanding allocations and waivers before reversing the assessment.

## Consequences

Migration 0023 leaves historical orders and entries unchanged. Staff must review older orders without structured authority before any further adjustment. A court with different scope rules needs its own mapping and review of how applicants are identified. The example makes no provision for a later assessment or an award covering future fees.

A missing acknowledgment leaves a payment or other command uncertain. Exhausted retries produce `reconciliationPending` under [events 1.8](../../schemas/events.v1.8.schema.json). Clients retain the original request ID. Staff must verify the receipt with the processor before treating the command as settled. Automated resolution and the handling of dependent commands remain [open](../engineering-backlog.md).
