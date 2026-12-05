# 0003. Use a PostgreSQL-backed command queue in a separate database

- Status: Accepted
- Date: 2026-12-01
- Replaces: RabbitMQ as the command transport (named in the first version of `AGENTS.md`)
- Amended by: [ADR 0018](0018-annotation-databases.md): the API also writes annotation databases directly. They hold users' notes, flags, annotations, and bookmarks, which are not court transactions.

## Context

All writes go through a queue. RabbitMQ was the first choice. Court write volume (filings, docket entries, orders, payments) is small compared with what PostgreSQL can queue with `SELECT … FOR UPDATE SKIP LOCKED`. A broker adds a system to run, secure, back up, and reconcile. Putting the queue table on the primary would force the API to write to the primary, which breaks [ADR 0002](0002-command-processor-owns-the-primary.md).

## Decision

- For every court-record write, the API appends the submitted command to the `command` table in a separate PostgreSQL instance, the **queue database**. This table serves as the application's write-ahead log (WAL), or commit log, of accepted commands. The API acknowledges acceptance only after the insert commits. The processor decides the court-record outcome in a later primary transaction.
- The caller assigns each logical write a unique transaction identifier (`requestId`, for example a UUID) before its first submission. The idempotency key is the pair (submitting authority, `requestId`). An identical retry under that key recovers the original `commandId` and its pending or final status. Reuse with different command content returns a conflict and preserves the original command.
- The log is append-only within the configured retention window. The submitted content, identity, and partition sequence are immutable. The processor tracks claims, attempts, and outcomes as processing metadata keyed by command ID. Retention may purge processed entries after the window expires. The durable court history lives on the primary in `case_event` and `audit_entry`.
- Processors claim commands with `SKIP LOCKED`, are woken by `LISTEN`/`NOTIFY`, and poll as a fallback.
- Each command has a partition key (case ID, or filing ID before a case exists). Keys hash into a fixed number of partitions. A processor holds a partition's advisory lock while it processes that partition in sequence order.
- Delivery is at least once. The processor records a receipt on the primary under the same idempotency key in the transaction that commits the effects. Redelivery after a lost commit reply recovers the recorded outcome and applies the effects only once.
- After the configured number of attempts, a command is marked `dead` and becomes reconciliation work.

## Consequences

- One fewer system. Operators can inspect the original commands and reconcile their processing status with SQL.
- The queue database is on the critical path for every write. Production needs a standby for it, and backups must cover it.
- The primary and queue commits are separate, so a crash between them causes redelivery. Request-ID deduplication must be tested for this case.
- Revisit only if measured load exceeds what the queue database can sustain.
