# Roadmap

**The first release is Guardian & Conservatorship at one court.** After the [pilot](pilot-scope.md) comes Probate, followed by Civil and Family, then Criminal ([ADR 0008](adr/0008-pilot-scope.md)).

**The next milestone is the first annual review of an appointment.** The development system can already open a case, enter an appointment order and calculate an accounting deadline. It tracks the [period of a filed account](../definitions/forms/4-account.packet.yaml), but it cannot yet compare the opening balance with the last settled account. A clerk needs to see who has authority today, what is overdue and what still prevents discharge.

## Next steps

The court selection, workflow and reliability work can start together. Use fictional records for development and testing.

| Suggested lead | First deliverable | How to check it |
| --- | --- | --- |
| Court and project leads | Select the pilot court and agree on a walkthrough with a clerk, examiner and judge. Document opening rules, required forms, service methods, legacy export and recovery targets. | Each [pilot requirement](requirements/guardianship.md) has a court example, an expected result and someone who can verify it. |
| Workflow team | Record each appointee's powers and term. Use those records to track an accounting by appointment and period, then carry the examiner's review through settlement and discharge. | Two co-appointees have different powers. Changing one preserves the other's authority and both histories. A missing final account prevents discharge. |
| Platform team | Run the PostgreSQL integration suite on pull requests. Exercise a primary outage, a queue restart and two clerks editing the same revision. | CI fails if the databases are missing. Accepted commands survive recovery in order, the workspace receives their outcomes, and a stale edit produces a conflict. |

Start with [engineering backlog](engineering-backlog.md) items **4–6** for the workflow and **9, 11–15 and 21** for reliability. The first three findings are [covered by integration tests](../tests/integration/pilot_opening_test.go).

## From development to a live pilot

| Milestone | Evidence needed to move on |
| --- | --- |
| Complete the annual review | A fiduciary receives a reminder and files an account. An examiner checks the balance and recommends action. The court can settle the account or request a correction. Staff can follow up on overdue reports. The public sees the permitted docket entry without the confidential figures. |
| Rehearse the whole case | Court staff use the workspace without the development fallback. They correct one deficient filing item, book a hearing and interpreter, issue notices and letters, record orders and fees, change an appointment and close the case after final discharge. Test the person, estate and combined petitions. |
| Rehearse conversion and cutover | Run [conversion](data-conversion.md) at production scale at least three times. Reconcile cases, docket entries, open deadlines, active appointments and balances. Check document digests. Record timings, resolve discrepancies and rehearse rollback. |
| Decide whether to go live | The court reviews the reconciliation reports and results of the production checks in step 9. Train clerks, examiners and judges on their daily work. Rehearse a service interruption and name who handles failed commands, missed notices and support requests. |
| Operate the pilot | Staff use the monitoring report to follow up on overdue filings and pending reviews. Compare it with the docket, investigate missed alerts and record how each discrepancy was resolved. |
| Complete the pilot | The court runs its guardianship calendar through **at least one full annual accounting cycle for new appointments**. Confirm reconciliation, accessibility, performance and recovery again. Verify that guardianship logic stays in configuration and `internal/domain/guardianship`. Review all [exit criteria](pilot-scope.md#exit-criteria) before starting Probate. |

Start conversion mapping and recovery planning as soon as the court supplies an extract specification and recovery targets.

## Decisions to make

Record significant decisions in [ADRs](adr/README.md). Keep local rules and mandated forms in the state's [configuration pack](adr/0010-state-configuration-packs.md).

| Decision | When it matters |
| --- | --- |
| Pilot court, legacy system, official forms and acceptance of SVG renditions | Before configuring local procedures and rehearsing conversion |
| One deployment per state or several courts sharing a database | Before finalizing data isolation and access tests |
| Identity providers for staff, attorneys and the public | Before configuring sign-in and enrolling users |
| Handling later commands for a case with a failed command awaiting reconciliation | Before implementing recovery behavior in backlog item 12 |
| Retention and destruction of records, audit entries and document bytes | Before configuring storage retention, deletion and restore procedures |
| Status and retention of messages and notes, including access on restricted records | Before setting each organization's annotation policy |
| Replica search or an index maintained from the outbox | After measuring search speed and disclosure checks at the pilot court's volume |

## Where things stand

The [development site](dev-server.md) combines the database-backed API with an in-memory fallback. The step numbers below match references in the [architecture decisions](adr/README.md) and source code.

### 1. A development environment

[Local clusters](adr/0021-development-databases-without-containers.md) run [PostgreSQL 19](adr/0036-postgresql-19.md) with a primary, one streaming replica for all read roles, the separate queue and an annotation database. [Development setup](../scripts/dev-db.sh) includes migrations and a write-once document directory. The [integration suite](../tests/integration/) uses these services locally.

### 2. The write path

The API authenticates the caller, enqueues court commands and pushes outcomes over the websocket. Only the [processor](../internal/processor/processor.go) connects to the primary. It checks authority and revisions, applies the pinned rules, commits effects with the event and audit, and copies outbox messages to the queue for delivery. The API reads the replica and can wait for a commit LSN.

[Failure tests](../tests/integration/failures_test.go) cover interrupted commits, stale workers and outbox replay. [Standby promotion](operations.md#open-work-before-enabling-production-writes) remains open. Other work includes typed queries with `sqlc`, a trace exporter and lag metrics for each [read replica](adr/0037-specialized-read-replicas.md).

### 3. The case engine and the court record

The [engine](adr/0023-case-commands-through-the-engine.md) runs versioned [case types](case-type-definitions.md), CEL rules and named Go use cases. The simulator checks fictional scenarios in CI. The court record includes parties, [history](historization.md), the docket, hearings, orders, appointments and [deadlines](calendars-and-deadlines.md).

The [case tests](../tests/integration/casework_test.go) cover a change of fiduciary while an accounting is overdue. [Schema tests](../tests/integration/design_test.go) cover a filing on two dockets and a sitting involving two cases. Their command workflows and the remaining [worked checks](reference-systems.md) need integration tests.

### 4. Move the workspace onto the real API

[Filings](adr/0024-gateway-and-filing-intake-on-the-write-path.md), [review and issuance](adr/0025-filing-into-open-cases-review-issue-docket-hearing.md), [hearings, case lists and deadlines](adr/0027-court-proceedings-reads-and-annotations-on-the-write-path.md) and [live updates](adr/0026-live-updates-from-the-write-path.md) use the database path. [Petition choices and judicial assignments](adr/0035-petition-opening-and-judicial-assignment.md) now drive opening and issuance. Next, let clerks return individual items, trace replacements and find signed orders awaiting entry in a work queue.

### 5. Access, sealing, and the public projection

[Disclosure controls](adr/0028-sealing-audited-reads-and-the-public-projection.md) cover sealing, expungement, audited reads, break-glass access and the public projection. Add a screen for reviewing emergency access grants and test confidential accountings across every read path. The 50,000-case bulk sealing exercise belongs with Criminal.

### 6. Identity and the court browser

[Staff sign-in](adr/0029-oidc-sign-in-and-server-side-sessions.md), MFA checks, account commands and the [read-only attorney service](adr/0030-external-reader-service-appearances-and-enrollment.md) exist. The demo uses development sessions. The [Windows browser prototype](../CEF/README.md) identifies each issued build. **Production staff writes remain blocked** until signed builds, hardware-backed enrollment and [certificate-bound staff sessions](authentication.md#prove-which-browser-is-making-the-write) are enforced. Staff also need an account management screen.

### 7. Money, notices, and documents

The [ledger](financial.md) supports fees, waivers, receipts, allocations and reversals. [Notices, service, signed orders and PDF/A copies](adr/0032-notices-service-archival-documents-and-signed-orders.md) run through the processor. The [delivery worker](../cmd/delivery/main.go) simulates mailing in development. Connect the court's delivery provider and verify confirmations and retries.

The [Spanish catalog](../ui/i18n/es.json) covers part of the product. The [deployment script](../scripts/deploy-dev.sh) generates English pages. Finish the pilot screens, form instructions, messages and notices in Spanish. Publish and test the full workflow in both languages.

### 8. Practice areas

After the pilot, expand one practice at a time in the order below. Use the shared engine for court procedure and practice-specific records for distinct legal facts. Each practice needs versioned examples, simulator scenarios and tests against its [requirements](requirements/README.md).

The [Civil and Criminal demos](forms.md#civil-and-criminal-examples) use fictional data and stop at review. Neither demo enters a judgment or conviction. These are proposed first workflows for the later releases.

| Practice | Build first | What the court should be able to verify |
| --- | --- | --- |
| [Probate](requirements/probate.md) | Reuse appointment and accounting work to [administer an estate](use-cases/09-probate-an-estate.md) from opening through distribution and discharge. | The representative's inventory, creditor payments and distributions reconcile with the final account. |
| [Civil](requirements/civil.md) | Extend the [single-defendant example](use-cases/05-civil-lawsuit-to-default.md) to separate claims, service dates and response deadlines. Follow a judgment through enforcement and satisfaction. | One defendant's answer leaves the other's deadline intact. A default request against the second defendant is checked against that defendant's service and deadline. |
| [Family](requirements/family.md) | Link related cases with access checks. Replace temporary orders with final custody and support terms. | Authorized staff can reconstruct the terms for each child on an earlier date. Linked cases stay hidden from users without access. |
| [Criminal](requirements/criminal.md) | Extend the [one-count example](use-cases/11-criminal-complaint-and-plea.md) to charge amendments, pleas, dispositions and sentences by defendant and count. | One count is amended and another dismissed. The original charges remain visible to authorized staff and partner reports reconcile with the outcome on each count. |

Verify the project's CJIS controls before handling criminal justice information.

### 9. Production readiness

Complete these checks before enabling live court work.

- **Access and records.** Verify workstation binding, court roles, disclosure and audit with development features disabled. Test object lock and digest checks. Resolve findings from an independent [security review and penetration test](threat-model.md).
- **Continuity.** Rehearse fenced promotion of both the primary and queue clusters. Restore the court record, queue and documents to a consistent point. Restore each organization's annotations independently. Measure against the court's [recovery targets](operations.md#backup-and-recovery).
- **Usability.** Verify WCAG 2.1 AA in English and Spanish with axe-core, keyboard and assistive technology testing. Measure the [95th percentile budgets](forms-and-ux.md#performance-budgets) under representative load. Allow 200 ms for reads, 1 s for command outcomes, 500 ms to read a new write and 1.5 s for a usable case or docket screen.
