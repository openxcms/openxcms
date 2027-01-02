# 0065. Judges have an annotation database of their own

- Status: Accepted
- Date: 2026-12-31
- Amends [ADR 0018](0018-annotation-databases.md) (the court's staff share one annotation database)

## Context

ADR 0018 gave the court's staff one annotation database. Colleagues can see each other's notes there, which suits a clerk's office. It does not suit a judge.

Judges' tools promise private notes ([requirements](../requirements/judges.md)). Courts have reasoned the same way. The Ohio Supreme Court held that a trial judge's personal handwritten notes are not public records (*State ex rel. Steffen v. Kraft*, 1993). Washington's Court of Appeals refused access to a judge's notes kept on a computer (*Beuhler v. Small*, 2003). The Ohio court relied on the notes being the judge's own: other officials did not use them, and the clerk did not hold them. Keeping them among the staff's notes would weaken it.

## Decision

1. **The judges have their own annotation database**, from the same migration set, with its own role, credentials, and backups. Several judges share it. Each judge's papers are a **bench**.
2. **The database keeps benches apart.** Every row names its judge and whether it is private. Row security is forced. It reads whose bench is open and who is asking from settings that last one transaction. The judge sees everything. Anyone else sees only rows that are not private, while the judge's grant lasts. With no judge named, there are no rows.
3. **Only the judge shares.** No administrator can grant access or read a bench through the service.
4. **The API serves it**, not a service of its own as for attorney offices. Judges are the court's users. They sign in once, and the case beside the notes is read through the same checks and audits as in the workspace. The API uses a separate connection for this database. The court annotation role has no rights to these tables.
5. **It is not the record.** A row names a case, hearing, or document by ID and copies none of it, except a document's title. Marks on a document are kept apart from the document.
6. **A prepared order is a working paper.** It becomes an order only through `order.sign`, sent by the judge. Staff may prepare and never sign.
7. **A case the reader may not see now takes its papers with it.** The service checks each time and says how many it left out.

## Consequences

- A mistake in a query cannot show one judge's notes to another, or a private note to staff.
- Someone with superuser rights to the database server can still read it. Encryption, backups, and restores need the same care as the notes.
- The software does not decide whether notes must be produced. A court's counsel does.
- A judge who leaves must copy or erase the bench before the role is removed.
- The case lists of [the workspace](../roles.md) and the staff's notes are unchanged. A judge can still write a note there for staff to read.
