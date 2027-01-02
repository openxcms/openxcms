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

Start with [engineering backlog](engineering-backlog.md) items **4–6** for the workflow, and **9, 11–15 and 21** for reliability. The first three findings are [covered by integration tests](../tests/integration/pilot_opening_test.go).

## Next steps for criminal, civil and family

These come from the [survey of court systems](research/court-systems-survey.md), which studied the three practices on December 25, 2026. They may proceed alongside the pilot, which keeps first priority ([ADR 0039](adr/0039-practice-expansion-alongside-the-pilot.md)). Live use still follows the order in [ADR 0008](adr/0008-pilot-scope.md): Probate, then Civil and Family, then Criminal.

`CS` numbers are the survey's [proposals](research/court-systems-survey.md#candidate-requirements). The survey records the answer to each. Take the steps in order within each group.

Progress on December 25, 2026:

- **Step 1:** 37 of the 38 proposals are provisionally accepted, each with a requirement number. CS-123 is deferred. A clerk or judge in each practice still has to confirm the answers. The full comparison with San Luis Obispo's requirements and the NODS guides remains.
- **Step 3:** arrest and incident numbers are recorded by count, and corrections keep the earlier value (CR-68). Excluded time is kept as separate periods for each defendant, and a mistaken one is voided with a reason (CR-38). An appearance records when representation started and ended and what a limited one covers, so the court can tell who had a lawyer on the day of a hearing (SH-87, in part: lawyers without an account, and people representing themselves, are not recorded). Other legal issues (SH-86) remain.
- **Step 13:** a jail term must add up (CR-64), and closing a case names every open count (CR-69, in part). Enhancements remain, and so do the checks on custody, bail, warrants and hearings.

`CR-FELONY-COUNTS` version 2 holds this work. Cases opened under version 1 stay on version 1.

| Step | Practice | First deliverable | How to check it |
| --- | --- | --- | --- |
| 1 | All three | Compare the accepted [civil](requirements/civil.md), [family](requirements/family.md) and [criminal](requirements/criminal.md) requirements with San Luis Obispo's requirements and the NODS guides. Accept, change or reject CS-106 to CS-143. | Each proposal has a recorded answer. Each accepted one has a requirement number and, for Civil, Criminal and Traffic, a [coverage](requirements/coverage.md) row. |
| 2 | Civil and Criminal | Finish the two rows already marked "Next" in [expansion areas](#expansion-areas): open the new case types from forms, and show their records in the workspace. | A clerk opens a three-defendant complaint and a five-count information, then reads both back with the right access. |
| 3 | All three | Add the facts that are hard to recover later: arrest and incident numbers, excluded time with its reason, when each lawyer's representation starts and ends, and other legal issues in the case (CS-108, CS-109, CS-141, CS-142). | A fictional case reports each of these NODS items. A correction keeps the earlier value. |
| 4 | Shared engine | One list of what a partner has not confirmed: sent, accepted, rejected, or no answer. Use it for every exchange (CS-64, CS-107). | A simulated agency rejects one message and ignores another. Both stay on the list until staff resolve them, and a retry does not send twice. |
| **Civil** | | | |
| 5 | Civil | Service and default: keep the evidence of service, list cases with no service or no activity, and check a default request for proof, military status and required documents (CV-02, CV-04, CS-124 to CS-126). | A default request without a military status check is stopped and names what is missing. A complete one goes to the judge. |
| 6 | Civil | Stays and grouped cases: a bankruptcy stay for one debtor, and consolidation that can be undone (CV-39, SH-64, SH-65, CS-127, CS-128). | A judgment against the stayed debtor is blocked. The other debtor's judgment goes ahead. |
| 7 | Civil | Judgments after entry: interest that changes by date, renewal, and garnishment with the employer or bank as a party (CV-31, CV-33, CV-36, CS-129). | The balance on any date matches a hand calculation across a rate change. A released garnishment stops collecting. |
| 8 | Civil | Small claims and landlord–tenant case types, with rent held by the court, a possession judgment and sealing on a set date (CV-10, CV-20 to CV-24, CS-130, CS-131). | The record closes to the public on the right day with no action by a clerk, on every read path. |
| **Family** | | | |
| 9 | Family | Protection orders: petition, same-day review, temporary order, hearing, service and expiry (FM-40 to FM-47, CS-138 to CS-140). Follow Washington's published safety rules. | The survivor's address appears on no read path the other party can use. A dismissed order reaches the simulated police register at once. |
| 10 | Family | Divorce, custody and support: terms for each child, temporary orders that end at the decree, and a support end date with exceptions (FM-01 to FM-09, FM-20 to FM-24, CS-136). | Staff can show the terms for one child on any earlier date. Support for the oldest child ends without changing the order for the others. |
| 11 | Family | Dependency and delinquency: separate findings for each child, court deadlines, and tribal inquiry and notice as fields (JV-01 to JV-08, CS-134, CS-135, CS-137). | One petition for three siblings makes three results. A report counts notices sent to tribes and answers received. |
| **Criminal** | | | |
| 12 | Criminal | Release, bail and warrants, with a daily custody list and a list of warrants on closed cases (CR-20 to CR-34, CS-111, CS-112). | Closing a case with an active warrant puts it on the list until the agency confirms the recall. A release order with no answer from the jail raises an alert. |
| 13 | Criminal | Sentencing and the courtroom: enhancements on each count, a check that the sentence adds up, and a list of what a result leaves open (CR-50, CR-51, CR-57, CS-106, CS-110, CS-113). | A clerk who sentences one of two counts sees that the other has no disposition. A sentence whose parts do not add up cannot be entered. |
| 14 | Criminal | Report every disposition to the state repository and the motor vehicle agency, using the list from step 4 (CR-59, TR-09, CS-107). | A test compares every disposed count with a confirmation and finds the one removed on purpose. |
| 15 | Criminal | Restitution with interest, then automatic record clearing (CR-61 to CR-63, CR-80, CS-117, CS-118). | Payments to three victims match the ledger to the cent. A record with a missing disposition is listed for review and is not cleared. |

Three things need a person before the work that depends on them:

- **Ask NCSC for its 2015 civil triage requirements.** The survey could not open them. Sorting civil cases into tracks (CS-123) waits for them.
- **Choose a clerk or judge in each practice** to answer step 1. The sources describe other courts, some of them more than ten years ago.
- **Complete the CJIS review** before Criminal handles real criminal justice information. Fictional data can be used until then.

## Next steps for attorney offices

The [attorney office service](attorney-offices.md) is built and tested ([requirements](requirements/attorney-offices.md)). In order of value to an office:

1. File documents and charges with the court from a matter. The external service needs a command endpoint first.
2. Send notices of deadlines, assignments, and hearings by email or text message.
3. Give clients, victims, and opposing counsel a portal, starting with discovery.
4. Search the text inside files, stamp page numbers, and redact.
5. Receive referrals and custody status from police and jails.
6. Accept files over 50 MiB, such as body camera video, in parts.

## Next steps for supervision agencies

The [supervision agency service](supervision-agencies.md) is built and tested ([requirements](requirements/supervision.md)). In order of value to an agency:

1. Have an officer and a supervisor try the sample agency, and correct the list.
2. Review CJIS and health privacy (42 CFR part 2) before any real data.
3. Send appointment reminders by text or email.
4. Receive a new case when the court enters a sentence, and file a violation report with the court.
5. Receive results from laboratories and alerts from monitoring devices.
6. Exchange cases with the interstate compact's system.

## Next steps for the judges' bench

The [judges' bench](judges-bench.md) is built and tested ([requirements](requirements/judges.md)). In order of value to a judge:

1. Watch two or three judges use it for a morning's calendar, and correct the list.
2. Find hearings that were held and have no order, and offer them as work.
3. Highlight inside PDFs, and search the text of documents. Both need the same text reader.
4. Put phrases, and Spanish, on the order page.
5. Make a judge's blocks of time stop a hearing from being set, through the court's scheduling.
6. Decide whether a copy may be kept for work without a connection.

## Next steps for the screens

A [review of other courts' screens](research/ui-examples.md) gave a [ranked list](requirements/ui.md). All of it is built. Next:

1. Ask the pilot court which roles may search by address (UI-48). The example gives it to clerks.
2. Watch a session in court, and decide whether staff need to enter several outcomes or warrants together (UI-29).
3. Record custody and support orders, inventories, and creditors' claims, and show them on the case.
4. Finish the workspace's Spanish catalog.
5. Have a clerk and a judge review the ranking.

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
| Keep searching the replica, or build an index from the outbox | Settled for the pilot: trigram indexes on the replica ([ADR 0066](adr/0066-faster-reads-and-tests.md)). Measure again at the pilot court's volume |

## Where things stand

The [development site](dev-server.md) combines the database-backed API with an in-memory fallback. The step numbers below match references in the [architecture decisions](adr/README.md) and source code.

### 1. A development environment

[Local clusters](adr/0021-development-databases-without-containers.md) run [PostgreSQL 19](adr/0036-postgresql-19.md) with a primary, one streaming replica for the staff, reader and reporting roles, the separate queue, an annotation database, a [public replica](public-replica.md) that holds only the public projection, and the `config` database behind the [configuration area](configuration-area.md). [Development setup](../scripts/dev-db.sh) includes migrations and a write-once document directory. The [integration suite](../tests/integration/) uses these services locally and on pull requests. A [browser test](../tests/integration/browser_test.go) submits a petition with the fallback disabled.

### 2. The write path

The API authenticates the caller, enqueues court commands and pushes outcomes over the websocket. Only the [processor](../internal/processor/processor.go) connects to the primary. It checks authority and revisions, applies the pinned rules, commits effects with the event and audit, and copies outbox messages to the queue for delivery. The API reads the replica and can wait for a commit LSN.

[Failure tests](../tests/integration/failures_test.go) cover interrupted commits, stale workers and outbox replay. The [recovery drill](../scripts/test-recovery.sh) checks promotion and restore on isolated clusters. [Production fencing and public subscription failover](operations.md#open-work-before-enabling-production-writes) remain open. Other work includes typed queries with `sqlc`, a trace exporter and lag metrics for each [read replica](adr/0037-specialized-read-replicas.md).

### 3. The case engine and the court record

The [engine](adr/0023-case-commands-through-the-engine.md) runs versioned [case types](case-type-definitions.md), CEL rules and named Go use cases. The simulator checks fictional scenarios in CI. The court record includes parties, [history](historization.md), the docket, hearings, orders, appointments and [deadlines](calendars-and-deadlines.md).

The [case tests](../tests/integration/casework_test.go) cover a change of fiduciary while an accounting is overdue. [Schema tests](../tests/integration/design_test.go) cover a filing on two dockets and a sitting involving two cases. Their command workflows and the remaining [worked checks](reference-systems.md) need integration tests.

### 4. Move the workspace onto the real API

[Filings](adr/0024-gateway-and-filing-intake-on-the-write-path.md), [review and issuance](adr/0025-filing-into-open-cases-review-issue-docket-hearing.md), [hearings, case lists and deadlines](adr/0027-court-proceedings-reads-and-annotations-on-the-write-path.md) and [live updates](adr/0026-live-updates-from-the-write-path.md) use the database path. [Petition choices and judicial assignments](adr/0035-petition-opening-and-judicial-assignment.md) now drive opening and issuance. Next, let clerks return individual items, trace replacements and find signed orders awaiting entry in a work queue.

### 5. Access, sealing, and the public projection

[Disclosure controls](adr/0028-sealing-audited-reads-and-the-public-projection.md) cover sealing, expungement, audited reads, break-glass access and the public projection. Add a screen for reviewing emergency access grants and test confidential accountings across every read path. The 50,000-case bulk sealing exercise belongs with Criminal.

The portal now reads a [public replica](public-replica.md) that receives only the four `public_*` tables and their columns by logical replication ([ADR 0040](adr/0040-public-replica-by-logical-replication.md)), so the court record is not on the server the public uses. [The public replica's integration test](../tests/integration/public_replica_test.go) covers opening, sealing and unsealing through it. Its open work is lag metrics, a WAL limit on its slot, failover slots and TLS on the subscription.

### 6. Identity and the court browser

[Staff sign-in](adr/0029-oidc-sign-in-and-server-side-sessions.md), MFA checks, account commands and the [read-only attorney service](adr/0030-external-reader-service-appearances-and-enrollment.md) exist. The demo uses development sessions. The [Windows browser prototype](../CEF/README.md) identifies each issued build. **Production staff writes remain blocked** until signed builds, hardware-backed enrollment and [certificate-bound staff sessions](authentication.md#prove-which-browser-is-making-the-write) are enforced. Staff also need an account management screen.

### 7. Money, notices, and documents

The [ledger](financial.md) supports fees, waivers, receipts, allocations and reversals. [Notices, service, signed orders and PDF/A copies](adr/0032-notices-service-archival-documents-and-signed-orders.md) run through the processor. The [delivery worker](../cmd/delivery/main.go) simulates mailing in development. Connect the court's delivery provider and verify confirmations and retries.

The [Spanish catalog](../ui/i18n/es.json) covers part of the product. The [deployment script](../scripts/deploy-dev.sh) generates English pages. Finish the pilot screens, form instructions, messages and notices in Spanish. Publish and test the full workflow in both languages.

### 8. Practice areas

After the pilot, expand one practice at a time in the order below. Use the shared engine for court procedure and practice-specific records for distinct legal facts. Each practice needs versioned examples, simulator scenarios and tests against its [requirements](requirements/README.md). [ADR 0039](adr/0039-practice-expansion-alongside-the-pilot.md) lets Civil and Criminal deepen alongside the pilot, in the shared engine and in their own packages, while the pilot keeps first priority.

The [Civil and Criminal demos](forms.md#civil-and-criminal-examples) use fictional data and stop at review. Three further fictional case types go on, beyond review: `CV-MULTI` carries several defendants through service, answer, default, judgment, payment, discharge and writs, `CR-FELONY-COUNTS` carries counts through amendment, plea, disposition and sentence, and `TR-CITATION` takes an infraction through payment, a late notice or a hearing. [Requirement coverage](requirements/coverage.md) is honest about the rest: **civil has 2 of 42 requirements built and 8 partly built, and criminal and traffic have 4 of 84 built and 14 partly built.** Neither practice is complete.

| Practice | Built so far | What the court should be able to verify next |
| --- | --- | --- |
| [Probate](requirements/probate.md) | Not started. Reuse appointment and accounting work to [administer an estate](use-cases/09-probate-an-estate.md). | The representative's inventory, creditor payments and distributions reconcile with the final account. |
| [Civil](requirements/civil.md) | A deadline for each defendant, default checked against that defendant, judgments with several debtors, payments, discharge of one debtor and writs, through the processor into [civil tables](database-model.md). | Claims and counterclaims, interest that changes by date, small claims and landlord–tenant case types, and a judgment's renewal. |
| [Family](requirements/family.md) | Not started. Link related cases with access checks. Replace temporary orders with final custody and support terms. | Authorized staff can reconstruct the terms for each child on an earlier date. Linked cases stay hidden from users without access. |
| [Criminal](requirements/criminal.md) | Counts by defendant, the charge as filed with every amendment, pleas, dispositions, sentences and credit for time served. | Speedy trial, release and bail, warrants, probation and partner reports (the repository, the motor vehicle agency). |

Verify the project's CJIS controls before handling criminal justice information.

## Expansion areas

A review on December 13, 2026 asked whether Civil and Criminal were complete enough and where else the project could grow. A full review on December 14 added the rows marked **New**: each starts from a design with no code yet, a tested library that no command uses, or a go-live milestone with no tool behind it. The first two rows are done. The others are in order of value and cost. Each names its first deliverable and what shows it works.

| Area | First deliverable | How to check it | Status |
| --- | --- | --- | --- |
| Engine support for several parties | A deadline that binds one participant, and an event that satisfies just that deadline. | One defendant's answer leaves the other's deadline open, through the simulator and the processor. | Done |
| Civil and Criminal depth, first slice | Records, use cases, tables, `CV-MULTI` and `CR-FELONY-COUNTS`, with [coverage](requirements/coverage.md) kept by a test. | Simulator scenarios, unit tests and [one integration test](../tests/integration/civil_criminal_records_test.go) through the write path. | Done |
| Open the new case types from forms | Let a packet repeat a party and a count, so a clerk can open `CV-MULTI` and `CR-FELONY-COUNTS` through filing acceptance. | A complaint against three defendants and an information with five counts open through the real path, and the forms are readable on paper. | Next. Needs the forms team. |
| Workspace and API reads for the new records | Judgment balance, each defendant's response status, counts with their history, with [role rights](roles.md) and public-docket rules (no sentence figures on the public docket). | A clerk sees a count's original and amended charge. A user without the right sees neither. Every read path hides restricted records. | Next |
| Changes after filing | Commands that change, correct or retroactively change a party's name, address and contacts through [`history.Change` and `history.Correct`](historization.md). Both are tested, but no command calls them, so nothing can change a historized attribute after opening. | A ward moves and the next notice goes to the new address, while a notice issued earlier still shows the old one. A corrected misspelling changes what was recorded without changing when the name was valid. | New |
| Court closures | A command that publishes a new [calendar](calendars-and-deadlines.md) version, such as an emergency closure, and moves open deadlines with [`calendar.Recalculate`](../internal/calendar/compute.go), which nothing calls yet. Each moved deadline gets a case event and a notice. | A closure on a due date moves the deadline to the next court day. Satisfied deadlines stay as they are, and each case shows why its deadline moved. | New |
| Fiduciary self-service | Guardians and conservators, often not lawyers, sign in through the [reader service](adr/0030-external-reader-service-appearances-and-enrollment.md), see their reporting deadlines and file the [accounting packet](../definitions/forms/4-account.packet.yaml). This serves the annual review milestone above. | A fiduciary gets a reminder, files an account and sees the examiner's status, and sees nothing of another fiduciary's cases. | New |
| Conversion toolkit | A `cmd/convert` that reads a fictional legacy extract, submits conversion commands through the write path (history already records `conversion` as a source) and writes the reconciliation report that [data conversion](data-conversion.md) describes. The cutover milestones above need it. | Converting the same extract twice gives identical digests. Running it again changes nothing, because request IDs repeat. The report's counts match the extract. | New |
| Load and budget harness | A generator of fictional cases and commands at pilot volume that measures the 95th percentile of reads, command outcomes and reading one's own writes against the [budgets](forms-and-ux.md#performance-budgets). | It reports each budget at 50,000 cases, and a deliberate slowdown makes it fail. Backlog items 16, 17 and 27 have numbers to compare against. | New |
| Traffic and infractions | A `TR-CITATION` case type on the criminal count records: bulk citations, pay without appearing, late penalties from the ledger, motor vehicle reports ([TR requirements](requirements/criminal.md#traffic-requirements)). | A payable citation is paid online and closes. An unpaid one gets its penalty on the scheduled date. | Started. `TR-CITATION` pays without appearing, sends a late notice and starts a final demand period, or goes to a hearing. Bulk citations, penalties from the ledger and motor vehicle reports remain. |
| Small claims and landlord–tenant | Case types on `CV-MULTI` with a hearing set at filing, rent paid into court, a writ of possession and sealing when the tenant prevails (CV-10, CV-20 to CV-24). | The hearing is set within the state's days. Rent held by the court is released only by order. | Planned |
| Release, bail and warrants | A bond on the ledger, forfeiture on failure to appear, a warrant and its recall (CR-20 to CR-34), with time on warrant excluded from speedy trial (CR-11). | A forfeited bond becomes a judgment. A recalled warrant reaches the agency at once. | Planned |
| Person index | Links between `Party` records across cases, never merging them, as [person index](person-index.md) designs, which has no code yet. Begin with fiduciaries: one professional fiduciary's appointments across every case. | A clerk sees all of one fiduciary's active appointments. Removing a link restores both records. A link never reveals a sealed case. | New |
| Probation and restitution | Supervision from a sentence, violations, and restitution prorated among victims (CR-61 to CR-63, CR-70 to CR-76). | Payments split among victims reconcile with the ledger. A revoked probation executes the stayed term. | Planned. The agency's own working files are [built](supervision-agencies.md); the court's record is not |
| Litigant access | Guided interviews and a status page for people with no lawyer, using the public portal and Spanish catalog (SH-requirements on self-represented litigants). | A self-represented plaintiff completes a complaint and sees the next date without an account. | Planned |
| Court performance | Case age, clearance rate and time standards from the reporting replica, not the primary ([ADR 0037](adr/0037-specialized-read-replicas.md)). | A court manager's report matches a hand count on the pilot's converted data. | Started. The workspace's [Reports](reports.md) view has eighteen reports, each a dashboard or a listing ([ADR 0042](adr/0042-reports-as-dashboard-or-listing.md)), including clearance rate, time to disposition, pending age and hearing date certainty. Time standards, filters and the check against converted data remain. |
| State configuration pack starter | A template repository with CI for a state's pack ([ADR 0010](adr/0010-state-configuration-packs.md)): schema and simulator checks, the overlap check in `defsim -check`, form validation, a definition diff for reviewers and a publish dry run. | A fictional state's pack builds, tests and publishes to the development system from its own repository. | New |
| Operations as code | Dashboards and alert rules for the metrics in [operations](operations.md): oldest command per partition, dead commands, replica lag, undelivered messages and free disk (backlog item 30). | Stopping the processor raises the oldest-command alert within its threshold, and restarting it clears the alert. | New |
| Remote hearings, recording and transcripts | New requirements first: no requirement covers them today. Then a hearing's link, its recording as a document and the court reporter's transcript order. | A hearing set with a link and a recording filed against it, with access limited to the parties. | To define |
| Partner exchanges | OASIS ECF for e-filing, the criminal history repository, the motor vehicle agency and the jail, over the outbox ([partner requirements](requirements/shared.md#exchanges-with-partners)). | A disposition reaches the repository once, even after a retry. | Planned, with Criminal |
| Jury, treatment courts, juvenile and mental health | Use the shared engine only after the practices above. | Not yet. | Later |

### 9. Production readiness

Complete these checks before enabling live court work.

#### Write-path recovery

1. **Reconcile exhausted commands automatically.** Have the processor recover committed or rejected outcomes from primary receipts and restore the queue status with a consistency token for committed writes. Preserve commands with missing receipts for investigation and check case ordering before any replay. Flag mismatched receipts for investigation.
2. **Separate infrastructure failures from command-specific failures.** Back off during database or object-storage outages without exhausting the retry budget for every affected command. Keep bounded retries for failures specific to a command.
3. **Rehearse coordinated failover and disaster recovery.** Exercise both clusters with in-flight commands, synchronous standby loss and old-writer fencing. After promotion or restore, verify that acknowledged writes survived and reconcile queue outcomes, receipts and outbox deliveries. See the [production write-path checks](operations.md#open-work-before-enabling-production-writes).
4. **Run outbox handoff independently of command completion.** Give the processor a separate relay loop so a delivery backlog cannot delay queue outcomes. Verify restart and duplicate handling.
5. **Fix the mail delivery role's queue permissions.** Let the worker submit and retry its own `service.record` commands while preserving the existing restrictions on access to other commands.
6. **Test with deployment database roles and interrupted connections.** Exercise enqueue, commit recovery, processor takeover and outbox replay using the service roles and real connection failures.

#### Other readiness checks

- **Access and records.** Verify workstation binding, court roles, disclosure and audit with development features disabled. Test object lock and digest checks. Resolve findings from an independent [security review and penetration test](threat-model.md).
- **Continuity.** Rehearse fenced promotion of both the primary and queue clusters. Restore the court record, queue and documents to a consistent point. Restore each organization's annotations independently. Measure against the court's [recovery targets](operations.md#backup-and-recovery).
- **Usability.** Verify WCAG 2.1 AA in English and Spanish with axe-core, keyboard and assistive technology testing. Measure the [95th percentile budgets](forms-and-ux.md#performance-budgets) under representative load. Allow 200 ms for reads, 1 s for command outcomes, 500 ms to read a new write and 1.5 s for a usable case or docket screen.
