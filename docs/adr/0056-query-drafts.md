# 0056. Keep unsaved queries as private drafts

- Status: Accepted
- Date: 2026-12-26
- Extends [ADR 0055](0055-queries-over-the-database.md).

## Context

FiveQL saves a query by itself, at an address anyone with the link can open. The Data binder saves a definition only when someone chooses to, because a report is shared by role and an integration is published. Closing the page lost whatever had not been saved.

## Decision

1. The Config DB table `editor_draft` holds one row for each user and definition: the definition's SQL, and any other queries open beside it.
2. Only the author can read, replace or delete a draft. It has no history and is never shared.
3. Typed SQL is kept four seconds after the last key, and only when SQLite accepts it. Any other change is kept at once.
4. Saving or publishing a definition removes its draft. Other open queries stay until they are closed.
5. A draft records the revision it started from. If someone has published since, it opens in a tab beside the new version and replaces nothing.

## Consequences

Saving and publishing stay deliberate, and work survives a closed page. A draft may hold a literal someone typed, so the rule against case data in SQL applies to drafts too, and logs never contain them. Drafts have no expiry yet.
