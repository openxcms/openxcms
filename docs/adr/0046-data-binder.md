# 0046. Save report layouts and sharing rules in the configuration database

- Status: Accepted, amended by [ADR 0052](0052-system-admin.md) and [ADR 0058](0058-modify-original-reports.md)
- Date: 2026-12-22
- Extends [ADR 0041](0041-configuration-area-and-database.md) and [ADR 0042](0042-reports-as-dashboard-or-listing.md).

## Context

Staff need to tailor dashboards and listings for different jobs without changing a court's reviewed measures. A shared snapshot could expose cases the recipient cannot see or keep showing information after a sealing order.

## Decision

1. The [data binder](../data-area.md) derives its templates from the workspace spec. Each copy selects figures, charts and listing columns from one template and chooses which view opens first. A copy of a copy remains independent and uses the same underlying measure.
2. The configuration service stores each revision in the configuration database, including the actor, owner, time and grants. This is personal or shared presentation configuration. Deployment settings retain their separate manager and reason requirements. No court transaction, result, case identifier, SQL or editable expression belongs in a layout.
3. Active staff with Reports can copy a template or a visible copy. The creator owns the new copy. The editor defaults to private access. Only the owner may grant or revoke viewing or editing for roles with Reports. Edit includes view. The service checks the current revision, the authenticated identity and direct and inherited roles. A role grant on a layout never grants Reports itself.
4. Every report, including exports, runs under the current viewer's workspace session with the existing disclosure rules and [ClickHouse safeguards](0045-clickhouse-reporting.md). A hidden column is a presentation preference. Users retain independent access to the original report.
5. Serve the page at `/data/` and put its metadata API under the existing workspace cookie path. Use the development switcher only on the development host. Require the same verified workspace identity on both services before production use.

## Consequences

Copies follow the underlying calculations and translations. Renaming or removing a binding requires a compatibility review. Configuration outages can interrupt access to saved layouts while the workspace reports remain available. The configuration database needs backup coverage for the new table. A public demo must contain only fictional settings and data.
