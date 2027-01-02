# 0066. Decide access in sets, search the record directly, and open packets one at a time

- Status: Accepted
- Date: 2027-01-01
- Extends [ADR 0015](0015-field-and-record-rights-in-roles.md), [ADR 0019](0019-live-record-updates.md), [ADR 0037](0037-specialized-read-replicas.md), and [ADR 0061](0061-accessible-forms.md).

## Context

The workspace was quick with a few hundred cases and slow with a court's worth. With 50,000 fictional cases, the recent cases took 2.1 seconds, a search 5 to 8 seconds, and the hearing week 5.6. The budget for a read is 200 ms. CPU profiles and query plans showed the causes:

- `case_disclosure` ran once for every candidate case, with several subqueries each time. Almost every case is ordinary: not sealed and not confidential, so the answer is the same for every reader of its division.
- Queries compared `id::text` with the text a user sent. No index can serve that.
- Search compared every name, caption, and number. Reports sent every visible case and hearing to Go to be counted.
- One request read the user's roles up to three times. One change read them once for every connected user.
- The filing page held the forms of every packet: 1 MB before the filer chose one.

## Decision

1. **IDs are compared as IDs.** `as_id(text)` turns an identifier a user sent into a `uuid`, and anything else into null, which matches no row. New queries use it, never a cast of the column.
2. **Ordinary cases are decided inside the query.** A case is ordinary when nothing restricts it. The query then needs only the user's roles, read once. Every other case still goes to `case_disclosure`, which stays the one rule. `TestOrdinaryCasesFollowTheRule` compares the two for every combination of restriction, role, and appearance. **A new restriction must be added to both**, and that test must learn it.
3. **Search uses trigram indexes on the record**, on the replica, with the same words and the same disclosure check as before. There is no second search store to keep in step, and no delay after a filing. This settles the open question of a search database for the pilot.
4. **Reports are counted in PostgreSQL** where the figures are counts. Reports that list records still read them. The development stand-in's cases are added in Go, as before. `TestReportsCountTheSameInTheDatabase` checks the totals against the plain calculation.
5. **Roles are read once for each request**, and once for all connected users when a change is announced. A websocket and a read that waits for the user's own write never reuse them.
6. **A processor's lease uses a pooled connection.** A connection that did not confirm the unlock is closed, never returned. The partition locks stay session locks.
7. **Each packet is a file, read when it is opened.** It carries its own fields' settings, so the form and its checks always match. Its address names its content. A read that fails says so, and the filer can try again.
8. **Archival PDFs use the default compression.** They are 3% larger and take a third of the time.
9. **The web server compresses scripts, styles, and drawings, never the API's answers.** The size of a compressed answer can reveal what it holds (BREACH).

## Consequences

- Six more indexes and three search indexes are kept up to date on every write. Their cost to a command has not been measured at a full court's volume.
- The primary needs the `pg_trgm` extension. It is a trusted extension, so the role that migrates can create it.
- A word of one or two letters cannot use the trigram index. Such a search reads the names as before.
- `TestPagesAtScale` measures the pages. With `OPENXCMS_TEST_SCALE=50000` it also holds them to a budget. Whole-court reports are allowed a second; they run on the reporting replica.
- A filer who loses the connection can no longer open a packet they had not opened before. Packets already open keep working.
- Measure again at the pilot court with its real volume.
