# UC-09. Probate an estate, from petition to discharge

- **Complexity:** Complex: months long, with eight filings by three different filers, documents the court issues, a creditor's claim, an inventory that must add up, and a final discharge.
- **Practice area:** Probate (the second area after the pilot).
- **Actors:** Petitioner and later personal representative (Drew Thistle), a creditor (Maple Lantern Services), clerk, judge.
- **Goal:** Admit Maris Thistle's will, appoint the executor, pay the estate's debts, account for its assets, distribute them, and discharge the executor.
- **Requirements:** estate opening, letters, creditor claims, inventory, and closing ([probate requirements](../requirements/probate.md)).

## Before you start

- Maris Thistle died on June 22, leaving a will dated April 16, 2019, that names Drew Thistle as executor.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Petitioner | Files **Probate a will or an estate** (`CA-DE-PROBATE-PACKET`, petition `CA-DE-111`): probate of the will and letters testamentary, the date of death, and the will's date. | `filing.submit`. The filing joins intake, with the caption "Estate of Maris Thistle". |
| 2 | Clerk | Chooses **Issue documents**. | Assigns a case number with prefix `PR`, sets the hearing, and issues three documents. The notice of petition to administer the estate (`CA-DE-121`) gets the hearing date, time, and department. The order for probate (`CA-DE-140`) and the letters (`CA-DE-150`) are drafts naming the personal representative. |
| 3 | Clerk | Chooses **Accept**. | Opens a case of type "Decedent's estate" with the decedent and the petitioner as parties, and dockets the petition and notice. |
| 4 | Petitioner | Publishes and mails the notice of petition. | — (outside the system; proof of publication is filed later) |
| 5 | Judge | At the hearing, admits the will and appoints the executor on the order for probate, and signs. | The order is docketed. The clerk issues the letters, dated the next day. Drew Thistle now has authority to act for the estate. |
| 6 | Personal representative | Files **Notify creditors of the estate** (`CA-DE-157`) for each known creditor, with the case number. | Files into the open case. The notice's date starts the creditor's time to claim. |
| 7 | Creditor | Files **File a creditor's claim** (`CA-DE-172`): $385.00 for unpaid garden maintenance before death. | The creditor files into the estate's case. The claim is docketed. |
| 8 | Personal representative | Files **Allow or reject a creditor's claim** (`CA-DE-174`): allowed in full, $385.00. | Docketed against the claim. |
| 9 | Personal representative | Files **File an inventory and appraisal** (`CA-DE-160`) with an attachment (`CA-DE-161`) listing the workshop equipment at $7,600.00. Gives cash of $24,800.00 and other assets of $7,600.00, but a total of $32,000.00. | Refuses the filing: "The total value must equal cash plus other assets." |
| 10 | Personal representative | Corrects the total to $32,400.00 and files again. | Accepted and docketed. The attachment is part of the same filing. |
| 11 | Personal representative | After paying the claim and distributing the estate under the court's order, files **Ask for final discharge** (`CA-DE-295`), with the date distribution was completed. | Docketed. The judge grants the ex parte petition, and the personal representative is discharged. The case is closed. |

## What can go differently

- **There is no will.** The petition asks for letters of administration. The order appoints an administrator, and the letters are of administration.
- **The claim is rejected.** The personal representative files the rejection. The creditor then has a limited time to sue on the claim in a civil case (UC-05).
- **A surviving spouse needs no full probate.** They file **Confirm a surviving spouse's property** (`CA-DE-SPOUSAL-PACKET`, `CA-DE-221`). It opens its own `PR` case, and the court issues the spousal property order (`CA-DE-226`) with the property description from the petition.
- **Only the home passes.** The judge signs **Order succession to a primary residence** (`CA-DE-315`) on the order page.
- **The executor takes too long.** Once deadlines are tracked, an overdue inventory escalates like an overdue guardianship report (GC-21).

## Result

One estate case holding:

- the petition, notice, order, and letters;
- each notice to creditors;
- the claim and its allowance;
- the inventory and its attachment;
- the discharge.

Each document is a `.form` document drawn as SVG, with the transaction that filed or issued it. The three filers each filed into the same case by its case number, and only through the court's intake.

## Behind the scenes

[Forms](../forms.md) (filing into open cases, checks), [ADR 0025](../adr/0025-filing-into-open-cases-review-issue-docket-hearing.md), and [ADR 0034](../adr/0034-demo-renditions-of-official-court-forms.md) (the probate forms are demo renditions of California forms).

## Try it

At https://openxcms.org/try/forms/, under **Probate**, file **Probate a will or an estate**, and issue and accept it as **Clerk**. Then use the new case number to file the notices to creditors, a creditor's claim, and an inventory. Give the inventory a wrong total first to see the check. Every probate form's completed example is under **Every form**.

## Not built yet

- No probate case type definition is published, so acceptance runs in the development server, not through the case engine.
- Claim periods, the inventory due date, and a ledger of the estate's own money are not tracked.
- Publication of the notice is not recorded as proof.
- The letters are issued with the petition as a draft. They are not issued again after the order.
