# Use case requirements

These documents list what courts expect a case management system to do, area by area. The requirements come from published state court procurements and national standards. Each one is restated in this project's vocabulary and mapped to the concept in the [canonical court-domain model](../court-domain-model.md) that will carry it.

The [use cases](../use-cases/README.md) follow selected processes step by step across all five areas.

| Document | Covers |
| --- | --- |
| [Shared requirements](shared.md) | Intake, case initiation, participants, scheduling, documents, orders, warrants, money, sealing and expungement, records, reporting, and partner exchanges. These apply to every practice area. |
| [Guardian & Conservatorship](guardianship.md) | Petitions for appointment, capacity evaluation, appointment and powers, monitoring, accountings, successor and termination. This is the pilot. |
| [Probate](probate.md) | Decedent estates, wills, personal representatives, creditor claims, inventories, distribution, trusts, and involuntary mental health commitments. |
| [Civil](civil.md) | General civil, small claims, landlord–tenant, service, default, judgments and their enforcement, and appeals from limited jurisdiction. |
| [Family](family.md) | Dissolution, parentage, custody, support, protection orders, and juvenile dependency and delinquency. |
| [Coverage: civil, criminal and traffic](coverage.md) | Which civil, criminal and traffic requirements are built, partly built or missing, with the evidence. |
| [Criminal](criminal.md) | Felony, misdemeanor, and traffic: charges, pretrial release and bail, warrants, pleas, sentencing, probation, restitution, and criminal history reporting. |

## How to read a requirement

Each requirement has an ID, a statement, the concept that carries it, and its sources.

| Column | Meaning |
| --- | --- |
| ID | `<AREA>-<NN>`. Areas: `SH` shared, `GC` guardianship, `PB` probate, `CV` civil, `FM` family, `JV` juvenile, `CR` criminal, `TR` traffic. IDs are stable. Retire a requirement by marking it withdrawn, not by reusing its ID. |
| Requirement | What the court must be able to do. It is stated as behavior, not as a screen. |
| Built on | The record or concept in the [domain model](../court-domain-model.md), or in this repository, that will carry it. |
| Source | Where the requirement came from, using the codes below. |

**Where behavior goes.** The [case type definitions](../case-type-definitions.md) carry court procedure as configured states, events, rules, and forms. A practice extension (`internal/domain/<practice>`) carries a legal fact only when the fact has its own identity, such as a charge, a support order, or an appointment. The engine carries neither. A requirement that names a local practice ("within 48 hours", "the clerk sends form X") belongs in a state's configuration pack ([ADR 0010](../adr/0010-state-configuration-packs.md)), not in the engine.

**Workflows.** Each practice file begins with the typical life of a case. These are composites drawn from many states. They are not one state's procedure, and a state's configuration pack defines its own.

## Sources

| Code | Source | What it contributed |
| --- | --- | --- |
| ND | North Dakota Supreme Court, *UCIS Replacement RFP 180-08-01, Attachment 4: Requirements* ([PDF](https://www.ndcourts.gov/Media/Default/court-administration/finance/case-management-system/UCIS_Replacement_RFP_180-08-01_Attachment_4.pdf)) | About 800 numbered requirements across intake, case management, participants, scheduling, documents, e-filing, reporting, disposition, judicial activity, accounting, research, interfaces, sealing, and expungement. Cited by number, such as ND-47. |
| HI | Hawaii State Judiciary, *RFP J12282, Appendix 4: Judiciary Integrated Case Management Functional Requirements* ([PDF](https://www.courts.state.hi.us/docs/financial_svcs/Solicitations/RFPs/technical_consulting/Attachment_10-Aequitas_Requirements.pdf)) | About 1,200 functions and reports for traffic, criminal, civil, appellate, and family divisions, plus jury, probation, and e-filing. Cited by prefix, such as HI-CRM or HI-PRB. |
| DC | District of Columbia Superior Court, *CMS Implementation Statement of Work*, 2019 ([PDF](https://www.dccourts.gov/sites/default/files/solicitations/J11-SOW_CMS.pdf)) | How a unified court sequences divisions: civil, small claims, landlord–tenant, tax, and probate first; then criminal with juvenile and family, because their participants overlap. |
| JTC | COSCA/NACM Joint Technology Committee, functional standards for civil (2001), domestic relations (2003), criminal (2003), juvenile (2004), and traffic (2005), and the 2017 court component model ([index](https://ncsc.org/about-us/committees/joint-technology-committee/jtc-court-technology-standards)) | The area structure these files follow. The standards are older than modern e-filing. Use them for coverage, not for design. |
| NODS | NCSC, [National Open Court Data Standards](https://www.ncsc.org/our-centers-projects/national-open-court-data-standards) | Common reporting vocabulary across the five practices, including hearings, dispositions and [guardianship monitoring](../research/nods.md). |
| GTS | NCSC, ABA Commission on Law and Aging, and National Disability Rights Network, guardianship technology standards ([SJI](https://www.sji.gov/guardianship-technology)) | Monitoring of guardianships: reports, accountings, and red flags. |
| CA | California CCMS V4 requirements and history ([research dossier](../research/california-ccms-v4/README.md)) | One statewide design covering every case category, and what a single design must handle. |
| CS | Proposals in the [survey](../research/court-systems-survey.md), where each source below is listed with its link | Accepted provisionally on December 25, 2026. A clerk or judge in each practice still has to confirm them. |
| SLO | San Luis Obispo Superior Court, California, case management requirements | Courtroom, criminal, civil and landlord–tenant detail. |
| LA, CSA, AB747, CDL, MYC | California: Los Angeles courts, State Auditor, Assembly Bill 747, dependency lawyers, and MyCitations | Unmatched dispositions, restitution, proof of service, sibling petitions, and ability to pay. |
| FL, IN, MD, MO, NE, NM, OH, OR, PA, TX, UT, WA | Court or state publications of Florida, Indiana, Maryland, Missouri, Nebraska, New Mexico, Ohio, Oregon, Pennsylvania, Texas, Utah and Washington | Practice-specific rules and reports. Another state may differ, so timing belongs in its configuration pack. |
| DAL, PHL, TSA | Dallas County, Philadelphia courts, and the Texas State Auditor | Custody lists, coordinated cases, and competency waiting times. |
| PEW, NA, CCWIS | Pew, New America, and the federal child welfare information system rule | Debt and eviction outcomes, and the exchange with child welfare agencies. |
| Practice | Common practice in U.S. state courts, stated where no single source above covers it | Marked so reviewers can verify it against the pilot court's rules. |

The procurements are public documents. Requirements here paraphrase them and add no data about real cases or people.

## Records added for these requirements

The requirements led to new records in the [domain model](../court-domain-model.md):

- **Shared** ([Enforcement, people, and court-held money](../court-domain-model.md#enforcement-people-and-court-held-money)): ParticipantRelationship, ParticipantAlert, CustodyStatus, TransportRequest, Warrant, Bond, TrustDeposit, PaymentPlan, Judgment, Writ, Exhibit, and Restriction.
- **Practice extensions** ([Practice-specific records](../court-domain-model.md#practice-specific-records)): Sentence and Supervision (criminal and juvenile), SupportOrder and ProtectionOrder (family), Placement (juvenile), and BeneficialInterest (probate).
- **Court-level** ([Court-level records](../court-domain-model.md#court-level-records)): JuryPool, JuryPanel, JurorService, FiduciaryRegistration, CitationBook, and StaffTimeEntry.

Each record lists the requirements that need it.
