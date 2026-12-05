# ADR 0024: The real API fronts the development server while the workspace moves onto the write path

- Status: Accepted
- Date: 2026-12-03

## Context

Roadmap step 4 replaces the development server's in-memory commands with the write path one command family at a time, and keeps `cmd/devserver` for UI work until the real API covers every screen. The workspace talks to one API base and one event socket. During the move, some records (filings on the write path) live on the primary and others (the generated fixture) only in the stand-in's memory.

## Decision

1. **The real API is the front door.** In development, `cmd/api -fallback <devserver URL>` answers what the write path covers and passes everything else to the stand-in: reads it has no route for, commands it does not route (including a routed command type whose record is not on the write path, such as Assign to me on a preview task), and command results it does not know. Production has no fallback; there an unrouted command is refused.
2. **One socket.** The API's event socket relays the stand-in's events for the same user, and passes the client's messages (record subscriptions) to it. Command outcomes from the write path come from the API itself.
3. **Merged lists.** A work queue lists its waiting filings from the replica first, then the stand-in's tasks; queue counts add up. A filing on the write path is the task `filing-<filing ID>`.
4. **Filing intake on the write path.** `filing.submit`, `task.assign` (Assign to me, on a filing task), `filing.return` (with a reason; the filer gets a `user.notice` through the outbox), and `filing.accept` run in the command processor. Who did what is the audit trail, which the task detail shows as its history.
5. **Acceptance opens the case through the engine.** A packet that opens a case says how, from packetSpec 4: `opens` names the case type definition's code and creating event, the event's input fields from shared answers (money with its currency), and the participants (the case's key, a participant role of the case type, and the shared key of the name). Acceptance runs that event under the court's published version, in the same transaction as the filing's new status. The case ID is derived from the filing ID, so a redelivery names the same case. A packet without `opens` is refused, not guessed at. Packets that need an examiner's review wait for review commands on the write path.
6. **Confidential filings.** A filing with a confidential form is visible to its filer and to staff holding the workspace role `clerk`; other staff do not see it. Its confidential documents follow the same rule.
7. **The pilot's court.** The processor opens accepted filings' cases in one court (`-court`, the pilot's), until filings carry their court.

## Consequences

- Screens move one family at a time without a flag day, and the stand-in's fixture keeps working beside real records.
- The gateway is development-only plumbing; nothing in production depends on it.
- Issuing documents, examiner review, docketing into an existing case, and hearings are the next families to move.
