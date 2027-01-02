# Architecture decision records

Each record states one decision, why it was made, and what it costs. Agents and contributors follow accepted records. To change one, write a new record that supersedes it and update the old record's status. Do not edit an accepted decision in place.

| ADR | Decision | Status |
| --- | --- | --- |
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions | Accepted |
| [0002](0002-command-processor-owns-the-primary.md) | Only the command processor connects to the primary | Accepted |
| [0003](0003-postgresql-command-queue.md) | Use a PostgreSQL-backed command queue in a separate database | Accepted, amended by 0018 |
| [0004](0004-state-tables-plus-case-event.md) | Keep state tables plus an append-only `case_event`, not event sourcing | Accepted |
| [0005](0005-outbox-delivered-through-queue-database.md) | Use a transactional outbox, delivered through the queue database | Accepted |
| [0006](0006-svg-court-forms.md) | Define court-generated forms in SVG; accept filed documents as received | Accepted |
| [0007](0007-cel-for-definition-rules.md) | Use CEL for guards and rule conditions in case type definitions | Accepted |
| [0008](0008-pilot-scope.md) | Pilot with Guardian & Conservatorship at one court | Accepted |
| [0009](0009-agpl-3-license.md) | License the engine under AGPL-3.0 | Accepted |
| [0010](0010-state-configuration-packs.md) | Keep each state's configuration in a separate repository | Accepted, amended by 0034 |
| [0011](0011-bitemporal-historization.md) | Historize changeable attributes with valid time and recorded time | Accepted |
| [0012](0012-declarative-ui-spec.md) | Generate the UI from a declarative UI spec | Accepted |
| [0013](0013-annotations-overlay-the-record.md) | Annotations overlay the record; they never change it | Accepted |
| [0014](0014-workspace-roles-in-configuration.md) | Workspace roles are configuration, enforced by the API | Accepted, amended by 0015; extended by 0057 |
| [0015](0015-field-and-record-rights-in-roles.md) | Roles give field and record rights, and groups hold roles | Accepted |
| [0016](0016-public-pages-and-public-projection.md) | Public pages have their own generators and read only the public projection | Accepted |
| [0017](0017-personalized-windows-court-browser.md) | Issue a personalized Windows court browser with CEF | Accepted |
| [0018](0018-annotation-databases.md) | Notes, flags, annotations, and bookmarks live in annotation databases, written directly | Accepted, amended by 0059 |
| [0019](0019-record-change-subscriptions.md) | Displays subscribe to the records they show, and flash when one changes | Accepted |
| [0020](0020-filing-attachments-and-form-documents.md) | Attachments upload before the filing; completed forms are stored as .form documents | Accepted |
| [0021](0021-development-databases-without-containers.md) | Development databases run as local PostgreSQL clusters; one migration tool runs every set | Accepted |
| [0022](0022-api-routes-commands-and-derives-new-record-ids.md) | The API routes each command type to its partition and derives new records' IDs from the request ID | Accepted |
| [0023](0023-case-commands-through-the-engine.md) | Case commands run through the engine in the command processor | Accepted |
| [0024](0024-gateway-and-filing-intake-on-the-write-path.md) | The real API fronts the development server while the workspace moves onto the write path; filing intake and acceptance run there | Accepted |
| [0025](0025-filing-into-open-cases-review-issue-docket-hearing.md) | Issuing, review, filing into an open case, docketing, and hearings on the write path | Accepted |
| [0026](0026-live-updates-from-the-write-path.md) | Live updates from the write path reach sockets through the queue database | Accepted |
| [0027](0027-court-proceedings-reads-and-annotations-on-the-write-path.md) | Hearings, deadlines, reads, and annotations on the write path, and the deferred UI items | Accepted |
| [0028](0028-sealing-audited-reads-and-the-public-projection.md) | Sealing, audited reads, break-glass access, and the public projection | Accepted |
| [0029](0029-oidc-sign-in-and-server-side-sessions.md) | OIDC sign-in with server-side sessions | Accepted |
| [0030](0030-external-reader-service-appearances-and-enrollment.md) | The external reader service, appearances of counsel, and account enrollment | Accepted |
| [0031](0031-court-ledger-fees-waivers-and-payments.md) | The court ledger: fees, waivers, and payments on the write path | Accepted, amended by 0043 |
| [0032](0032-notices-service-archival-documents-and-signed-orders.md) | Notices and service through the outbox, archival PDF/A from SVG, and signed orders | Accepted |
| [0033](0033-demo-form-finder.md) | Match demo form requests through OpenRouter | Accepted |
| [0034](0034-demo-renditions-of-official-court-forms.md) | Define demo renditions of the researched official court forms | Accepted |
| [0035](0035-petition-opening-and-judicial-assignment.md) | Select the opening from the petition and name the assigned judicial officer on issued documents | Accepted |
| [0036](0036-postgresql-19.md) | Run PostgreSQL 19, from the PostgreSQL apt repository | Accepted |
| [0037](0037-specialized-read-replicas.md) | Give each read replica one job | Accepted |
| [0038](0038-filing-acceptance-and-case-ordering.md) | Verify filing evidence and order follow-up work by case | Accepted |
| [0039](0039-practice-expansion-alongside-the-pilot.md) | Practice areas deepen alongside the pilot | Accepted |
| [0040](0040-public-replica-by-logical-replication.md) | Serve the portal from a public replica that holds only the projection | Accepted |
| [0041](0041-configuration-area-and-database.md) | Keep the deployment's configuration in a configuration database, viewed and changed at /config/ | Accepted, amended by 0052 |
| [0042](0042-reports-as-dashboard-or-listing.md) | Compute each report once, and show it as a dashboard or a listing | Accepted |
| [0043](0043-payment-and-waiver-authority.md) | Check payment input before queuing and record the scope of a signed waiver | Accepted |
| [0044](0044-nods-reporting.md) | Map court records to NODS and CSP with versioned reporting rules | Accepted |
| [0045](0045-clickhouse-reporting.md) | Use a ClickHouse projection for case flow and clearance | Accepted |
| [0046](0046-data-binder.md) | Save report layouts and sharing rules in the configuration database | Accepted, amended by 0048, 0052 and 0058 |
| [0047](0047-clickhouse-hearings.md) | Include hearing settings in the ClickHouse case projection | Accepted |
| [0048](0048-listing-sql.md) | Run listing SQL over disclosed report rows | Accepted, amended by 0055 |
| [0049](0049-integration-extracts.md) | Define integration extracts with listing SQL | Accepted, amended by 0053 and 0055 |
| [0050](0050-data-link-schedules.md) | Schedule staff links in the Data binder | Accepted, amended by 0052 |
| [0052](0052-system-admin.md) | Open the configuration area and the data binder to the System Admin only | Accepted |
| [0053](0053-integration-pages.md) | Give each integration direction a page with its definition, partner, schedule and runs | Accepted |
| [0054](0054-successor-versions.md) | Let an open-ended case type version run until its successor starts | Accepted |
| [0055](0055-queries-over-the-database.md) | Write report and integration queries over the database tables | Accepted, extended by 0056 |
| [0056](0056-query-drafts.md) | Keep unsaved queries as private drafts | Accepted |
| [0057](0057-user-admin.md) | Maintain users, groups, and the court's own roles in the workspace | Accepted |
| [0058](0058-modify-original-reports.md) | Modify changes the original report | Accepted |
| [0059](0059-attorney-offices.md) | Attorney offices share one service and one annotation database, or ask for their own | Accepted |
| [0060](0060-supervision-offices.md) | Supervision agencies are a type of office, in the same service | Accepted |
| [0061](0061-accessible-forms.md) | Give every court form a simple layout, and tag its documents | Accepted |
| [0062](0062-workspace-at-any-width-and-session-warning.md) | Show one pane at a time in narrow windows, and warn before a session ends | Accepted |
| [0063](0063-practice-facts-and-personal-work-tools.md) | Each practice gives its facts to the case page, and personal work tools stay out of the record | Accepted |
| [0064](0064-standing-orders-concerns-and-stamps.md) | Keep warrants, bonds, protection orders, and letters in one record, and a reviewer's cleared concerns out of it | Accepted |
| [0065](0065-judges-bench.md) | Judges have an annotation database of their own | Accepted |
| [0066](0066-faster-reads-and-tests.md) | Decide access in sets, search the record directly, and open packets one at a time | Accepted |

## Template

```markdown
# NNNN. Title

- Status: Proposed | Accepted | Superseded by NNNN
- Date: YYYY-MM-DD

## Context
What forces the decision.

## Decision
What we will do.

## Consequences
What becomes easier, what becomes harder, and what we must now do.
```
