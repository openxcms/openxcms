# 0055. Write report and integration queries over the database tables

- Status: Accepted
- Date: 2026-12-23
- Extends [ADR 0053](0053-integration-pages.md). Supersedes the part of [ADR 0048](0048-listing-sql.md) and [ADR 0049](0049-integration-extracts.md) that limits a query to the columns of one report's listing.

## Context

A report's SQL read one table named after the report, such as `FROM caseload`. It hid how the rows are found, and no other column of the database could be added. The example integrations read one table each and sent internal IDs.

## Decision

1. Each report has a full query over the database tables, in `internal/dataarea/queries`. New reports and integrations start from it. Its result columns carry the names of the listing's columns, which keep their labels and formats.
2. The query still runs in the viewer's browser, over the rows `GET /table-rows` gives that viewer. The services never run typed SQL.
3. The worker adds two functions. `court_now()` is the court's present time, sent with the rows. `court_date(instant)` is the court's calendar day.
4. A query that names a report's listing as a table still works. Protective orders are in no database table yet, so that report starts from its listing, linked to `court_case`.
5. Dashboards, and the listing of a report nobody has edited, still come from the reports API.
6. The Config DB holds every table, column, key and link. A link the primary keeps without a foreign key is listed in `internal/dataarea/links.go` and marked `declared`. The view `editor_backlink` gives each link from the other end. The copy is compared with the replica every minute.
7. In development the stand-in server supplies its generated cases as table rows, as it does for reports.

## Consequences

A definition shows its joins and conditions, and any column can be added. A browser test compares every query with its report, so a change to a report's rules must change its query too. The queries leave out confidential and sealed cases, which reports count, so their totals can be lower. Each table gives at most 10,000 rows. NODS and CSP classifications are written into the query from the example mapping: a court with its own mapping needs its own queries.
