# 0037. Give each read replica one job

- Status: Accepted, amended by [ADR 0040](0040-public-replica-by-logical-replication.md) (the public replica)
- Date: 2026-12-05

## Context

[ADR 0002](0002-command-processor-owns-the-primary.md) sends every read to "a replica", and the architecture picture showed one. The readers are not alike:

- **Staff and filers** use the API. Their reads must be fast, and the read after a command waits until the replica has replayed the command's commit LSN ([ADR 0036](0036-postgresql-19.md)).
- **The public** uses the public API, which reads only the `public_*` projection through the `openxcms_public` role ([ADR 0028](0028-sealing-audited-reads-and-the-public-projection.md)). Its traffic is the least predictable.
- **Attorneys** use the external reader service, which may run outside the court's network and reads only through the `external_*` functions ([ADR 0030](0030-external-reader-service-appearances-and-enrollment.md)).
- **Reports, exports, statistics, and conversion reconciliation** run long queries. On a hot standby, a long query either delays replay, which makes the replica lag, or is cancelled when replay needs the rows it reads.

On one replica these needs collide. A month-end report lags the replica, and every clerk's read-your-own-write wait grows with it. A burst of public searches takes connections that staff need. And the replica the reader service reaches from outside the network is the same one that serves the workspace.

Failover is a separate need. Preserving acknowledged writes through promotion requires a synchronous standby ([operations](../operations.md#open-work-before-enabling-production-writes)). A standby that also serves reads competes with them, and a synchronous standby slowed by queries slows every commit.

## Decision

The primary streams to a pool of replicas. Each has one job, its own database role, and its own connection setting:

| Replica | Readers | Connection | Tuning |
| --- | --- | --- | --- |
| Workspace, two or more | The API's staff and filer reads, live updates, and access checks | `OPENXCMS_REPLICA_URL` (`openxcms_reader`) | Low lag. Replay comes first: a query that blocks replay is cancelled (`max_standby_streaming_delay` small). Every read that carries a consistency token goes here. |
| Public | The public API and portal | `OPENXCMS_PUBLIC_URL` (`openxcms_public`) | Sized for public traffic. May sit in its own network zone. Since [ADR 0040](0040-public-replica-by-logical-replication.md), a logical subscriber that holds only the public projection, not a physical copy. |
| Reader | The external reader service | `OPENXCMS_EXTERNAL_URL` | May run outside the court's network. |
| Reporting | Reports, exports, statistics, reconciliation | A reporting URL, added with the first report that needs it | Long queries may delay replay rather than be cancelled, so it may lag. It never serves a read that waits for an LSN. A report states the LSN or time it reflects. |
| Synchronous standby | No one | None | Named in `synchronous_standby_names`, kept for promotion only. |

Rules:

1. A read that carries a consistency token goes only to a workspace replica. An API instance with several workspace replicas waits on the one it reads from.
2. Every streaming replica applies the same access functions (`case_disclosure`, `filing_disclosure`), because each is a full physical copy of the primary. The role, not the replica, limits what a reader can reach.
3. A deployment may point several settings at the same replica. Development runs one replica for every read role. The settings stay separate, so adding a replica changes configuration, not code.
4. A new kind of reader gets its own replica and setting only when its load or its network zone differs from the existing ones.

## Consequences

- A long report, or a burst of public traffic, no longer delays a clerk's read of their own write.
- The replica that leaves the court's network serves only the reader service.
- Failover does not depend on a replica that is also serving queries.
- Production runs at least five PostgreSQL servers for the court record: the primary, the standby, and three read replicas, with a second workspace replica for availability. Each needs monitoring of its replay lag, and the replica-lag metric is reported per replica.
- The cloud mappings ([AWS](../cloud-aws.md), [Azure](../cloud-azure.md)) assign each replica to a managed service.
- Still to build: per-replica lag metrics, and the reporting connection with the first report that needs it.
