# Family and juvenile requirements

Family covers dissolution of marriage, legal separation, parentage, custody and parenting time, child and spousal support, protection orders, and adoption. Juvenile covers dependency (abuse and neglect) and delinquency. Some states hear juvenile cases in a family division and some in a separate juvenile court. Either way, juvenile cases share participants with family and criminal cases, which is why DC Superior Court put family and juvenile in the same track as criminal (DC). Juvenile requirements use the `JV` prefix.

## Typical life of a dissolution

1. **Petition.** One spouse files, with financial disclosures and, when there are children, a proposed parenting plan. Many courts require a parenting class.
2. **Temporary orders.** Either party can ask for temporary custody, support, or use of the home while the case is pending.
3. **Custody.** The court may refer the parents to mediation, appoint a guardian ad litem, or order a custody evaluation.
4. **Resolution.** The parties settle by agreement, or the court decides at trial. The decree divides property and debt, sets custody and parenting time, and sets support.
5. **After the decree.** Either party can ask to modify custody or support when circumstances change, or to enforce the decree through contempt. These requests can come years later and reopen the case.

## Typical life of a protection order

1. **Ex parte petition.** The petitioner files without a fee, often in person, sometimes after hours. A judge reviews it the same day and can issue a temporary order.
2. **Service.** Law enforcement serves the respondent. The order goes into the state registry and the national protection order file.
3. **Hearing.** The court holds a hearing within a short time, often 14 days, and issues a final order for a set term or dismisses. The order can require the respondent to surrender firearms.
4. **After.** The petitioner can ask to extend, modify, or end the order. A violation is a crime, which starts a criminal case.

## Typical life of a dependency case

1. **Removal.** The child welfare agency removes a child and files a petition. A shelter care hearing follows within a time such as 72 hours.
2. **Adjudication.** The court decides whether the child is dependent.
3. **Disposition.** The court approves a case plan and a placement.
4. **Review.** Review hearings follow every six months or less, and a permanency hearing within 12 months.
5. **Permanency.** The child reunifies with a parent, or the court terminates parental rights and the child is adopted or placed with a guardian.

## Typical life of a delinquency case

1. **Referral.** Police refer a youth. Intake may divert the case without filing a petition.
2. **Detention.** A detained youth has a detention hearing within one or two days.
3. **Adjudication.** The prosecutor files a petition, and the court decides whether the allegations are proved.
4. **Disposition.** The court orders probation, restitution, treatment, or commitment to the youth services agency.
5. **Transfer.** The state may ask to try the youth as an adult, which moves the case to the criminal court.
6. **Sealing.** The record may be sealed when the youth reaches an age, or after a waiting period.

## Family requirements

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| FM-01 | Record relationships among participants (spouses, parents, children, and others) and which children each request concerns. | CaseParticipant, ParticipantRelationship | Domain model, ND-22 |
| FM-02 | Link all cases that involve the same family across family, juvenile, and criminal divisions, so that one judge can see them ("one family, one judge") within each viewer's access rights. | CaseRelationship, person index | ND-728, ND-733, HI-FAM |
| FM-03 | Record temporary orders that end when the final decree is entered. | Order terms, intervals | Practice |
| FM-04 | Refer parents to mediation, a parenting class, or a custody evaluation, and track completion as a deadline. | Task, Deadline | Practice |
| FM-05 | Appoint a guardian ad litem or child's attorney, and record their reports. | Appointment, Deadline | ND-496 |
| FM-06 | Record dispositions: dismissal, judgment, decree, trial, settlement, summary judgment, arbitration award, or default. | Disposition | ND-445 |
| FM-07 | Capture the terms of custody, parenting time, property division, and spousal support in the decree, by child and by party. | Order terms | ND-463, ND-498 |
| FM-08 | Record each modification of custody, parenting time, or support, and keep what was ordered originally. | Order modification | ND-464 |
| FM-09 | Reopen a closed case for a post-decree motion, and count reopenings separately. | EventDefinition | ND-414 |
| FM-10 | Order genetic testing in a parentage case, and record the result and the parentage judgment. Send it to vital records. | Order, outbox | Practice |
| FM-11 | Hide a survivor's address from the other party and the public, while still allowing service. | Restriction on contact | [Sealing](../sealing-and-public-access.md) |
| FM-12 | Record each service or evaluation ordered, for whom, when it is due and what came of it. | Order, Deadline | NODS, MD, CS-143 |
| FM-20 | Record support orders: obligor, obligee, children, amounts and frequency, start and end dates, and medical support. | SupportOrder | ND-505, ND-673 |
| FM-21 | Calculate support under the state's guidelines from income and parenting time. Keep the worksheet with the order. | Rules (configuration pack) | Practice |
| FM-22 | Link a support order to its IV-D child support case, and exchange orders and modifications with the IV-D agency. | SupportOrder, outbox | Practice |
| FM-23 | Issue an income withholding order with each support order unless an exception is found. | FormDefinition, outbox | Practice |
| FM-24 | Record the original support amount and every modification, and link each support order to its proof of service. | SupportOrder | ND-505, ND-506 |
| FM-25 | Accept enforcement motions for unpaid support: contempt, license suspension, and arrears judgments. | Matter, Order | ND-565 |
| FM-26 | Hear IV-D cases before a child support magistrate on an expedited calendar, and let a judge review the magistrate's decision. | Hearing, CaseRelationship | ND-532 |
| FM-27 | Register and enforce support orders from other states. | CaseRelationship | Practice |
| FM-28 | Prompt before support ends because a child comes of age, and record any exception such as disability or school. | SupportOrder, Deadline | FL, CS-136 |
| FM-30 | Handle adoptions as confidential cases: consents and relinquishments, home study, termination of parental rights, the final decree, and a report to vital records. | CaseTypeVersion, Restriction | DC, ND-460 |
| FM-40 | Accept protection order petitions without a fee, in person and electronically, including after hours, and route each one to a judge the same day. | Filing, Task | Practice |
| FM-41 | Issue temporary ex parte orders and set the hearing within the time the state requires. | Order, Deadline | Practice |
| FM-42 | Record the protection order's terms: protected people (including children and pets), stay-away distances, firearm surrender, and expiry. | ProtectionOrder | Practice |
| FM-43 | Send orders and their service status to law enforcement, the state registry, and the national protection order file at once. Send every change, extension, and dismissal. | Outbox | Practice |
| FM-44 | Record service by law enforcement, including service in court when the respondent attends. | ServiceRecord | Practice |
| FM-45 | Record firearm surrender and the proof filed. | Deadline, Task | Practice |
| FM-46 | Extend, modify, or dismiss an order, and keep the history. | Order modification | Practice |
| FM-47 | Show existing protection orders between the same people to the judge in any related family, juvenile, or criminal case. | Person index, CaseRelationship | ND-733 |
| FM-48 | Protect people who ask for protection online: a quick exit, drafts that expire, safe contact choices, a warning before download, and access for an advocate. | Filing, public portal | WA, CS-138 |
| FM-49 | Set a review after each order to surrender firearms. Record compliance, violations and what the court did, and alert the police. | ProtectionOrder, Deadline, Outbox | WA, SLO, CS-139 |
| FM-50 | Mark a finding of domestic violence in any type of case, and show it to the judge in related cases. | Finding, CaseRelationship | NODS, CS-140 |

## Juvenile requirements

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| JV-01 | Accept delinquency referrals from police and dependency petitions from the child welfare agency electronically, with intake review. | Filing channel, Task | HI-FAM |
| JV-02 | Use a master file per child or family to group a child's dependency, delinquency, and related cases. | CaseRelationship | ND-24, ND-728 |
| JV-03 | Identify juvenile participants and apply juvenile confidentiality rules wherever they appear, including citations. | Restriction | ND-33, ND-34 |
| JV-04 | Keep a child's statuses separately (for example, a delinquency status and a dependency status), with their histories. | Case state per case | ND-159 |
| JV-05 | Record dispositions per parent or participant: each parent may be ordered to do different things. | Order terms | ND-512 |
| JV-06 | Inquire about and record a child's possible tribal membership, notify tribes under the Indian Child Welfare Act, and track their responses and intervention. | Notice, Deadline | Practice |
| JV-07 | Appoint a guardian ad litem or court appointed special advocate, and counsel for parents and children. | Appointment | ND-496, HI-FAM |
| JV-08 | Calculate the statutory deadlines for the shelter care or detention hearing, adjudication, review hearings, and permanency hearings, and warn before each. | Deadline, `internal/calendar` | ND-756, Practice |
| JV-09 | Record diversion and informal adjustment without a petition, and dismiss on completion. | EventDefinition | ND-97 |
| JV-10 | Transfer a youth to adult court, and recognize adult cases that began as juvenile cases. | CaseRelationship | ND-685 |
| JV-11 | Seal juvenile records at the age or after the waiting period the law sets, and notify partners. | Restriction, outbox | SH-70 |
| JV-12 | Charge parents fees for services where the law allows, and track payments. | FinancialObligation | ND-88 |
| JV-13 | Issue pick-up and hold orders for juveniles and send them to law enforcement. | Warrant | ND-490–ND-493 |
| JV-14 | Issue transport orders for a detained youth. | FormDefinition, outbox | ND-507, HI-FAM |
| JV-15 | Record restitution ordered against a youth and the youth's parents. | FinancialObligation | HI-FAM |
| JV-16 | Copy one petition to a case for each sibling, and keep each child's findings and orders separate. | Case, CaseRelationship | CDL, CS-134 |
| JV-17 | Record the inquiry into tribal membership, each notice, each answer and each placement finding as fields, with a standard list of tribes. | CaseParticipant, Notice, Finding | OR, CS-135 |
| JV-18 | Exchange hearing dates, orders and placement changes with the child welfare agency in both directions. | Placement, Outbox | CCWIS, CS-137 |
| JV-24 | Assign probation or protective supervision, record conditions and compliance, and report violations to the court. | Supervision | HI-FAM, HI-PRB |
| JV-30 | Record each placement of a child: type, provider, start and end, and reason. | Placement | ND-458 |
| JV-31 | Calculate time in out-of-home placement across placements that are not consecutive. | Placement | ND-459 |
| JV-32 | Link dependency cases to related termination, adoption, and delinquency cases, and to children in foster care. | CaseRelationship | ND-460, ND-461 |
| JV-33 | Record which parent's rights were terminated, and when. | Order terms | ND-462 |
| JV-40 | Report child welfare performance measures: safety, permanency by type, both parents served, and time to adjudication, first permanency hearing, permanent placement, and termination. | Read projection | ND (child welfare measures 1–9) |
