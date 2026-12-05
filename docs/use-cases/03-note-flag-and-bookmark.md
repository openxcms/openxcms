# UC-03. Note, flag, and bookmark a case

- **Complexity:** Simple: one user, no court record changes.
- **Practice area:** Any.
- **Actors:** Clerk (Rosa Okafor), examiner (Daniel Whitfield).
- **Goal:** Leave a colleague a note about a case, flag it for their attention, and bookmark it to come back to.
- **Requirements:** notes and annotations as an overlay on the record ([ADR 0013](../adr/0013-annotations-overlay-the-record.md)).

## Before you start

- Both users may see the case.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Clerk | Opens a case and chooses **Add note**. Types "Bond not yet posted; letters on hold." | Checks against the replica that the clerk may see the case, then writes the note to the court's annotation database in one transaction. There is no queue, processor, or replica wait, and the answer is the result ([ADR 0018](../adr/0018-annotation-databases.md)). |
| 2 | Clerk | Chooses **Flag**, picks Daniel Whitfield as the recipient, and sends. | Stores the flag as a note with recipients. Daniel gets a toast and an unread notice on Messages. |
| 3 | Examiner | Opens the notice. | Opens the case with the note in its notes thread. Reading the case marks the note seen. The clerk can see who has seen it. |
| 4 | Examiner | Presses the bookmark ribbon on the case. | Stores a bookmark, a note with no text that only its author sees. The case appears under Bookmarks on Daniel's dashboard, grouped by kind. |
| 5 | Clerk | Annotates the case's judge field: "Reassignment pending". | Stores the annotation for the field, shown in yellow to everyone who may see the field. The judge field itself is unchanged. |

## What can go differently

- **The case is sealed later** (UC-10). Its notes, flags, and bookmarks stay in the annotation database, but each is shown only to users who may see the case *now*, so they disappear with it.
- **The user may not edit the annotated field.** The annotation is refused, because annotating a field needs the right to edit it.
- **Double-click on Save.** A request ID per user makes the repeat harmless.

## Result

Rows in the court's annotation database only: `user_note`, `user_note_recipient`, and `user_note_seen`. These are not the court record. They have no `case_event`, `audit_entry`, or revision. Exports, notices to parties, reports, and case type rules never read them. A law firm's own notes would live in the firm's own annotation database, which court staff never read.

## Try it

At https://openxcms.org/try/, open the workspace as **Clerk**. Add a note on a case and flag it to Daniel Whitfield. Then go back and open the workspace as **Probate examiner** to see the notice and bookmark the case.

## Not built yet

- Retention of notes, and who may read notes on restricted records, are open decisions ([AGENTS.md](../../AGENTS.md#open-decisions)).
- The development server keeps notes in memory. The real API writes the annotation database.
