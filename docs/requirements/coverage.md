# Requirement coverage for guardianship, civil, criminal and traffic

Where each [guardianship and conservatorship](guardianship.md), [civil](civil.md) and [criminal and traffic](criminal.md) requirement stands in the code. A requirement is **Built** when a use case or definition does what it says and a test covers it. It is **Partial** when part of it works, and the evidence column says what is missing. It is **Not built** when nothing implements it yet.

`TestCoverageListsEveryRequirement` fails when a requirement is added or retired without a row here. Update the row in the same change that moves it.

## Guardian and conservatorship

| ID | Requirement | Scope | Status | Evidence and remaining work |
| --- | --- | --- | --- | --- |
| GC-01 | Accept petitions for guardianship, conservatorship, or both, for adults and for minors, by paper and e-filing. | Pilot | Partial | [Petition selection](../../tests/integration/pilot_opening_test.go) covers the three opening paths. Paper intake and minor-specific checks remain. |
| GC-02 | Accept a petition for temporary or emergency appointment. Set an expedited hearing, and end the temporary term by date or by later order. | Pilot | Not built |  |
| GC-03 | Record the respondent (the protected person) as the subject of the case, not as an opposing party. | Pilot | Built | The [opening packet](../../definitions/forms/1-guardianship.packet.yaml) records the protected person. [Appointment test](../../internal/domain/guardianship/guardianship_test.go). |
| GC-04 | Record the relatives and other people who are entitled to notice, from the petition, and generate their notice of hearing. | Pilot | Partial | [Party notices](../../tests/integration/money_test.go) cover recorded participants. The petition needs a complete relative list. |
| GC-05 | Record personal service on the respondent, and the advisement of rights, as its own proof. | Pilot | Partial | [Service records](../../tests/integration/money_test.go) include personal service. Separate proof of advisement remains. |
| GC-06 | Appoint counsel, a court visitor, or a guardian ad litem for the respondent, notify them, and track their report as a deadline. | Pilot | Partial | [Appearances](../../internal/casework/appearance.go) link counsel. Appointment and visitor reporting remain. |
| GC-07 | Order a capacity evaluation, track its due date, and keep the report confidential. | Pilot | Not built |  |
| GC-08 | Record findings at the hearing, and whether less restrictive alternatives were considered. | Pilot | Partial | [Hearing outcomes](../../tests/integration/proceedings_test.go) record notes. Structured alternatives findings remain. |
| GC-09 | Record the appointment: appointee, type (person, estate, or both), powers granted and withheld, rights the person keeps, limits, and term. Co-appointees can hold different powers. | Pilot | Partial | [Appointments](../../internal/domain/guardianship/guardianship.go) hold powers and intervals. Individual powers and retained rights remain. |
| GC-10 | Require the appointee's acceptance, oath, bond, and any training or background check before letters issue. | Pilot | Not built |  |
| GC-11 | Issue letters of office, record each certified copy, and let a third party verify that letters are current. | Pilot | Not built |  |
| GC-12 | Register and certify professional guardians, and list all their appointments and their reports' status in one place. | Later | Not built |  |
| GC-20 | Calculate deadlines for the inventory, care plan, annual report on the person, and annual accounting from the appointment date. Send reminders before each is due. | Pilot | Partial | [Annual deadlines](../../tests/integration/proceedings_test.go) use court calendars. Inventory and care plan schedules remain. |
| GC-21 | Mark overdue reports, notify the appointee, and escalate to an order to show cause. | Pilot | Partial | [Overdue example](../../definitions/examples/substitution-while-overdue.scenario.yaml) preserves the obligation. [Reminders](../../tests/integration/proceedings_test.go) go out by a clerk's command, for one case or a whole list. Automatic reminders and escalation remain. |
| GC-22 | Accept an accounting as structured data (beginning balance, receipts, disbursements, assets, ending balance) as well as a document. Check that it balances and that it continues the prior period. | Pilot | Partial | The [account packet](../../definitions/forms/4-account.packet.yaml) checks figures. Settlement by period remains. |
| GC-23 | Route each report to an examiner or auditor, record the review result, and let the reviewer ask questions or recommend action. | Pilot | Partial | [Review](../../tests/integration/intake_family_test.go) allows questions and recommendations. Settlement still needs a court decision. |
| GC-24 | Flag warning signs in reports: large or unusual disbursements, payments to the appointee, missing periods, falling asset values, and changes of residence. | Later | Partial | Payments above receipts, a falling balance, a balance not carried over, and missing days are flagged, and a reviewer clears one with a reason. Payments to the appointee and changes of residence are not checked. [Test](../../tests/integration/intake_family_test.go). |
| GC-25 | Keep the care plan and the person's medical and financial details confidential, while the docket entry stays public. | Pilot | Partial | [Disclosure](../../tests/integration/access_test.go) protects confidential records. Verify every financial and medical field across all outputs. |
| GC-26 | Require court approval before certain acts (sale of real property, a change of residence, a move out of state, or fees), and link each approval to its request. | Later | Not built |  |
| GC-27 | Record the appointee's fee and expense requests and the amounts approved. | Later | Not built |  |
| GC-30 | Modify the appointment: add or remove powers, or restore some rights. Keep the earlier terms. | Pilot | Not built |  |
| GC-31 | Remove or accept the resignation of an appointee, and appoint a successor in the same case. | Pilot | Partial | [Substitution](../../tests/integration/casework_test.go) preserves earlier terms. Separate removal and resignation workflows remain. |
| GC-32 | Terminate the appointment on the person's death, restoration of capacity, or a minor reaching majority. Require a final accounting and discharge before closing. | Pilot | Partial | [Discharge](../../tests/integration/casework_test.go) ends the term. Final settlement checks and termination grounds remain. |
| GC-33 | Accept a petition to restore rights from the protected person, without a lawyer, at any time. | Pilot | Not built |  |
| GC-40 | Transfer or receive a guardianship to or from another state, under the state's version of the interstate guardianship act. | Later | Not built |  |
| GC-41 | Report adjudications that restrict firearm rights to the state repository where state law requires it. | Later | Not built |  |
| GC-42 | Track a court visitor's periodic visits and reports. | Later | Not built |  |
| GC-43 | Calculate the bond required from the estate's value, and change it when an accounting shows the value changed. | Later | Not built |  |
| GC-44 | Hold a minor's or protected person's money in a blocked account or court trust, and release it only by order. | Later | Not built |  |
| GC-45 | Report on the court's monitoring: overdue reports, reviews pending, and cases by appointee type. | Pilot | Partial | [Reports](../reports.md#national-reporting-and-fiduciary-oversight) list open duties by due date and pending account submissions by review stage. Matching periods, review after acceptance and grouping by appointee type remain. |

## Civil, criminal and traffic

Both practices run on fictional example case types, which stay separate from the [first demos](../forms.md#civil-and-criminal-examples) until the pilot reaches them ([ADR 0039](../adr/0039-practice-expansion-alongside-the-pilot.md)). Nothing here reads like a state's final procedure: a state's configuration pack sets that.

| Status | Civil | Criminal and traffic |
| --- | --- | --- |
| Built | 2 of 42 | 4 of 84 |
| Partial | 8 of 42 | 14 of 84 |
| Not built | 32 of 42 | 66 of 84 |

| ID | Requirement | Status | Evidence and what is missing |
| --- | --- | --- | --- |
| CR-01 | Accept charging documents from prosecutors and arrest and booking data from police electronically, with quality-control review. | Partial | A fictional complaint packet reaches review. No partner feed or quality-control queue. |
| CR-02 | Hold a first appearance for a person in custody before the charging document is filed, and attach it to the case when it is filed. | Not built |  |
| CR-03 | Record charges per defendant and count: statute and its edition, offense level and degree, offense date, and the state's offense code. Several statutes can apply to one count. | Partial | Counts per defendant with statute, level and offense date. The state's offense code and several statutes on one count are not recorded. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v1.yaml) |
| CR-04 | Keep the charge as originally filed, and record every amendment with a reason. Tell an amendment from a correction of a data entry error. | Built | The charge as filed stays. Every amendment or correction is kept with its reason. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v1.yaml) |
| CR-05 | Keep the charging, convicted, and sentencing statutes separately, and the original charge alongside a lesser charge. | Partial | The original and current charge are kept. Convicted and sentencing statutes are not separate. |
| CR-06 | Derive the case type and default fine or bail from the charges entered, and change the case type when the charges are amended. | Not built |  |
| CR-07 | Bind a felony over from a preliminary hearing in a lower court, and link the two cases. | Not built |  |
| CR-08 | Handle cases with several defendants: each has their own counts, pleas, counsel, and disposition, and they can be severed. | Partial | Each defendant has their own counts, pleas, dispositions and sentences. Counsel per defendant and severance are not. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v1.yaml) |
| CR-09 | Determine indigence, appoint the public defender or other counsel, and record any fee ordered for counsel. | Not built |  |
| CR-10 | Record pleas per count at any point in the case (arraignment, plea change, probation violation), and keep their history. | Built | Pleas are kept in order per count. A conviction on a plea needs a guilty or no contest plea. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v1.yaml) |
| CR-11 | Calculate speedy trial deadlines, pausing for continuances the defense asked for and for time when a warrant was outstanding. | Not built |  |
| CR-12 | Order competency evaluations, suspend the proceedings, and track restoration and review hearings. | Not built |  |
| CR-13 | Record victims, their rights to notice, and notify them of hearings and outcomes when they ask to be notified. | Not built |  |
| CR-14 | Record disposition per count: jury trial, bench trial, plea agreement, dismissal, nolle prosequi, deferred judgment, or diversion. Record verdicts, including directed verdicts and dismissals during trial. | Partial | Convicted on a plea or at trial, acquitted, dismissed, nolle prosequi or deferred, by count. Directed verdicts and a deferred judgment's end are not. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v1.yaml) |
| CR-15 | For a deferred judgment or a dismissal on conditions, check at the end of the stay whether the conditions were met, and prompt the clerk to dismiss or proceed. | Not built |  |
| CR-16 | Record a charge that is reduced in level by the sentence ordered, such as a felony deemed a misdemeanor. | Not built |  |
| CR-17 | Accept search warrant applications and returns, often outside any case and sealed. | Not built |  |
| CR-18 | Handle wiretap orders under their own confidentiality rules. | Not built |  |
| CR-20 | Set release conditions and bail, using the state's bail schedule or pretrial risk assessment, and tie each condition to the judge who set it. | Not built |  |
| CR-21 | Record bail posted: by whom (the defendant, another person, or a surety company), its type and amount, and to whom it is returned. | Partial | Bonds record the defendant, type and amount. Who posted it and who is repaid are not recorded. [Test](../../tests/integration/standing_test.go). |
| CR-22 | Record a bail forfeiture when the defendant fails to appear. Notify the surety, track the time to set it aside, and enter judgment on the bond. | Not built |  |
| CR-23 | Apply bail to fines, fees, and restitution in the same or another case, requiring the full amount to be allocated. | Not built |  |
| CR-24 | Transfer bail between cases and counties. | Not built |  |
| CR-25 | Warn about liens on bail before it is refunded or forfeited, and file the federal report for large cash bail where required. | Not built |  |
| CR-26 | Exonerate the bond when the case ends, and refund it. | Partial | A bond ends with a reason. No refund is made. [Test](../../tests/integration/standing_test.go). |
| CR-27 | Report each bail decision to the state within its time limit where the state requires it, and list those not yet sent. | Not built |  |
| CR-30 | Issue a bench warrant when the defendant fails to appear, and send it to law enforcement and the state warrant registry. | Partial | A warrant is entered with a signed order and shown on the case and in lists. It is not sent to law enforcement or a registry. [Test](../../tests/integration/standing_test.go). |
| CR-31 | Recall a warrant when the defendant appears or pays, and notify the agency at once. | Partial | A warrant is recalled with its date and reason. No agency is notified. [Test](../../tests/integration/standing_test.go). |
| CR-32 | Record when a warrant is served, and schedule the defendant's appearance. | Partial | A warrant ends as served, with its date. No appearance is scheduled. [Test](../../tests/integration/standing_test.go). |
| CR-33 | Report active warrants and their age. | Not built |  |
| CR-34 | Exclude time when a warrant was outstanding from case age and speedy trial calculations. | Not built |  |
| CR-35 | List warrants still active on closed cases, confirm that the agency received each recall, and show an active warrant whenever the person's record is opened. | Not built |  |
| CR-36 | List each day who is in custody on the court's orders, why, for how long, and the next hearing. Flag anyone held past a release order. | Not built |  |
| CR-38 | Keep time excluded from speedy trial as separate periods, each with its dates, reason, requester and order. | Built | Separate periods for each defendant with first and last day, reason, requester and order. A mistake is voided and kept. Overlapping days count once. The speedy trial deadline itself is CR-11. [Excluded time](../../internal/domain/criminal/excluded.go) · [definition](../../definitions/examples/criminal-felony-counts.v2.yaml) |
| CR-39 | Keep a sealed indictment closed to the public until the event the state names, such as arrest, service or arraignment, then open it automatically. | Not built |  |
| CR-40 | Track a search warrant as its own confidential matter, with a timed release that a judge can extend, and link it to a later case. | Not built |  |
| CR-41 | Load the state's charge code table with effective dates, and keep each charge on the version in force on the offense date. | Not built |  |
| CR-42 | Record each victim's requests for notice and redaction, and apply a redaction to related civil and family files too. | Not built |  |
| CR-50 | Record the sentence per count: incarceration, probation, fines, fees, restitution, community service, and other conditions, concurrent or consecutive. | Partial | Jail (stayed or executed), probation, fine, restitution, credit for time served, consecutive or concurrent, by count. Community service and alternatives are not. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v1.yaml) |
| CR-51 | Check sentences against mandatory minimums and sentencing guidelines, and record enhancements applied and their level. | Not built |  |
| CR-52 | Record alternative sentences such as community service, treatment, or electronic monitoring. | Not built |  |
| CR-53 | Order a presentence investigation, track its due date, and keep the report confidential. | Not built |  |
| CR-54 | Record each sentence modification (resentencing, probation violation, or appeal result), linked to the original sentence. Tell a court-ordered modification from a data entry correction. | Not built |  |
| CR-55 | Tell the imposition of new sanctions from the execution of a stayed sentence on revocation. | Not built |  |
| CR-56 | Record vacated sentences, pardons, and commutations. | Not built |  |
| CR-57 | Calculate credit for time served. | Partial | Credit days are recorded and checked against the term. They are not calculated from custody dates. |
| CR-58 | Send judgment and commitment orders to the jail or the department of corrections, and receive prisoner transport and release information. | Not built |  |
| CR-59 | Report each disposition to the state criminal history repository, linked to the arrest, so no arrest is left without a disposition. | Not built |  |
| CR-60 | Show charge, disposition, and sentencing history, including revocations and diversions. | Partial | Charge, amendment, plea, disposition and sentence history are in tables. No screen or projection yet. |
| CR-61 | Order restitution to several victims, prorate payments among them, and manage joint and several restitution across defendants, cases, and counties. | Not built |  |
| CR-62 | Turn unpaid fines and restitution into a civil judgment linked to the criminal case, so that a payment on either reduces both. | Not built |  |
| CR-63 | Show what one victim is owed and which defendants owe it, and pay restitution to an agency in one payment with an itemized list. | Not built |  |
| CR-64 | Check that the parts of a sentence add up, and record which sentence each consecutive sentence follows. | Built | Days to serve and days suspended must equal the jail term, credit cannot exceed the days to serve, and a consecutive sentence must follow one already imposed. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v2.yaml) |
| CR-65 | Attach each enhancement, prior conviction or special allegation to its count, with its own plea and finding. | Not built |  |
| CR-66 | Add interest to restitution where the state requires it, apply payments in the order the law sets, and report the share collected by the year it was ordered. | Not built |  |
| CR-67 | Match every disposed count to a confirmation from the state repository or the motor vehicle agency. List those never sent, rejected or unmatched until someone resolves them. | Not built |  |
| CR-68 | Record the arrest number, arresting agency and incident number for each charge, or why there was no arrest. Keep each correction with its reason, and prompt until the arrest is recorded and fingerprints are taken. | Partial | Arrest, agency and incident by count, or the reason there was none, with every correction kept. A task prompts for a missing arrest. Fingerprints are not tracked. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v2.yaml) |
| CR-69 | Before a case closes or a courtroom result is final, list everything it leaves open: custody or bail not addressed, an active warrant, a count with no disposition, or a hearing that no longer applies. | Partial | Closing names every count without a disposition, sentence or arrest record. Custody, bail, warrants and hearings are not checked, and nothing is listed before each courtroom result. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/criminal-felony-counts.v2.yaml) |
| CR-70 | Open a probation case at sentencing, assign an officer, and keep the officer assignment history and caseloads. | Not built |  |
| CR-71 | Record supervision conditions linked to the charges they relate to, and track compliance with each. | Not built |  |
| CR-72 | Record drug tests, treatment, and their results. | Not built |  |
| CR-73 | Record probation compliance reports, discharge, and diversion. | Not built |  |
| CR-74 | Accept a petition to revoke probation, schedule the hearing, and record the outcome. | Not built |  |
| CR-75 | Transfer supervision to another county or state. | Not built |  |
| CR-76 | Record risk and needs assessments, and high-risk designations (gang involvement, violence, weapons, domestic abuse). | Not built |  |
| CR-80 | Expunge or seal convictions when eligible by statute, including automatic sealing where the law requires it, and notify the repository and agencies. | Partial | The shared engine can seal and expunge. Criminal eligibility rules and agency notices are not configured. |
| CR-81 | Send appeals and the record on appeal to the appellate court, and apply its mandate. | Partial | A demo appeal form exists ([packet](../../definitions/forms/7k42-ca-cr-appeal-packet.packet.yaml)). The record on appeal and the mandate are not. |
| CR-82 | Accept post-conviction petitions linked to the original case. | Not built |  |
| CR-83 | Run treatment court dockets (drug, mental health, veterans): eligibility, phases, sanctions, incentives, and graduation. | Not built |  |
| CR-84 | Find records eligible for automatic clearing, list those that cannot be decided because data is missing, and confirm that the repository cleared each one. | Not built |  |
| CR-85 | Show how long each person has waited for a competency evaluation and for a treatment bed. | Not built |  |
| CV-01 | Record claims and counterclaims by party: who asserts each, against whom, on what basis, and the relief sought. Cross-claims and third-party claims add parties to the case. | Partial | Complaint and parties only. Claims, counterclaims and their relief are not modeled. |
| CV-02 | Issue a summons per defendant, including reissued and alias summonses, and track each one's service. | Partial | Summons issued at opening by the [demo packet](../../definitions/forms/2-civil.packet.yaml); proof of service per defendant. No alias or reissued summons. [Civil use cases](../../internal/domain/civil/civil.go) · [definition](../../definitions/examples/civil-multi-defendant.v1.yaml) |
| CV-03 | Calculate each defendant's response deadline from that defendant's effective service date. | Built | Each defendant's response deadline runs from that defendant's service date. [Civil use cases](../../internal/domain/civil/civil.go) · [definition](../../definitions/examples/civil-multi-defendant.v1.yaml) |
| CV-04 | Enter a default against a defendant who did not respond, and then a default judgment, after checking service, the deadline, and any required military status affidavit. | Partial | Default requested, then entered, per defendant, after that defendant's service and deadline, with a military status declaration. A default judgment can name only defaulted defendants. Not yet: a signed affidavit document, a request for default judgment as its own step. [Civil use cases](../../internal/domain/civil/civil.go) · [definition](../../definitions/examples/civil-multi-defendant.v1.yaml) |
| CV-05 | Set aside a default or a default judgment, and keep the original. | Not built |  |
| CV-06 | Issue scheduling orders whose deadlines are calculated from court rules, and track compliance. | Not built |  |
| CV-07 | Track motions from filing through response, reply, hearing, and ruling, and report motions pending past the time standard. | Not built |  |
| CV-08 | Refer cases to mediation or arbitration. Record the provider and the result, and enter an arbitration award as judgment if no one asks for a new trial in time. | Not built |  |
| CV-09 | Record dispositions per claim: jury trial, bench trial, summary judgment, default judgment, arbitration award, settlement, or dismissal (with or without prejudice). | Partial | Judgment kinds recorded. Dispositions per claim, and dismissals with or without prejudice by claim, are not. |
| CV-10 | Move a small claims case to the regular civil docket when the defendant removes it or a counterclaim exceeds the limit. | Not built |  |
| CV-11 | Let small claims parties without lawyers file and receive notices without an account in the e-filing system. | Not built |  |
| CV-12 | Accept filings in bulk from high-volume filers (debt collectors, landlords), with the same per-case review. | Not built |  |
| CV-14 | List cases with no service or no activity past a set time, send the notice, and dismiss only on a judge's order. | Not built |  |
| CV-15 | Check a default request for proof of service, a current military status check and the documents debt law requires, and show the judge what is missing. | Not built |  |
| CV-16 | Keep evidence with each proof of service where the state requires it, such as a photograph with its time and place, and flag it when missing. | Not built |  |
| CV-20 | Set the first hearing in a landlord–tenant case when it is filed, within the time the state's rules require. | Not built |  |
| CV-21 | Record rent paid into the court while the case is pending, and release it by order. | Not built |  |
| CV-22 | Enter a judgment for possession, with or without money, and issue the writ to the sheriff after any required waiting period. | Not built |  |
| CV-23 | Seal or restrict landlord–tenant records where state law requires, such as when the tenant prevailed or the case was dismissed. | Not built |  |
| CV-24 | Refer eligible tenants to legal aid or mediation, and record the referral. | Not built |  |
| CV-25 | Record a judgment for possession separately from the money judgment, including unnamed occupants, and pause the case while rental aid is pending. | Not built |  |
| CV-26 | Seal or open a landlord–tenant record on the date the law sets, without waiting for a clerk. | Not built |  |
| CV-30 | Record money judgments with several creditors and debtors, the liability of each (joint and several or separate), the principal, costs, fees, and interest. | Partial | One creditor, several debtors, each joint and several or with a share. Several creditors are not recorded. [Civil use cases](../../internal/domain/civil/civil.go) · [definition](../../definitions/examples/civil-multi-defendant.v1.yaml) |
| CV-31 | Calculate post-judgment interest at rates that change by effective date. | Not built |  |
| CV-32 | Show a judgment's outstanding balance. | Partial | The balance follows payments and releases. Interest accrual is not calculated, and no screen or read endpoint shows it yet. |
| CV-33 | Issue writs of execution and garnishment, record the sheriff's returns and the amounts collected, and guide the clerk through these steps in order. | Partial | Writs of execution and garnishment are issued against a liable debtor, returned, and the amount collected is applied. No guided steps and no per-type content. [Civil use cases](../../internal/domain/civil/civil.go) · [definition](../../definitions/examples/civil-multi-defendant.v1.yaml) |
| CV-34 | Record partial and full satisfactions, several at once. Close the judgment automatically when it is fully satisfied. | Partial | Payments apply to a judgment, and the case closes only at zero balance with every writ returned. A judgment's full satisfaction is not yet a filed satisfaction document. |
| CV-35 | Discharge a judgment against one debtor without affecting the others. | Built | One debtor's discharge leaves the others liable and releases that debtor's unpaid several share. [Civil use cases](../../internal/domain/civil/civil.go) · [definition](../../definitions/examples/civil-multi-defendant.v1.yaml) |
| CV-36 | Renew a judgment before it expires, and report judgments that lapsed without renewal. | Not built |  |
| CV-37 | Record a judgment transcribed to another county, and register foreign judgments from other states. | Not built |  |
| CV-38 | Record judgments for specific real or personal property. | Not built |  |
| CV-39 | When the court receives notice of a bankruptcy, stay the case against the debtor and record any discharge. | Not built |  |
| CV-40 | Send judgments and satisfactions to title and abstract companies in a standard electronic format. | Not built |  |
| CV-41 | Hold settlements for minors in a blocked account or court trust, with interest, until release by order. | Not built |  |
| CV-42 | Warn before a judgment or order is entered against a party protected by a stay. | Not built |  |
| CV-43 | Tell consolidated, coordinated and related cases apart, show the lead case on each, and undo a consolidation. | Not built |  |
| CV-44 | Add the employer or bank to a garnishment as a party, and follow the writ from application to service, answer and release. | Not built |  |
| CV-45 | Track a foreclosure sale: date, bids, proceeds, surplus money and claims to it. | Not built |  |
| CV-50 | Accept appeals from limited-jurisdiction courts and agencies, receive the record, and apply the standard of review the case type sets. | Not built |  |
| CV-51 | When a case is appealed, stay it as the rules require. Track the cost or supersedeas bond, and release it when the appeal ends. | Not built |  |
| CV-52 | Accept name change petitions, with required publication, background checks, and sealing where the petitioner is a survivor of violence. | Not built |  |
| CV-53 | Report default rates, representation and outcomes by type of filer in debt and eviction cases. | Not built |  |
| TR-01 | Accept electronic citations from law enforcement in bulk, check them against state edits with local overrides, and fix and resubmit rejected ones. | Not built |  |
| TR-02 | Record citation details: location, driver or passenger, agency control number, offense codes, vehicle type and plate, commercial vehicle, hazardous materials, driver's license, and speed. | Partial | The citation number is recorded, checked, and found in the public search. The other details are not recorded. [Test](../../tests/integration/standing_test.go). |
| TR-03 | Accept a citation for an offense not yet in the statute table, and resolve it later. | Not built |  |
| TR-04 | Read driver's license barcodes to fill in the defendant's details. | Not built |  |
| TR-05 | Track citation books issued to officers. | Not built |  |
| TR-06 | Let a defendant pay a payable citation online without appearing, and close the case on full payment. | Partial | An infraction can be paid without appearing, which records the conviction and the fine and closes the count. Not yet: an online payment channel, the ledger entry, or closing the case on full payment by itself. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/traffic-citation.v1.yaml) |
| TR-07 | Apply late penalties, late notices, and final demand notices on a schedule the state sets, with local overrides. | Partial | A late notice and a final demand deadline follow a missed due date. Penalty amounts from the ledger are not added. [Criminal use cases](../../internal/domain/criminal/criminal.go) · [definition](../../definitions/examples/traffic-citation.v1.yaml) |
| TR-08 | Reduce or suspend a fine, dismiss a citation with a reason and audit trail, and reactivate a closed one. | Not built |  |
| TR-09 | Report convictions, failures to appear, license suspensions, and reinstatements to the motor vehicle agency. | Not built |  |
| TR-10 | Handle implied consent cases linked to the criminal case from the same incident. | Not built |  |
| TR-11 | Refer drivers to traffic school or diversion, and dismiss on completion. | Not built |  |
| TR-12 | Move a citation to another defendant without re-entering it. | Not built |  |
| TR-13 | Let a person ask online for a lower fine because of low income, and apply the judge's decision to the balance. | Not built |  |
