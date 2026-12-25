# Guardianship monitoring and the NCSC data guide

For the newer workbooks, court workflows and statistical counting rules, see [NODS and the guardianship pilot](nods.md).

**Recommendation for the pilot.** Use the guide to check what the court can reconstruct and report from its official records. Keep the annotation database unchanged. An examiner can bookmark a questionable expense there. If the court takes a complaint, orders an audit or extends a deadline, staff need a record of that action even if the examiner deletes the bookmark.

The National Center for State Courts published [*Guardianship/Conservatorship Monitoring Recommended Data Elements*, second edition, June 2024](https://www.ncsc.org/sites/default/files/media/document/Report_NODS-for-Guardianship-Cases-2024_0.pdf). Pages 3–4 distinguish National Open Court Data Standards (NODS) elements from additional local monitoring suggestions marked with an asterisk. The guide is selective. The pilot court still needs to decide which facts it collects, who may see them and what it can share.

## Three meanings of a flag

| Example | Where it belongs |
| --- | --- |
| An examiner flags an accounting for a colleague to look at. | The organization's annotation database. Removing the flag has no effect on a court task, deadline, notice or report ([ADR 0018](../adr/0018-annotation-databases.md)). |
| A report asks whether a court interpreter was used (table 1f, pp. 9–10). | Derive the answer from recorded hearing participation. A request for an interpreter alone does not establish use. If evidence is incomplete, identify the gap before exporting a yes or no. |
| A rule detects a large payment to the fiduciary (GC-24, later). | If the warning requires court follow-up, record the trigger and open a review task through the command processor. Keep the warning, any allegation and the court's eventual finding distinct. |

Official monitoring can start without a filed document (pp. 28–29). For example, if the court accepts a telephone complaint, an authorized user could record the date, source and concern through a restricted case command. Link any site visit, audit deadline, filed audit, finding and resulting order to that intake. This is a proposed workflow to verify with the court. An investigation of a fiduciary is distinct from the system's `audit_entry` tracking who performed a transaction.

## Where the guide fits

These are proposed mappings to the [domain model](../court-domain-model.md). The [requirement coverage table](../requirements/coverage.md) tracks implementation.

| Guide | Court record or reporting question | Related requirements |
| --- | --- | --- |
| Tabs 1 and 4, pp. 5–10, 16–17, 20–21 | Preserve the petition's requested authority and the order's actual grant separately. Report the scope in force on a given date, including later changes. Retain the reason for closure and the originating court on transfers. | GC-01, GC-09, GC-30–32, GC-40 |
| Tabs 2 and 3, pp. 10–15, 18–19 | Use Party, CaseParticipant and Appearance for identity, relationships and representation over time. Link qualification to the appointment. For professional credentials and expiry, use the planned FiduciaryRegistration. | GC-03, GC-06, GC-10, GC-12 |
| Tabs 5–8, pp. 22–27 | Link each request and reason to the matter, hearing, decision and order. Track attendance, postponements and interpreter use at the hearing. Link ordered actions to deadlines and evidence of compliance. | GC-07–09, GC-26, GC-33 |
| Tab 15, p. 28 | Preserve the inventory as of appointment, including amendments. Compare financial assets, personal property and real property with subsequent accountings. Keep the original filing available. Estate values belong with oversight reports, separate from the ledger for money the court holds. | GC-20, GC-22–25, GC-44 |
| Tab 15, pp. 28–29 | Track each obligation, filing, reminder, waiver or extension, examiner review and court decision separately. A complaint and its follow-up may span several reports. | GC-20–23, GC-42, GC-45. Complaint intake and audit findings need separate scoping. |

## What to check first with the pilot court

1. **Can staff distinguish a missing report from one awaiting review?** The [person example](../../definitions/examples/guardianship-person.v1.yaml) schedules an annual well-being report. The [combined example](../../definitions/examples/guardianship-conservatorship.v1.yaml) schedules only the accounting. Its `file_accounting` event opens an examiner task without satisfying a specific deadline. Where both reports are required, track each by appointment, type and period. Link the filing that meets the obligation to the corresponding deadline. Keep review and settlement open until their own decisions.
2. **Can staff explain why a reminder was suppressed?** Retain the original due date, the authority and reason for any waiver, and the revised date for any extension. Apply relief only to the affected obligation. A filing fee waiver has no bearing on a reporting duty. Use the court's [calendar rules](../calendars-and-deadlines.md) for due dates.
3. **Can staff count cases under supervision without counting years of monitoring as time awaiting a decision?** The [current report](../reports.md) shows active cases and hearings. For GC-45, derive a separate status from petition decisions and continuing oversight. A granted petition can leave a case under review with no hearing scheduled. A successor petition makes a decision pending again while existing duties continue. Show final closure only once oversight ends. Keep the general terminal-state measure in [ADR 0042](../adr/0042-reports-as-dashboard-or-listing.md) intact.

**Suggested walkthrough.** In a fictional combined case, waive the first year's well-being report and extend that year's accounting. After the original dates pass, neither should trigger escalation. Once the extension expires, only the unfiled accounting should appear overdue. File it and verify that one review is pending and nothing remains overdue. Removing all personal flags should leave those results unchanged.

Use the same authorized replica data for counts, listings and downloads. Exclude hidden cases from totals and protect sensitive fields even when a docket entry is visible. Review any proposed demographic collection, cross-case identifier or external disclosure separately with the court. The guide alone gives no authority to publish those details.
