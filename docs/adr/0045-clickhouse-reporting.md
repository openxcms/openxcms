# 0045. Use a ClickHouse projection for case flow and clearance

- Status: Accepted. [ADR 0047](0047-clickhouse-hearings.md) supersedes the field limit in decision 2.
- Date: 2026-12-22
- Extends [ADR 0037](0037-specialized-read-replicas.md) and [ADR 0042](0042-reports-as-dashboard-or-listing.md). For these aggregates, the API may also read a derived analytical replica under [ADR 0002](0002-command-processor-owns-the-primary.md).

## Context

Filing and disposition counts can be grouped by practice and month without loading court records, captions, hearings or documents into the workspace API. A shared total computed before disclosure can reveal a sealed case. An old count can also survive an expungement or a correction.

## Decision

1. Use an optional, private ClickHouse database for aggregate reports. A separate Go loader reads one repeatable-read snapshot on the PostgreSQL reporting standby. Publish a complete replacement after checking row count and unique case IDs. Keep the loader off the command path. The API has read-only access.
2. Project only an internal case ID, revision, practice and two instants. Exclude expunged cases. Treat the projection and staging tables as restricted because they include facts about sealed and confidential cases. Keep case detail, annotations and identities out of ClickHouse.
3. For each request the API checks the Reports role and computes visible case IDs and revisions on PostgreSQL. ClickHouse groups only that set. If any visible revision is missing, a row is duplicated or the query fails, compute the entire report on the same PostgreSQL snapshot. A PostgreSQL disclosure failure always fails the request.
4. A consistency token bypasses ClickHouse and uses the workspace replica. The report carries the PostgreSQL replay position and names the aggregation engine. Both paths use the same court calendar boundaries, rate calculations and listing limits.

## Consequences

The pilot can run without ClickHouse. The initial design trades a full refresh and a per-request scan of authorized keys for straightforward deletion, reproducibility and enforcement of changing access rights. A busy court may fall back frequently between refreshes. Measure refresh duration, fallback counts and read latency before expanding to additional measures. Rebuild after any restore or change in source database. See [operation and verification](../clickhouse.md).
