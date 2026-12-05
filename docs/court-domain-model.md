# Canonical court-domain model

A **court** exercises authority in a **jurisdiction**, offers configured **case types**, and maintains the official record of each **case**. A case type describes what the court permits. A case records what actually happened, to whom, when, and under whose authority. Criminal, civil, family, probate, and guardianship and conservatorship proceedings share this structure.

This is a logical model for a state court CMS. Entity names and relationships are the contract for future implementations. Example states, event names, role labels, and deadlines belong to local configurations.

## Model at a glance

```text
Court
├── Jurisdiction assignments        where and over which matters the court acts
├── Case types available there
│   └── Case type version
│       ├── States                  stages a case can occupy
│       ├── Events                  permitted actions and transitions
│       ├── Rules                   conditions, authority, and effects
│       └── Forms                   inputs, templates, and versions
└── Cases on the court's docket
    ├── Parties and other participants
    ├── Attorneys and appearances
    ├── Charges, claims, and requests for relief
    ├── Case events and docket entries
    ├── Hearings and settings
    ├── Documents and versions
    ├── Filings, review decisions, and service
    ├── Orders and dispositions
    ├── Tasks
    ├── Deadlines
    ├── Financial obligations and payments
    ├── Warrants, bonds, and court-held money
    ├── Judgments and writs
    ├── Exhibits
    ├── Restrictions (sealing and expungement)
    └── Audit trail
Court-level records                 jury, fiduciary registry, citation books, staff time
```

## Court authority and configuration

| Record | Identity, relationships, and meaning |
| --- | --- |
| Court | Stable court ID, official name, state or territory, divisions, locations, and calendars. A courthouse is a location. A move between courtrooms changes the hearing setting. |
| Jurisdiction | ID, territorial scope, subject-matter scope, and legal authority. A court can exercise several jurisdictions. A jurisdiction can apply to several courts. Each court–jurisdiction assignment has effective dates. |
| CaseType | Stable code, practice area, and local title, such as “Estate administration.” Multiple courts can adopt the same type. An adoption selects a court, a jurisdiction it exercises, and the effective case type version for new cases. |
| CaseTypeVersion | Immutable published definition with an effective interval, initial state, states, event definitions, rules, forms, typed fields, and role and code lists. A court can adopt a state definition with permitted local variations. Resolve the variations into one identifiable version before use. |
| StateDefinition | Code scoped to the version, local display name, and meaning. A case occupies one case-level state at a time. Counts, hearings, and appointments retain independent statuses. |
| EventDefinition | Code, allowed source states, resulting state or “keep current,” permitted actor roles, input form and guard rules, and ordered effects. Creation may have an empty source state. Examples of effects include making a docket entry or opening a review task. |
| RuleDefinition | Code, authority or policy reference, inputs, condition, and result. A result might require a document, restrict disclosure, calculate a due date, or route work to a clerk. Retain the version used to make a decision. |
| FormDefinition | Form code, edition, field definitions and validation, template reference, and mapping to case or filing data. Retain submitted values and the exact document version produced from them. Event-specific field bindings identify readable, writable, and required inputs for each authorized role. Validate those bindings again when the event is submitted, including input from an API. |

The court selects the applicable adoption when opening a case. Reject ambiguous effective versions for the same court, jurisdiction, type, and date. An existing case pins its definition. Applying a revision to an open case requires an explicit migration event with the old and new versions, the state and field mapping, and the effective date. Historical events keep the definitions under which they occurred. A newly effective access restriction can still govern present-day disclosure of an older record.

## The case record

Each case has a stable internal ID, the court and jurisdiction assignment, the case type version, a caption, a current state, and an opening date. Court-issued case numbers carry an issuing authority and numbering series. A CaseNumberReservation holds a number in its issuing series, with reservation time, status, and optional assignment to one case. A number can be assigned once in that series. A reservation does not count as an opened case. Retain earlier and imported numbers as aliases. References between records use internal IDs, so renumbering a case preserves its history.

Unless otherwise specified, a case can have zero or more records of each kind below. Each case-owned record belongs to exactly one case. Courts own pre-case intake, number reservations, filing groups, and joint sittings. The case-specific filings and settings link back to that shared work. A typed CaseRelationship can link two distinct cases for consolidation, transfer, or related proceedings. Each retains its own docket and access decisions. For a shared order, link the same signed version to an explicitly authorized entry on each affected docket.

| Record | What the court tracks |
| --- | --- |
| Party and CaseParticipant | A Party identifies a person, organization, or other legally recognized subject. A CaseParticipant assigns one party a role in one case over an effective interval. One party can serve in several roles. A case can concern a child, decedent, or protected person without treating that person as an opposing litigant. Keep case-specific names, service contacts, and protected addresses with the participation. |
| Attorney and Appearance | An Attorney references a person and their admissions by issuing authority. One Appearance links an attorney to one represented participant, with scope, effective dates, and entry or withdrawal event. Co-counsel and attorneys representing several parties have multiple appearances. Self-representation requires no attorney record. |
| JudicialAssignment | Links a judge or judicial officer to a case, assignment role, and interval. Substitution preserves the officer who signed an earlier order. An authenticated account acting for an office is recorded separately from the office or case role. |
| Matter and Disposition | A Matter is an independently decidable issue. A Charge identifies a count, accused participant, statute and edition, and alleged conduct date. A Claim identifies the asserting participants, respondents where applicable, legal basis, and relief sought. A petition can request relief without a respondent. A Disposition identifies the affected matter and participants, outcome, deciding order or event, and effective date. Amended counts and claims reference their predecessors. |
| CaseEvent | An occurrence of one EventDefinition with actor, case sequence, occurrence and recording times, prior and resulting states, and affected record IDs. It can record an action that leaves the case state unchanged. |
| DocketEntry | An official entry in the case's register of actions. Carries a per-case entry number, entry date, legally effective date where applicable, text, originating event, and optional links to filing items, orders, and exact document versions. A minute entry can stand without a file. A correction or authorized strike links to the original entry. A strike records its authority and retires the pending work that the applicable rule associates with that entry. |
| Hearing and HearingSetting | A Hearing identifies the proceeding, matters to be heard, participants, and outcome. A setting records calendar, local date and time, time zone, location or remote venue, assigned officer, and resource reservations such as interpreter, language, and reporter. A continuance preserves the former setting and its disposition and creates a new setting. A calendar session can list many separate hearings. For matters heard together, one JointSitting identifies the actual shared slot and links its case-specific settings. Record attendance, outcome, and any continuance per case. A ResourceRequest records an outstanding need such as an interpreter for a participant and language. A reservation links a resource to the setting or joint sitting it will cover. On rescheduling, retain the old booking and check coverage for the new time. |
| Document and DocumentVersion | A Document identifies a logical instrument, its type, and title. Each immutable version identifies content by storage reference, media type, digest, creation time, and provenance. Signed, filed, and redacted renditions link to their sources. A docket entry, filing item, or proof of service identifies exactly which version it used. A SignatureAssertion identifies a signed version, signer, method, and any recorded verification results. Verification applies to that version. |
| Filing and FilingItem | A Filing records a submission to a court, filer, represented party if any, channel, receipt identifier, submission and receipt times, intended case type or existing case, and optional prior filing ID for resubmission. Its items identify lead or supporting documents, their order, and any parent item. Preserve each item's review result, reason, reviewer, and time. Initiating filings and their documents can exist under court intake before a case number exists. |
| FilingGroup | A submission to several existing cases can group one Filing per target case. Record the selected case IDs at submission, group request ID, and filer. Each target has independent authorization, review, docketing result, and service list. The group receipt identifies the case-specific outcomes. Reconciliation operates on the original targets using current authority. |
| DocketingAttempt | Links the reviewed filing items and their reviewed versions to a request for entry. Track acknowledgment, terminal recording result, reason, and resulting entries if accepted. Review can accept a filing that the record system subsequently rejects. The intake receipt continues to identify the submission. |
| Notice | Communication triggered by a filing, order, setting, or deadline. Track purpose, recipient, channel, and delivery attempts. If delivery has legal effect under court policy, link the evidence to a ServiceRecord. |
| ServiceRecord | A service attempt for specified document versions and one legal target, with actual delivery recipient (which can be counsel or an agent), method, destination as used, actor, attempt time, result, effective service date when established, and proof. A failed delivery and later successful service are separate attempts. Mere transmission or a reminder does not establish service. |
| Order | Judicial direction with issuing officer, affected matters and participants, terms, and any signed document version. Track issuance, entry, service, and effectiveness separately. A modification identifies the earlier order and which terms it changes. An order can decide one issue while other issues remain pending. |
| Task | An assignable unit of work, such as clerk review. Records the triggering filing or event, work queue, assignee, status, and completion. Intake tasks can belong to a filing before a case opens. |
| Deadline | A legal or administrative obligation with responsible participant or office, triggering event, due date or instant, calculation rule and calendar versions, status, and satisfaction event. Retain the original calculation when an order extends or suspends the obligation. Several tasks can contribute to one deadline. |
| FinancialObligation, Payment, and Allocation | An assessed fee, fine, or other obligation identifies its authority, debtor, amount, and currency. A payment records payer, amount, currency, receipt, and settlement status. Allocations apply settled funds to obligations, supporting partial and split payments. Waivers reduce the obligation by recorded adjustment. Refunds and reversals reference the original transactions. |
| AuditEntry | Restricted chronological evidence of an action, including actor or system identity, authority, time, target, operation, outcome, and correlation ID. Case, pre-case filing, and configuration actions have identifiable targets. Authorized record changes preserve before/after version references. Audit entries can also record access to sealed material. |

## Enforcement, people, and court-held money

These records apply to several practice areas, so they are shared, not practice extensions. Each belongs to one case unless it says otherwise. The [use case requirements](requirements/README.md) that need each are listed in the last column.

| Record | What the court tracks | Requirements |
| --- | --- | --- |
| ParticipantRelationship | A typed link between two participants (spouse, parent of, child of, guardian of) with an effective interval and its source (pleading, finding, or order). Relationships between people are facts about participants in a case; the person index links the same person across cases, and neither replaces the other. | FM-01 |
| ParticipantAlert | A warning about a participant (security risk, violence, gang involvement, suicide risk, weapons, domestic abuse) with its source, the role that raised it, an effective interval, and who may see it. The alert is shown wherever the participant appears to authorized users, and is never part of the public record. | SH-14, CR-76 |
| CustodyStatus | Whether a participant is in custody, the facility, and the interval, from booking, commitment, and release information. A historized attribute of the participant. | SH-17 |
| TransportRequest | A request that a facility bring a person in custody to a hearing setting, with the facility, the setting, its status, and the order that requires it. Rescheduling the setting reissues the request. | SH-28, JV-14 |
| Warrant | A court's command to bring a person before it: type (arrest, bench, body attachment, juvenile pick-up and hold), the subject participant, the issuing order and judge, the reason, any bail amount set in it, and its status (requested, issued, served, recalled, quashed, expired) with the time and authority of each change. Issuance, recall, and service are events, and each issues or cancels its registry entry through the outbox. The interval a warrant was outstanding can be excluded from case age and speedy trial time. | SH-40–SH-43, CR-30–CR-34, JV-13 |
| Bond | Money or a promise posted as security: purpose (bail, cost bond, appeal or supersedeas bond, fiduciary bond), type (cash, surety, property, personal recognizance), amount, the participant it secures, the poster and surety, the person to whom it is returned, liens against it, and its conditions. Status changes (posted, forfeited, forfeiture set aside, exonerated, transferred, applied) are events. Cash moves only through ledger entries: applying bail to fines is an Allocation, and transferring it to another case is a pair of ledger entries. | SH-55, CR-20–CR-26, PB-08, GC-43, CV-51 |
| TrustDeposit | Money the court holds for a case and does not own: a minor's settlement, rent paid into court, an estate share, or a deposit. Records the beneficiary, the depositing order, the account (and whether it earns interest), the earliest release date, and the releasing order. Balances live in the ledger as a liability account per deposit. Unclaimed deposits follow the escheat workflow. | SH-56, CV-21, CV-41, GC-44, PB-34 |
| PaymentPlan | An arrangement for a debtor to pay obligations in instalments: the obligations it covers, the schedule, the approving authority, and its status. A missed instalment is a Deadline whose miss can trigger a notice, a show-cause hearing, or a warrant request, as the case type's rules say. | SH-53 |
| Judgment | A money or property judgment: the deciding order, the creditors and debtors and each debtor's liability (joint and several or separate), principal, costs, fees, interest rate history, entry date, and expiry. Satisfactions (partial or full, per debtor) and renewals are events. A judgment can be transcribed to another court, registered from another state, or created from unpaid criminal obligations; a CaseRelationship links it to its source, and a payment on either side reduces both through Allocations. | CV-30–CV-40, CR-62, FM-25 |
| Writ | A post-judgment or possession command to an officer: type (execution, garnishment, possession, restitution of premises), the judgment or order it enforces, the target and garnishee, issuance date, and the officer's return with amounts collected or property delivered. | CV-22, CV-33 |
| Exhibit | An item offered or received in a proceeding: number, description, the offering participant (its owner), the hearing, whether it was admitted, its custodian and location, and its final disposition (returned, destroyed, or transferred) with the authority. A documentary exhibit links to its DocumentVersion. | SH-34 |
| Restriction | A sealing, confidentiality, or expungement decision: kind (seal, confidential, expunge), scope (whole case, a count, a participant's part, a document, or a field), authority, interval, and whether partners are notified. A case type can impose a restriction by default (juvenile, adoption, commitment). Expungement removes the record from every read path, including the person index, while statistics keep an anonymous count. See [sealing](sealing-and-public-access.md). | SH-70–SH-76, CR-80, JV-11 |

## Practice-specific records

The engine routes and records work through configured events. A practice extension gives a legal fact a stable identity when it can change independently or must be reported across cases. The following are illustrative profiles that a state can refine.

| Practice | Distinct facts and relationships | Example path through the shared engine |
| --- | --- | --- |
| Criminal | Charge by accused and count, plea and finding per charge, sentence terms tied to the disposition. Preserve the cited law and the charge as originally filed. | A charging instrument opens two counts. At arraignment the clerk records separate pleas. A later order dismisses one count. The other remains pending. |
| Civil | Claims and counterclaims by party, requested remedies, judgments against specific parties, and amounts awarded. | A complaint opens the case. Service on each defendant starts the applicable response clock. A judgment resolves one claim and identifies the parties bound. |
| Family | Relationships among participants, children affected by each request, effective intervals for parenting or support terms, and modifications to particular terms. | A petition concerns two children. A temporary order applies to one child. A later hearing changes that child's schedule and preserves the original order. |
| Probate | Estate and decedent, personal representative appointments, inventories, creditor claims, accountings, and distribution orders. An estate asset or creditor distribution is distinct from a fee paid to the court. | An appointment order authorizes a representative. An inventory is filed. The court resolves a creditor claim and later approves distribution and discharge. |
| Guardian & Conservatorship | An Appointment connects an appointee to a protected person, appointing order, granted powers, limits, and term. An OversightReport identifies the appointment, reporting period, report type, filing, and review outcome. Co-appointees can have different authority over personal decisions and property. | A court grants limited property powers, orders periodic accounts, and opens review deadlines. Replacing the conservator ends that appointment and starts a successor's term in the same case. |

The practice extensions also carry these records:

| Practice | Record | What the court tracks | Requirements |
| --- | --- | --- | --- |
| Criminal | Sentence | The sentence on one count of one defendant: components (incarceration, probation, fine, fee, restitution, community service, treatment, electronic monitoring), each imposed, stayed, or suspended, concurrent with or consecutive to others, with credit for time served and any enhancements or mandatory minimum applied. A modification (resentencing, revocation, appeal result) is a new version that references the one it changes and says whether it imposes a new sanction or executes a stayed one. A data entry correction is a correction, not a modification. Pardons, commutations, and vacated sentences are events. | CR-50–CR-60 |
| Criminal, juvenile | Supervision | Probation or protective supervision ordered on a case: the ordering sentence or disposition, the supervising office and officer (with assignment history), conditions linked to the counts they relate to, compliance records (reports, drug tests, treatment, community service), risk and needs assessments, transfers to other jurisdictions, and discharge. A violation report opens a Matter for the revocation hearing. Supervision records not on the court's own staff come through an exchange. | CR-70–CR-76, CR-83, JV-24 |
| Family, juvenile | SupportOrder | An order to pay child, spousal, or medical support: obligor, obligee, the children covered, amount and frequency, start and end, the guideline worksheet used, any IV-D case number, and income withholding. Modifications are new versions that keep the original. Arrears become a Judgment when ordered. | FM-20–FM-27 |
| Family | ProtectionOrder | Temporary or final protection: petitioner, respondent, the protected people (including children and animals), its terms (stay away, no contact, vacate, firearm surrender), effective and expiry times, and its service status. Extensions and modifications are new versions. Each version and its service status are sent to the state registry and national file through the outbox. | FM-40–FM-47 |
| Juvenile | Placement | Where a child lives while under the court's jurisdiction: placement type, provider, start and end, and reason. Placements need not be consecutive, so time in out-of-home care is the sum of their intervals. | JV-30–JV-33 |
| Probate | BeneficialInterest | An heir's, devisee's, or beneficiary's share in an estate or trust, as a fraction, amount, or specific asset, with its source (will, intestacy, or order). Distribution orders and receipts refer to it. | PB-04, PB-15 |

Probate and protective proceedings can share Appointment and accounting records. Each appointment identifies its subject, whether an estate or protected person. The order controls which powers the appointee may exercise. California's limited conservatorship guidance supplies an example of separately granted powers, confidential care plans, and estate accountings. The case type supplies the local terminology, forms, and reporting interval. [California Courts guidance](https://www.selfhelp.courts.ca.gov/responsibilities-and-duties-limited-conservator)

## Court-level records

These belong to a court, not to a case.

| Record | What the court tracks | Requirements |
| --- | --- | --- |
| JuryPool, JuryPanel, and JurorService | A pool built from source lists for a term; panels drawn from it for a trial or grand jury; and each person's service: summons, questionnaire answers, excusal or postponement with reason, attendance, panel moves, and payments (mileage and per diem through the ledger). A panel links to the hearing setting it serves, and the trial's outcome and cost are reported per panel. | SH-90–SH-95 |
| FiduciaryRegistration | A professional guardian's, conservator's, or fiduciary's certification: the person or organization, credential, training, background check, and status with its interval. Each Appointment can reference the registration it relied on, which gives one view of all of a fiduciary's appointments. | GC-12 |
| CitationBook | A numbered range of paper citations issued to an officer or agency, with issue and return dates, so a filed citation's number can be checked against its book. | TR-05 |
| StaffTimeEntry | Time a judge, reporter, or clerk spent, by case category and activity, for weighted caseload studies. It may be sampled for a study period rather than kept continuously. | SH-82 |

## Worked example — a clerk accepts a petition for appointment

Assume a fictional court has adopted version 3 of a protective-proceeding case type. It opens cases on acceptance, permits paper intake, and treats the care plan as confidential. Its initial case state is `pending`. The following identifiers show how the records join.

| Action | Records and effects |
| --- | --- |
| Receive the petition | Intake assigns receipt `F18` to a paper filing. Its items point to petition version `D20.1` and care plan `D21.1`. A review task points to `F18`. The filer can obtain the receipt before a case exists. |
| Accept and enter | The clerk records a review decision on each item. The configured opening event creates case `C42` in `pending`, links `F18`, and records the petitioner, proposed appointee, and protected person. Docket entry 1 references the accepted petition. Access to the care plan and its metadata follows its restriction. If intake returns the entire filing, the filer retains the receipt and reasons and can submit a linked correction. |
| Hear and decide | The clerk sets hearing `H7` and reserves an interpreter. After the hearing, the judge signs order `O4`. Entry of the order creates docket entry 2, records the appointment and granted powers, and moves `C42` to `under_supervision` under version 3. |
| Monitor the appointment | The order requires an accounting for a specified period. The court records the obligation as deadline `L9`, including its trigger and calculation. A service attempt identifies the served version of `O4` and its recipient. Filing the accounting links a report to the appointment and period. Its review task and the next reporting period have their own identities. |

For the third step, the event definition authorizes an entering clerk, requires the signed order and named appointee, allows `pending → under_supervision`, and declares the docket, appointment, and deadline effects. The resulting CaseEvent records the clerk, the transition, the version used, and the affected IDs. The order independently identifies the judge as its signer.

## Rules that preserve the record

1. **Commit a transition once.** Resolve the pinned definition, authorize the actor in the case, check the expected case revision, and evaluate guards. Commit the event, new state, local effects, and audit reference together. Deduplicate retries by submitting authority and request ID. Reuse of an ID with different content is a conflict. Record any required outgoing notification in the same commit. Deliver it after commit and track attempts independently.
2. **Keep the three histories distinguishable.** The case event history explains workflow. The docket establishes what the court entered. The audit trail accounts for who performed or accessed an operation. Reading a sealed order can generate an audit entry without generating a case event or docket entry. Preserve corrections, superseding instruments, and their authority subject to applicable retention or destruction orders.
3. **Apply access at the point of disclosure.** Evaluate court, role, case relationship, target record or field, effective restriction, and authorized exceptions. A sealing or unsealing decision records scope, authority, and interval. Filter docket text, search results, calendars, exports, and notifications as well as document downloads. A public rendition has its own version and disclosure decision. A related case or a former appearance alone confers no access.
4. **Preserve the court's clock.** Record instants with offsets and the court calendar's time zone. Keep date-only obligations as local dates. Distinguish submission, receipt, acceptance, and legally effective filing time. A clerk can docket on a later day with an earlier effective filing date when authorized. A calendar or rule change must be traceable wherever it changes an existing due date.
5. **Reconcile money by obligation.** Use exact amounts in a single currency per allocation. Net applied funds cannot exceed available settled funds or the outstanding obligation. A payment callback replay cannot create another receipt. Track any unapplied balance and link every adjustment to its authority.

## Exchange and application boundaries

Application use cases such as receive filing, enter order, continue hearing, and record payment enforce the same rules for the clerk's screen, paper intake, and partner APIs. They depend on domain records and interfaces for storage, identity, calendars, payments, and delivery. ECF XML, legacy codes, database rows, and screen forms are translated at those boundaries.

| OASIS ECF 5.0 operation | Canonical interpretation |
| --- | --- |
| `GetPolicy` | Publish the court's effective filing policy, supported operations, and code lists. Keep exchange policy versions identifiable alongside case type versions. |
| `ReviewFiling`, `NotifyFilingReviewComplete` | Translate the submission into a Filing and FilingItems. Correlate the acknowledgment with its court filing ID. Send the final result on clerk rejection, court-approved cancellation, or receipt of the recording outcome, as applicable. |
| `RecordDocketing`, `NotifyDocketingComplete` | Send reviewed items to the court record and correlate completion with the case and resulting docket entries. Persist docketing status independently of review. |
| `ServeFiling`, `ServeProcess` | Map the requested service and exact documents to recipients. Record attempt, result, and any returned proof under the appropriate service procedure. |
| `GetCase`, `GetDocument` | Return the case projection or document rendition authorized for the requester. |

An ExchangeDefinition identifies the partners, direction, edition and profile, triggering business event, code mappings, disclosure rules, and expected response. For example, a criminal disposition exchange identifies the affected count, outcome, and any sentence on that count. An exchange record references that definition, the sender’s message ID, original request ID when responding, transaction ID, local record references, and outcome. Scope attachment IDs to their message transmission. Preserve external identifiers with their issuing system. Map explicit external case type and category codes to the court's adopted type. A civil XML augmentation can carry a locally classified guardianship filing. Record unknown codes for reconciliation before applying an ambiguous action. These mappings identify integration points. Wire conformance requires validating the selected profile, XML schemas, code lists, and message sequences. [OASIS ECF 5.0 Committee Specification 01, §§3–6](https://docs.oasis-open.org/legalxml-courtfiling/ecf/v5.0/cs01/ecf-v5.0-cs01.html)

## How the sources shaped the model

The [detailed source digest](reference-systems.md) traces the workflow evidence behind these decisions and includes one worked check for each source.

| Public material | Observation | Decision for this CMS |
| --- | --- | --- |
| DAWSON, U.S. Tax Court | Petition intake, fee payment tied to a docket number, consolidation, and sealing are documented court workflows. Its architecture places entities and use cases inside the application boundary. | Use stable cases and linked dockets, scoped restrictions, and common use cases across intake channels. [Court workflow FAQ](https://www.ustaxcourt.gov/dawson-faqs-case-management/) · [DAWSON architecture](https://github.com/ustaxcourt/ef-cms/blob/staging/docs/clean-architecture.md) |
| HMCTS Core Case Data | The configuration generator defines events with state transitions, grants, callbacks, and required fields. The data store handles case records and workbaskets. | Put permissible transitions, roles, and forms in a published case type version. Store occurrences and assigned work against individual cases or filings. [CCD configuration examples](https://github.com/hmcts/dtsse-ccd-config-generator) · [CCD data store](https://github.com/hmcts/ccd-data-store-api) |
| Federal Courts Software Factory, Open Case Filing System | The project describes itself as under construction. Its feature outline proposes filing receipts, a case timeline, and judicial assignments. | Give a submission its own receipt, retain assignment intervals, and build the timeline from dated case records. These are design inputs from the prototype. [OCFS repository](https://github.com/federal-courts-software-factory/open-case-filing-system) · [Feature outline](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/FEATURES.md) |
| OASIS LegalXML Electronic Court Filing | The specification separates filing review, docketing, callbacks, service, and policy discovery. A filing can carry lead and connected documents with review information. | Identify filing items and review results individually. Retain message correlation across receipt, clerk review, docketing, and service. [ECF 5.0, §§3.2, 4.1, 5 and 6.1](https://docs.oasis-open.org/legalxml-courtfiling/ecf/v5.0/cs01/ecf-v5.0-cs01.html) |
| California CCMS V4 | The Judicial Council design called for multiple case categories, interpreter and reporter scheduling, statewide reporting, and justice-partner exchanges. The State Auditor documented conversion and partner-readiness risks. The Council later halted V4 deployment. | Model hearing resources explicitly. Map versioned local codes to statewide reporting categories while preserving original values. Retain legacy identifiers and source provenance, reconcile converted dockets against court records, and validate partner exchanges court by court. [V4 design, attachment 1, p. 25](https://courts.ca.gov/sites/default/files/courts/default/2024-10/jc-20120327-iteme.pdf#page=25) · [State Auditor report 2010-102](https://information.auditor.ca.gov/pdfs/reports/2010-102.pdf) · [Deployment decision](https://information.auditor.ca.gov/reports/responses/2010-102/33) |
