# This project's own decisions

Requirements that come from this project's model, decisions and design documents, or that follow another requirement.

**What it contributed.** Facts the shared model has to hold, and the pilot's scope. Where a requirement cites another one, such as SH-103, look there for its published source.

- **Cited as:** Project
- **In this project:** [Domain model](../../court-domain-model.md) · [Pilot scope](../../pilot-scope.md) · [ADR 0008, pilot scope](../../adr/0008-pilot-scope.md)

## Requirements from this source (27)

### Shared requirements (2)

From [Shared requirements](../shared.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| SH-12 | Keep several addresses and contacts per person, each with a use and an effective interval, and keep their history. | [historization](../../historization.md) |
| SH-27 | Publish public calendars that exclude confidential case types and restricted participants. | [sealing](../../sealing-and-public-access.md) |

### Guardian & Conservatorship requirements (7)

From [Guardian & Conservatorship requirements](../guardianship.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| GC-01 | Accept petitions for guardianship, conservatorship, or both, for adults and for minors, by paper and e-filing. | ADR 0008 |
| GC-03 | Record the respondent (the protected person) as the subject of the case, not as an opposing party. | Domain model |
| GC-09 | Record the appointment: appointee, type (person, estate, or both), powers granted and withheld, rights the person keeps, limits, and term. Co-appointees can hold different powers. | Domain model |
| GC-23 | Route each report to an examiner or auditor, record the review result, and let the reviewer ask questions or recommend action. | Pilot scope |
| GC-25 | Keep the care plan and the person's medical and financial details confidential, while the docket entry stays public. | Pilot scope |
| GC-30 | Modify the appointment: add or remove powers, or restore some rights. Keep the earlier terms. | Domain model |
| GC-31 | Remove or accept the resignation of an appointee, and appoint a successor in the same case. | Domain model |

### Probate requirements (5)

From [Probate requirements](../probate.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| PB-03 | Record the decedent, date of death, and domicile, and keep the decedent out of party lists that expect a living litigant. | Domain model |
| PB-07 | Appoint a personal representative, record the type of letters, and issue them. Co-representatives and successors keep their own terms. | Domain model |
| PB-10 | Record creditor claims: claimant, amount, priority class, and whether the representative allowed or rejected it. Keep each claim distinct from fees owed to the court. | Domain model |
| PB-12 | Accept inventories, appraisals, and accountings as structured data and as documents, and review them as for guardianships. | GC-22 |
| PB-33 | Keep commitment cases confidential by case type. Report adjudications that restrict firearm rights where state law requires. | SH-76 |

### Civil requirements (2)

From [Civil requirements](../civil.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| CV-01 | Record claims and counterclaims by party: who asserts each, against whom, on what basis, and the relief sought. Cross-claims and third-party claims add parties to the case. | Domain model |
| CV-03 | Calculate each defendant's response deadline from that defendant's effective service date. | Domain model |

### Family and juvenile requirements (3)

From [Family and juvenile requirements](../family.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| FM-01 | Record relationships among participants (spouses, parents, children, and others) and which children each request concerns. | Domain model |
| FM-11 | Hide a survivor's address from the other party and the public, while still allowing service. | [Sealing](../../sealing-and-public-access.md) |
| JV-11 | Seal juvenile records at the age or after the waiting period the law sets, and notify partners. | SH-70 |

### Criminal and traffic requirements (3)

From [Criminal and traffic requirements](../criminal.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| CR-01 | Accept charging documents from prosecutors and arrest and booking data from police electronically, with quality-control review. | SH-101 |
| CR-59 | Report each disposition to the state criminal history repository, linked to the arrest, so no arrest is left without a disposition. | SH-101 |
| TR-09 | Report convictions, failures to appear, license suspensions, and reinstatements to the motor vehicle agency. | SH-103 |

### Attorney office requirements (3)

From [Attorney office requirements](../attorney-offices.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| AO-100 | Keep each office's work product from the court and from every other office. | Project |
| AO-101 | Let offices share one service, each experiencing it as its own, or give an office its own service and database. | Project |
| AO-107 | Use the system in Spanish, by keyboard, and with a screen reader. | Project |

### Judges' bench requirements (2)

From [Judges' bench requirements](../judges.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| JE-46 | Warn the judge of a name they may have to step aside for. | Project |
| JE-96 | Work by keyboard, at 320 pixels wide, in English and Spanish. | Project |

This page is generated by `go run ./cmd/sourcegen`. Change the requirement documents or [sources.yaml](../sources.yaml), not this page.
