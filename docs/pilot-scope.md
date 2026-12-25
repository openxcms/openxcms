# Pilot scope

The first release serves **Guardian & Conservatorship** at **one pilot court**, end to end. [ADR 0039](adr/0039-practice-expansion-alongside-the-pilot.md) permits parallel development of later practices while preserving that release order. [ADR 0008](adr/0008-pilot-scope.md) records why.

## The pilot path

Each step works through the shared engine, with nothing guardianship-specific in the engine itself.

| Step | Pilot capability | Shared concept proven |
| --- | --- | --- |
| Intake | Paper and electronic petitions, a receipt before a case exists, item-by-item clerk review | Filing, FilingItem, Task |
| Opening | Case opened on acceptance, case number assigned from the court's series | CaseEvent, CaseNumberReservation |
| Docketing | Register of actions with corrections and strikes | DocketEntry |
| Hearing | Setting, continuance, interpreter request and booking | Hearing, HearingSetting, ResourceRequest |
| Order | Signed order, appointment with granted powers and term | Order, SignatureAssertion, Appointment |
| Deadlines | Inventory and annual accounting deadlines, overdue tracking | Deadline, court calendar |
| Service and notice | Notice of hearing and of order entry, proof of service | Notice, ServiceRecord, outbox |
| Monitoring | Accountings filed against an appointment and period, examiner review | OversightReport, Task |
| Access | Confidential care plan, public docket view | Disclosure filtering, public projection |
| Money | Filing fees, fee waivers | FinancialObligation, Payment, Allocation |
| Conversion | Open guardianship cases imported from the court's legacy system | [Data conversion](data-conversion.md) |

The pilot's detailed requirements, including those designed now and built later, are in [Guardian & Conservatorship requirements](requirements/guardianship.md).

## Out of scope for the pilot

- Other practice areas, including probate decedent estates. Probate is second.
- Partner exchanges other than e-filing through OASIS ECF, if the pilot court uses an e-filing provider.
- Statewide reporting beyond what the pilot court already submits.
- Bulk sealing (designed now, built with criminal).

## Exit criteria

The pilot is complete when:

1. The pilot court runs its guardianship calendar on the system for at least one full annual accounting cycle for new appointments.
2. Converted cases reconcile with the legacy system: case counts, docket entry counts, open deadlines, and balances.
3. No guardianship-specific code exists outside `internal/domain/guardianship` and the court's configuration pack.
4. Accessibility, performance, and recovery targets in [forms and UX](forms-and-ux.md) and [operations](operations.md) are met and tested.

## Decisions the pilot court supplies

- Which event opens a case and assigns its number.
- Which delivery methods count as service.
- The forms the court mandates, and whether an SVG-generated rendition is accepted (see [forms and UX](forms-and-ux.md)).
- Recovery point and recovery time objectives.
- The legacy system and the extract it can provide.
