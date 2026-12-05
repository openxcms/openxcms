# ADR 0025: Issuing, review, filing into an open case, docketing, and hearings on the write path

- Status: Accepted
- Date: 2026-12-03

## Context

ADR 0024 put filing submission, assignment, return, and acceptance that opens a case on the write path. The rest of the intake family, and the first clerk commands on an open case, were still answered by the development server: issuing the court's documents, the examiner's review some packets require, filing into an open case, a clerk's docket entry, and setting the first hearing.

## Decision

1. **Issuing (`filing.issue`).** The processor generates the documents a packet's `issues` call for, stores each as a `.form` document, and adds it to the filing as an `issued` document labeled Issued or Generated for signature. The first time, a filing that opens a case reserves the number that case will have, in its case type's series, so the documents can name it; accepting the filing gives the case that number. The documents name the court's today, the issuing clerk, a judge (the first active user with the `judge` role, until judicial assignment is on the write path), and a first hearing and a report due date `HearingAfterDays` (21) and `ReportAfterDays` (90) days out, each rolled to the next court day on the court calendar, at the court's hearing time and room. The hearing date is kept on the filing. Accepting a filing whose documents are not issued issues them first, in the same transaction.
2. **Review (`review.question`, `review.recommend`).** A packet with `reviewBeforeAccept` starts with review pending. Only the workspace role `examiner` reviews. A question keeps the filing waiting and sends the filer a `user.notice`; a recommendation records the reviewer and findings. The clerk can accept only after a recommendation.
3. **Filing into an open case.** A packet with `existingCase` names its case by number; submission refuses a number that names no case. Packet version 4 adds `files: { event, fields }`: acceptance runs that event of the case's pinned case type with input from the shared answers, the filing's documents as `input.filing.items`, and nothing changes if the engine refuses. Who may file into which case comes with access control (roadmap step 5); for now any active user may.
4. **Court events outside the definition.** `docket.addEntry` (a docket entry in the clerk's words) and `hearing.set` exist for every case type, so they are not in case type definitions. Each is a `case_event` under the case's pinned version by a user holding a staff role of that case type, and moves the case's revision. `hearing.set` sets the case's first hearing at the setting its issued citation names, or `HearingAfterDays` out on a court day, in a `calendar_session` shared by hearings at the same time and room; a case has one scheduled hearing (one without an outcome) at a time. Either command may name the case through its opening filing's task.
5. **Reads.** The API serves cases on the write path from the replica (detail with participants, docket, and hearings; hearing detail; the case lists without filters, merged before the development server's). A case opened from a confidential filing is visible to its filer and to staff with the restricted role; a docket entry whose documents include a confidential filed document is shown only to them.

## Consequences

- The intake family runs end to end on the write path, and the first hearing and docket of a new case with it.
- Filtered case lists, search, history, and notes for cases on the write path are still the development server's.
- Hearing outcomes, continuances, and orders are the next families.
