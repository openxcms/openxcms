# 0064. Orders that stand on a case, a reviewer's concerns, and stamps

- Status: Accepted
- Date: 2026-12-29
- Extends [ADR 0018](0018-annotation-databases.md), [ADR 0032](0032-notices-service-archival-documents-and-signed-orders.md), and [ADR 0063](0063-practice-facts-and-personal-work-tools.md)

## Context

Staff need to see a warrant, a bond, or a protection order wherever a case is listed. Examiners need to see what looks wrong in an account and note why it is all right. Judges need to mark a ruling on an order ([UI-08, UI-41, UI-44, UI-45](../requirements/ui.md)).

## Decision

1. **One shared record for orders that stand until they end.** `case_standing` holds warrants, bonds, protection orders, and letters. `internal/domain/standing` provides the steps to begin, serve, and end one. Each practice package registers them under its own names, with its own roles and reasons. A case type calls them with an `invoke` effect. An order is ended with a reason and never removed.
2. **Marks are for court staff.** Lists show them to staff only. The public never sees them.
3. **A concern is computed, not stored.** The practice package works it out from the filed figures each time. Clearing one is a reviewer's note in the annotation database, visible to colleagues. It is not a finding, and nothing in the record depends on it. The reviewer's role must allow it, and no one clears a concern on their own filing.
4. **A stamp is part of the order the judge signs.** The packet lists the rulings, and choosing one is then required. The stamp is drawn into the signed document. Nothing is stamped on a document that someone else filed.
5. **A public search value is declared by the case type.** `publicSearch` adds the field's value to the words the public search matches, for public cases only.

## Consequences

- A new kind of standing order needs a value in the table's check and a few lines in its practice package.
- If a court wants cleared concerns in the record, the examiner's review must carry them. A later ADR would decide that.
- A warrant or protection order is not sent to law enforcement. Staff still do that outside the system.
