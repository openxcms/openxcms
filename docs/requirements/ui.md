# User interface requirements

What the screens of a court case system must do for the people who use them all day. These come from user manuals, training guides, and product pages of systems in use for civil, criminal, family, juvenile, probate, guardianship, and traffic cases. The [review](../research/ui-examples.md) describes each one and what its screens show.

The other requirement documents say what the court must be able to do. This one says how the screen should help: what to show first, how to get to the next thing, and how to keep a person from missing something.

## How they are ranked

A requirement is ranked by how often staff meet the need, what it costs to miss it, and how many of the systems reviewed have it.

- **Priority 1** is needed on every case or every day, and missing it can harm someone or lose a deadline.
- **Priority 2** saves work on many cases.
- **Priority 3** is useful, but it needs an outside system or a court decision first, or few people would use it.

**Built** means it works and a test covers it. **Partial** means part of it works, and the row says what is missing. **Not built** means nothing implements it yet. Unless a row says otherwise, the evidence is [the browser tests](../../tests/e2e/glance_test.go).

## Priority 1

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| UI-01 | Show the facts that matter for this type of case on the case page: charges in a criminal case, claims and judgments in a civil case, appointments in a guardianship. | Built | Charges, sentences, warrants, and bonds; claims, service, and judgments; appointments; protection orders; and an estate's letters. Custody and support orders, inventories, and creditors' claims are not records yet ([family](family.md), [probate](probate.md)). [Test](../../tests/integration/standing_test.go). | NMKEY, FCE, DNET, TYLERECM |
| UI-02 | Let a person move between the parts of a case by mouse and by keyboard. Show how much is in each part, and leave out parts that do not apply. | Built | The section bar. Alt+G moves to it. An empty practice section is not shown. | NMKEY, FCE |
| UI-03 | Warn about what needs attention at the top of the case: notes for staff, overdue items, and hearings with no result. | Built | The attention band shows flags, overdue deadlines, past hearings with no outcome, and the next hearing. | FCE, PAGTS, TYLERECM |
| UI-04 | After finishing one task, go straight to the next. Let a person set a task aside until a day they choose, with a note to themselves. | Built | Next in list (Alt+J), Set aside, and Take up again. The day and note are personal and never part of the court record. | UNCJ |
| UI-05 | Accept letters for common dates, such as T for today. | Built | In a date box: T, Y, W, Shift+W, B, E, and N for the next Monday. + and - move a day. [Test](../../tests/e2e/screens_test.go). | NMKEY |
| UI-06 | List what is due soon and what is overdue across all cases, not one case at a time. | Built | The Deadlines view: overdue, this week, this month, later, and by practice area. | PAGTS, DNET, TYLERECM |
| UI-07 | Show the other cases of the same parties, so that a judge or clerk does not decide one case without knowing of another. | Built | Related cases come from the same party record. **Same name in other cases** lists other party records with exactly the same legal name, for court staff to compare. It links nothing, and a different spelling is not found. A party in more than 25 cases is left out of related cases. [Test](../../tests/integration/standing_test.go). | FCE, TYLERECM, DNET |
| UI-08 | Show whether a protection order has been served on the person it restrains. | Built | The case says Not served in its attention band until service is recorded. Sending the order to law enforcement is not built. [Test](../../tests/integration/standing_test.go). | MTOP |

## Priority 2

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| UI-20 | Filter a long docket, and remember the order each person prefers. | Built | A filter box and a newest-first switch. The browser remembers the order. | UNCJ |
| UI-21 | Give the judge one page for a hearing: the case, its parties, charges or claims, orders, and past hearings. | Built | A hearing shows its case beside it, limited to what the role may see. | OCOURT, TYLERECM, DNET |
| UI-22 | Filter the hearing calendar by judge, courtroom, and day. | Built | Three filters over the Hearings view. | OCOURT, FCE |
| UI-23 | Keep two cases or documents open at once. | Built | Open in a new window. The address of a record can also be shared with a colleague, who sees it only if their role allows. | UNCJ |
| UI-24 | Move one hearing, several, or a whole calendar to another day in one step. | Built | One hearing, the ones chosen, or every scheduled hearing on a calendar. Each hearing is its own command and can be refused on its own. [Test](../../tests/e2e/screens_test.go). | OCOURT, CLAIMS |
| UI-25 | Show the public the next court date first, and let them add it to their own calendar. | Built | The [public portal](../sealing-and-public-access.md#the-public-portal) shows the next date and offers a calendar file, with a warning that the date may change. [Portal test](../../tests/e2e/portal_test.go). | PEW, Practice |
| UI-26 | Move from an error message to the field that needs fixing. | Built | Submitting with a required field empty goes to that field and says what is missing. When the court refuses a command, Change it reopens the form with what was entered. [Test](../../tests/e2e/screens_test.go). | NMKEY |
| UI-27 | Before a case is closed, show what is still open. | Built | **Before closing** lists open deadlines, hearings, fees, orders, and tasks. It informs and does not block. A case type can refuse to close through its guard, as the example estate does while its inventory is due. [Test](../../tests/integration/standing_test.go). | MTCITE, ARPROB |
| UI-28 | Send reminders for several overdue reports at once. | Built | Send reminders, in the Deadlines view. The court's notice goes to whoever is responsible, through counsel or by mail, with a docket entry. The same deadline waits 7 days before another. Escalation to an order is still a judge's step (GC-21). | PAGTS |
| UI-29 | Work through a whole session in court from one screen: outcome, docket entry, and orders for each case, and warrants for those who did not appear. | Built | From a hearing: the case beside it, the outcome with text for its docket entry, signing an order, and Next in the list. Warrants are entered one at a time, because a judge signs each. [Test](../../tests/e2e/screens_test.go), [docket test](../../tests/integration/proceedings_test.go). | ARSD |

## Priority 3

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| UI-40 | Show the calendar by day, week, month, or as an agenda, with a color for each type of hearing. | Built | A list, and a calendar by week, month, or agenda. Each type of hearing has a color, and the key names it. The browser remembers the choice. [Test](../../tests/e2e/screens_test.go). | OCOURT |
| UI-41 | Mark problems in the margin of a guardian's report, and let the reviewer clear one with a reason. | Built | Four signs: payments above receipts, a balance down by more than a quarter, a beginning balance that differs from the last ending balance, and days no account covers. A reviewer clears one with a reason that colleagues see. The rest of GC-24 is not built. [Test](../../tests/integration/intake_family_test.go). | PAGTS |
| UI-42 | Show how a dependency case stands against its legal time limits: probable cause, adjudication, review, and permanency. | Built | A dependency case type sets a deadline for each limit, counted from the day the child was placed. They show on the case and in the Deadlines view. The example limits are fictional. [Scenario](../../definitions/examples/dependency.v1.scenario.yaml). | DNET |
| UI-43 | Let each person arrange the parts of their own start page. | Built | Arrange, on the start page: move, hide, and show tiles, or put them back. Kept in that browser only. [Test](../../tests/e2e/screens_test.go). | CLAIMS, TYLERECM |
| UI-44 | Let a judge place a stamp, such as Granted, on a proposed order. | Built | A packet can require a stamp: Granted, Granted in part, or Denied. The judge chooses it when signing the order on a motion. A stamp on a document that someone else filed is not built and needs a court rule. [Test](../../tests/integration/money_test.go). | UNCJ |
| UI-45 | Show icons for bonds, warrants, and protection orders wherever a case is listed. | Built | Marks in every case list, with their names for a screen reader, for court staff only. [Test](../../tests/integration/standing_test.go). | TYLERECM |
| UI-46 | Search the public portal by citation number. | Built | The portal's search box finds a citation by its number. The number is matched and never shown. [Test](../../tests/integration/standing_test.go). | FCE |
| UI-47 | Enter a company that files many cases once, and pick it from a short list. | Built | In three or more cases, in the Parties view, lists the parties in the most cases. Filers still type the name on a form. [Test](../../tests/e2e/screens_test.go). | CLAIMS |
| UI-48 | Find a party by address. | Built | The Parties search takes a number and a street. Only a role with the right `search_addresses` can use it, and each court decides which. Anyone in a restricted case or one with a protection order is left out, with anyone of the same name, and the screen does not say so. A restricted case is the court's to mark, so an unmarked danger is not known. [Test](../../tests/integration/standing_test.go). | CSCIVIL |
| UI-49 | Find a case by a number from outside the court, such as a ticket. | Built | The search finds a citation by its full number. Warrant, arrest, and state identification numbers are not recorded yet. [Test](../../tests/integration/standing_test.go). | COOKJP |
| UI-50 | Warn when a new person may already be in the system, and mark people with a flag. | Built | Same name in other cases, and flags in the attention band. The warning comes on the case, after filing, not while typing. [Test](../../tests/integration/standing_test.go). | PAJCMS, TXJCMS |
| UI-51 | Record the same outcome for several cases of a session at once. | Built | Record outcomes, in the Hearings view, for the hearings chosen. Each is its own command, and one that has not begun is refused on its own. [Test](../../tests/e2e/screens_test.go). | TYLERCE, VASDS |

## Rules every screen keeps

These were settled before this review and apply to each row above.

- Everything works by keyboard and with a screen reader, at 320 pixels wide and at 400% zoom ([ADR 0062](../adr/0062-workspace-at-any-width-and-session-warning.md)).
- Color is never the only sign.
- A screen shows only what the person's role allows. Counts, warnings, and related cases follow the same rule.
- The text is in the translation catalog. The workspace's Spanish catalog is not complete.
