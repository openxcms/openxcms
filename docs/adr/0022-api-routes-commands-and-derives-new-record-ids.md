# 0022. The API routes each command type to its partition and derives new records' IDs from the request ID

- Status: Accepted
- Date: 2026-12-03
- Builds on: [ADR 0002](0002-command-processor-owns-the-primary.md), [ADR 0003](0003-postgresql-command-queue.md), [ADR 0021](0021-development-databases-without-containers.md)

## Context

Every command needs a partition key before it is enqueued: the case ID, or the filing ID before a case exists (ADR 0003). A new filing has no ID until someone assigns one, and the API is the last component to see the command before it is enqueued. If the API made a fresh random ID on each request, a retry after a lost acceptance reply would carry a different target. Its content would then differ from the original, and the retry would be reported as a conflict instead of recovering the original command.

Other questions came up while building `cmd/api`: what a caller sees when it reuses a request ID with different content, what it sees when a command dies, and which commands the API accepts before the case engine exists.

## Decision

- **Routing.** `cmd/api` holds a table of the command types it accepts. For each type, the table says how to find the partition key and target from the request. A type without an entry is refused with HTTP 400, "not on the write path yet". The workspace's other commands stay on the development server until their family moves to the write path (roadmap step 4).
- **Derived IDs.** The ID of a record that a command creates is a name-based UUID (version 5). It is derived from the submitting user and the request ID, under a namespace for each record kind. A retry therefore carries the same target, hashes into the same partition, and recovers the original command. `filing.submit` takes no target from the client.
- **Conflicts.** Reusing a request ID with different content leaves the original command untouched. The caller receives HTTP 202 with a new command ID, and that ID's only outcome is `conflict`, sent on the websocket and also available from `GET /commands/{id}`. The API keeps these outcomes in memory for an hour. They have no queue row because nothing was enqueued.
- **Dead commands.** The user sees a dead command as `rejected`, with a reason saying that the court could not complete the request and that staff will follow up. Operators see it as `dead` in the queue database and in the `openxcms_commands_dead` metric, and reconcile it.
- **The outcome names the record.** `commandOutcome` carries `filingId` (events schema 1.4). The client can then read the new filing with `GET /api/v1/filings/{filingId}?lsn=…` ([filings.openapi.yaml](../../schemas/filings.openapi.yaml)).
- **Sign-in until OIDC.** `cmd/api` accepts only development sessions, and starts only with `OPENXCMS_ENV=DEV`, until OIDC is built ([roadmap](../roadmap.md) step 6). `cmd/delivery` likewise has only development senders, which log IDs and topics.

## Consequences

- A client can retry any submission blindly with the same request ID, including one that creates a record.
- A derived ID reveals nothing beyond what its creator already knows. Access to the record is still checked on every read.
- Adding a command family to the write path means adding its route, its processor handler, and its tests.
