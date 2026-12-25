# UC-08. Appoint a conservator, from petition to letters

- **Complexity:** Complex: the pilot's central process. Five people, a case opened through the case engine, a fee, service on the respondent, a hearing, a signed order that changes the case's state, and deadlines that follow.
- **Practice area:** Guardianship and conservatorship (the pilot, [ADR 0008](../adr/0008-pilot-scope.md)).
- **Actors:** Petitioner (who proposes a conservator), the respondent (the protected person), clerk (Rosa Okafor), hearing coordinator (Daniel Whitfield), judge (Celia Moreno).
- **Goal:** Appoint a conservator of the estate for an adult who can no longer manage their finances, and put the conservator under the court's supervision.
- **Requirements:** GC-01, GC-03, GC-04, GC-05, GC-08, GC-09, GC-10, GC-11, and GC-20 ([guardianship requirements](../requirements/guardianship.md)).

## Before you start

- The court has published its case type for conservatorship of the estate (the fictional `GC-CONS-ESTATE`, version 3), with its events, roles, and powers ([case type definitions](../case-type-definitions.md)).
- The petitioner knows the respondent's address and the estate's approximate value.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Petitioner | On the court forms page, chooses **Ask for a guardian or conservator** (`GC-PETITION-PACKET`). | Opens the petition, the citation, and an optional request to waive the filing fee. |
| 2 | Petitioner | Fills in the respondent, the proposed conservator, the appointment asked for (conservator of the estate), the estate's estimated value, and the reasons. | Shared answers fill the citation too: the respondent's name and address are typed once. |
| 3 | Petitioner | Attaches the physician's declaration as a PDF, and submits. | Uploads the PDF first and verifies its SHA-256 on both sides ([ADR 0020](../adr/0020-filing-attachments-and-form-documents.md)). Then `filing.submit`: the API queues the command, and the processor records the filing on the primary. The receipt arrives over the websocket. |
| 4 | Clerk | Opens the filing in intake and chooses **Assign to me**, then **Issue documents**. | `filing.issue`: assigns case number `GC-…`, sets the hearing on the citation three weeks out, and issues the citation and a draft appointment order "Generated for signature". |
| 5 | Clerk | Chooses **Accept** (Ctrl+Enter). | `filing.accept` runs the case type's opening event, `open_on_acceptance`, in the engine. It records the respondent as the subject of the case, not an opposing party (GC-03), and the petitioner and proposed conservator as participants, each with an address of record for notices. It dockets the petition, citation, and declaration, and makes the care plan confidential under the case type's rule. It assesses the first paper fee against the petitioner, and opens a task in the probate clerks' queue: "Set hearing on petition". All of this is one primary transaction. |
| 6 | Clerk | Takes the filing fee at the counter. In Payments, chooses **Record payment** with cash. | `payment.record`: issues receipt `R-YYYY-NNNNNN` and applies the payment to the fee in the double-entry ledger ([ADR 0031](../adr/0031-court-ledger-fees-waivers-and-payments.md)). |
| 7 | Hearing coordinator | From the task, sets the hearing at the setting on the citation. | `hearing.set`. The hearing appears on the judge's calendar and on the case. |
| 8 | Clerk | Records personal service of the citation on the respondent. | `service.record` with the method, date, and server (GC-05). The notices to participants go out through the transactional outbox and the delivery worker ([ADR 0032](../adr/0032-notices-service-archival-documents-and-signed-orders.md)). |
| 9 | Judge | Opens the hearing from the calendar, then **Sign an order**. | Opens the order page with the court's draft from the filing, and the case number and judge filled in. |
| 10 | Judge | Completes the order after the hearing: findings, the conservator appointed, the powers granted (manage income and accounts, sell real property with approval), the rights the respondent keeps, and the bond. Reads the signing statement and signs. | `order.sign`, after a fresh sign-in. The processor sets the case number, judge, and date itself, stamps "/s/ Celia Moreno" with the date and time, and stores the `.form` and its PDF/A archival copy. |
| 11 | Clerk | Chooses **Enter order**. | `order.enter` runs the event `enter_appointment_order`. Its guard requires a signed order, at least one appointee, and powers from the case type's code list. Powers the order maps to `manage_bank_accounts` and `sell_real_property` pass. The case moves from *pending* to *under supervision*. The versioned use case `guardianship.CreateAppointment` records the appointment (GC-09), and the first annual accounting is due under the case type's rule (GC-20). A notice of the order goes to the petitioner, the conservator, and counsel. |
| 12 | Conservator | A year later, files the annual account. | See UC-06. |

## What can go differently

- **The petitioner asks to waive the fee.** The request is part of the packet. Issuing also generates the fee waiver order, and the judge signs it on the order page (**Sign an order on a request to waive court fees**). The clerk enters the signed order and applies any granted relief to the covered fees (UC-04).
- **The guard refuses the order.** For example, no appointee is named. The outcome is `rejected` with the reason, and the case stays *pending*. The judge corrects the order and signs again.
- **The clerk returns the petition.** For example, the respondent's address is missing. `filing.return` with a reason sends the petitioner a notice. No case is opened and no case number is used.
- **The respondent objects.** The objection is filed into the case and docketed, and the judge hears it at the hearing.
- **A minor needs a guardian now.** The California packets **Ask for a guardian of a minor** and **Ask for a temporary guardian of a minor now** issue the notice of hearing, the order, and letters with the filing.
- **The conservator is replaced later.** The case type's `substitute_conservator` event, from a substitution order, keeps the earlier appointment's terms (GC-30, GC-31).

## Result

A case of type conservatorship of the estate, in state *under supervision*. Its record holds:

- the participants, with the respondent as the subject of the case;
- the petition, citation, declaration, and signed order on the docket, each as an immutable document version with its SHA-256;
- the paid fee and its receipt in the ledger;
- the hearing;
- the appointment with its powers;
- the first accounting deadline.

Each change is a `case_event` with its `audit_entry`, written in the same transaction as the new state.

## Behind the scenes

[Court domain model](../court-domain-model.md), [case type definitions](../case-type-definitions.md), [forms](../forms.md), [ADR 0023](../adr/0023-case-commands-through-the-engine.md) (case commands through the engine), [ADR 0024](../adr/0024-gateway-and-filing-intake-on-the-write-path.md), [ADR 0025](../adr/0025-filing-into-open-cases-review-issue-docket-hearing.md), and [ADR 0032](../adr/0032-notices-service-archival-documents-and-signed-orders.md).

## Try it

At https://openxcms.org/try/forms/, file **Ask for a guardian or conservator**, choosing a conservator of the estate. Then:

1. Open the workspace as **Clerk** to assign, issue, and accept it.
2. As **Probate examiner**, who also holds the hearing coordinator role, set the hearing.
3. As **Judge**, sign the order.
4. As **Clerk**, enter it.

## Not built yet

- Letters of conservatorship are not issued after the order (GC-10, GC-11). The acceptance, oath, and bond are not tracked either.
- Notice of hearing to relatives entitled to notice (GC-04), and the appointment of counsel or a court visitor (GC-06).
- Reminders before the accounting is due, and escalation when it is overdue (GC-20, GC-21).
- Assigning the case to its judge when the case opens is in progress.
