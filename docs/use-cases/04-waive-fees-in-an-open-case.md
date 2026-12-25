# UC-04. Ask the court to waive fees in an open case

- **Complexity:** One request, a judicial decision and a ledger adjustment.
- **Practice area:** Any.
- **Actors:** Filer (a party who cannot afford the fees), judge, clerk.
- **Goal:** Have the court's fees waived for a party in a case that is already open.
- **Requirements:** fee waivers ([financial](../financial.md)), confidential financial details ([shared requirements](../requirements/shared.md)).

## Before you start

- The case is open, and the filer knows its case number.
- The filer qualifies by public benefits, low household income, or being unable to pay for basic needs and fees.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Filer | On the court forms page, chooses **Ask the court to waive fees** (packet `CA-FW-PACKET`). | Opens the request to waive court fees (`CA-FW-001`), drawn as an SVG form with native fields over it. |
| 2 | Filer | Enters the case number, their name, why they qualify, household size, and gross monthly household income. | Keeps the answers as a draft in the browser until the packet is filed. Each field's information button explains it, in English or Spanish. |
| 3 | Filer | Presses **Submit**. | Checks the answers in the browser, then sends `filing.submit`. The server checks again: the edition, the required answers, the types, and the case number. The filing gets a receipt number and joins the clerk's **intake** queue. The request is marked confidential, because it holds the filer's finances. |
| 4 | Clerk | Opens the filing in intake and chooses **Assign to me**. | Records the clerk as assignee (`task.assign`). |
| 5 | Clerk | Reads the request, then chooses **Issue documents**. | Runs `filing.issue`. Generates a draft order on the fee waiver (`CA-FW-003`), with today's date and the case number filled in, and adds it to the filing. |
| 6 | Clerk | Chooses **Accept** (Ctrl+Enter). | Runs `filing.accept`. Dockets the request and the issued document in the open case. The entries for confidential documents are hidden from users who may not see them, while the case stays public. |
| 7 | Judge | In the example guardianship case, signs the waiver order (`FW-ORDER-PACKET`) for the named petitioner. | `order.sign` records the decision. For a grant it records the existing USD fees for that petitioner and any partial limit. |
| 8 | Clerk | Enters the signed order. | `order.enter` records entry on the docket. A draft alone cannot authorize relief. |
| 9 | Clerk | In Payments, chooses **Waive fee** on a covered fee, selects the grant and optionally enters an amount. | `fee.waive` reduces the fee by the specified amount or the available relief, up to the remaining balance. |

## What can go differently

- **Wrong case number.** Acceptance dockets the filing in the case named by its case number once that case is open. If no such case exists, the clerk returns the filing (`filing.return`) with a reason, and the filer gets a notice.
- **The request is denied.** The judge signs a denial. The fee stays due.
- **The court grants partial relief.** The judge sets a dollar limit. Applying the order to one covered fee reduces the amount available for the others.
- **The waiver is filed with a new case**, such as with a dissolution petition. The fee waiver form is an optional part of that packet. The order is issued only when the filer included the request (`issues: … when: CA-FW-001`).

## Result

The case has the request and the order docketed, with the request restricted. For a grant the ledger links each adjustment to the signed order. The examiner, who may not see restricted documents, sees the docket entry without the confidential document.

## Behind the scenes

[Forms](../forms.md), [ADR 0020](../adr/0020-filing-attachments-and-form-documents.md) (stored as `.form` documents), [ADR 0025](../adr/0025-filing-into-open-cases-review-issue-docket-hearing.md), and [ADR 0031](../adr/0031-court-ledger-fees-waivers-and-payments.md) (ledger) and [ADR 0043](../adr/0043-payment-and-waiver-authority.md) (scope of relief).

## Try it

At https://openxcms.org/try/forms/, choose **Ask the court to waive fees** (or **Ask to waive court fees** for the fictional Riverbend form). File it, then open the workspace as **Clerk** to issue and accept it.

## Not built yet

- The clerk books the waiver in the ledger as a separate step. Entering the order does not book it yet.
