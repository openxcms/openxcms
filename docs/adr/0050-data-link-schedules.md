# 0050. Schedule staff links in the Data binder

- Status: Accepted, amended by [ADR 0052](0052-system-admin.md)
- Date: 2026-12-23
- Extends [ADR 0046](0046-data-binder.md) and [ADR 0049](0049-integration-extracts.md).

## Context

Administrators need to create reports and integrations from authorized listings and distribute a recurring link. Staff authority, case visibility and the definition may change before a recipient opens it.

## Decision

Use the existing deployment manager role with Reports for administrator creation and scheduling. Allow standalone SQL extracts without a configured partner. A schedule belongs to a single definition revision in Config DB. Only the administrator who owns a scheduled definition may edit it. Clones start with delivery off. Saving a revision supersedes the prior schedule.

The configuration service computes recurrences in the court zone. It rechecks the owner and staff role memberships, serializes sends with edits, and records each recipient's receipt by revision and occurrence. A delivery places a link in the Data binder or sends a generic link through a deployment-controlled HTTPS mail service. The URL identifies a definition. It grants no access. The workspace enforces current disclosure at read time.

## Consequences

Recipients see live results. Config DB stores schedules and delivery metadata without result rows or recipient addresses. The mail provider must deduplicate retries by idempotency key. These staff reminders have no effect on the court record. Formal notices and partner transmissions continue through the transactional outbox. See the [operator instructions](../data-area.md#delivery-service).
