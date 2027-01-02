# Supervision agency requirements

What probation, parole, pretrial services, diversion, and specialty court agencies expect of the system they run their own work on. The court's system holds the court's record: the order, the conditions, and any revocation. The agency keeps something else: contacts, assessments, tests, treatment, and its officers' judgment. Those are the agency's working files. They live in an [annotation database](../adr/0018-annotation-databases.md) and never in the court's record ([ADR 0060](../adr/0060-supervision-offices.md)).

The starting point is Tyler Technologies' Enterprise Supervision. The other sources are national standards for probation and treatment courts, two states' requests for proposals, a state's study of its treatment courts, a federal privacy rule, and a similar product. The [survey](../research/supervision-systems.md) describes each and says how it was read. How the service works is in [supervision agencies](../supervision-agencies.md).

## Typical life of a case

1. **Referral.** A court, a board, or another state sends a person. The agency may first be asked for a report: pretrial, presentence, or a screening for diversion.
2. **Assignment.** A supervisor, or the rotation, gives the case to an officer.
3. **Assessment.** The officer scores the agency's instrument. The level follows from the score.
4. **Plan.** Goals follow the needs found. Referrals to treatment need the person's consent.
5. **Supervision.** The level sets how often the officer sees the person. Conditions, tests, hours of service, and payments are followed.
6. **Response.** Good conduct earns an incentive. A violation gets a response in proportion, or a report to the court.
7. **Changes.** The term may be paused, extended, or reduced. The case may move to another county or state.
8. **Ending.** The case closes with an outcome, after what is still open is settled.

## Requirements

**Built** means the service does it and a test covers it. **Partial** means part of it works, and the row says what is missing. **Not built** means nothing implements it yet. Unless a row says otherwise, the evidence is [the integration tests](../../tests/integration/supervision_test.go) and [the browser test](../../tests/e2e/office_test.go).

### Cases, terms, and assignment

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| SV-01 | Keep one case for each supervised person, for probation, parole, pretrial, diversion, treatment court, and juvenile supervision. | Built | `matter`, with eight programs. | TSUP, APPA-1.1.1 |
| SV-02 | Hold several terms at once, from different courts or a board, and say which one governs. | Built | `term`. | APPA-1.1.14, RIP |
| SV-03 | Compute the end of a term from its start and length. Stop the clock when the law says so, and add credit, extensions, and reductions. | Built | `adjustment`, each with its reason. The end date is computed, never typed. | APPA-1.1.20, APPA-4.3, APPA-4.4 |
| SV-04 | Give a new case to the officer next in rotation, or by weight. A supervisor can choose someone else. | Built | Assign picks the officer with the lightest weighted caseload, and leaves out anyone screened from the case. A supervisor can name someone instead. | APPA-1.2.4, AZP |
| SV-05 | Move one case or many to another officer. | Built | Bulk transfer from the list. | APPA-2.2.4 |
| SV-06 | Find a person by other names and near spellings, and warn before adding them twice. | Built | The same name search as for attorney offices. | APPA-1.1.23, APPA-1.1.13 |
| SV-07 | Receive a new case from the court when a sentence is entered. | Not built | An officer enters the case and may link the court's case, if they may read it. | TSUP, APPA-1.1.7 |
| SV-08 | Record safety warnings and show them before a visit. | Built | `safety`, at the top of the case. | AZP |

### Assessment and planning

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| SV-20 | Score an assessment with the agency's own instrument, and set the level from the score. | Built | `instrument` and `assessment`. The agency enters its own questions. No licensed instrument is included. | TSUP, RIP, AZP |
| SV-21 | Let an officer override the level, with a reason and a supervisor's approval. | Built | The level does not change until the override is approved. | APPA-2.2.12, Practice |
| SV-22 | Remind the officer when a person is due to be assessed again. | Built | `nextOn`, on My day. | APPA-3.4.1 |
| SV-23 | Keep a plan with goals tied to the needs found. | Built | `goal`, with strengths and readiness to change. | AZP, APPA-2.1.5 |
| SV-24 | Exchange scores with the vendor's assessment system. | Not built | | TSUP, AZP |

### Contacts and conditions

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| SV-30 | Record every contact: where, how, with whom, and the result, including missed ones. | Built | `visit`. | APPA-1.1.18, AZP |
| SV-31 | Say how often each level must be seen, and show who is due or overdue. | Built | `standard`. My day and the report Contact standards. A person in custody is not counted. | APPA-3.4.1, APPA-7.1.9 |
| SV-32 | Follow each condition: special conditions, due dates, and whether it was met. | Built | `requirement`. | APPA-4.6, APPA-4.8 |
| SV-33 | Follow hours of community service against the hours ordered. | Built | `serviceHours`. | APPA-4.6, TSUP |
| SV-34 | Keep the history of homes, jobs, and schools, and when each was verified. | Built | `place`. | APPA-1.1.24 |
| SV-35 | Let the supervised person check in without a visit. | Partial | The person's own page, in English and Spanish. There is no automated phone call, voice check, or kiosk. | TSUP, AZP, RIP |
| SV-36 | Show the person their own conditions, dates, and what they owe. | Built | The same page. It never shows notes, violations, or assessments. | AZP |
| SV-37 | Remind people of appointments by text, email, or phone. | Not built | | TSUP, AZP |
| SV-38 | Work without a connection, and plan a route for field visits. | Not built | The page fits a phone, but needs a connection. | AZP |

### Testing, treatment, and specialty courts

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| SV-40 | Draw people for a drug test at random from a group, and show that the draw was fair. | Built | Draw. The log keeps the size of the group and who was drawn. | TSUP, ALLRISE-VII |
| SV-41 | Record each test and its result, with refusals and confirmation by a laboratory. | Built | `drugTest`. Results are typed. No laboratory sends them. | APPA-4.10, TSUP |
| SV-42 | Refer a person to a program and follow attendance and the result. | Built | `referral`. | APPA-2.1.9, MTDC |
| SV-43 | Record treatment information only with the person's written consent, and stop when it ends or is withdrawn. | Built | `consent`. The service refuses details of substance use treatment without a consent in force. | PART2 |
| SV-44 | Follow the phases of a program, and advance a person only when they meet its rules. | Built | `phaseRule` sets days and sobriety. An early advance needs a reason. | MTDC, ALLRISE-IV |
| SV-45 | Prepare the team's meeting: progress, advice, and the decision. | Built | `staffing`. | MTDC |
| SV-46 | Give incentives and sanctions from the agency's own guide, and show how many of each. | Built | `guide` suggests, and a person decides. Only a court or a board can order jail. | AZP, MTDC, ALLRISE-IV |

### Violations, monitoring, and moves

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| SV-50 | Record a violation, what was found, and what was done. | Built | `violation`. It cannot be marked revoked unless it was admitted or proven. | APPA-4.8, MTDC |
| SV-51 | Write a report to the court from a template, with the facts filled in. | Built | Templates make Word documents. | TSUP, APPA-5.1.1 |
| SV-52 | File a motion to revoke with the court from the case. | Not built | The officer files the document as any filer does. | TSUP |
| SV-53 | Follow electronic monitoring and its alerts. | Partial | `monitor` and `alert`, typed by the officer. No device sends its location. | TSUP, RIP |
| SV-54 | Follow warrants the agency asked for. | Built | `warrant`. The court's own warrant is the record. | APPA-4.8 |
| SV-55 | Send a case to another county or state, and follow the reply. | Partial | `transfer`, with the date a reply is due. Nothing is sent to the interstate compact's system. | RIP |

### Money, reports, and closing

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| SV-60 | Follow fines, fees, and restitution, with payments, waivers, and receipts. | Partial | `obligation` and `payment`. The court's ledger stays the official account. No online payments, recurring invoices, or interest. | TSUP, APPA-4.5, RIP |
| SV-61 | Prepare pretrial, presentence, and other reports, with a due date, advice, and the decision. | Built | `investigation`. | APPA-5.1.1, Practice |
| SV-62 | Stop a case from being closed while something is open. Record why it closed. | Built | An active warrant always stops it. A successful ending also needs every condition settled, nothing owed, and no violation pending. | APPA-6.2, APPA-6.3, APPA-6.5 |
| SV-63 | Give managers figures: caseloads, contacts, outcomes, tests, and violations. | Built | 14 reports, each also a spreadsheet. Managers cannot build their own yet. | APPA-7.1.2, APPA-7.2.2, AZP |
| SV-64 | Measure pretrial success: court dates kept and no new offense. | Built | The report Pretrial outcomes. | Practice |
| SV-65 | Compare outcomes and sanctions between groups of people. | Built | The report Fairness, by the agency's own questions. | ALLRISE |
| SV-66 | Show who read or changed a case. | Partial | Each case has an activity log of changes. It does not list who read a case. | APPA-8.1.3, APPA-2.2.7 |

### Outside this service

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| SV-70 | Run a juvenile detention facility: rooms, visitors, and room checks. | Not built | A different kind of system. | TSUP |
| SV-71 | Exchange data with jails, police, laboratories, and treatment providers. | Not built | | TSUP, APPA-4.9, AZP |
| SV-72 | Take a person's signature on a phone or tablet. | Not built | Signed papers are scanned and added. | AZP |

## Related court requirements

The court's side is in [criminal](criminal.md) (CR-61 to CR-63 for restitution, CR-70 to CR-76 for supervision, CR-83 for treatment courts) and [family](family.md) (JV-09 and JV-24). Nothing in this service changes the court's record.
