# 0048. Run listing SQL over disclosed report rows

- Status: Accepted, amended by [ADR 0055](0055-queries-over-the-database.md)
- Date: 2026-12-22
- Supersedes the restriction on SQL in [ADR 0046](0046-data-binder.md), decision 2. All other requirements continue to apply.

## Context

Staff want to filter, sort and summarize a report listing and export the result. The workspace computes the reviewed measures and applies disclosure rules for each viewer.

## Decision

Give each report a local SQLite table populated solely from its listing bindings and the current viewer's authorized report response. Run one SELECT in a disposable browser worker for preview, listing and CSV. Keep the dashboard calculations in the workspace. The configuration service stores SQL and field backlinks in each copy revision with its layout, owner, grants and change history. The workspace and configuration services never execute the submitted SQL. Backlinks describe relationships and grant no access.

## Consequences

The query sees up to the export limit of 10,000 source rows. A saved query can yield different results for different viewers. Editors must keep identifying information out of literals and aliases. The worker has a five-second execution budget. The [Data binder guide](../data-area.md) covers the editor and attribution.
