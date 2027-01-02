# North Dakota: case system requirements

North Dakota Supreme Court, UCIS Replacement RFP 180-08-01, Attachment 4: Requirements. 2008.

**What it contributed.** About 800 numbered requirements across intake, case management, participants, scheduling, documents, e-filing, reporting, disposition, judicial activity, accounting, research, interfaces, sealing, and expungement. Cited by number, such as ND-47.

- **Cited as:** ND
- **How much was read:** Read
- **Read it:** [Attachment 4: Requirements](https://www.ndcourts.gov/Media/Default/court-administration/finance/case-management-system/UCIS_Replacement_RFP_180-08-01_Attachment_4.pdf) · [NCSC functional standards for North Dakota, Appendix C](https://www.ndcourts.gov/Media/Default/court-administration/finance/case-management-system/NCSC_Report_final_12-06_Appendix_c.pdf)

## Requirements from this source (174)

### Shared requirements (66)

From [Shared requirements](../shared.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| SH-01 | Open a case from one initiating filing, entering everything needed to start it in one step, for any case type. | ND-4, ND-5 |
| SH-02 | Open several cases, or several counts, from one complaint or referral when it is filed. | ND-2 |
| SH-03 | Accept initiating filings by paper, e-filing, and batch electronic transfer from partner agencies (police citations, prosecutor charging documents, agency petitions), with quality-control review before acceptance. | ND-26 |
| SH-04 | Give each case a unique number that does not change when the court location, division, or county is reorganized. Keep earlier and imported numbers as searchable aliases. | ND-46 |
| SH-05 | Classify each case by the NCSC Court Statistics Project and NODS case types, in addition to the state's own case types. | ND-1 |
| SH-06 | When an initiating filing arrives, search for existing people by name and date of birth and prefill the new case from a match. | ND-11, ND-12, ND-22 |
| SH-07 | Schedule a hearing and send notices before the case exists, and attach them to the case when it is filed (for example, an in-custody first appearance before the complaint is filed). | ND-23 |
| SH-08 | Receive and keep documents that belong to no case yet, such as search warrants, lodged wills, and requests for notice. | ND-262 |
| SH-09 | Prevent duplicate cases and duplicate citations, and let a clerk create a shell case that is completed later. | ND-74 |
| SH-10 | Find a person by identifier, name, alias, date of birth, business name or "doing business as", driver's license number, or party type. | ND-123 |
| SH-11 | Let one person hold several roles in a case at once (a self-represented party), and change roles over time. | ND-142, ND-143 |
| SH-12 | Keep several addresses and contacts per person, each with a use and an effective interval, and keep their history. | ND-140 |
| SH-14 | Mark a participant as a security risk, and show that warning wherever the person appears. | ND-146 |
| SH-15 | Record a participant's need for an interpreter and the language. Prompt for it when a hearing is set, and book the interpreter for a case, a hearing, or a person. | ND-147–ND-155 |
| SH-17 | Track whether a participant is in custody, and where. | ND-161 |
| SH-20 | Define recurring calendar blocks by case type or event (for example, arraignments every weekday morning), with or without an assigned judge and courtroom. | ND-165, ND-171 |
| SH-21 | Keep court working hours and non-working days per court and per person, and use them in deadline and scheduling calculations. | ND-177 |
| SH-22 | Allow scheduling rules that vary by court, location, and case type. | ND-196–ND-199 |
| SH-24 | Schedule events automatically from a preceding event (for example, a plea change sets a sentencing hearing), and send notices and reminders. | ND-209 |
| SH-25 | Record continuances with who asked, why, and the result, and report them. | ND-389 |
| SH-30 | Generate notices, orders, and forms from templates merged with case data. Let the clerk choose recipients per document, with defaults set by document and event type. | ND-255, ND-256, ND-301 |
| SH-31 | Generate and route documents automatically when an event happens (for example, a judgment produces a commitment order to the jail). | ND-258 |
| SH-32 | List the documents a case type requires and permits, and show which have been received and how. | ND-267 |
| SH-33 | Let a filing set a due date and an action that happens automatically when the date passes, and let a filing type trigger other activities. | ND-305, ND-306 |
| SH-34 | Record exhibits and evidence: who offered and owns each, where it is held, and its return or destruction under court rules. | ND-719 |
| SH-35 | Let parties submit proposed orders to a judge, and let the judge return a modified version, with or without docketing it. | ND-364, ND-365 |
| SH-36 | Endorse and sign orders electronically, including the court seal. | ND-281 |
| SH-37 | Record two times for e-filed documents: when received and when accepted. | ND-261 |
| SH-38 | Represent a document as parts, such as a complaint whose parts are its counts. | ND-269 |
| SH-39 | Remind judges and staff when ordered reports (evaluations, investigations, transcripts) are due. | ND-508 |
| SH-40 | Record the request for a warrant (bench warrant, arrest warrant, body attachment, or juvenile pick-up order): its type, who requested it, and why. | ND-490 |
| SH-41 | Issue the warrant and send it electronically to law enforcement and the state warrant registry. | ND-491 |
| SH-42 | Recall, quash, or cancel a warrant at once and notify the agency, including automatically when the amount owed is paid. | ND-77, ND-430, ND-493 |
| SH-43 | Search active and past warrants by person across the county and state, and report their age. | ND-415, ND-429, ND-492 |
| SH-50 | Keep fee, fine, and surcharge schedules with effective dates. Calculate amounts from statute and local ordinance, and allow an authorized override with a reason. | ND-52, ND-60, ND-616 |
| SH-51 | Accept cash, check, card, money order, electronic payment, agency transfer, and applied bail. Card data never enters the system. | ND-534 |
| SH-52 | Apply payments in an order set by local rules (restitution before fines, for example), split across cases, and move money between cases with an audit trail. | ND-65, ND-567 |
| SH-53 | Set up payment plans, track missed payments, and act on them (notice, show-cause hearing, or warrant). | ND-583 |
| SH-55 | Record bonds posted in civil and criminal cases (cost bonds, appeal bonds, bail): who posted, liens on them, forfeiture, transfer, and return. | ND-596–ND-601 |
| SH-56 | Hold money in trust for a case (minor's settlements, deposits, disputed rent), with interest where required, and release it by order. | ND-594, ND-595 |
| SH-57 | Hold unidentified payments in a suspense account until they are matched to a case. | ND-556 |
| SH-58 | Balance each cash drawer daily, deposit to the bank, and remit amounts owed to state and local agencies. | ND-391, ND-407, ND-636 |
| SH-59 | Report unclaimed funds and transfer them to the state when the holding period ends. | ND-652 |
| SH-60 | Refer delinquent accounts to collections and tax intercept, and record each collection method used. | ND-565, ND-626 |
| SH-61 | Show one person's obligations and payments across all their cases and counties. | ND-539 |
| SH-62 | Set time standards by case type and report case age against them, excluding time when a warrant was outstanding or the case was stayed. | ND-107, ND-659 |
| SH-63 | Transfer a case to another division, court, or case type, and keep its history. | ND-20 |
| SH-64 | Link and consolidate cases (same incident, same family, same parties) while each keeps its own docket and access rules. | ND-728, ND-732 |
| SH-65 | Stay all or part of a case when it is appealed or a bankruptcy is filed, and lift the stay. | ND-533, ND-481 |
| SH-66 | Close and reopen cases with a reason, and count reopenings. | ND-68, ND-414 |
| SH-67 | Keep notes and messages that are not part of the court record, with access controls. | ND-332, ND-333 |
| SH-70 | Seal a whole case, or part of one (a count, a party, or a set of documents), with an audit of who requested and entered it. | ND-741–ND-743 |
| SH-71 | Update a sealed case without unsealing it, for users with the right authority. | ND-744 |
| SH-72 | Expunge a case, a count, or one participant's part of a case, with an audit trail. | ND-720–ND-722 |
| SH-73 | Notify the state repository, prosecutor, and law enforcement of a sealing or expungement, or choose not to where the order says so. | ND-723, ND-746 |
| SH-74 | Count sealed and expunged cases in statistics without disclosing them. | ND-724, ND-747 |
| SH-75 | Apply retention schedules and destruction orders. Never destroy a case with open money, bonds, trust funds, or license suspensions. List what was destroyed. | ND-712, ND-740 |
| SH-76 | Handle confidential case types (juvenile, adoption, mental health) with access rules that follow the case type. | ND-34 |
| SH-80 | Report filings, dispositions, pending caseload, clearance, and age by court, judge, and case type. Include five-year and 13-month trends. | ND-414, ND-415 |
| SH-82 | Track judge, reporter, and clerk time by case category for weighted caseload studies. | ND-528, ND-679 |
| SH-83 | Provide a data dictionary and ad hoc reporting for analysts. | ND-382, ND-675 |
| SH-84 | Count how cases were resolved (plea, trial, dismissal, diversion, default, settlement). | ND-681 |
| SH-95 | List pending jury trials with dates, parties, and attorneys. | ND-230 |
| SH-100 | Exchange filings through OASIS ECF and data through NIEM. | ND-315, ND-704 |
| SH-103 | Report license suspensions, convictions, and reinstatements to the motor vehicle agency. | ND-565 |
| SH-105 | Exchange child support orders and payments with the IV-D agency. | ND-505 |

### Guardian & Conservatorship requirements (4)

From [Guardian & Conservatorship requirements](../guardianship.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| GC-06 | Appoint counsel, a court visitor, or a guardian ad litem for the respondent, notify them, and track their report as a deadline. | ND-496 |
| GC-20 | Calculate deadlines for the inventory, care plan, annual report on the person, and annual accounting from the appointment date. Send reminders before each is due. | ND-602 |
| GC-21 | Mark overdue reports, notify the appointee, and escalate to an order to show cause. | ND-602 |
| GC-44 | Hold a minor's or protected person's money in a blocked account or court trust, and release it only by order. | ND-594 |

### Probate requirements (5)

From [Probate requirements](../probate.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| PB-01 | Lodge an original will without a case, index it by the testator's name, and retrieve it when a case is opened. | ND-262 |
| PB-16 | Discharge the representative and close the estate. Reopen it when assets are discovered later. | ND-68 |
| PB-20 | Supervise trusts: petitions for instructions, trustee appointment and removal, and trust accountings. | ND-602 |
| PB-22 | Watch estates for inactivity, and set status hearings when a case exceeds its time standard. | ND-107 |
| PB-34 | Hold estate funds or a beneficiary's share in a court trust account until an order releases them, such as a missing heir's or a minor's share. | ND-594 |

### Civil requirements (19)

From [Civil requirements](../civil.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| CV-04 | Enter a default against a defendant who did not respond, and then a default judgment, after checking service, the deadline, and any required military status affidavit. | ND-443 |
| CV-07 | Track motions from filing through response, reply, hearing, and ruling, and report motions pending past the time standard. | ND-674 |
| CV-08 | Refer cases to mediation or arbitration. Record the provider and the result, and enter an arbitration award as judgment if no one asks for a new trial in time. | ND-443 |
| CV-09 | Record dispositions per claim: jury trial, bench trial, summary judgment, default judgment, arbitration award, settlement, or dismissal (with or without prejudice). | ND-443 |
| CV-10 | Move a small claims case to the regular civil docket when the defendant removes it or a counterclaim exceeds the limit. | ND-20, ND-96 |
| CV-30 | Record money judgments with several creditors and debtors, the liability of each (joint and several or separate), the principal, costs, fees, and interest. | ND-465, ND-467, ND-470 |
| CV-31 | Calculate post-judgment interest at rates that change by effective date. | ND-469, ND-633 |
| CV-32 | Show a judgment's outstanding balance. | ND-466 |
| CV-33 | Issue writs of execution and garnishment, record the sheriff's returns and the amounts collected, and guide the clerk through these steps in order. | ND-471, ND-473, ND-487 |
| CV-34 | Record partial and full satisfactions, several at once. Close the judgment automatically when it is fully satisfied. | ND-468, ND-475 |
| CV-35 | Discharge a judgment against one debtor without affecting the others. | ND-483 |
| CV-36 | Renew a judgment before it expires, and report judgments that lapsed without renewal. | ND-486, ND-488 |
| CV-37 | Record a judgment transcribed to another county, and register foreign judgments from other states. | ND-20, ND-487 |
| CV-38 | Record judgments for specific real or personal property. | ND-485 |
| CV-39 | When the court receives notice of a bankruptcy, stay the case against the debtor and record any discharge. | ND-481 |
| CV-40 | Send judgments and satisfactions to title and abstract companies in a standard electronic format. | ND-484 |
| CV-41 | Hold settlements for minors in a blocked account or court trust, with interest, until release by order. | ND-594 |
| CV-50 | Accept appeals from limited-jurisdiction courts and agencies, receive the record, and apply the standard of review the case type sets. | ND-532 |
| CV-51 | When a case is appealed, stay it as the rules require. Track the cost or supersedeas bond, and release it when the appeal ends. | ND-392, ND-533 |

### Family and juvenile requirements (29)

From [Family and juvenile requirements](../family.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| FM-01 | Record relationships among participants (spouses, parents, children, and others) and which children each request concerns. | ND-22 |
| FM-02 | Link all cases that involve the same family across family, juvenile, and criminal divisions, so that one judge can see them ("one family, one judge") within each viewer's access rights. | ND-728, ND-733 |
| FM-05 | Appoint a guardian ad litem or child's attorney, and record their reports. | ND-496 |
| FM-06 | Record dispositions: dismissal, judgment, decree, trial, settlement, summary judgment, arbitration award, or default. | ND-445 |
| FM-07 | Capture the terms of custody, parenting time, property division, and spousal support in the decree, by child and by party. | ND-463, ND-498 |
| FM-08 | Record each modification of custody, parenting time, or support, and keep what was ordered originally. | ND-464 |
| FM-09 | Reopen a closed case for a post-decree motion, and count reopenings separately. | ND-414 |
| FM-20 | Record support orders: obligor, obligee, children, amounts and frequency, start and end dates, and medical support. | ND-505, ND-673 |
| FM-24 | Record the original support amount and every modification, and link each support order to its proof of service. | ND-505, ND-506 |
| FM-25 | Accept enforcement motions for unpaid support: contempt, license suspension, and arrears judgments. | ND-565 |
| FM-26 | Hear IV-D cases before a child support magistrate on an expedited calendar, and let a judge review the magistrate's decision. | ND-532 |
| FM-30 | Handle adoptions as confidential cases: consents and relinquishments, home study, termination of parental rights, the final decree, and a report to vital records. | ND-460 |
| FM-47 | Show existing protection orders between the same people to the judge in any related family, juvenile, or criminal case. | ND-733 |
| JV-02 | Use a master file per child or family to group a child's dependency, delinquency, and related cases. | ND-24, ND-728 |
| JV-03 | Identify juvenile participants and apply juvenile confidentiality rules wherever they appear, including citations. | ND-33, ND-34 |
| JV-04 | Keep a child's statuses separately (for example, a delinquency status and a dependency status), with their histories. | ND-159 |
| JV-05 | Record dispositions per parent or participant: each parent may be ordered to do different things. | ND-512 |
| JV-07 | Appoint a guardian ad litem or court appointed special advocate, and counsel for parents and children. | ND-496 |
| JV-08 | Calculate the statutory deadlines for the shelter care or detention hearing, adjudication, review hearings, and permanency hearings, and warn before each. | ND-756 |
| JV-09 | Record diversion and informal adjustment without a petition, and dismiss on completion. | ND-97 |
| JV-10 | Transfer a youth to adult court, and recognize adult cases that began as juvenile cases. | ND-685 |
| JV-12 | Charge parents fees for services where the law allows, and track payments. | ND-88 |
| JV-13 | Issue pick-up and hold orders for juveniles and send them to law enforcement. | ND-490–ND-493 |
| JV-14 | Issue transport orders for a detained youth. | ND-507 |
| JV-30 | Record each placement of a child: type, provider, start and end, and reason. | ND-458 |
| JV-31 | Calculate time in out-of-home placement across placements that are not consecutive. | ND-459 |
| JV-32 | Link dependency cases to related termination, adoption, and delinquency cases, and to children in foster care. | ND-460, ND-461 |
| JV-33 | Record which parent's rights were terminated, and when. | ND-462 |
| JV-40 | Report child welfare performance measures: safety, permanency by type, both parents served, and time to adjudication, first permanency hearing, permanent placement, and termination. | ND (child welfare measures 1–9) |

### Criminal and traffic requirements (51)

From [Criminal and traffic requirements](../criminal.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| CR-02 | Hold a first appearance for a person in custody before the charging document is filed, and attach it to the case when it is filed. | ND-23 |
| CR-03 | Record charges per defendant and count: statute and its edition, offense level and degree, offense date, and the state's offense code. Several statutes can apply to one count. | ND-25 |
| CR-04 | Keep the charge as originally filed, and record every amendment with a reason. Tell an amendment from a correction of a data entry error. | ND-47, ND-48 |
| CR-05 | Keep the charging, convicted, and sentencing statutes separately, and the original charge alongside a lesser charge. | ND-54, ND-456 |
| CR-06 | Derive the case type and default fine or bail from the charges entered, and change the case type when the charges are amended. | ND-49, ND-51 |
| CR-07 | Bind a felony over from a preliminary hearing in a lower court, and link the two cases. | ND-532 |
| CR-08 | Handle cases with several defendants: each has their own counts, pleas, counsel, and disposition, and they can be severed. | ND-447 |
| CR-09 | Determine indigence, appoint the public defender or other counsel, and record any fee ordered for counsel. | ND-88 |
| CR-10 | Record pleas per count at any point in the case (arraignment, plea change, probation violation), and keep their history. | ND-160, ND-446 |
| CR-11 | Calculate speedy trial deadlines, pausing for continuances the defense asked for and for time when a warrant was outstanding. | ND-659 |
| CR-14 | Record disposition per count: jury trial, bench trial, plea agreement, dismissal, nolle prosequi, deferred judgment, or diversion. Record verdicts, including directed verdicts and dismissals during trial. | ND-444, ND-449 |
| CR-15 | For a deferred judgment or a dismissal on conditions, check at the end of the stay whether the conditions were met, and prompt the clerk to dismiss or proceed. | ND-104 |
| CR-16 | Record a charge that is reduced in level by the sentence ordered, such as a felony deemed a misdemeanor. | ND-105 |
| CR-17 | Accept search warrant applications and returns, often outside any case and sealed. | ND-262 |
| CR-20 | Set release conditions and bail, using the state's bail schedule or pretrial risk assessment, and tie each condition to the judge who set it. | ND-52, ND-454 |
| CR-21 | Record bail posted: by whom (the defendant, another person, or a surety company), its type and amount, and to whom it is returned. | ND-597, ND-600, ND-613 |
| CR-22 | Record a bail forfeiture when the defendant fails to appear. Notify the surety, track the time to set it aside, and enter judgment on the bond. | ND-601 |
| CR-23 | Apply bail to fines, fees, and restitution in the same or another case, requiring the full amount to be allocated. | ND-84, ND-599 |
| CR-24 | Transfer bail between cases and counties. | ND-87 |
| CR-25 | Warn about liens on bail before it is refunded or forfeited, and file the federal report for large cash bail where required. | ND-393, ND-596 |
| CR-30 | Issue a bench warrant when the defendant fails to appear, and send it to law enforcement and the state warrant registry. | ND-491 |
| CR-31 | Recall a warrant when the defendant appears or pays, and notify the agency at once. | ND-77, ND-430 |
| CR-33 | Report active warrants and their age. | ND-415, ND-429 |
| CR-34 | Exclude time when a warrant was outstanding from case age and speedy trial calculations. | ND-659 |
| CR-50 | Record the sentence per count: incarceration, probation, fines, fees, restitution, community service, and other conditions, concurrent or consecutive. | ND-99, ND-498 |
| CR-51 | Check sentences against mandatory minimums and sentencing guidelines, and record enhancements applied and their level. | ND-451, ND-455, ND-522 |
| CR-52 | Record alternative sentences such as community service, treatment, or electronic monitoring. | ND-518 |
| CR-53 | Order a presentence investigation, track its due date, and keep the report confidential. | ND-421 |
| CR-54 | Record each sentence modification (resentencing, probation violation, or appeal result), linked to the original sentence. Tell a court-ordered modification from a data entry correction. | ND-509–ND-511 |
| CR-55 | Tell the imposition of new sanctions from the execution of a stayed sentence on revocation. | ND-102 |
| CR-56 | Record vacated sentences, pardons, and commutations. | ND-516 |
| CR-58 | Send judgment and commitment orders to the jail or the department of corrections, and receive prisoner transport and release information. | ND-258 |
| CR-60 | Show charge, disposition, and sentencing history, including revocations and diversions. | ND-442, ND-513 |
| CR-61 | Order restitution to several victims, prorate payments among them, and manage joint and several restitution across defendants, cases, and counties. | ND-603, ND-608–ND-611 |
| CR-62 | Turn unpaid fines and restitution into a civil judgment linked to the criminal case, so that a payment on either reduces both. | ND-476–ND-479, ND-576 |
| CR-63 | Show what one victim is owed and which defendants owe it, and pay restitution to an agency in one payment with an itemized list. | ND-605, ND-607 |
| CR-68 | Record the arrest number, arresting agency and incident number for each charge, or why there was no arrest. Keep each correction with its reason, and prompt until the arrest is recorded and fingerprints are taken. | ND |
| CR-72 | Record drug tests, treatment, and their results. | ND-694 |
| CR-73 | Record probation compliance reports, discharge, and diversion. | ND-97 |
| CR-74 | Accept a petition to revoke probation, schedule the hearing, and record the outcome. | ND-446 |
| CR-76 | Record risk and needs assessments, and high-risk designations (gang involvement, violence, weapons, domestic abuse). | ND-695 |
| CR-80 | Expunge or seal convictions when eligible by statute, including automatic sealing where the law requires it, and notify the repository and agencies. | ND-720–ND-723 |
| TR-01 | Accept electronic citations from law enforcement in bulk, check them against state edits with local overrides, and fix and resubmit rejected ones. | ND-26, ND-27, ND-31 |
| TR-02 | Record citation details: location, driver or passenger, agency control number, offense codes, vehicle type and plate, commercial vehicle, hazardous materials, driver's license, and speed. | ND-25 |
| TR-03 | Accept a citation for an offense not yet in the statute table, and resolve it later. | ND-30 |
| TR-04 | Read driver's license barcodes to fill in the defendant's details. | ND-75 |
| TR-06 | Let a defendant pay a payable citation online without appearing, and close the case on full payment. | ND-66 |
| TR-07 | Apply late penalties, late notices, and final demand notices on a schedule the state sets, with local overrides. | ND-61, ND-119 |
| TR-08 | Reduce or suspend a fine, dismiss a citation with a reason and audit trail, and reactivate a closed one. | ND-62–ND-64, ND-68 |
| TR-10 | Handle implied consent cases linked to the criminal case from the same incident. | ND-732 |
| TR-12 | Move a citation to another defendant without re-entering it. | ND-72 |

This page is generated by `go run ./cmd/sourcegen`. Change the requirement documents or [sources.yaml](../sources.yaml), not this page.
