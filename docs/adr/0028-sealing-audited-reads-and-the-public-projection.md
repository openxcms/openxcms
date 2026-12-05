# ADR 0028: Sealing, audited reads, break-glass access, and the public projection

- Status: Accepted
- Date: 2026-12-03

## Context

Roadmap step 5 asks for disclosure enforced on every read path, audited reads of restricted material, break-glass access, and a public projection built from committed data (ADR 0016). Before this change the API filtered cases and filings with two SQL fragments that knew only confidential filings. Nothing could seal or expunge a whole case. Reads of restricted material left no record. The public portal read the development server's fixture projection.

## Decision

### One disclosure rule, on the primary

1. **`case_disclosure` and `filing_disclosure`.** Two SQL functions (migration `0017_access.sql`) decide what a viewer may know of a case or a filing. They return `hidden`, `open`, `confidential`, or `sealed`. The replica has them too, so every API read path calls the same rule: case lists, detail, history, hearings, search, calendars, party pages, work queues, tasks, filings, document downloads, dashboards, and websocket events.
   - **Expunged:** hidden from everyone, break-glass included.
   - **Sealed:** readable only by a viewer whom every active seal admits, or who holds an active break-glass grant. A seal admits the case type's staff and judicial officer roles (its `audience`) and, with `participants`, the case's filer. Everyone else finds nothing.
   - **Confidential** (a case opened from a confidential filing): readable by the filer, by the role that works confidential filings, and by a holder of a break-glass grant.
   - **Otherwise:** open to staff and to the filer, as before.
2. **Whole-case restrictions are `disclosure_restriction` rows** with `kind` `seal` or `expunge` and target `case`. A restriction is in force until an event ends it (`ended_event_id`). Within-case restrictions from `restrictDisclosure` keep kind `confidential`.

### Commands

3. **`case.seal`, `case.unseal`, `case.expunge`** are court events on the case (`internal/casework/access.go`). Each needs the cited authority and a staff or judicial officer role on the case type, writes a case event, and, for a seal and an unsealing, a docket entry. An expungement has no docket entry, since no one may read the docket. Bulk sealing is many ordinary commands; there is no bulk update.
4. **`access.breakGlass`** (input `{ caseNumber, reason }`) grants a user with any workspace role a time-limited read of a sealed or confidential case. The reason needs at least 10 characters. The grant (`access_grant`) runs on the database's clock for `-break-glass` (2 hours by default). It is audited, published to the outbox (`access.breakGlass`) for review, and told to the user as a court notice. The API finds the case by its number, since a user who may not see a case cannot select it.

### Audited reads

5. **The API enqueues `audit.read` before it releases restricted material.** For every detail read at level `sealed` or `confidential`, the API inserts an `audit.read` command into the queue database: a case's detail and history, a hearing, a task, a filing, or a document. Only once that insert commits does it answer. If the insert fails, it answers 503 and releases nothing. The processor writes the `audit_entry` (`read.<level>.<what>`). Lists show sealed cases with the caption "Sealed case" and need no audit. Users cannot submit `audit.read`, and its outcome is never pushed to them.
6. **Search leaves sealed cases out** of caption and party-name matches. An exact case number still finds a sealed case for a viewer in its audience.

### Live updates

7. **A record that leaves a viewer leaves their screens.** When a change makes a record unreadable to a connected user, the API sends `recordChanged` only to the sockets that already show that record. They reload it and get 404. Users who do not show it hear nothing.

### The public projection

8. **The processor keeps `public_case`, `public_party`, `public_hearing`, and `public_docket` in the command's transaction.** `processor.Processor.Project` receives the rows each committed command changed. `internal/publicview` rewrites the affected cases under the court's publication policy (`-public-policy`, example `definitions/public-policy.yaml`). A case is public when its practice area is listed, it was not opened from a confidential filing, and no seal or expungement is in force. A seal removes the case from the projection in the same commit.
9. **A changed policy rebuilds the projection at start-up.** Its digest is kept in `public_projection_state`.
10. **The public API reads only the projection**, through a replica role (`openxcms_public`, `OPENXCMS_PUBLIC_URL`) granted SELECT on the `public_*` tables and nothing else. A static test checks that the public handlers name no other table. In development the stand-in's fictional public records follow the projection's; counties and protective orders stay with the stand-in.

## Consequences

- Every read path applies one rule, so a new restriction kind changes one function, not each handler.
- Each restricted detail read costs one queue insert. Reads become unavailable if the queue database is down, which is the intended failure.
- Break-glass is reviewable from the outbox and `access_grant`; a review screen comes later.
- The projection is as fresh as the primary, and its role cannot read the court record.
- Open: retention of audit entries for reads, how a reviewer signs off a break-glass grant, and per-document seals within an otherwise public case.
