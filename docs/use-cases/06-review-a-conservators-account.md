# UC-06. Review and accept a conservator's account

- **Complexity:** Medium: three roles, a balance check, an examiner's review with a question back to the filer, and an acceptance that waits for the review.
- **Practice area:** Guardianship and conservatorship (the pilot).
- **Actors:** Conservator (the filer), examiner (Daniel Whitfield), clerk (Rosa Okafor), judge (Celia Moreno).
- **Goal:** File the conservator's annual account, have an examiner review it, and put it on the case's record.
- **Requirements:** GC-22 (a structured account that balances), GC-23 (routing to an examiner, questions, and a recommendation), and GC-25 (confidential details) ([guardianship requirements](../requirements/guardianship.md)).

## Before you start

- The conservatorship case is open (UC-08), and its first annual accounting is due.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Conservator | On the court forms page, chooses **File a conservator's account** (`GC-ACCOUNT-PACKET`). From the case, the workspace's **File an account** opens it with the case filled in. | Opens the account form: the period, the beginning balance, receipts, disbursements, and the ending balance. |
| 2 | Conservator | Enters a beginning balance of $12,000.00, receipts of $3,600.00, disbursements of $2,400.00, and an ending balance of $13,300.00. Submits. | Refuses the filing on the ending balance field: "The ending balance must equal the beginning balance plus receipts minus disbursements." The check is the beginning balance plus receipts minus disbursements, computed in whole cents. The error summary links to the field. |
| 3 | Conservator | Corrects the ending balance to $13,200.00 and submits again. | `filing.submit` with a new request ID. The packet has `reviewBeforeAccept`, so the filing goes to the **accountings** queue, the examiners' queue, not intake. |
| 4 | Examiner | Opens the filing in accountings and reads the account. | Shows the filed form drawn as SVG, with its transaction ID on every page. |
| 5 | Examiner | Chooses **Ask the filer** and asks "Explain the $900 payment to the conservator's own account on June 3." | `review.question`: sends the filer a notice with the question. The review stays open. |
| 6 | Clerk | Tries to **Accept** the filing. | Refused: an examiner has not recommended approval. |
| 7 | Conservator | Answers by filing a declaration in the case (`CA-MC-030`). | The declaration is docketed in the case. |
| 8 | Examiner | Chooses **Recommend approval** and records the findings: "Disbursements supported; reimbursement explained." | `review.recommend`: records the findings and marks the filing ready to accept. |
| 9 | Clerk | Chooses **Accept** (Ctrl+Enter). | `filing.accept`: dockets the account and the examiner's review together in the case. |
| 10 | Judge | Opens the case from the hearing calendar or search. | Reads the docket with the account and the review. The judge sees no addresses or phone numbers of the parties. |

## What can go differently

- **The examiner finds a problem.** The examiner keeps asking questions, and the clerk returns the filing with a reason (`filing.return`), so the conservator files a corrected account.
- **The account is for a small estate.** The conservator may instead file **Ask to waive an accounting** (`CA-GC-410`), which also goes to the accountings queue.
- **Washington.** The conservator files a **conservatorship inventory** (`WA-GDN-R-201`), whose total must equal the sum of its assets, reviewed the same way.

## Result

The account and the examiner's review are docketed in the case. The ledger is unchanged, because an account reports the protected person's money and is not a court transaction.

## Behind the scenes

[Forms](../forms.md#accepting-or-returning-a-filing) (checks, review before acceptance), [ADR 0025](../adr/0025-filing-into-open-cases-review-issue-docket-hearing.md) (examiner review on the write path).

## Try it

At https://openxcms.org/try/forms/, file **File a conservator's account** with a balance that is off by $100, then correct it. Open the workspace as **Probate examiner** to ask a question and recommend approval, then as **Clerk** to accept.

## Not built yet

These are the [known gaps](../forms.md#known-gaps):

- The account is not confidential yet, because the examiner who reviews it could not then see it.
- There is no continuity check against the prior period.
- No due dates, reminders, or overdue escalation (GC-20, GC-21).
- The clerk's role can also recommend approval.
- The review is a docket entry's text, not an `OversightReport` record.
- Warning signs (GC-24), such as payments to the appointee, are not flagged automatically.
