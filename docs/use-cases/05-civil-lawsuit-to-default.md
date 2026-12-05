# UC-05. Start a civil lawsuit, serve it, and ask for a default

- **Complexity:** Medium: four filings over several weeks, two parties, a summons the clerk issues, and a deadline to respond.
- **Practice area:** Civil.
- **Actors:** Plaintiff (Avery Lark), defendant (Northwind Cartworks), a process server, clerk, judge.
- **Goal:** Open a personal injury case, have the defendant served, and when the defendant does not answer, get a default and then a judgment.
- **Requirements:** civil filing, service, default, and judgment ([civil requirements](../requirements/civil.md)).

## Before you start

- The plaintiff has the defendant's name and an address for service.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Plaintiff | On the court forms page, chooses **Sue for personal injury or property damage** (`CA-CV-PI-PACKET`). | Opens the civil case cover sheet, the complaint, and the summons, with an optional request to waive fees. |
| 2 | Plaintiff | Fills in the cover sheet (case type, limited or unlimited, not complex), then the complaint (date of incident, causes of action, damages). | Fills the plaintiff's and defendant's names once for all three forms: they share `plaintiff.name` and `defendant.name`. |
| 3 | Plaintiff | Presses **Submit**. | `filing.submit`: checks every form and the answers they share. The filing joins intake with a receipt number. |
| 4 | Clerk | Opens the filing and chooses **Issue documents**. | `filing.issue`: assigns a case number with prefix `CV`, and issues the summons (`CA-SUM-100`) with the case number, date issued, and deputy clerk filled in. The court's part of the form was shaded for the plaintiff. |
| 5 | Clerk | Chooses **Accept** (Ctrl+Enter). | `filing.accept`: opens a case of type "Civil, personal injury" with the plaintiff and defendant as parties, and dockets the cover sheet, complaint, and summons. All or nothing: if acceptance is refused, nothing changes and no case number is used. |
| 6 | Process server | Delivers the summons and complaint to the defendant's agent on July 17. | — (outside the system) |
| 7 | Plaintiff | Files **Prove the summons was served** (`CA-CV-SERVICE-PACKET`, proof of service `CA-POS-010`) with the case number, the person served, the documents, the method, and the date and time. | The packet files into the open case (`existingCase`), so the filer must give the case number. The clerk accepts it, and it is docketed. Service starts the defendant's 30 days to respond. |
| 8 | — | 30 days pass with no answer. | The response deadline, computed from the service date on the court's calendar (`internal/calendar`), passes. |
| 9 | Plaintiff | Files **Ask for a default** (`CA-CV-DEFAULT-PACKET`, request `CA-CIV-100`), asking for entry of default and a court judgment. | The clerk checks that service is proven and no answer is on the docket, then accepts. The default is docketed. |
| 10 | Judge | On the order page, opens **Sign a civil judgment** (`CA-JUD-100`) for the case, enters damages and costs, and signs. | `order.sign`, which needs a fresh sign-in. The form refuses a total that is not damages plus costs, in whole cents. The processor stamps "/s/" with the date and time, stores the `.form` and its PDF/A archival copy. |
| 11 | Clerk | Chooses **Enter order**. | Dockets the signed judgment. The plaintiff may then file **Give notice of a judgment or order** (`CA-CIV-130`) and, to collect, **Get a writ to collect a judgment** (`CA-EJ-130`), which the clerk issues. |

## What can go differently

- **The defendant answers in time.** For a contract claim, they file **Answer a contract lawsuit** (`CA-PLD-C-010`). There is no default. The case goes to a case management conference and trial.
- **The plaintiff asks to waive fees.** They include the optional request. The clerk issues the fee waiver order with the summons, because the packet issues `CA-FW-003` only when `CA-FW-001` was included.
- **The plaintiff settles.** They file **Dismiss a case** (`CA-CIV-110`), with or without prejudice, for the whole action or part of it.
- **The proof of service names the wrong defendant.** The clerk returns it with a reason (`filing.return`), and the plaintiff gets a notice.

## Result

One civil case with two parties, and a docket of the complaint, summons, proof of service, default, and judgment. Each filed or issued document is stored as a `.form` and drawn as SVG with its transaction ID on every page. The signed judgment also has a PDF/A copy.

## Behind the scenes

[Forms](../forms.md) (packets, shared answers, issuing, signing), [calendars and deadlines](../calendars-and-deadlines.md), [ADR 0024](../adr/0024-gateway-and-filing-intake-on-the-write-path.md), [ADR 0025](../adr/0025-filing-into-open-cases-review-issue-docket-hearing.md), [ADR 0032](../adr/0032-notices-service-archival-documents-and-signed-orders.md), and [ADR 0034](../adr/0034-demo-renditions-of-official-court-forms.md) (the forms are demo renditions).

## Try it

At https://openxcms.org/try/forms/, under **Civil**, file **Sue for personal injury or property damage**. Open the workspace as **Clerk** to issue the summons and accept it. Then file the proof of service with the new case number. The fictional **Start a civil lawsuit** packet does the same with the Riverbend forms.

## Not built yet

- The response deadline is not computed or tracked. The clerk checks it by reading the docket.
- No case type definition for civil cases is published, so civil acceptance runs in the development server, not through the engine.
- Electronic service and the service registry.
