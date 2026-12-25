# NODS and the guardianship pilot

**Which reports does a fiduciary still owe? Which submissions await court action?** The [oversight reports](../reports.md#national-reporting-and-fiduciary-oversight) list open deadlines separately from submissions awaiting review or acceptance. A clerk still needs to match each filing to the correct period before treating an open deadline as a missing report. The [2024 monitoring review](guardianship-monitoring.md) describes the underlying obligations. This follow-up compares the NCSC workbooks, exchange model, statistical rules and court workflows with the project as of December 2026.

## What to incorporate first

| Priority | Proposed change | How to check it with the pilot court |
| --- | --- | --- |
| 1. Two work queues (GC-20–23, GC-45) | Give each report an appointment, type, period, effective due date and filing history. Give examiner work a separate owner, start date and review target. Track returns, reassignments and settlement. | Receive an account on time. If the local filing rule is met, take it off the missing list. When the examiner's target passes, alert staff. Reassignment preserves the original wait. A correction keeps both versions and counts as one reporting obligation. |
| 2. Appointment and bond checks (GC-09–11, GC-43) | Distinguish registration, qualification, order entry and letters. Record bond ordered, amount, type and proof filed (15.18–21). | An order alone cannot establish that proof was filed. Show the evidence required before issuing letters. Later, compare current coverage with the estate under the court's rules and route discrepancies for review. |
| 3. Decisions and retained rights (GC-08–09, GC-30–33) | Record why a petition was denied (5.33) and the scope actually granted (8.22). Preserve the person's stated preferences separately from findings. | Distinguish a denial because a less restrictive option is available, a limited grant and later restoration. Show who can make each decision on the selected date. |
| 4. Review and response (GC-23–24, GC-42) | Show the examiner prior and current reports together. Track missing evidence, repeated figures, changed needs and possible financial discrepancies. Let staff resolve or escalate concerns with reasons. | An unchanged account can be legitimate. Keep the review disposition, any complaint, investigation, finding, resulting order and follow-up distinct. A dismissed alert must never count as substantiated abuse. |
| 5. Access after substitution (GC-31) | Check current appointment authority for self-service and time-limited delegation. Keep earlier filings attributable to their authors. | End a fiduciary's term during a session. Recheck downloads and queued submissions. Remove access derived from that appointment, preserve independent authority and verify what remains due from each person. |

The [account packet](../../definitions/forms/4-account.packet.yaml) requires review **before** acceptance and passes only period dates into the case event. Preserve receipt, effective filing, acceptance, review and settlement times separately. Ask the court which event stops a delinquency notice while review is pending. Use [court calendars](../calendars-and-deadlines.md) for both kinds of deadlines. A delivery retry must never count as a second reminder.

**Two useful screens for the walkthrough.** Give the judge a hearing summary with current powers, retained rights, the next reporting dates, bond proof, latest estate valuation and links to the controlling orders and visitor report. Give the fiduciary a filing view that can carry forward the last settled balance, request confirmation of changed details and show a receipt followed by review status. Never copy an earlier attestation into a new filing.

These proposals draw on the Joint Technology Committee's [standards, procurement questions and user stories](https://www.ncsc.org/our-centers-projects/joint-technology-committee/court-technology-standards), the [system scenarios, pp. 1–7](https://nationalcenterforstatecourts.app.box.com/s/pov1klupx4cu6ml4kwv681h5s5n9frxc), and NCSC's [review](https://www.ncsc.org/resources-courts/guardianship-review-protocol-red-flags-well-being-accounting) and [response](https://www.ncsc.org/resources-courts/adopting-guardianship-response-protocol) protocols. They leave [pilot scope](../pilot-scope.md) unchanged. Cross-court alerts and agency matching need separate authority, identity checks and a way to correct false matches.

## One case, three reporting questions

Consider a fictional adult petition for full authority over both care and property. The court grants limited authority over both, then schedules an administrative review without a hearing.

| Reader | Expected result |
| --- | --- |
| Clerk | One local [combined case](../../definitions/examples/guardianship-conservatorship.v1.yaml) under supervision. The order controls powers. The case remains active under the workspace's [terminal-state convention](../adr/0042-reports-as-dashboard-or-listing.md). |
| National Open Court Data Standards (NODS) case-level extract | Preserve the combined adult petition (1.7), limited grant (8.22), decision date (1.21) and dated transition to review (4.1–2). Final closure (1.22) remains empty. Derive status at extraction (1.13) from the history. |
| Court Statistics Project (CSP) period return | Count one adult guardianship, with no second conservatorship count. In the respective periods count the new filing and judgment. At period end count the scheduled review under Set for Review, outside active pending cases. |

Use separate mappings for [SH-05](../requirements/shared.md). The [March 2026 statistical guide](https://www.ncsc.org/sites/default/files/media/document/State-Court-Guide-to-Statistical-Reporting.pdf) explains the combined-case rule under civil probate types and the administrative review exception under Set for Review. Neither an upcoming hearing nor a terminal case state is a reliable substitute for these facts.

For GC-45, add reviews completed during the period, closures by reason and estate value under supervision as of a date. Test two co-appointees and an amended inventory. Count the estate once using the applicable valuation, keep currencies separate and report missing valuations separately from zero. See the [September 2025 CMS guide, pp. 7–8](https://nationalcenterforstatecourts.app.box.com/s/zfv64at3qr1zrhipc1qvj3u4eg83t40s).

## How to use the mapping worksheet

The [probate worksheet](nods-probate.json) groups item numbers by proposed court record and gives each group a check. For example, 15.9 means tab 15, item 9. The worksheet covers the broader probate category, including fields irrelevant to some guardianships. It describes candidates for review. [Requirement coverage](../requirements/coverage.md) describes working software.

* **Reconcile editions.** Compare the probate marks in the [data elements workbook](https://nationalcenterforstatecourts.app.box.com/s/olj8c2nrjbjub7p4zlyshtq30e7ioo29) with the priority workbook in the [NIEMOpen package](https://nationalcenterforstatecourts.app.box.com/s/axqrmyl41ls0b6ll71rdpcdpwy0q4ry5) by tab and item. Both file digests are in the worksheet. The 90 essential, 57 highly recommended and 15 best-practice items agree with [NCSC's evaluation, table 2](https://nationalcenterforstatecourts.app.box.com/s/yrqisppm7qjks47rkwblm2g853uoil2d). The priority workbook also marks 2.20 (fiduciary relationship) and 5.29 (later petition reason) with an unranked x. Both matter for the pilot.
* **Resolve differences explicitly.** The elements workbook still marks 2.7, 2.7a and 2.7b for probate but labels them discontinued. Preserve legacy provenance. Item 3.7, case-specific attorney admission, has a probate rank but only a civil mark in the elements workbook. Verify applicability before including it.
* **Start with tab 15.** All 27 monitoring items have references in `model/mapping/niem-mapping.csv`. The XML schema allows repeated reviews, accounts, complaints and reminders. A single row per case would lose history. Test a second period, multiple complaint sources and a superseding report against an agreed exchange profile before claiming interoperability. Use fictional fixtures.
* **Assign a steward.** For each selected field, record the local definition, event, effective date, mapping version, allowed audience and treatment of unknown, inapplicable and withheld values. Measure missing or conflicting data against eligible records. Reconcile samples to the docket. [NCSC's leadership guide](https://www.ncsc.org/resources-courts/national-open-court-data-standards-leadership-guide) supports incremental adoption. Its [data governance guide](https://www.ncsc.org/resources-courts/data/improve-your-data) covers stewardship, release and quality checks.

## Reuse across practices

| Area | Next mapping to test |
| --- | --- |
| [Shared reports](../requirements/shared.md) (SH-15, SH-25, SH-62, SH-81, SH-83) | Separate interpreter booking from attendance, preserve the requester and reason for each continuance, and retain excluded intervals. Reconcile the hearing history against local docket samples in each practice. |
| [Probate](../requirements/probate.md) (PB-07, PB-08, PB-12) | Reuse qualification, bond proof, inventory revisions and account periods for an estate. Omit personal care obligations. |
| [Civil](../requirements/civil.md) (CV-08, CV-30) | Use tabs 12 and 17 to test partial mediation followed by judgment against only one defendant. Keep the referral outcome separate from the award. |
| [Family and juvenile](../requirements/family.md) (FM-09, JV-40) | Test reopening after a decree and, separately, tab 14 permanency milestones for siblings whose placements and closure dates differ. |
| [Criminal and traffic](../requirements/criminal.md) (CR-03, CR-14, CR-54, SH-103) | Use tabs 9–11, 13 and 16 to follow filed and resolved counts, release, diversion, sanctions and violations. Verify each reporting destination and transmission separately. |

Read committed facts from authorized replica views. Keep staff-only concerns, demographic details and identifying links out of public outputs. Review disclosure risk even in aggregate results. An official monitoring action follows the audited command path. Personal flags and notes stay in the organization's [annotation database](../adr/0018-annotation-databases.md) and never feed these reports.
