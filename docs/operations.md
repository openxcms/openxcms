# Operations

## Components

| Component | State | Notes |
| --- | --- | --- |
| Primary PostgreSQL | Authoritative court record | Connected only to the command processor. |
| Replicas | Read copies | Serve every read. A pool, each with one job: workspace (two or more), public, reader, and reporting ([ADR 0037](adr/0037-specialized-read-replicas.md)). |
| Public replica | The public projection only | A logical subscriber to the primary's `openxcms_public` publication, holding only the four `public_*` tables ([public replica](public-replica.md), [ADR 0040](adr/0040-public-replica-by-logical-replication.md)). Its slot on the primary holds WAL until the subscriber confirms it. |
| Synchronous standby | Failover copy of the primary | Takes no reads. Promoted with fencing of the old primary. |
| Queue database | Commands, outcomes, deliveries | Separate PostgreSQL instance. On the critical path for every write. |
| Annotation databases | Notes, flags, annotations, bookmarks | One per organization (the court's staff; each law firm or agency), not the court record. Written directly by the API ([ADR 0018](adr/0018-annotation-databases.md)). Not on the court-record write path. |
| Configuration database | The deployment's settings and their history | Its own PostgreSQL server, `config`. Viewed and changed at `/config/` ([configuration area](configuration-area.md), [ADR 0041](adr/0041-configuration-area-and-database.md)). Not the court record. Changes are recorded, then applied by the deployment. |
| Object storage | Document bytes | Object lock (WORM) enabled. |
| `api`, `processor`, `delivery` | Stateless | Scale horizontally. Processors coordinate through partition advisory locks. |

## Report routing

Set `OPENXCMS_REPORTING_URL` to the reporting replica with its own read-only role. The API requires this setting outside DEV. Development uses the streaming replica for both pools. The [reports guide](reports.md) describes how a consistency token changes the route.

## Verification

Pull requests run database and browser tests against six disposable clusters. The weekly [workflow](../.github/workflows/ui-specs.yml) adds race detection, fuzzing, a caseload benchmark and a [recovery drill](../scripts/test-recovery.sh). Run the drill as an unprivileged user from the repository root with PostgreSQL 19 on PATH and `OPENXCMS_ENV=DEV`. It builds private clusters, checks synchronous replication, stops each writer abruptly, promotes the standby and restores a logical backup. It checks a fictional command and receipt independently. Production still needs coordinated recovery, fencing, point-in-time restore and verification of the public subscription.

A queue command with exhausted attempts is reported to its submitter as `reconciliationPending`. Preserve its request ID. Staff must verify the receipt by authority and request ID before deciding whether the operation succeeded. The queue error alone cannot establish that.

## Open work before enabling production writes

The development server still keeps command results in memory, but the write path itself is built: `cmd/api`, the queue database, `cmd/processor`, the outbox handoff, and `cmd/delivery`. `tests/integration` covers each row below except standby promotion, which still needs synchronous standbys and a fenced promotion procedure: see `failures_test.go`, `writepath_test.go`, and `api_test.go`. Processors use the fencing design described below. A single primary transaction covers the case change, event, effects, audit entry, and outbox rows. A lost connection during `COMMIT` leaves the outcome unknown to the caller. The queue can still show a pending command after the primary has committed. [Primary transaction](adr/0002-command-processor-owns-the-primary.md) · [Queue](adr/0003-postgresql-command-queue.md) · [Outbox](adr/0005-outbox-delivered-through-queue-database.md)

| Failure | Required recovery behavior | Test on the production write path |
| --- | --- | --- |
| The client loses the queue acceptance reply | A retry with the same submitting authority, request ID, and content recovers the command. Reuse with changed content returns a conflict. | Drop the HTTP reply after the queue insert commits. Repeat the POST and verify both attempts resolve to one command ID and one log entry. Retry with changed content and verify the original entry and partition sequence are intact. Check the original outcome and the single effect on the replica. |
| A processor loses its queue session while its primary session survives | Fence stale workers at the primary. Recover the oldest unresolved command before advancing. Condition queue completions on the current claim. | Pause worker A with an open primary transaction, drop only its queue session, and let worker B take the partition. Exercise both commit and rollback by A. Resume a stale A after B takes ownership. Check command order and progress on a different partition. |
| The primary commit reply or the subsequent queue outcome update is lost | Recover the primary receipt first, then publish its outcome with a consistency token covering the commit. Keep an ambiguous command available for reconciliation even if it exhausts its retries. | Interrupt before commit, after commit before the reply, and before the queue outcome update. Check zero effects after rollback and all effects after commit. After replay, verify one event, one revision increment, the associated audit and outbox entries, and the next command in order. |
| The processor loses the reply for the outbox copy | Reuse the primary outbox message ID as a unique delivery key. Mark handoff complete only after the queue copy is durable. Downstream recipients can see retries with that same ID. | Interrupt after the delivery insert commits and before the primary handoff marker commits. Replay twice and check one delivery row. A rolled-back court command must produce zero delivery rows. |
| The primary fails over while the public replica subscribes | The public replica's logical slot is on the new primary (failover slots, PostgreSQL 17+), or the replica is resubscribed with a fresh copy. The portal never shows a row the policy has since withdrawn. | Promote the standby with the subscription active. Seal a case on the new primary and verify that it leaves the public replica. ([public replica](public-replica.md#production)) |
| A partition separates the old writer from a standby | For failover that preserves acknowledged writes, both PostgreSQL clusters need synchronous replication to an eligible standby and a promotion procedure that fences the old writer. Configure `synchronous_standby_names` as well as `synchronous_commit`. Pause acknowledgments or promotion when durability or exclusive ownership cannot be established. The pilot court still needs to set its disaster recovery targets. | Partition and promote each cluster independently. Verify the former writer cannot accept writes, every acknowledged queue insert and court commit survives, and serving resumes in order. Exercise loss of the synchronous standby as well. |

One fencing design to evaluate assigns increasing ownership generations under the queue partition lock. On takeover the processor advances the generation on a primary partition row. Each command locks that row, checks its generation, and holds the lock through commit. This lets a transaction already holding the row finish and prevents an older generation from writing after takeover.

The primary receipt needs a unique key on submitting authority and request ID, a content fingerprint, and the original outcome. Write it in the same transaction as the effects. Concurrent retries must contend on the key and consult the receipt before checking the case revision. Test a retry after the revision advances, reuse with changed content that preserves the original receipt, and replay of a terminal rejection with zero case changes. Queue retention must preserve the ability to deduplicate on the primary.

Run these tests with two processors, independent queue and primary connections, and reads through the replica API. Record both what the client observed and what each database committed. [PostgreSQL connection termination](https://www.postgresql.org/docs/current/protocol-flow.html#PROTOCOL-FLOW-TERMINATION) · [Advisory locks](https://www.postgresql.org/docs/current/explicit-locking.html#ADVISORY-LOCKS) · [Synchronous replication](https://www.postgresql.org/docs/current/warm-standby.html#SYNCHRONOUS-REPLICATION) · [Failover](https://www.postgresql.org/docs/current/warm-standby-failover.html)

## Document integrity

- Document bytes are stored with object lock (write once, read many) for the retention period, so a stored version cannot be altered or deleted early, even by an administrator.
- A scheduled job recomputes the SHA-256 digest of a rotating sample of stored objects (every object at least once a year) and compares it with `DocumentVersion`. A mismatch opens an incident.
- Court-ordered destruction is the only way to remove bytes before retention ends. It runs as an audited command and uses the storage provider's legal-hold and retention controls.

## Backup and recovery

- Continuous WAL archiving and point-in-time recovery for the primary and the queue database.
- The public replica is not backed up: it is rebuilt from the primary by subscribing again, which copies the projection as it is ([public replica](public-replica.md)). After a primary restore, drop the subscription and resubscribe, so withdrawn rows cannot remain.
- The judges' annotation database ([ADR 0065](adr/0065-judges-bench.md)) holds private notes. Back it up on its own, encrypt it with its own key, and record every restore. A judge who leaves copies or erases the bench before the role is removed.
- Attorney offices share one annotation database unless an office asks for its own ([ADR 0059](adr/0059-attorney-offices.md)). Back up the offices' files with their database: the rows hold each file's SHA-256, so a restore can be checked. Moving an office is in [attorney offices](attorney-offices.md#give-an-office-its-own-service). Supervision agencies are in the same database and follow the same plan ([ADR 0060](adr/0060-supervision-offices.md)). An agency whose auditor needs separate backups or keys uses its own database.
- Each annotation database is backed up and restored on its own, under its organization's retention, and is not part of the court record's consistent point. After a restore, rows may point at records that do not exist or are no longer visible; reads hide them. An outside organization's annotation database is deleted when the organization leaves, after any export it is owed.
- Recovery targets (how much data can be lost, how long until service returns) are agreed with each court and recorded in its deployment configuration. Suggested starting point for the pilot: at most 5 minutes of data lost and service restored within 4 hours.
- A restore must bring the primary, the queue database, and object storage back to a consistent point. After restore, the processor reprocesses commands not recorded as committed, and request-ID deduplication keeps that safe.
- Restore drills run at least quarterly. Each drill restores into an isolated environment, runs the reconciliation checks, and records the time taken.

## Observability

- OpenTelemetry traces carry the correlation ID from the API through the queue database, processor, primary commit, outbox, and delivery.
- Metrics and alerts:
  - age of the oldest unprocessed command, per partition;
  - number of `dead` commands;
  - replica replay lag;
  - the public replica's subscription lag (`pg_stat_subscription`) and the WAL its slot holds on the primary (`pg_replication_slots`), with `max_slot_wal_keep_size` set so the slot cannot fill the primary's disk;
  - age of the oldest undelivered outgoing message;
  - time for a read with a consistency token to wait for the replica;
  - command rejection and conflict rates by event.
- Logs never contain case data, document content, or personal data. They contain IDs and the correlation ID.

## Environments

Development, test, staging, and production. Production data never goes to development or test. Staging uses converted data only under the court's data-handling agreement, with the same controls as production.
