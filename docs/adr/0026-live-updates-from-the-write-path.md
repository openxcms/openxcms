# ADR 0026: Live updates from the write path reach sockets through the queue database

- Status: Accepted
- Date: 2026-12-03

## Context

ADR 0019 decided that screens subscribe to the records they show and that the processor publishes `record.changed` through the outbox. Until now only the development server pushed changes. On the write path the processor published `record.changed` and `user.notice` messages, and they reached the queue database's `delivery` table, but no API instance read them, so a clerk's second window, or a filer whose filing was returned, heard nothing.

## Decision

1. **Each API instance reads recent handoffs.** It listens for `openxcms_delivery_ready` and `openxcms_command_done` on the queue database, with a 2 s poll as the fallback, and reads the `record.changed` and `user.notice` rows handed off since its last look. It rereads 5 s before that look, because handoffs by different processors can commit out of order, and drops repeats by outbox ID. It needs no write to the queue database, so many instances can read the same rows. The delivery worker still sends (logs, in development) each message, so its state and the undelivered-age metric stay meaningful.
2. **A change waits for its command's outcome.** The processor hands off the outbox before it records the outcome and commit LSN, so a row whose command is still pending is held back until the outcome is in, for up to a minute.
3. **A change waits for the replica.** Before telling anyone, the instance waits until the replica has replayed the commit LSN, so a client that reads again sees the change.
4. **Access is checked when the change is sent, not only when subscribing.** For each connected user, the instance reads the record from the replica with that user's visibility rule (filings: their filer, or staff, with the restricted role for confidential ones; cases and their hearings: as the case reads). A user who may not read the record now is told nothing, which also covers access lost after subscribing. A subscription itself stores only the keys, up to 500 per connection.
5. **What is sent.** As in ADR 0019 and `events.v1.5`: `changed` with the list and detail paths the record appears in (the work queues and the task for a filing; the case lists and the case for a case; the hearing), to every socket of a user who may read it; and `recordChanged` with the record key the workspace subscribes to (`task/filing-<id>`, `court_case/<id>`, `hearing/<id>`) and the commit LSN, to the sockets that show it. `user.notice` goes to its user as `notice`.
6. **The stand-in keeps its own.** Subscriptions are also passed to the development server, which keeps pushing changes to its own records.

## Consequences

- A clerk's other windows, other staff, and filers see write-path changes without reloading, and filers get the court's notices.
- Each change costs one replica read per connected user. That is fine for a court's staff; if it is not, the instance can first narrow to users with a subscription or an open list of that kind.
- Notices reach only users connected at the time. A durable inbox for notices (and mail) is still to come.
- A calendar gap is now a rejection the clerk can act on ("the court calendar does not cover the dates this needs yet") rather than a dead command, when issuing documents or setting a hearing.
