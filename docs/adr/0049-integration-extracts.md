# 0049. Define integration extracts with listing SQL

- Status: Accepted, amended by [ADR 0053](0053-integration-pages.md) and [ADR 0055](0055-queries-over-the-database.md)
- Date: 2026-12-23
- Extends [ADR 0048](0048-listing-sql.md), [ADR 0046](0046-data-binder.md) and [ADR 0041](0041-configuration-area-and-database.md).

## Context

Staff need to prepare and review data for a partner using the same fields and disclosure rules they use for reports. Deployment managers control connections and credentials separately.

## Decision

The Data binder lists the current integration IDs and titles from the configuration catalog. A staff member with Reports selects one service and one workspace report listing. The FiveQL editor builds a SQLite SELECT over that viewer's authorized rows. Each saved extract is a listing with its own name, SQL, backlinks, revision, owner and role grants. Store the service ID alongside every revision in the configuration database. Bind the source and service at creation. Retiring the service hides associated extracts and preserves their history.

## Consequences

Preview and CSV generation use the viewer's session and the report export limit. Saving or opening an extract never transmits it to a partner. Deployment settings and delivery authority remain separate. Court-record changes and outbound messages still follow the command and [outbox](0005-outbox-delivered-through-queue-database.md) paths.
