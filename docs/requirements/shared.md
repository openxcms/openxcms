# Shared requirements

These requirements apply to every practice area. They belong in the shared engine, in configuration, or in shared domain records, never in one practice's code. See the [README](README.md) for columns and source codes.

## Intake and case initiation

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-01 | Open a case from one initiating filing, entering everything needed to start it in one step, for any case type. | Filing, opening EventDefinition | ND-4, ND-5 |
| SH-02 | Open several cases, or several counts, from one complaint or referral when it is filed. | FilingGroup, Matter | ND-2 |
| SH-03 | Accept initiating filings by paper, e-filing, and batch electronic transfer from partner agencies (police citations, prosecutor charging documents, agency petitions), with quality-control review before acceptance. | Filing channel, Task | HI-CRM, HI-FAM, ND-26 |
| SH-04 | Give each case a unique number that does not change when the court location, division, or county is reorganized. Keep earlier and imported numbers as searchable aliases. | CaseNumberReservation, aliases | ND-46, HI-CRM |
| SH-05 | Classify each case by the NCSC Court Statistics Project and NODS case types, in addition to the state's own case types. | [Versioned mapping](../adr/0044-nods-reporting.md) by court and pinned case type | ND-1, NODS |
| SH-06 | When an initiating filing arrives, search for existing people by name and date of birth and prefill the new case from a match. | Person index | ND-11, ND-12, ND-22 |
| SH-07 | Schedule a hearing and send notices before the case exists, and attach them to the case when it is filed (for example, an in-custody first appearance before the complaint is filed). | Pre-case intake, Hearing | ND-23 |
| SH-08 | Receive and keep documents that belong to no case yet, such as search warrants, lodged wills, and requests for notice. | Filing under court intake | ND-262 |
| SH-09 | Prevent duplicate cases and duplicate citations, and let a clerk create a shell case that is completed later. | Rules, Task | ND-74, HI-CRM |

## Participants

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-10 | Find a person by identifier, name, alias, date of birth, business name or "doing business as", driver's license number, or party type. | Person index, search | ND-123 |
| SH-11 | Let one person hold several roles in a case at once (a self-represented party), and change roles over time. | CaseParticipant intervals | ND-142, ND-143 |
| SH-12 | Keep several addresses and contacts per person, each with a use and an effective interval, and keep their history. | Historized attributes | ND-140, [historization](../historization.md) |
| SH-13 | Link the same person across cases without merging records, and undo a wrong link. | Person index | HI-CRM "merge/unmerge person records" |
| SH-14 | Mark a participant as a security risk, and show that warning wherever the person appears. | ParticipantAlert | ND-146, HI-PRB |
| SH-15 | Record a participant's need for an interpreter and the language. Prompt for it when a hearing is set, and book the interpreter for a case, a hearing, or a person. | ResourceRequest | ND-147–ND-155 |
| SH-16 | Record disability accommodations for participants and apply them when scheduling. | ResourceRequest | HI-CRM, HI-CIV |
| SH-17 | Track whether a participant is in custody, and where. | CustodyStatus | ND-161 |
| SH-18 | Record attorneys, their admissions, and their appearances and withdrawals per represented participant. | Attorney, Appearance | Practice |

## Scheduling and hearings

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-20 | Define recurring calendar blocks by case type or event (for example, arraignments every weekday morning), with or without an assigned judge and courtroom. | Calendar sessions | ND-165, ND-171, HI-CRM |
| SH-21 | Keep court working hours and non-working days per court and per person, and use them in deadline and scheduling calculations. | `internal/calendar` | ND-177 |
| SH-22 | Allow scheduling rules that vary by court, location, and case type. | Configuration pack | ND-196–ND-199 |
| SH-23 | Detect and resolve conflicts for judges, attorneys, parties, interpreters, and rooms. | HearingSetting, reservations | HI-CRM, HI-CIV |
| SH-24 | Schedule events automatically from a preceding event (for example, a plea change sets a sentencing hearing), and send notices and reminders. | EventDefinition effects | ND-209, HI-CRM |
| SH-25 | Record continuances with who asked, why, and the result, and report them. | HearingSetting history | ND-389 |
| SH-26 | Record hearing minutes and results per case, including cases heard together. | Hearing, JointSitting | HI-CRM, HI-CIV |
| SH-27 | Publish public calendars that exclude confidential case types and restricted participants. | Public projection | HI-FAM, [sealing](../sealing-and-public-access.md) |
| SH-28 | Calendar transport of people in custody to court, with the detention facility. | TransportRequest | HI-CRM, HI-FAM |

## Documents, orders, and exhibits

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-30 | Generate notices, orders, and forms from templates merged with case data. Let the clerk choose recipients per document, with defaults set by document and event type. | FormDefinition, Notice | ND-255, ND-256, ND-301 |
| SH-31 | Generate and route documents automatically when an event happens (for example, a judgment produces a commitment order to the jail). | EventDefinition effects, outbox | ND-258, HI-CRM |
| SH-32 | List the documents a case type requires and permits, and show which have been received and how. | Rules, Filing | ND-267 |
| SH-33 | Let a filing set a due date and an action that happens automatically when the date passes, and let a filing type trigger other activities. | Deadline, rules | ND-305, ND-306 |
| SH-34 | Record exhibits and evidence: who offered and owns each, where it is held, and its return or destruction under court rules. | Exhibit | ND-719, HI-CRM, HI-CIV |
| SH-35 | Let parties submit proposed orders to a judge, and let the judge return a modified version, with or without docketing it. | Filing, Order drafts | ND-364, ND-365 |
| SH-36 | Endorse and sign orders electronically, including the court seal. | SignatureAssertion | ND-281, HI-CRM |
| SH-37 | Record two times for e-filed documents: when received and when accepted. | Filing, FilingItem review | ND-261 |
| SH-38 | Represent a document as parts, such as a complaint whose parts are its counts. | FilingItem parent | ND-269 |
| SH-39 | Remind judges and staff when ordered reports (evaluations, investigations, transcripts) are due. | Deadline, Task | ND-508 |

## Warrants

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-40 | Record the request for a warrant (bench warrant, arrest warrant, body attachment, or juvenile pick-up order): its type, who requested it, and why. | Warrant | ND-490 |
| SH-41 | Issue the warrant and send it electronically to law enforcement and the state warrant registry. | Warrant, outbox | ND-491, HI-CRM |
| SH-42 | Recall, quash, or cancel a warrant at once and notify the agency, including automatically when the amount owed is paid. | Warrant | ND-77, ND-430, ND-493 |
| SH-43 | Search active and past warrants by person across the county and state, and report their age. | Warrant | ND-415, ND-429, ND-492 |

## Money

[Financial](../financial.md) defines the ledger. These are the workflows it must support.

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-50 | Keep fee, fine, and surcharge schedules with effective dates. Calculate amounts from statute and local ordinance, and allow an authorized override with a reason. | FinancialObligation, rules | ND-52, ND-60, ND-616 |
| SH-51 | Accept cash, check, card, money order, electronic payment, agency transfer, and applied bail. Card data never enters the system. | Payment | ND-534 |
| SH-52 | Apply payments in an order set by local rules (restitution before fines, for example), split across cases, and move money between cases with an audit trail. | Allocation | ND-65, ND-567 |
| SH-53 | Set up payment plans, track missed payments, and act on them (notice, show-cause hearing, or warrant). | PaymentPlan | ND-583, HI-PRB |
| SH-54 | Waive or reduce fees for indigence, and record the order or rule that authorizes it. | Adjustment | HI-CRM, HI-FAM |
| SH-55 | Record bonds posted in civil and criminal cases (cost bonds, appeal bonds, bail): who posted, liens on them, forfeiture, transfer, and return. | Bond | ND-596–ND-601 |
| SH-56 | Hold money in trust for a case (minor's settlements, deposits, disputed rent), with interest where required, and release it by order. | TrustDeposit | ND-594, ND-595, HI-CIV |
| SH-57 | Hold unidentified payments in a suspense account until they are matched to a case. | Ledger suspense account | ND-556 |
| SH-58 | Balance each cash drawer daily, deposit to the bank, and remit amounts owed to state and local agencies. | Ledger | ND-391, ND-407, ND-636 |
| SH-59 | Report unclaimed funds and transfer them to the state when the holding period ends. | Ledger | ND-652, HI-ADM |
| SH-60 | Refer delinquent accounts to collections and tax intercept, and record each collection method used. | Outbox exchange | ND-565, ND-626 |
| SH-61 | Show one person's obligations and payments across all their cases and counties. | Ledger by party | ND-539 |

## Case management

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-62 | Set time standards by case type and report case age against them, excluding time when a warrant was outstanding or the case was stayed. | Rules, reports | ND-107, ND-659 |
| SH-63 | Transfer a case to another division, court, or case type, and keep its history. | CaseRelationship, migration event | ND-20, HI-CRM |
| SH-64 | Link and consolidate cases (same incident, same family, same parties) while each keeps its own docket and access rules. | CaseRelationship | ND-728, ND-732 |
| SH-65 | Stay all or part of a case when it is appealed or a bankruptcy is filed, and lift the stay. | Case state, rules | ND-533, ND-481 |
| SH-66 | Close and reopen cases with a reason, and count reopenings. | EventDefinition | ND-68, ND-414 |
| SH-67 | Keep notes and messages that are not part of the court record, with access controls. | User notes ([ADR 0013](../adr/0013-annotations-overlay-the-record.md)) | ND-332, ND-333 |

## Sealing, expungement, and retention

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-70 | Seal a whole case, or part of one (a count, a party, or a set of documents), with an audit of who requested and entered it. | Restriction, AuditEntry | ND-741–ND-743 |
| SH-71 | Update a sealed case without unsealing it, for users with the right authority. | Disclosure filtering | ND-744 |
| SH-72 | Expunge a case, a count, or one participant's part of a case, with an audit trail. | Restriction (expunge, partial scope) | ND-720–ND-722 |
| SH-73 | Notify the state repository, prosecutor, and law enforcement of a sealing or expungement, or choose not to where the order says so. | Outbox | ND-723, ND-746 |
| SH-74 | Count sealed and expunged cases in statistics without disclosing them. | Reporting projection | ND-724, ND-747 |
| SH-75 | Apply retention schedules and destruction orders. Never destroy a case with open money, bonds, trust funds, or license suspensions. List what was destroyed. | Open decision: retention | ND-712, ND-740, HI-GEN |
| SH-76 | Handle confidential case types (juvenile, adoption, mental health) with access rules that follow the case type. | Restriction | ND-34, HI-FAM |

## Reporting and research

The [NODS review](../research/nods.md) illustrates SH-05 with one combined guardianship case. The [reports](../reports.md#national-reporting-and-fiduciary-oversight) describe current coverage of SH-81.

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-80 | Report filings, dispositions, pending caseload, clearance, and age by court, judge, and case type. Include five-year and 13-month trends. | Read projection | HI-ADM, ND-414, ND-415 |
| SH-81 | Report available NODS items for all five practices, including guardianship and conservatorship monitoring. Preserve repeated observations and identify unmapped cases. | Reporting replica and versioned mapping | NODS |
| SH-82 | Track judge, reporter, and clerk time by case category for weighted caseload studies. | StaffTimeEntry | ND-528, ND-679 |
| SH-83 | Provide a data dictionary and ad hoc reporting for analysts. | Replica reporting schema | ND-382, ND-675 |
| SH-84 | Count how cases were resolved (plea, trial, dismissal, diversion, default, settlement). | Disposition codes | ND-681 |
| SH-85 | Report courtroom use. | HearingSetting | HI-CRM |
| SH-86 | Record one main case type and any number of other legal issues in the case. | Case | NODS, CS-141 |
| SH-87 | Record when each lawyer's representation starts, ends or is limited, so that representation at every hearing is known. | Appearance | NODS, CS-142 |

## Jury

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| SH-90 | Build the master jury list from source lists, and summon jurors. | JuryPool, JuryPanel, JurorService | HI-JRY |
| SH-91 | Record questionnaire answers, and excuse or postpone jurors with a reason. | JuryPool, JuryPanel, JurorService | HI-JRY |
| SH-92 | Select jurors for petit and grand jury panels, and move jurors between panels. | JuryPool, JuryPanel, JurorService | HI-JRY |
| SH-93 | Record attendance, and pay mileage and per diem. | JurorService, ledger | HI-JRY |
| SH-94 | Record each jury trial's outcome and cost. | JuryPool, JuryPanel, JurorService | HI-JRY |
| SH-95 | List pending jury trials with dates, parties, and attorneys. | Hearing | ND-230 |

## Exchanges with partners

All exchanges use the outbox and follow the message schemas.

| ID | Requirement | Partner | Source |
| --- | --- | --- | --- |
| SH-100 | Exchange filings through OASIS ECF and data through NIEM. | E-filing providers, justice partners | ND-315, ND-704 |
| SH-101 | Accept citations, arrests, and bookings from law enforcement. Return dispositions to the state criminal history repository. | Police, sheriff, state repository | HI-CRM, NODS |
| SH-102 | Receive charging documents and give case inquiry to prosecutors and public defenders. | Prosecutor, public defender | HI-CRM |
| SH-103 | Report license suspensions, convictions, and reinstatements to the motor vehicle agency. | DMV | ND-565, HI-TRF |
| SH-104 | Receive proof of service from the sheriff and process servers. | Sheriff | HI-CIV |
| SH-105 | Exchange child support orders and payments with the IV-D agency. | Child support agency | ND-505, Practice |
| SH-106 | Send appeals and the record on appeal to the appellate court. | Appellate court | HI-CRM, HI-CIV |
| SH-107 | Send commitments and release orders to detention facilities, and juvenile matters to the youth services agency. | Corrections, youth services | HI-CRM, HI-FAM |
| SH-108 | Provide public case and calendar inquiry, filtered by access rules. | Public projection | HI-CRM |
