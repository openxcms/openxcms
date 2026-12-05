# UC-01. Look up a case on the public portal

- **Complexity:** Simple: one person, reads only, no sign-in.
- **Practice area:** Any.
- **Actor:** A member of the public, such as a tenant checking an eviction case or a reporter.
- **Goal:** Find a case and read its public parties, hearings, and docket, or check whether a protective order is in force.
- **Requirements:** public access and confidentiality by default ([shared requirements](../requirements/shared.md)).

## Before you start

- The court publishes cases under its public policy. Criminal, civil, and probate cases are public unless marked confidential. Family, juvenile, and guardianship and conservatorship cases are not ([sealing and public access](../sealing-and-public-access.md#public-view)).
- The person needs nothing else: no account, no session.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Visitor | Opens the court's public portal. | Shows the state's name, "Court Public Access Portal", one search box, and an Advanced Search link. |
| 2 | Visitor | Types a name, such as `finch hol`. | Suggests matching cases and parties on every keypress, from the public projection only. Every typed word must start a word of the result. |
| 3 | Visitor | Picks a suggestion with the arrow keys and presses Enter. | Opens the case on a full page: caption, case number, county, filing date, parties, hearings, and docket. |
| 4 | Visitor | Opens a party from the case. | Shows the party and only their *public* cases. |
| 5 | Visitor | Opens Advanced Search, chooses **PO #**, and enters an order number. | Shows the protective order's status only: number, kind, status, issue and expiry dates, and county. It never shows the parties, the case, or the case number. |

## What can go differently

- **The case is not public** (a guardianship, a sealed case, or one marked confidential). The portal answers as if the case did not exist: no suggestion, no result, and 404 for its address. Public search never reveals that a restricted record exists.
- **Too many results.** Advanced Search narrows by kind (case, party, hearing, PO #), file dates, and county, and returns up to 100 records, newest first.

## Result

Nothing is written. The portal reads only the public projection, which the processor rewrites in the same transaction as each change to a case.

## Behind the scenes

- `cmd/portalgen` builds the portal from `ui/portal/portal.yaml` ([ADR 0016](../adr/0016-public-pages-and-public-projection.md)).
- The API's public endpoints ([contract](../../schemas/public.openapi.yaml)) read only the `public_*` tables, as a database role that may read nothing else, and ignore any session they are sent ([ADR 0028](../adr/0028-sealing-audited-reads-and-the-public-projection.md)).
- When a case is sealed (UC-10), its public rows are removed in the sealing transaction, so the portal stops showing it once the replica replays that commit.

## Try it

At https://openxcms.org/try/, choose **Public portal**. Search for a party name, open a case, then try Advanced Search with **PO #**.

## Not built yet

- Redacted public renditions of documents. The portal shows the docket, but no documents yet.
- Bulk data for researchers from the same projection.
