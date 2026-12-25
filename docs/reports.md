# Reports

The workspace's **Reports** view lists the court's reports by group. Each report can be viewed in two ways ([ADR 0042](adr/0042-reports-as-dashboard-or-listing.md)):

- **Dashboard:** its figures, such as *Active cases* or *Clearance rate, 12 months*, and its charts.
- **Listing:** the records behind the figures, one per row, each opening its case. *Download CSV* saves every row.

Tabs above the report switch between the two (Arrow Left and Arrow Right, Home and End move between them), and the workspace remembers the choice for each report. Both views come from one answer of the API, so the numbers and the rows always agree.

The API uses one read-only, repeatable-read snapshot on the reporting replica. The response includes `replayLSN`, the observed replay position at the start of the query. Ordinary dashboards can lag the workspace. A request carrying `X-Consistency-Token` waits on the workspace replica and reads its snapshot there. The browser omits that token for routine reports.

A disposition uses the most recent transition into the current terminal state. Later docket entries that leave the state unchanged preserve that date. The guardianship report counts every scheduled hearing in the next 90 days for active cases. The listing shows the next hearing for each case.

## The reports

| Group | Report | Dashboard | Listing |
| --- | --- | --- | --- |
| Caseload | **Active caseload** | Active cases; opened and disposed in the last 30 days; confidential. By practice area, status, and county. | Active cases, newest first, with days pending |
| Caseload | **New filings** | Filed in the last 12 months against the 12 before, the change, and this month. Filings by month, and by practice area. | Cases filed in the last 12 months |
| Caseload | **Age of pending cases** (CourTools 4) | Median days pending, cases pending over a year, the oldest. Cases by age, and median age by practice area. | Active cases, oldest first |
| Court performance | **Clearance rate** (CourTools 2) | Disposed as a share of filed over 12 months, the counts, and the caseload change. Filed and disposed by month, and the rate by practice area. | Each month: filed, disposed, rate |
| Court performance | **Time to disposition** (CourTools 3) | Cases disposed in 12 months, median and 90th percentile days, and the share disposed within a year. By practice area and by duration. | Cases disposed, latest first, with days |
| Court performance | **Hearing date certainty** (CourTools 5) | Of hearings set for the last 90 days with an outcome, the share held on the day set, and the counts continued and vacated. By outcome and by hearing type. | The hearings continued or vacated |
| Calendar | **Upcoming hearings** | Hearings today and over the next 13 days, today's, the courtrooms and cases. By day, courtroom, and hearing type. | Hearings in time order |
| Calendar | **Judicial workload** | Judges, active cases, average and most for one judge. Active cases and the next 30 days' hearings by judge. | Each judge: active, filed and disposed in 12 months, clearance, hearings in 30 days |
| Practice areas | **Guardianships and conservatorships** | Active cases of the pilot's practice area, hearings in the next 90 days, cases with no hearing set. By status and county. | Active cases, next hearing first |
| Practice areas | **Protective orders in force** | Orders in force, expiring in 30 days, temporary. By order type and status. | Orders, soonest to expire first |

**Definitions:**

- A case is **active** from its filing until it is **disposed**, which is when it reaches a state its case type marks `terminal`.
- *Days pending* runs from the filing to now. *Days to disposition* runs from the filing to the disposition.
- Months and days are the court's, in its time zone. "The last 12 months" is the twelve months before now. The by-month charts show the current month and the eleven before it.
- A rate with nothing to divide by, such as the clearance rate of a month with no filings, is shown as a dash on the dashboard and left blank in the listing, never as 0%.
- *Held as set* counts hearings held or decided on the day set. Hearings with no outcome recorded yet are left out.

## Who sees what

Roles with the Reports view are the clerk, examiner, judge, court investigator, and courtroom clerk ([roles](roles.md)). A report counts only the cases the user may see, by the same disclosure rule as every other read:

- A sealed case is counted, with its caption shown as *Sealed case*, for those who may see it.
- A case hidden from the user is not counted, and neither are its hearings or orders.

The production API answers reports to court staff only. Outside users, such as attorneys, get 403. In development the stand-in refuses report reads to roles without the view.

## How it works

| Part | What it does |
| --- | --- |
| `internal/reports` | Computes each report from `Facts`: cases, hearings, and protective orders. No database access and no access checks. |
| `internal/api/reports.go` | `GET /api/v1/reports/{id}` ([contract](../schemas/reports.openapi.yaml)). It reads the facts from the reporting replica, never the primary, and in development merges the stand-in's facts before computing. |
| `internal/devserver/reports.go` | The same report over the stand-in's generated cases, and `GET /api/v1/dev/report-facts` for the API. |
| `ui/specs/clerk.ui.yaml`, view `reports` | The catalog (a `nav` pane with fixed `items`) and each report's description, figures, charts, and listing (a `report` pane). See [UI specification](ui-specification.md#reports). |
| `internal/uigen/runtime/natui.js` | Draws the tabs, figures, charts, and listing, and builds the CSV. |

The answer holds `stats`, `series`, `rows`, `total`, and `shown`. The listing shows the first 100 rows. `?rows=all` returns up to 10,000 for a download. The CSV has the listing's columns as shown, translated and formatted. A value starting with `=`, `+`, `-`, or `@` is prefixed with an apostrophe, so a spreadsheet does not run it as a formula.

## Adding a report

1. Write its function in `internal/reports`, add it to `IDs` and `runners`, and test it on a hand-counted fixture in `reports_test.go`.
2. Add a nav item and a `reports` entry to the `reports` view in `ui/specs/clerk.ui.yaml`: a description, figures, charts, and a listing. `go run ./cmd/uigen -spec ui/specs/clerk.ui.yaml -roles ui/roles/clerk.roles.json -check` checks that every nav item has a report.
3. Add its labels to `ui/i18n/es.json`, its `id` to the contract's enum, and fictional preview data for `/api/v1/reports/{id}` to `ui/preview/clerk.preview.json`.

## Tests

- **Unit** (`internal/reports`): every report on a hand-counted fixture. That covers active and disposed cases, cases filed after now, hearings and orders on cases the viewer cannot see, rates of nothing, percentiles, the row limit, and merging facts. `internal/uigen` checks the report pane's rules and their translations.
- **Development server** (`internal/devserver/reports_test.go`):
  - the clerk assigned the confidential cases counts them, and a judge does not;
  - the fiscal clerk gets no report and no facts;
  - limits and unknown reports are refused.
- **Integration** (`tests/integration/reports_test.go`), against the replica:
  - a case opened through the engine is counted;
  - sealing it masks its caption for the clerk and removes it from the examiner's counts;
  - an attorney gets 403;
  - through the gateway, the stand-in's cases and the write path's are counted in one report.
- **End to end** (`tests/e2e/reports_test.go`), with axe-core on the dashboard, the listing, and a multi-series chart:
  - switch to the listing by keyboard;
  - the choice is kept per report;
  - the download has every row;
  - a row opens its case;
  - the fiscal clerk is not offered the view.

## Open work

- [ ] **Filters:** court, practice area, judge, and date range, sent to the API like the case list filters.
- [ ] **A reporting projection** on the reporting replica, built from committed data, when the in-memory computation is too slow at a state's volume. Measure it with the load harness first.
- [ ] **Time standards:** the share of cases disposed within each case type's standard (CourTools 3 against a target), from the case type definition.
- [ ] **Money reports** for the fiscal clerk, from the ledger: receipts by day, outstanding balances, and waivers.
- [ ] **Overdue fiduciary accounts** for the pilot's annual review, from deadlines.
- [ ] **Saved and scheduled reports**, and printing a dashboard.
