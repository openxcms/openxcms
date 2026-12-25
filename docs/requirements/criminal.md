# Criminal and traffic requirements

Criminal covers felonies and misdemeanors. Traffic covers infractions and traffic misdemeanors filed on a citation. Criminal is the last practice area to be built. It has the most partner exchanges, and the strictest security rules: the FBI CJIS Security Policy applies wherever the deployment handles criminal justice information. Traffic requirements use the `TR` prefix.

## Typical life of a felony case

1. **Arrest and first appearance.** Police book the defendant. The court holds a first appearance within a short time, often 48 hours, sometimes before any charging document is filed. The judge advises the defendant of their rights, appoints counsel if they are indigent, and sets release conditions or bail.
2. **Charging.** The prosecutor files a complaint or information, or a grand jury returns an indictment. Felonies may first go through a preliminary hearing in a lower court and then be bound over.
3. **Arraignment.** The defendant pleads to each count.
4. **Pretrial.** Discovery, motions to suppress or dismiss, competency evaluations, and plea negotiations follow. Speedy trial deadlines run throughout. The defendant may fail to appear, which leads to a bench warrant and bond forfeiture.
5. **Resolution.** Each count is resolved separately: a plea agreement, a trial, a dismissal, or diversion. A deferred judgment ends in dismissal if the defendant meets the conditions.
6. **Sentencing.** A presentence investigation may come first. The sentence sets incarceration (stayed or executed), probation and its conditions, fines, fees, restitution, and community service, count by count, concurrent or consecutive.
7. **Post-sentence.** Probation is supervised, and violations lead to revocation hearings. Sentences are modified. Fines and restitution are collected. The disposition goes to the state criminal history repository.
8. **After.** Appeals and post-conviction petitions follow. Later, the defendant may ask for expungement or sealing.

## Typical life of a traffic citation

1. An officer issues a citation, usually transmitted electronically.
2. The defendant can pay without appearing (for payable offenses), ask for a hearing, or attend traffic school or diversion.
3. If the defendant does nothing, late penalties are added, the license may be suspended, and a warrant may issue for a misdemeanor.
4. Convictions and suspensions are reported to the motor vehicle agency.

## Criminal requirements

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| CR-01 | Accept charging documents from prosecutors and arrest and booking data from police electronically, with quality-control review. | Filing channel, Task | HI-CRM, SH-101 |
| CR-02 | Hold a first appearance for a person in custody before the charging document is filed, and attach it to the case when it is filed. | Pre-case intake | ND-23 |
| CR-03 | Record charges per defendant and count: statute and its edition, offense level and degree, offense date, and the state's offense code. Several statutes can apply to one count. | Charge | ND-25, HI-CRM, NODS |
| CR-04 | Keep the charge as originally filed, and record every amendment with a reason. Tell an amendment from a correction of a data entry error. | Charge history | ND-47, ND-48 |
| CR-05 | Keep the charging, convicted, and sentencing statutes separately, and the original charge alongside a lesser charge. | Charge, Disposition | ND-54, ND-456 |
| CR-06 | Derive the case type and default fine or bail from the charges entered, and change the case type when the charges are amended. | Rules | ND-49, ND-51 |
| CR-07 | Bind a felony over from a preliminary hearing in a lower court, and link the two cases. | CaseRelationship | ND-532 |
| CR-08 | Handle cases with several defendants: each has their own counts, pleas, counsel, and disposition, and they can be severed. | Matter per defendant | ND-447 |
| CR-09 | Determine indigence, appoint the public defender or other counsel, and record any fee ordered for counsel. | Appointment, FinancialObligation | HI-CRM, ND-88 |
| CR-10 | Record pleas per count at any point in the case (arraignment, plea change, probation violation), and keep their history. | Charge, plea history | ND-160, ND-446 |
| CR-11 | Calculate speedy trial deadlines, pausing for continuances the defense asked for and for time when a warrant was outstanding. | Deadline, rules | ND-659 |
| CR-12 | Order competency evaluations, suspend the proceedings, and track restoration and review hearings. | Stay, Deadline | Practice |
| CR-13 | Record victims, their rights to notice, and notify them of hearings and outcomes when they ask to be notified. | CaseParticipant, Notice | HI-PRB |
| CR-14 | Record disposition per count: jury trial, bench trial, plea agreement, dismissal, nolle prosequi, deferred judgment, or diversion. Record verdicts, including directed verdicts and dismissals during trial. | Disposition | ND-444, ND-449 |
| CR-15 | For a deferred judgment or a dismissal on conditions, check at the end of the stay whether the conditions were met, and prompt the clerk to dismiss or proceed. | Deadline, Task | ND-104 |
| CR-16 | Record a charge that is reduced in level by the sentence ordered, such as a felony deemed a misdemeanor. | Disposition | ND-105 |
| CR-17 | Accept search warrant applications and returns, often outside any case and sealed. | Filing under court intake, Restriction | ND-262 |
| CR-18 | Handle wiretap orders under their own confidentiality rules. | Restriction | HI-CRM |
| CR-20 | Set release conditions and bail, using the state's bail schedule or pretrial risk assessment, and tie each condition to the judge who set it. | Bond, Order terms | ND-52, ND-454 |
| CR-21 | Record bail posted: by whom (the defendant, another person, or a surety company), its type and amount, and to whom it is returned. | Bond | ND-597, ND-600, ND-613 |
| CR-22 | Record a bail forfeiture when the defendant fails to appear. Notify the surety, track the time to set it aside, and enter judgment on the bond. | Bond, Deadline | ND-601, Practice |
| CR-23 | Apply bail to fines, fees, and restitution in the same or another case, requiring the full amount to be allocated. | Bond, Allocation | ND-84, ND-599 |
| CR-24 | Transfer bail between cases and counties. | Bond | ND-87 |
| CR-25 | Warn about liens on bail before it is refunded or forfeited, and file the federal report for large cash bail where required. | Bond | ND-393, ND-596 |
| CR-26 | Exonerate the bond when the case ends, and refund it. | Bond, Payment | HI-CRM |
| CR-27 | Report each bail decision to the state within its time limit where the state requires it, and list those not yet sent. | Bond, Outbox | TX, CS-122 |
| CR-30 | Issue a bench warrant when the defendant fails to appear, and send it to law enforcement and the state warrant registry. | Warrant | HI-CRM, ND-491 |
| CR-31 | Recall a warrant when the defendant appears or pays, and notify the agency at once. | Warrant | ND-77, ND-430 |
| CR-32 | Record when a warrant is served, and schedule the defendant's appearance. | Warrant, Hearing | Practice |
| CR-33 | Report active warrants and their age. | Warrant | ND-415, ND-429 |
| CR-34 | Exclude time when a warrant was outstanding from case age and speedy trial calculations. | Warrant, rules | ND-659 |
| CR-35 | List warrants still active on closed cases, confirm that the agency received each recall, and show an active warrant whenever the person's record is opened. | Warrant, Outbox | DAL, MO, OH, CS-112 |
| CR-36 | List each day who is in custody on the court's orders, why, for how long, and the next hearing. Flag anyone held past a release order. | CustodyStatus, Hearing | FL, DAL, CS-111 |
| CR-38 | Keep time excluded from speedy trial as separate periods, each with its dates, reason, requester and order. | Deadline, Order | NODS, NE, CS-109 |
| CR-39 | Keep a sealed indictment closed to the public until the event the state names, such as arrest, service or arraignment, then open it automatically. | Restriction, Rules | SLO, CS-114 |
| CR-40 | Track a search warrant as its own confidential matter, with a timed release that a judge can extend, and link it to a later case. | Matter, Restriction, CaseRelationship | SLO, CS-115 |
| CR-41 | Load the state's charge code table with effective dates, and keep each charge on the version in force on the offense date. | Charge, configuration pack | MO, SLO, CS-116 |
| CR-42 | Record each victim's requests for notice and redaction, and apply a redaction to related civil and family files too. | CaseParticipant, Restriction, CaseRelationship | OH, CS-121 |
| CR-50 | Record the sentence per count: incarceration, probation, fines, fees, restitution, community service, and other conditions, concurrent or consecutive. | Sentence | ND-99, ND-498, NODS |
| CR-51 | Check sentences against mandatory minimums and sentencing guidelines, and record enhancements applied and their level. | Rules | ND-451, ND-455, ND-522 |
| CR-52 | Record alternative sentences such as community service, treatment, or electronic monitoring. | Sentence | ND-518 |
| CR-53 | Order a presentence investigation, track its due date, and keep the report confidential. | Deadline, Restriction | HI-PRB, ND-421 |
| CR-54 | Record each sentence modification (resentencing, probation violation, or appeal result), linked to the original sentence. Tell a court-ordered modification from a data entry correction. | Sentence versions | ND-509–ND-511 |
| CR-55 | Tell the imposition of new sanctions from the execution of a stayed sentence on revocation. | Sentence | ND-102 |
| CR-56 | Record vacated sentences, pardons, and commutations. | Sentence | ND-516 |
| CR-57 | Calculate credit for time served. | Sentence, rules | Practice |
| CR-58 | Send judgment and commitment orders to the jail or the department of corrections, and receive prisoner transport and release information. | Outbox | ND-258, HI-CRM |
| CR-59 | Report each disposition to the state criminal history repository, linked to the arrest, so no arrest is left without a disposition. | Outbox | NODS, SH-101 |
| CR-60 | Show charge, disposition, and sentencing history, including revocations and diversions. | Read projection | ND-442, ND-513 |
| CR-61 | Order restitution to several victims, prorate payments among them, and manage joint and several restitution across defendants, cases, and counties. | FinancialObligation, Allocation | ND-603, ND-608–ND-611 |
| CR-62 | Turn unpaid fines and restitution into a civil judgment linked to the criminal case, so that a payment on either reduces both. | Judgment | ND-476–ND-479, ND-576 |
| CR-63 | Show what one victim is owed and which defendants owe it, and pay restitution to an agency in one payment with an itemized list. | Ledger | ND-605, ND-607 |
| CR-64 | Check that the parts of a sentence add up, and record which sentence each consecutive sentence follows. | Sentence | IN, CS-110 |
| CR-65 | Attach each enhancement, prior conviction or special allegation to its count, with its own plea and finding. | Charge | SLO, CS-113 |
| CR-66 | Add interest to restitution where the state requires it, apply payments in the order the law sets, and report the share collected by the year it was ordered. | FinancialObligation, ledger | CSA, CS-117 |
| CR-67 | Match every disposed count to a confirmation from the state repository or the motor vehicle agency. List those never sent, rejected or unmatched until someone resolves them. | Outbox, Task | LA, OH, SLO, CS-107 |
| CR-68 | Record the arrest number, arresting agency and incident number for each charge, or why there was no arrest. Keep each correction with its reason, and prompt until the arrest is recorded and fingerprints are taken. | Charge, Task | NODS, ND, CS-108 |
| CR-69 | Before a case closes or a courtroom result is final, list everything it leaves open: custody or bail not addressed, an active warrant, a count with no disposition, or a hearing that no longer applies. | Rules, EventDefinition | SLO, CS-106 |
| CR-70 | Open a probation case at sentencing, assign an officer, and keep the officer assignment history and caseloads. | Supervision | HI-PRB, HI-CRM |
| CR-71 | Record supervision conditions linked to the charges they relate to, and track compliance with each. | Supervision | HI-PRB |
| CR-72 | Record drug tests, treatment, and their results. | Supervision | HI-PRB, ND-694 |
| CR-73 | Record probation compliance reports, discharge, and diversion. | Supervision | ND-97 |
| CR-74 | Accept a petition to revoke probation, schedule the hearing, and record the outcome. | Matter, Hearing | ND-446 |
| CR-75 | Transfer supervision to another county or state. | CaseRelationship | HI-PRB |
| CR-76 | Record risk and needs assessments, and high-risk designations (gang involvement, violence, weapons, domestic abuse). | Supervision, ParticipantAlert | ND-695, HI-PRB |
| CR-80 | Expunge or seal convictions when eligible by statute, including automatic sealing where the law requires it, and notify the repository and agencies. | SH-72, SH-73 | ND-720–ND-723 |
| CR-81 | Send appeals and the record on appeal to the appellate court, and apply its mandate. | Outbox, CaseRelationship | HI-CRM |
| CR-82 | Accept post-conviction petitions linked to the original case. | CaseRelationship | Practice |
| CR-83 | Run treatment court dockets (drug, mental health, veterans): eligibility, phases, sanctions, incentives, and graduation. | CaseTypeVersion, Supervision | Practice |
| CR-84 | Find records eligible for automatic clearing, list those that cannot be decided because data is missing, and confirm that the repository cleared each one. | Restriction, Rules, Outbox | UT, PA, CS-118 |
| CR-85 | Show how long each person has waited for a competency evaluation and for a treatment bed. | Stay, Deadline | TSA, CS-119 |

## Traffic requirements

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| TR-01 | Accept electronic citations from law enforcement in bulk, check them against state edits with local overrides, and fix and resubmit rejected ones. | Filing channel | ND-26, ND-27, ND-31 |
| TR-02 | Record citation details: location, driver or passenger, agency control number, offense codes, vehicle type and plate, commercial vehicle, hazardous materials, driver's license, and speed. | Charge, FormDefinition | ND-25 |
| TR-03 | Accept a citation for an offense not yet in the statute table, and resolve it later. | Charge | ND-30 |
| TR-04 | Read driver's license barcodes to fill in the defendant's details. | Intake form | ND-75 |
| TR-05 | Track citation books issued to officers. | CitationBook | HI-CRM |
| TR-06 | Let a defendant pay a payable citation online without appearing, and close the case on full payment. | Payment, EventDefinition | ND-66 |
| TR-07 | Apply late penalties, late notices, and final demand notices on a schedule the state sets, with local overrides. | Rules, Notice | ND-61, ND-119 |
| TR-08 | Reduce or suspend a fine, dismiss a citation with a reason and audit trail, and reactivate a closed one. | Order, FinancialObligation | ND-62–ND-64, ND-68 |
| TR-09 | Report convictions, failures to appear, license suspensions, and reinstatements to the motor vehicle agency. | Outbox | SH-103 |
| TR-10 | Handle implied consent cases linked to the criminal case from the same incident. | CaseRelationship | ND-732 |
| TR-11 | Refer drivers to traffic school or diversion, and dismiss on completion. | Deadline, EventDefinition | Practice |
| TR-12 | Move a citation to another defendant without re-entering it. | EventDefinition | ND-72 |
| TR-13 | Let a person ask online for a lower fine because of low income, and apply the judge's decision to the balance. | Filing, Order, FinancialObligation | MYC, CS-120 |
