# Guardian & Conservatorship requirements

This is the pilot area ([ADR 0008](../adr/0008-pilot-scope.md), [pilot scope](../pilot-scope.md)). It covers guardianships of adults and minors (decisions about the person) and conservatorships (management of property). States name these differently. Some say "guardian of the estate" for a conservator, and the configuration pack supplies the local terms.

The pilot builds everything below marked **Pilot**. The rest is designed now and built later.

The [NCSC monitoring guide review](../research/guardianship-monitoring.md) maps the recommended data to these requirements and gives a pilot walkthrough for overdue reports, waivers and examiner review.

## Typical life of a case

1. **Petition.** A relative, agency, or hospital files a petition to appoint a guardian, a conservator, or both. It names the respondent, the proposed appointee, the relatives who must get notice, and the powers asked for. It often includes a physician's statement. A petition for a temporary or emergency appointment may come with it.
2. **Notice and protections.** The respondent is served in person and told their rights. The court appoints counsel for the respondent, and often a court visitor or guardian ad litem, who interviews the respondent and reports.
3. **Evaluation.** A physician or psychologist examines the respondent and files a capacity report.
4. **Hearing.** The court decides whether the respondent needs a guardian, and whether something less restrictive would do (supported decision-making or a power of attorney). The respondent may attend and may ask for a jury in some states.
5. **Appointment.** The order names the appointee, the powers granted and withheld, the rights the person keeps (voting, marriage, driving), and the term. The appointee posts any bond, files an acceptance and oath, may complete training and a background check, and receives letters of office.
6. **Monitoring.** The appointee files an inventory within a set time, then an annual report on the person's wellbeing and an annual accounting of the estate. Court staff review them, and the court approves them or asks questions. Some acts need approval in advance: selling a home, moving the person out of state, or paying fees.
7. **Change.** The court can modify powers, restore rights, remove an appointee, accept a resignation, and appoint a successor.
8. **End.** The case ends when the person dies or regains capacity, or when a minor reaches majority. The appointee files a final accounting, the court discharges them, and the bond is released.

## Requirements

| ID | Requirement | Built on | Source | Pilot |
| --- | --- | --- | --- | --- |
| GC-01 | Accept petitions for guardianship, conservatorship, or both, for adults and for minors, by paper and e-filing. | Filing, opening event | ADR 0008 | Pilot |
| GC-02 | Accept a petition for temporary or emergency appointment. Set an expedited hearing, and end the temporary term by date or by later order. | Appointment term, Deadline | Practice | Pilot |
| GC-03 | Record the respondent (the protected person) as the subject of the case, not as an opposing party. | CaseParticipant role | Domain model | Pilot |
| GC-04 | Record the relatives and other people who are entitled to notice, from the petition, and generate their notice of hearing. | CaseParticipant, Notice | Practice | Pilot |
| GC-05 | Record personal service on the respondent, and the advisement of rights, as its own proof. | ServiceRecord | Practice | Pilot |
| GC-06 | Appoint counsel, a court visitor, or a guardian ad litem for the respondent, notify them, and track their report as a deadline. | Appointment (non-fiduciary), Deadline | ND-496 | Pilot |
| GC-07 | Order a capacity evaluation, track its due date, and keep the report confidential. | Deadline, Restriction | Practice | Pilot |
| GC-08 | Record findings at the hearing, and whether less restrictive alternatives were considered. | Hearing outcome, Order terms | GTS | Pilot |
| GC-09 | Record the appointment: appointee, type (person, estate, or both), powers granted and withheld, rights the person keeps, limits, and term. Co-appointees can hold different powers. | Appointment | Domain model | Pilot |
| GC-10 | Require the appointee's acceptance, oath, bond, and any training or background check before letters issue. | Rules, Deadline | Practice | Pilot |
| GC-11 | Issue letters of office, record each certified copy, and let a third party verify that letters are current. | Document, Order | Practice | Pilot |
| GC-12 | Register and certify professional guardians, and list all their appointments and their reports' status in one place. | FiduciaryRegistration | GTS | Later |
| GC-20 | Calculate deadlines for the inventory, care plan, annual report on the person, and annual accounting from the appointment date. Send reminders before each is due. | Deadline, `internal/calendar` | ND-602 | Pilot |
| GC-21 | Mark overdue reports, notify the appointee, and escalate to an order to show cause. | Deadline, Task, EventDefinition | ND-602, GTS | Pilot |
| GC-22 | Accept an accounting as structured data (beginning balance, receipts, disbursements, assets, ending balance) as well as a document. Check that it balances and that it continues the prior period. | OversightReport, FormDefinition | GTS | Pilot |
| GC-23 | Route each report to an examiner or auditor, record the review result, and let the reviewer ask questions or recommend action. | Task, OversightReport | Pilot scope | Pilot |
| GC-24 | Flag warning signs in reports: large or unusual disbursements, payments to the appointee, missing periods, falling asset values, and changes of residence. | Rules | GTS | Later |
| GC-25 | Keep the care plan and the person's medical and financial details confidential, while the docket entry stays public. | Restriction, public projection | Pilot scope | Pilot |
| GC-26 | Require court approval before certain acts (sale of real property, a change of residence, a move out of state, or fees), and link each approval to its request. | Matter, Order | Practice | Later |
| GC-27 | Record the appointee's fee and expense requests and the amounts approved. | Matter, Order | Practice | Later |
| GC-30 | Modify the appointment: add or remove powers, or restore some rights. Keep the earlier terms. | Order modification | Domain model | Pilot |
| GC-31 | Remove or accept the resignation of an appointee, and appoint a successor in the same case. | Appointment intervals | Domain model | Pilot |
| GC-32 | Terminate the appointment on the person's death, restoration of capacity, or a minor reaching majority. Require a final accounting and discharge before closing. | EventDefinition, Deadline | Practice | Pilot |
| GC-33 | Accept a petition to restore rights from the protected person, without a lawyer, at any time. | Filing | Practice | Pilot |
| GC-40 | Transfer or receive a guardianship to or from another state, under the state's version of the interstate guardianship act. | CaseRelationship, exchange | Practice | Later |
| GC-41 | Report adjudications that restrict firearm rights to the state repository where state law requires it. | Outbox | Practice | Later |
| GC-42 | Track a court visitor's periodic visits and reports. | Task, OversightReport | GTS | Later |
| GC-43 | Calculate the bond required from the estate's value, and change it when an accounting shows the value changed. | Rules, Bond | HI-CIV "Calculate bond requirements (Probate)" | Later |
| GC-44 | Hold a minor's or protected person's money in a blocked account or court trust, and release it only by order. | TrustDeposit | ND-594 | Later |
| GC-45 | Report on the court's monitoring: overdue reports, reviews pending, and cases by appointee type. | Read projection | GTS | Pilot |
