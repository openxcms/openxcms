# 0053. Give each integration direction a page with its definition, partner, schedule and runs

- Status: Accepted
- Date: 2026-12-23
- Extends [ADR 0046](0046-data-binder.md), [ADR 0049](0049-integration-extracts.md) and [ADR 0050](0050-data-link-schedules.md). Supersedes the part of ADR 0049 that opens the query editor directly from a service's tile.

## Context

A service's tile opened a query editor. Nothing said who receives the data, how it travels, when it runs, or whether it worked. Data coming in had no place at all.

## Decision

1. The configuration catalog gives each integration one or both directions, `outgoing` and `incoming`. The data binder shows a group for each.
2. Each direction has a page with five tabs: Dashboard, Definition, Target (Source when incoming), Schedule and Analytics.
3. Definition, partner and schedule are published separately. Each publish adds a row to `integration_revision` and is refused when someone else published first. An outgoing definition is a query. An incoming one names the process that consumes the data.
4. Outgoing data goes by sFTP or secure link. Incoming data arrives by a RESTful service or sFTP. Credentials are names in the secret store, never the secrets.
5. A schedule is hourly, daily, weekly or monthly in the court's zone. A failed run can repeat up to ten attempts in all, at a fixed wait or one that doubles each time. All waits together are at most seven days.
6. `integration_run` keeps one row per attempt with times, a record count and a reason code. It holds no content.
7. No runner exchanges data with a partner yet. In development a simulator makes up each outcome, marks the row `simulated`, and the page says so. Outside development nothing runs.

## Consequences

"Review & Publish" saves at once. A review step can be added before the insert. A real runner must take case data only through the court's delivery path and access rules ([ADR 0048](0048-listing-sql.md) keeps the services from running typed SQL), so running an outgoing definition needs its own decision. The schedule on this page runs the exchange. Delivery of internal links to staff stays as ADR 0050 describes it.
