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
| [Attorney offices](attorney-offices.md) | What prosecutors, defenders, and law firms expect of their own office's system, and where each requirement stands. |
| [Judges' bench](judges.md) | What judges expect of the screen they work from, and where each requirement stands. |
| [Supervision agencies](supervision.md) | What probation, parole, pretrial, diversion, and specialty court agencies expect, and where each requirement stands. |
| [User interface](ui.md) | What the screens must do for the people who use them, ranked by priority, and where each requirement stands. |

## How to read a requirement

Each requirement has an ID, a statement, the concept that carries it, and its sources.

| Column | Meaning |
| --- | --- |
| ID | `<AREA>-<NN>`. Areas: `SH` shared, `GC` guardianship, `PB` probate, `CV` civil, `FM` family, `JV` juvenile, `CR` criminal, `TR` traffic, `AO` attorney offices, `SV` supervision agencies, `JE` judges' bench, `UI` user interface. IDs are stable. Retire a requirement by marking it withdrawn, not by reusing its ID. |
| Requirement | What the court must be able to do. It is stated as behavior, not as a screen. |
| Built on | The record or concept in the [domain model](../court-domain-model.md), or in this repository, that will carry it. |
| Source | Where the requirement came from, using the codes in [Sources](sources/README.md). |

**Where behavior goes.** The [case type definitions](../case-type-definitions.md) carry court procedure as configured states, events, rules, and forms. A practice extension (`internal/domain/<practice>`) carries a legal fact only when the fact has its own identity, such as a charge, a support order, or an appointment. The engine carries neither. A requirement that names a local practice ("within 48 hours", "the clerk sends form X") belongs in a state's configuration pack ([ADR 0010](../adr/0010-state-configuration-packs.md)), not in the engine.

**Workflows.** Each practice file begins with the typical life of a case. These are composites drawn from many states. They are not one state's procedure, and a state's configuration pack defines its own.

## Sources

[Sources of the requirements](sources/README.md) explains every code in the Source column. Each source has its own page: what it is, a link to it, how much of it was read, and every requirement that cites it.

The pages are generated from the requirement documents and [sources.yaml](sources.yaml). After you add, change or withdraw a requirement, run `go run ./cmd/sourcegen`. A code that `sources.yaml` does not list is an error, so add the source first.

## Records added for these requirements

The requirements led to new records in the [domain model](../court-domain-model.md):

- **Shared** ([Enforcement, people, and court-held money](../court-domain-model.md#enforcement-people-and-court-held-money)): ParticipantRelationship, ParticipantAlert, CustodyStatus, TransportRequest, Warrant, Bond, TrustDeposit, PaymentPlan, Judgment, Writ, Exhibit, and Restriction.
- **Practice extensions** ([Practice-specific records](../court-domain-model.md#practice-specific-records)): Sentence and Supervision (criminal and juvenile), SupportOrder and ProtectionOrder (family), Placement (juvenile), and BeneficialInterest (probate).
- **Court-level** ([Court-level records](../court-domain-model.md#court-level-records)): JuryPool, JuryPanel, JurorService, FiduciaryRegistration, CitationBook, and StaffTimeEntry.

Each record lists the requirements that need it.
