# 0040. Serve the portal from a public replica that holds only the projection

- Status: Accepted
- Date: 2026-12-16
- Amends: [ADR 0037](0037-specialized-read-replicas.md) (the public replica and rule 2)

## Context

[ADR 0037](0037-specialized-read-replicas.md) gives the public API a replica of its own. That replica is a streaming replica: a full physical copy of the primary. It holds every court-record table, including sealed cases, confidential filings, protected parties' addresses and audit entries. Only the `openxcms_public` role's grants on the `public_*` tables keep the portal away from the rest ([ADR 0028](0028-sealing-audited-reads-and-the-public-projection.md)).

The portal is the system's least trusted, most exposed reader. A mistaken grant, a role misconfiguration, or a database privilege escalation on that server would reach the whole court record. The server may also sit in its own network zone, so a copy of everything in that zone is a larger exposure than the portal needs.

The portal needs very little. It reads four tables, `public_case`, `public_party`, `public_hearing` and `public_docket`, that the processor already keeps under the court's publication policy in the same transaction as each change. PostgreSQL's logical replication can copy chosen tables, with a chosen column list for each, to a separate server.

## Decision

1. **The public replica is a logical subscriber, not a streaming replica.** It is its own PostgreSQL server, with its own schema (the `public` migration set, `migrations/public/`), holding only the published tables. No other court-record table, function, or row exists there.
2. **The primary publishes the projection with explicit column lists.** The `openxcms_public` publication lists each table and its columns, as `internal/publicreplica.Tables` defines. That list is the single source of truth. Tests check that the primary's projection, the publication, and the replica's tables agree, and that a new projection table or column is either published or recorded in `Excluded` with its reason. Today every column of the four tables is published: the portal reads each one. `public_projection_state` stays behind.
3. **The publication carries inserts, updates, deletes, and truncates.** A seal or expungement removes rows from the projection in the change's transaction, and the removal reaches the public replica like any other change.
4. **A dedicated publication role connects to the primary.** `openxcms_publication` has the `REPLICATION` attribute and SELECT on the published tables only, for the initial copy. `pg_hba.conf` rejects its physical replication connections, so it cannot take a base backup of the primary. Its password lives only in the subscription, which only a superuser on the public replica can read.
5. **The public API reads only the public replica.** `OPENXCMS_PUBLIC_URL` names the public replica as `openxcms_public`. Without it, the API falls back to the workspace replica and logs a warning, as before.
6. **The migration tool keeps both ends.** `cmd/migrate -set primary -publish` creates or updates the publication after the primary's migrations, as the tables' owner. `cmd/migrate -set public -subscribe <conninfo>` applies the public set, then creates or refreshes the subscription. Both are idempotent, and the deployment runs them each time.
7. **A projection change is made in three places, in one change:** the primary migration, `publicreplica.Tables`, and a public-set migration. Deploy the replica's migration and the primary migration before running `-publish`, then `-subscribe` (which refreshes the publication's tables).

[ADR 0037](0037-specialized-read-replicas.md)'s rule 2 now reads: every *streaming* replica applies the same access functions, because each is a full physical copy. The public replica is not, and needs none: it holds only what the policy has already released.

## Consequences

- A mistake in the public API, its role, or its server can expose only what is already public.
- The public replica can have its own indexes, its own PostgreSQL major version, and its own tuning. Its long or bursty queries never delay replay on the primary's standbys.
- The primary must run with `wal_level = logical`, which writes somewhat more WAL. Changing it on an existing primary requires a restart.
- A logical slot holds WAL on the primary until the subscriber confirms it. A public replica that is down for long can fill the primary's disk. Set `max_slot_wal_keep_size` in production, and alert on the slot's retained WAL and on the subscription's lag ([operations](../operations.md)).
- The public replica's data trails the primary by replication lag, as before. Public reads never carry a consistency token.
- Logical replication does not carry schema changes. The two migration sets must change together, as point 7 says.
- A `REPLICATION` role can decode the primary's whole WAL with any installed output plugin, such as `test_decoding`, through its own logical slot. The publication's credential therefore needs the same protection as the primary's. Keep it on the public replica server only, which may sit in the court's network while the public API sits in the outer zone.
- A failover of the primary must carry the logical slot to the new primary (PostgreSQL 17+ failover slots, `sync_replication_slots` on the standby), or the public replica must be resubscribed with a fresh copy. This is added to the [open production write-path checks](../operations.md#open-work-before-enabling-production-writes).
- The steps, settings, and checks are recorded in [the public replica](../public-replica.md).
