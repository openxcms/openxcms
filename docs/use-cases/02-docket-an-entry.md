# UC-02. Docket an entry and see it at once

- **Complexity:** Simple: one clerk, one command. It shows the write path every other use case relies on.
- **Practice area:** Any.
- **Actor:** Clerk (Rosa Okafor in the demo).
- **Goal:** Add an entry to a case's docket, such as "Proof of personal service on respondent filed", and see it on the next screen.
- **Requirements:** docketing and the performance budget for reading your own write ([forms and UX](../forms-and-ux.md)).

## Before you start

- The case is open, and the clerk's role may send `docket.addEntry` for it ([roles](../roles.md)).

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Clerk | Opens the case from search or Recently opened. | Reads the case from a replica, filtered by what the clerk may see. Subscribes the page to the case, so later changes flash in place. |
| 2 | Clerk | Chooses **Docket entry** and types the entry's text. | Checks the text in the browser. |
| 3 | Clerk | Saves. | The browser gives the command a new `requestId` and sends `docket.addEntry`. The API checks the session and the command's shape and inserts it into the queue database. It answers with a `commandId` at once. The entry shows as pending. |
| 4 | — | — | The command processor claims the command from the case's partition. In one primary transaction it checks the actor's authority and the case revision, and writes the docket entry, a `case_event`, and an `audit_entry`. |
| 5 | — | — | The processor records the outcome, `committed`, with the commit's LSN against the command ID in the queue database. The API hears of it and pushes `commandOutcome` over the websocket. |
| 6 | Clerk | Sees the entry no longer pending. | The page reloads the docket with the header `X-Consistency-Token: <lsn>`. The API waits until the replica has replayed that LSN, then reads. The new entry is there, numbered after the last one. |
| 7 | Other users with the case open | — | Get `recordChanged` for the case. Their docket reloads and the change flashes ([ADR 0019](../adr/0019-record-change-subscriptions.md)). |

## What can go differently

- **The clerk's connection drops after step 3.** The browser retries with the same `requestId`. The API recognizes the idempotency key and returns the original `commandId` and status, so there is never a second entry.
- **The processor crashes between the primary commit and the queue update.** The command is delivered again. The processor finds the request ID on the primary, treats it as a duplicate, and records the original outcome.
- **The case changed in between** (an expected revision check fails). The outcome is `conflict`. The page reloads the case, and the clerk tries again.
- **The clerk may not docket on this case.** The outcome is `rejected` with a reason, shown on the page. It is a normal result, not an error.

## Result

A docket entry, a `case_event`, and an `audit_entry`, written together on the primary. The queue keeps the command until retention purges it. The primary's records are the durable account.

## Behind the scenes

[Architecture](../architecture.html), [ADR 0002](../adr/0002-command-processor-owns-the-primary.md), [ADR 0003](../adr/0003-postgresql-command-queue.md), [ADR 0022](../adr/0022-api-routes-commands-and-derives-new-record-ids.md), and [ADR 0025](../adr/0025-filing-into-open-cases-review-issue-docket-hearing.md). The budgets (95th percentile): outcome over the websocket within 1 s, and the read of your own write within 500 ms.

## Try it

Open the workspace as **Clerk** at https://openxcms.org/try/. Open a case that was opened this session (UC-04 or UC-08 opens one), and add a docket entry. Cases opened through the write path take the full path above. The generated example cases are kept by the development server.

## Not built yet

- Docket entries on the generated example cases go to the development server, not through the queue and processor.
