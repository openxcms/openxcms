# 0042. Compute each report once, and show it as a dashboard or a listing

- Status: Accepted
- Date: 2026-12-16

## Context

Court managers, clerks, and judges need numbers about the court's work as well as its records: how many cases are pending and for how long, whether the court keeps up with its filings, which hearings went ahead on the day set, and what is coming next. The roadmap's *Court performance* row asks for case age, clearance rate, and time standards from the reporting replica ([ADR 0037](0037-specialized-read-replicas.md)). The National Center for State Courts' CourTools measures give these figures their common definitions: clearance rate (measure 2), time to disposition (3), age of the active pending caseload (4), and trial date certainty (5).

The same report is read in two ways. A manager wants the figures and the shape at a glance. A clerk who follows up wants the cases behind them, one by one, and often a spreadsheet. If the dashboard and the listing come from different queries, they will disagree, and the court will stop trusting both.

The workspace is generated from a spec ([ADR 0012](0012-declarative-ui-spec.md)). Every label comes from translation catalogs. The query service enforces access on every read, including counts (domain model rule 3).

## Decision

1. **One report, one answer, two views.** `internal/reports` computes each report from the cases, hearings, and protective orders that a viewer may see. It returns one answer with `stats` (the figures), `series` (what the charts draw), and `rows` (the listing), with `total` and `shown`. The workspace shows the answer either as a **dashboard** or as a **listing**, chosen with tabs and kept for each report. The figures are counted from the same records the listing lists.
2. **Read from the reporting replica, under the same disclosure rule.** The API reads its facts from the replica that plays the reporting role: cases by the `case_disclosure` rule, as on every read path, and their hearings. It never reads the primary.
   - A sealed case is counted, with its caption masked as in any listing, for those who may see it.
   - A case hidden from the viewer is not counted.
   - A case is disposed when it reaches a state that its case type marks `terminal`, at the latest event that entered that state.

   `internal/reports` does no database access and no access checks, so it can be tested on its own, and a future reporting projection can feed it.
3. **The spec says how a report looks; the API answers only values.** A new pane type, `report`, lists each report's description, figures, charts (bars or columns, one value or up to three series), and listing (a table section). A `nav` pane may now give its entries as fixed `items`, such as the report catalog, instead of a source. The labels are translated with the rest of the spec, and two formatters are added: `percent` and `month`.
4. **Ten reports to start:**
   - Caseload: Active caseload, New filings, and Age of pending cases.
   - Court performance: Clearance rate, Time to disposition, and Hearing date certainty.
   - Calendar: Upcoming hearings and Judicial workload.
   - Practice areas: Guardianships and conservatorships (the pilot), and Protective orders in force.
5. **Access follows the roles.** The Reports view is in the roles of the clerk, examiner, judge, court investigator, and courtroom clerk. Every report's rows hold case and hearing fields that those roles may already read. The fiscal clerk, the hearing coordinator, and the observer do not have the view, and the development server refuses their report reads. The production API runs reports for court staff only.
6. **Downloads are the listing, built in the browser.** *Download CSV* asks for every row (`?rows=all`, at most 10,000) and writes the listing's own columns, translated and formatted as shown. A value that a spreadsheet would read as a formula is prefixed with an apostrophe.
7. **Development counts both sources.** In development the API asks the stand-in for its generated cases (`/api/v1/dev/report-facts`, refused to roles without the view). It merges them with the write path's cases before computing, so a median or a rate covers both. The two are never added together after computing.

## Consequences

- A report's dashboard and listing cannot disagree, and a report can be tested on a hand-counted fixture without a database.
- Each report reads every visible case of the viewer and computes in memory. That is fine at the pilot's volume. At a state's volume, the reports will need a reporting projection on the reporting replica, built from committed data, which feeds the same package. The load harness (roadmap) should measure this.
- Labels that the records hold, such as statuses, practice areas, hearing types, and age ranges, come from the API in English, like the rest of the workspace's data.
- New reports need a function in `internal/reports`, an entry in the spec, and their translations. Filters by court, judge, or date range, and saved or scheduled reports, are open work ([reports](../reports.md)).
