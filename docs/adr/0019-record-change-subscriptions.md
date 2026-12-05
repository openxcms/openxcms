# 0019. Displays subscribe to the records they show, and flash when one changes

- Status: Accepted
- Date: 2026-12-03

## Context

A clerk's screen goes stale while someone else works the same case. Today the development server broadcasts `changed` events naming API paths, and the workspace reloads any pane whose source matches ([ui-specification](../ui-specification.md)). That works for one server and a handful of users. It has three weaknesses:

- **It is coarse.** A path names a whole list or detail. Any change on it reloads the pane, and the user cannot see what changed.
- **It is broadcast.** The server tells every connected user about every path, not only the users who are looking at it.
- **It has no home in the production design.** The production API learns command outcomes from the queue database ([ADR 0003](0003-postgresql-command-queue.md)), but nothing yet carries "this row changed" from the processor to the screens that show the row.

The proposal is publish/subscribe keyed by record: when a user displays a list of records or one record, each displayed `table_name` + `row_id` is registered with that user. When a write changes the row, the user's socket is told, the display updates, and the changed row or field shows a brief, fading highlight.

Two stores were suggested for the registry: LMDB, or a table in the annotation database.

## Decision

**Subscriptions are session state, held in memory by the API instance that owns the websocket.** They are not stored in an annotation database or in LMDB.

- A subscription only means something while its socket is open, and a socket lives on exactly one API instance. When the socket closes, or the instance restarts, the subscription is gone, and the client re-subscribes on reconnect with what it shows. Nothing needs to survive a restart, so there is nothing to persist.
- An annotation database holds an organization's own material about records, written on purpose by users ([ADR 0018](0018-annotation-databases.md)). Writing one row each time a list scrolls or a record opens would turn every read into a write, in a database per organization that is backed up and retained, for data that is stale within seconds.
- LMDB is local to one process, which is where the subscription already lives in memory. It would add a store to run without adding a reader.

**The registry:** each API instance keeps `(table_name, row_id) → set of connections`, and for each connection the keys it holds. The client replaces a pane's keys when the pane redraws: `{ "type": "subscribe", "pane": "cases/list", "rows": [{ "table": "court_case", "row": "…" }, …] }`. An empty list unsubscribes the pane. A connection holds at most a configured number of keys (500 at first). Lists subscribe to the rows they draw, not every row they could page to.

**Publishing:**

- **Court record writes.** The command processor adds one `record_changed { table, row_id }` message per changed row to the outbox, in the same primary transaction as the change ([ADR 0005](0005-outbox-delivered-through-queue-database.md)). After the commit it hands them to the queue database with the commit LSN, and a `NOTIFY` wakes every API instance. Each instance looks up its subscribers and sends `{ "type": "recordChanged", "table", "row", "lsn" }` on their sockets.
- **Annotation writes** (notes, flags, annotations, bookmarks). The API that writes them publishes the same event after its commit. Other instances learn of it through `LISTEN`/`NOTIFY` on that organization's annotation database, as ADR 0018 already requires. Only that organization's users are told.
- **Membership changes.** A row subscription cannot announce a new row, such as a case added to "Recently opened". A list also subscribes to its own source path, and inserts and removals publish that path, as `changed` events do today.

**Disclosure.** An event carries only the table, the row ID, and the LSN, never data. The client re-reads through the query service with the LSN as its consistency token, and the query service enforces access as on any read (domain rule 3). A subscription is accepted only for a row the user could read when subscribing. Sealing a record, or a user's loss of access, drops the matching subscriptions, so the timing of later changes is not disclosed either.

**The display.** On `recordChanged`, the workspace reloads the affected pane, keeping the scroll position, selection, and focus. Then it highlights what changed:

- in a list, the changed row;
- in a detail, the fields and table rows whose values differ from what was shown before. If none differ visibly, as for a change to a hidden field, the header is highlighted.

The highlight is the accent color at low opacity, fading in over 0.3 s and out over 2 s, once. It never flashes more than three times a second (WCAG 2.3.1). With `prefers-reduced-motion`, it shows without the fade and clears after 2 s. A detail that changes while open also says so once, politely, through an `aria-live` region ("Case updated by another user"). Rows the user changed themselves are not highlighted, because their own command result already confirms the change. Events for one pane within 250 ms reload it once.

## Consequences

- Screens stay current with no polling, and users see what changed.
- Each event goes only to users looking at the row, not to everyone.
- The API instances hold more memory: at most the per-connection key limit for each open socket.
- The processor writes one outbox row per changed row. Bulk commands, such as bulk sealing, can publish many. The handoff batches them, and the API coalesces them per pane.
- Delivery is best effort. An event lost in a restart or reconnect is covered by the client re-subscribing and reloading its panes on reconnect. The court record never depends on these events.
- The development server implements the same protocol in memory, replacing its path broadcast for record panes. It keeps path events for list membership and dashboard tiles.
- This adds the `subscribe` client message and the `recordChanged` event to the websocket contract, and bumps its version.
