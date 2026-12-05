# ADR 0027: Hearings, deadlines, reads, and annotations on the write path, and the deferred UI items

- Status: Accepted
- Date: 2026-12-03

## Context

ADR 0024 and ADR 0025 moved filing intake, case opening, docketing, issuing documents, examiner review, and the first hearing onto the write path. The development server still did the rest of a case's working life. That covered continuing, vacating, and recording hearings, and deadlines. It also covered the filtered case lists, search, history, calendars, and party pages for cases on the write path, and notes, flags, annotations, and bookmarks (ADR 0018). Notices to users who were not connected were lost (ADR 0026). Version 1 of the UI specification had also deferred four items: commands that open court forms, a calendar grid, a light theme, and unread state for tasks.

## Decision

### Hearing and deadline commands

1. **New command types.** `hearing.vacate`, `hearing.continue`, `hearing.outcome`, `deadline.satisfy`, and `deadline.extend` run in `internal/casework` (practice-neutral). Each locks the case and checks the expected revision. Each writes the case event, the docket entry, and the outbox in one primary transaction, like ADR 0025's commands.
   - The API resolves a hearing command from the selected hearing. It reads the hearing's case from the replica and sends target `{ caseId, hearingId }`.
   - Deadline commands target the case. They name the deadline in their input.
2. **Rules.**
   - **Vacate.** Only a hearing that has not begun can be vacated.
   - **Continue.** A continuance needs a reason. Its new date must be a court day, after the hearing and after today. The default is 21 days later, rolled forward to a court day by `internal/calendar`. The continued hearing keeps a link to the new one.
   - **Outcome.** An outcome (`held` or `decided`) can be recorded only once the hearing has begun.
   - **Satisfy.** Satisfying a deadline records who satisfied it, and when.
   - **Extend.** An extension needs a reason and a later court day. It supersedes the old deadline with a new one rather than changing the old one.
   - **Limits.** Reasons and notes are limited to 1,000 characters.
   - **Docket entries.** Every change is docketed in plain words, such as "Hearing of March 16, 2027 continued to April 6, 2027. Reason: …".
3. **The citation date applies only to a case's first hearing.** Later hearings are set at the next session.

### Reads

4. **The API serves the case's other reads from the replica.** The development server's answers come after them through the fallback. The endpoints are:
   - case lists with filters, and the filter options;
   - search by `kind` (case, party, task, hearing);
   - case and hearing history, from `case_event`;
   - calendar sessions and their settings;
   - party pages;
   - the Hearing week grid (`/api/v1/hearing-week`).

   Every read applies the same visibility rule as the case detail.
5. **The court's clock in development.** `cmd/api -clock-shift` moves the court's clock, as `cmd/processor -clock-shift` does. It is for development only. With it, "this week" agrees with the processor's "today".

### Annotations and notices

6. **Annotations on the write path go to the annotation database.** This covers notes, flags, annotations, and bookmarks on write-path records. The API writes them directly, as ADR 0018 decided.
   - **Checks.** Before writing, the API checks against the replica that the user may see the record. Annotating also needs the `annotate` permission and a staff role.
   - **Limits.** Notes are limited to 4,000 characters, annotation values to 500, recipients to 20, and bookmarks to 200 a user.
   - **Repeats.** The command ID is a UUID v5 of the user, type, and request ID, so a repeat is harmless.
   - **Outcomes.** The outcome is the write's result, sent on the user's sockets.
   - **Live updates.** `pg_notify('openxcms_annotation', …)` tells every API instance to push `changed` and notices to the other users who may see the record.
   - **The stand-in's records.** Notes on records the stand-in holds stay with the stand-in.
7. **A durable inbox for court notices.**
   - **Storing.** `Env.Notice` writes `user_notice` on the primary in the command's transaction, and publishes `user.notice`. Notices are limited to 1,000 characters.
   - **Seen state.** Seen state is the user's own, in the annotation database (`user_notice_seen`).
   - **Where users see them.** Messages shows the notices as a conversation, "Court notices". The unread badge counts unseen notices, so users who were away still get them.

### The deferred UI items

8. **Commands that open court forms.** A UI spec command may have `form: { href, packet, values }`. It opens the forms page at `#packet=CODE&key=value…`, with values bound to the selected record. The forms page writes each value into the fields with that `shared` key, and never into court-use fields. Opening a packet files nothing.
9. **A `calendar` pane type.** The source answers `{ week, items }` for `?week=YYYY-MM-DD`, or for the current week in the court's time zone. The runtime draws a week of days by hours. Its items are listbox options, chosen like rows. Hearing changes add `/api/v1/hearing-week` to their `changed` paths.
10. **A light theme.**
    - **Generation.** `theme.css` carries both token sets, keyed by `html[data-theme]`. The spec's `theme` is the default, and its `tokens` override only that theme.
    - **Switching.** The `toggleTheme` action switches themes. The browser remembers the choice in `localStorage`, and no setting is stored on the server.
    - **Contrast.** Text on fills uses tokens (`accentText`, `warningText`, `dangerText`), so both themes keep WCAG 2.1 AA contrast. `TestTokenContrast` checks both themes.
11. **Unread state for tasks.**
    - **What it means.** A work-queue task is new (`isNew`, drawn bold) to each user until that user opens it.
    - **Where it is kept.** The API records the opening in the annotation database's `user_record_seen`, because what a user has read is that user's own state, not the court record (ADR 0018).
    - **Refreshing.** The first opening pushes `changed` for that user's queue list.
    - **The stand-in.** It does the same in memory for its tasks.

## Consequences

- A hearing's whole life and a case's deadlines are now on the write path, and every change is docketed and audited.
- The development server's fixture cases have no deadlines or outcomes. The stand-in now rejects `hearing.outcome`, `deadline.satisfy`, and `deadline.extend`, saying so, rather than pretending to commit them.
- **Orders.** Entering an order is a case-type event (`case.event`, such as `enter_appointment_order`) and already runs through the engine. There is no workspace screen yet to fill in and sign the order form. That belongs with issued documents in roadmap step 7.
- **Cost of reads.** Some reads cost one replica query per hearing or row to apply case visibility. That is fine at a court's volumes. A projection can replace it if measurements say so.
- **Unread state.** It is kept per record, not per change. A task that changes after it was opened is not bold again. Whether it should be is left to the pilot court.
- **Theme choice.** It is per browser. A server-side user preference can come with identity (roadmap step 6).
