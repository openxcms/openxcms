# Judges' bench requirements

What judges expect of the screen they work from, on the bench and in chambers. The court's system holds the court's record. A judge also keeps something of their own: notes, marks on documents, matters still to decide, and orders not yet signed. Courts have treated a judge's personal notes as the judge's own papers, so they live in a [database of their own](../adr/0065-judges-bench.md) and never in the record or the court staff's notes.

The starting point is Tyler Technologies' Enterprise Justice Judge Edition. The other sources are similar products, two states' own bench systems, Florida's technology standards, and court rules on matters under advisement. The [survey](../research/judge-tools.md) describes each one and says how it was read. How the bench works is in [the judges' bench](../judges-bench.md).

## Requirements

**Built** means the bench does it and a test covers it. **Partial** means part of it works, and the row says what is missing. **Not built** means nothing implements it yet. Unless a row says otherwise, the evidence is [the integration tests](../../tests/integration/bench_test.go), [the browser test](../../tests/integration/bench_browser_test.go), and [the unit tests](../../internal/bench/bench_test.go).

### The day's calendar

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| JE-01 | Show the day's hearings, with the case, time, courtroom, and status. | Built | Day. It opens on the judge's own hearings, and can show all. | AISB, JALIGN, MOEB |
| JE-02 | Give each line a number that stays the same when lines are hidden, so the courtroom can call "line 12". | Built | Numbers are set before any filter. | MOEB |
| JE-03 | Mark a case checked in and heard, and filter by those marks. | Built | The marks belong to the bench. The official result is still recorded in the workspace. | MOEB |
| JE-04 | Write a short note on a calendar line, and print the calendar with the notes. | Built | Up to 200 characters. | MOEB |
| JE-05 | Open a case that is not on the calendar. | Built | "Open another case", by number or name. | MOEB, TJE |
| JE-06 | Let a judge who covers a calendar see it and what the absent judge shares. | Built | All hearings can be shown for any day. A grant can end by itself on a date. | WADMS |
| JE-07 | Keep the judge's own time: chambers, trials, time away, repeating, with a limit on cases. | Partial | Blocks show on the day and warn when hearings exceed the limit. They do not stop a clerk from setting a hearing. | FLSTD |
| JE-08 | Let lawyers book open time themselves. | Not built | It belongs to the court's scheduling, not to the judge's own papers. | FLSTD |
| JE-09 | Export the calendar for another calendar program. | Built | A file for 60 days, with case numbers and no names. | FLSTD |

### The case and its documents

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| JE-20 | See the same case summary as staff: parties, charges, hearings, and docket. | Built | Read from the court's record each time, under the judge's own rights. | TJE |
| JE-21 | Keep several cases open and move between them. | Built | Open cases stay as tabs. A case can also open in its own window. | TJE, UNCJ, MOEB |
| JE-22 | Show up to three documents side by side, with paging, zoom, and turning. | Partial | Built for the court's own forms and images. PDFs use the browser's reader. A page cannot be mirrored. | FLSTD, UNCJ |
| JE-23 | Open a chosen kind of document as soon as the case opens. | Built | None, the newest, or the newest order. | FLSTD |
| JE-24 | Search the docket by word, and tell orders from other entries. | Built | Find in the docket, and Orders only. | FLSTD |
| JE-25 | Search the text inside documents. | Not built | The search covers the bench's own notes, work, matters, and orders. | AISB, WADMS |
| JE-26 | Play sound and video, and show photographs. | Partial | The viewer handles them. Whether one can be filed depends on the court's accepted types. | AISB |
| JE-27 | Show a photograph of the defendant. | Not built | The court's record holds no photographs. | TJE |
| JE-28 | Mark confidential documents. | Built | Listed only for those who may open them, with the word "Confidential". | MOEB |

### Notes and marks

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| JE-40 | Write notes on a case that only the judge can read. | Built | A note is private unless the judge shares it. The database enforces it. | TJE, WADMS, FLSTD, STEFFEN |
| JE-41 | Bookmark a page and highlight part of it, by touch, mouse, or keyboard. | Partial | Highlights work on the court's own forms and on images. On a PDF, notes and bookmarks name the page. | TJE, WADMS, AISB |
| JE-42 | Open the document a note is about, at its page. | Built | Each note links to it. | FLSTD |
| JE-43 | Let the judge decide who sees and who changes what they share. | Built | Sharing: read only, or read and change, with an optional last day. | FLSTD, AISB |
| JE-44 | Never put marks on the filed document. | Built | A mark is kept apart and drawn over the page. | FLSTD |
| JE-45 | Group cases and documents in folders the judge names. | Built | Folders. | TJE |
| JE-46 | Warn the judge of a name they may have to step aside for. | Built | The list and the warning are the judge's alone. It compares names and decides nothing. | Project |
| JE-47 | Give the judge a copy of their papers, and let them erase them. | Built | Sharing: a copy as a file, and erase, which asks for a typed word. | STEFFEN |

### Work and matters to decide

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| JE-60 | Keep a list of work with due dates and priority, from a case, a document, or nothing. | Built | My desk. | FLSTD, WICCAP |
| JE-61 | Pause an item, and start the next one that is not paused. | Built | Paused until a chosen day. | UNCJ |
| JE-62 | Give work to a member of the judge's staff. | Built | To anyone the judge has let in. | WICCAP |
| JE-63 | List matters under advisement with the days each has waited. | Built | The days run from submission. The limit is 60 unless the judge changes it. | FLSTD, IA22 |
| JE-64 | Produce the monthly report of matters past the limit, with the reason and the expected date. Say "none" when there are none. | Built | Under advisement, for any month, ready to print. The judge submits it. | IA22, FLSTD |
| JE-65 | List hearings that were held but have no order. | Partial | The judge can add a matter from a case. Nothing finds them automatically. | FLSTD |
| JE-66 | Watch a case and see what is new in it. | Built | New docket entries since the judge last looked. | FLSTD |
| JE-67 | Send reminders. | Not built | My desk shows what is due. The bench sends no messages. | FLSTD |
| JE-68 | Tell the clerk about an error in the record. | Built | "Tell the clerk" sends an ordinary flag on the case. | FLSTD |
| JE-69 | Show statistics on the age of the judge's cases. | Partial | The workspace's Reports show caseload and age. They are not on the bench. | WICCAP |

### Orders

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| JE-80 | Prepare an order from the court's forms, filled in from the case. | Built | From the case. "Keep on the bench" on the order page keeps it unsigned. | FLSTD, AISB, UNCJ |
| JE-81 | Let staff prepare an order for the judge to sign. | Built | Someone the judge let in may prepare it. Only the judge can sign. | FLSTD, WICCAP |
| JE-82 | Review, then sign one, several, or all that wait. | Built | Each order is one ordinary court command. If one fails, the others still count, and the page says which failed. | FLSTD, AISB, WICCAP |
| JE-83 | Send an order back with the reason. | Built | Return. | FLSTD |
| JE-84 | Pass an order to another judge. | Built | To a judge who has let this one change their bench. | FLSTD |
| JE-85 | Stamp a proposed order granted, denied, or as the court decides. | Built | The order form's own stamps ([ADR 0064](../adr/0064-standing-orders-concerns-and-stamps.md)). | UNCJ |
| JE-86 | Send a signed order to the clerk to docket. | Built | The court's own signing and entry, unchanged. | AISB |
| JE-87 | Keep phrases to reuse, filled in from the case. | Partial | In notes and other long text on the bench. On the order page they must be copied. | FLSTD |

### The judge's own way of working

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| JE-90 | Work by touch from the bench. | Built | Buttons, fields, and the area around a check box are at least 44 pixels high. | TJE |
| JE-91 | Remember how much to show and in what order. | Built | Text size, spacing, documents side by side, order, and number of docket entries. | TJE, UNCJ |
| JE-92 | Keep links to outside sources. | Built | Links, `https` only. | AISB |
| JE-93 | Work without a connection, from a copy made overnight. | Not built | A copy on a laptop would outlast a sealing. It needs a decision first. | WADMS |
| JE-94 | Search legal research services from the bench. | Not built | Links open them. | AISB |
| JE-95 | Draft or summarize with artificial intelligence. | Not built | This project uses no such service. | AISB |
| JE-96 | Work by keyboard, at 320 pixels wide, in English and Spanish. | Partial | The bench does. The order page is in English. | Project |
