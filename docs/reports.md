# Reports

The workspace's **Reports** view lists the court's reports by group. Each report can be viewed in two ways ([ADR 0042](adr/0042-reports-as-dashboard-or-listing.md)):

- **Dashboard:** its figures, such as *Active cases* or *Clearance rate, 12 months*, and its charts.
- **Listing:** the records behind the figures, one per row, each opening its case. *Download CSV* saves every row.

Tabs above the report switch between the two (Arrow Left and Arrow Right, Home and End move between them), and the workspace remembers the choice for each report. Both views come from one answer of the API, so the numbers and the rows always agree.

The API uses one read-only, repeatable-read snapshot on the reporting replica. It reads only the facts the report needs, and figures that are counts are counted in PostgreSQL ([ADR 0066](adr/0066-faster-reads-and-tests.md)). The response includes `replayLSN`, the observed replay position at the start of the query. Ordinary dashboards can lag the workspace. A request carrying `X-Consistency-Token` waits on the workspace replica and reads its snapshot there. The browser omits that token for routine reports.

**Case flow by practice**, **Clearance rate**, **Filing cohorts**, **Hearing outcomes** and **Six-week hearing demand** can run on [ClickHouse](clickhouse.md) under [ADR 0045](adr/0045-clickhouse-reporting.md) and [ADR 0047](adr/0047-clickhouse-hearings.md). PostgreSQL determines the cases and revisions visible to the viewer. The API uses the PostgreSQL snapshot for the entire calculation when the warehouse is unavailable or incomplete. The response names the engine used for court data. The development server's generated cases are always added separately.

A disposition uses the most recent transition into the current terminal state. Later docket entries that leave the state unchanged preserve that date. The guardianship report counts every scheduled hearing in the next 90 days for active cases. The listing shows the next hearing for each case.

Use the [data binder](data-area.md) to search all reports, clone dashboards or listings and manage access to saved copies.

## The reports

| Group | Report | Dashboard | Listing |
| --- | --- | --- | --- |
| Caseload | **Active caseload** | Active cases; opened and disposed in the last 30 days; confidential. By practice area, status, and county. | Active cases, newest first, with days pending |
| Caseload | **New filings** | Filed in the last 12 months against the 12 before, the change, and this month. Filings by month, and by practice area. | Cases filed in the last 12 months |
| Caseload | **Age of pending cases** (CourTools 4) | Median days pending, cases pending over a year, the oldest. Cases by age, and median age by practice area. | Active cases, oldest first |
| Court performance | **Clearance rate** (CourTools 2) | Disposed as a share of filed over 12 months, the counts, and the caseload change. Filed and disposed by month, and the rate by practice area. | Each month: filed, disposed, rate |
| Court performance | **Case flow by practice** | Rolling filings, dispositions, net change and clearance. Monthly and practice totals. | One row per month and practice with activity |
| Court performance | **Filing cohorts** | Filed, pending and disposed to date, and share disposed. By filing month and practice. | Each filing month and practice with filings |
| Court performance | **Time to disposition** (CourTools 3) | Cases disposed in 12 months, median and 90th percentile days, and the share disposed within a year. By practice area and by duration. | Cases disposed, latest first, with days |
| Court performance | **Hearing date certainty** (CourTools 5) | Of hearings set for the last 90 days with an outcome, the share held on the day set, and the counts continued and vacated. By outcome and by hearing type. | The hearings continued or vacated |
| Court performance | **Hearing outcomes** | Settings with a recorded outcome, share held as set, continued and vacated. By month and practice. | Counts and share held by setting month and practice |
| Calendar | **Upcoming hearings** | Hearings today and over the next 13 days, today's, the courtrooms and cases. By day, courtroom, and hearing type. | Hearings in time order |
| Calendar | **Six-week hearing demand** | Scheduled hearings, first seven days, peak weekly volume and number of practices. | Scheduled hearings and distinct cases by week and practice |
| Calendar | **Judicial workload** | Judges, active cases, average and most for one judge. Active cases and the next 30 days' hearings by judge. | Each judge: active, filed and disposed in 12 months, clearance, hearings in 30 days |
| Practice areas | **Guardianships and conservatorships** | Active cases of the pilot's practice area, hearings in the next 90 days, cases with no hearing set. By status and county. | Active cases, next hearing first |
| Practice areas | **Protective orders in force** | Orders in force, expiring in 30 days, temporary. By order type and status. | Orders, soonest to expire first |
| National reporting | **NODS case register** | Cases by national category and status, including a count of unmapped cases | One row per case with filing, decision and closure dates where known |
| National reporting | **CSP classifications** | Court Statistics Project types and current statistical status | Local and CSP types side by side with the current status date |
| Fiduciary oversight | **Reporting deadlines** | Overdue, due today and due later by report type | Open duties by effective due date, earliest first |
| Fiduciary oversight | **Filing reviews** | Submissions awaiting an examiner, follow-up or clerk acceptance, and age of the oldest submission | Received filings by receipt date with reviewer and stage |

**Definitions:**

- A case is **active** from its filing until it is **disposed**, which is when it reaches a state its case type marks `terminal`.
- *Days pending* runs from the filing to now. *Days to disposition* runs from the filing to the disposition.
- Months and days are the court's, in its time zone. "The last 12 months" is the twelve months before now. The by-month charts show the current month and the eleven before it.
- A rate with nothing to divide by, such as the clearance rate of a month with no filings, is shown as a dash on the dashboard and left blank in the listing, never as 0%.
- *Held as set* counts hearings held or decided on the day set. Hearings with no outcome recorded yet are left out.

**Filing cohorts** and **Hearing outcomes** include the current partial calendar month and the preceding eleven. A case filed in June and disposed in December counts as disposed in the June cohort. Its disposition contributes to December's case flow. Recent cohorts have had less time to reach disposition. A continued hearing counts in the month it was originally set. Its replacement has its own setting date and outcome.

**Six-week hearing demand** uses six consecutive seven-day periods starting at local midnight today. Only settings without an outcome count. Two hearings on one case in a week contribute two hearings and one case. The same case can count again in a later week. Charts include empty periods, while listings include only periods and practices with activity.

## National reporting and fiduciary oversight

The [example mapping](../definitions/reporting/nods.v1.json) implements [ADR 0044](adr/0044-nods-reporting.md). Use `cmd/api -report-mapping <path>` to load the court's versioned JSON file at startup. Give each revision a new `version` and retain the old file in the state pack. All four reports return `mappingVersion`. Reconcile classifications against the local docket before using them for statistics.

The court code must be listed in `courts`. Each entry in `types` pairs a practice, pinned code and version with a local state map, NODS category and item, CSP type and optional decision event. A missing match or unknown state increments **Unmapped**. A known type survives an unknown state. The demo alone can match generated cases by label. The pack covers the published examples and illustrates family dissolution and probate estates with fictional types. It treats the example guardianship petitions as adult petitions and the example traffic citation as noncriminal. A court with mixed populations needs evidence for those distinctions.

For example, a combined adult petition produces one NODS combined case and one CSP adult guardianship. The example maps supervision to a statistical review status while the local case remains active. The pilot court must confirm that supervision qualifies for review under its procedures. The CSP report is a current classification check. A complete period return still needs rules for new, reopened and disposed cases and reviews at period end. See the [NCSC sources and worked example](research/nods.md#one-case-three-reporting-questions).

The listing and CSV show selected columns. The `nodsCases` [JSON response](../schemas/reports.openapi.yaml) also gives the following item numbers. Missing items indicate unavailable data. These staff reports do not authorize publication.

| Field | NODS items and source |
| --- | --- |
| `elements` | First issued number (1.1), court (1.3), category (1.4), mapped category or type (1.5, 1.7, 1.9, 1.10 or 1.11 in the example), current status (1.13) and confidentiality flag (1.24) from opening confidentiality and active restrictions. The flag alone cannot establish release eligibility. |
| `elements` dates | Filing (1.17) uses the first docket filing date, falling back to receipt or opening. The example uses the first recorded state change on entry of an appointment order for the petition decision (1.21). Final closure (1.22) requires a transition into the current closed status. |
| `statusHistory` | Court-local date and new statistical status (4.1–2) in revision order. A change that keeps the same statistical status preserves its start date. |
| `hearings` | Each setting's local date (7.1) and any recorded outcome (7.5). A decided hearing counts as held. A vacated setting counts as cancelled. A continued hearing and its replacement each keep their own dates. |
| `monitoring` | Independent dates for inventory (15.1), accounting (15.9) and well-being (15.16) duties where recorded, excluding superseded dates. Only the example accounting packet supplies a filed date (15.11), after acceptance. It uses the linked docket filing date or the receipt date when no override exists. |

**Check both oversight lists before sending a reminder.** An extension replaces the earlier deadline. A recorded satisfaction removes that duty from the open list. Receipt starts the review clock, and reassignment preserves it. A recommendation stays visible until the clerk acts. Acceptance takes the filing off that list. It cannot identify which period the court has marked satisfied. An open obligation and a filing under review can therefore appear for the same case. Days late and review age use local calendar dates.

The person example schedules the annual well-being report. The estate and combined examples schedule accounting. The configuration also recognizes inventory deadlines when present. The reports create no new duties or notices. They omit annotations, document contents, review notes, financial amounts and party names.

## Who sees what

Roles with the Reports view are the clerk, examiner, judge, court investigator, and courtroom clerk ([roles](roles.md)). A report counts only the cases the user may see, by the same disclosure rule as every other read:

- A sealed case is counted, with its caption shown as *Sealed case*, for those who may see it.
- A case hidden from the user is not counted, and neither are its hearings or orders.

The API checks the Reports view against direct and inherited staff roles. Staff without the grant and outside users get 403. Filings also pass the filing disclosure check. In development the stand-in checks its own role grants.

## How it works

| Part | What it does |
| --- | --- |
| `internal/reports` | Computes reports from visible cases, transitions, hearings, deadlines, filings and protective orders. No database access and no access checks. |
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
- [Mapping tests](../internal/reports/national_test.go) check every published example state, reject mismatched item numbers, count a combined case once and check review age across a daylight saving change.
- [Proceedings](../tests/integration/proceedings_test.go) and [filing intake](../tests/integration/intake_family_test.go) exercise the command and replica paths. They check continued and vacated hearings, extension and satisfaction of a deadline, and the point when an accounting gains a filed date.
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
- [ ] **Fiduciary follow-up** by appointment and reporting period, including review after acceptance, correction and settlement.
- [ ] **Scheduled reports**, and printing a dashboard.
