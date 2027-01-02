# Sealing, redaction, and public access

Domain rule 3 says access is applied at the point of disclosure. This document covers three hard cases: sealing at scale, redaction, and the public view.

## Sealing at scale

"Clean Slate" laws in several states seal eligible criminal records automatically, sometimes hundreds of thousands at a time.

- Bulk sealing is a batch of ordinary audited commands, one per case or record, each citing its authority. There is no "bulk update" path around the engine.
- An eligibility run is a recorded job: the rule version, the input set, the cases selected, and the cases excluded with reasons. Courts can review the run before commands are queued.
- Access filtering reads the restriction from the replica, so a sealed record is hidden on every read path as soon as its command commits and the replica replays it. Tests measure that interval.
- Everything derived from a sealed record must be covered: docket text, search indexes, calendars, exports, the person index, the public projection, and cached renditions.
- Unsealing is the same process in reverse, with its own authority.

### On the write path

[ADR 0028](adr/0028-sealing-audited-reads-and-the-public-projection.md) builds this for cases on the write path.

- **One rule.** The primary's `case_disclosure` and `filing_disclosure` functions decide, for each viewer, whether a case or filing is `hidden`, `open`, `confidential`, or `sealed`. Every API read path calls them on the replica: lists, detail, history, hearings, search, calendars, party pages, work queues, tasks, filings, downloads, dashboards, and websocket events.
- **Commands.** `case.seal`, `case.unseal`, and `case.expunge` cite their authority and are entered by staff or judicial officers. A seal admits the case type's staff and judicial officers and the case's filer. An expungement admits no one. In the workspace they are in the Case menu; a sealed case shows a "Sealed" chip.
- **Lists and search.** Lists show a sealed case to its audience as "Sealed case". Search by caption or party name leaves it out; its exact case number still finds it.
- **Audited reads.** Before the API releases a sealed or confidential case, hearing, history, task, filing, or document, it queues an `audit.read` command. If that fails, the read answers 503. The processor records `read.<level>.<what>` in `audit_entry`.
- **Break-glass.** `access.breakGlass` (Case menu, Break-glass access) takes a case number and a reason of at least 10 characters. It grants a staff user 2 hours of audited access to a sealed or confidential case, publishes `access.breakGlass` for review, and tells the user when access ends. Expunged cases cannot be opened.
- **Leaving screens.** A user who loses access while a record is on screen gets `recordChanged` for it, reloads, and finds it gone. No one else is told.

## Redaction

- Redaction rules are configuration in the state's pack: which fields or patterns (Social Security numbers, financial account numbers, minors' names, protected addresses) are withheld from which audiences.
- A redacted rendition of a document is a new `DocumentVersion` linked to its source, with its own disclosure decision. The original is never altered.
- Automatic detection proposes redactions. A person approves them before a redacted rendition becomes public, unless the court's policy allows automatic release for a specific pattern.

## Public view

- The public portal reads a **public projection**: a separate read model containing only what has been approved for public disclosure. It is built from committed data and never queries restricted tables.
- Confidential by default: juvenile, family, guardianship, and protective-order records are excluded unless court policy publishes a specific record type.
- Bulk data for researchers and the press comes from the same projection, with the same rules.
- Public search does not reveal that a restricted record exists.
- **On the write path** (ADR 0028) the processor rewrites a case's rows in `public_case`, `public_party`, `public_hearing`, and `public_docket` in the transaction of each change to it, under the court's policy (`cmd/processor -public-policy`, example [`definitions/public-policy.yaml`](../definitions/public-policy.yaml)). A changed policy rebuilds the projection at start-up. The API's public endpoints read only those tables, as the `openxcms_public` role (`OPENXCMS_PUBLIC_URL`), which may read nothing else. They read them on the [public replica](public-replica.md), a separate server that receives only those tables and their columns by logical replication, so the court record is not on the server the portal uses ([ADR 0040](adr/0040-public-replica-by-logical-replication.md)).

### The public portal

`cmd/portalgen` generates the portal from `ui/portal/portal.yaml` ([ADR 0016](adr/0016-public-pages-and-public-projection.md)). It reads only the public API ([contract](../schemas/public.openapi.yaml)). The API needs no session and ignores any session it is sent.

- **Search page:** the state's name and "Court Public Access Portal" in the middle of the page, a search box, a Search button, and an Advanced Search link. As in the workspace, suggestions appear on every keypress. The arrow keys choose one and Enter opens it; Enter with no suggestion chosen searches. OPEN x CMS appears only, small, in the footer.
- **Results and records:** `?q=` lists results. `?case=`, `?party=`, `?hearing=`, and `?po=` show one record on a full page, with the search box moved to the top. A case shows its parties, hearings, and docket. A party shows only their public cases.
- **Numbers outside the court:** a case type can mark a field, such as a citation number, with `publicSearch`. The search then finds the public case by it. The page does not show the number.
- **Next court date:** a case and a hearing page show the next scheduled hearing first, with a calendar file to download. The file holds only what the page shows, and both say that the date may change.
- **Advanced Search** (`advanced/`): Search by (Case, Party, Hearing, PO #), search text, file date from and to, and county. It returns up to 100 records, newest first. File dates are the case's filing date; for PO #, the order's issue date.
- **Policy** (`devdata.DefaultPublicPolicy` in development): criminal, civil, and probate cases are public unless marked confidential. Family, juvenile, and guardianship and conservatorship cases are not. A record that is not published answers 404, like a missing one, and is left out of search, party case lists, and hearing lists.
- **Protective orders** are status only: the number, kind, status, issue and expiry dates, and county. The portal never shows the parties, the case, or the case number. 18 U.S.C. § 2265(d)(3) bars publishing anything likely to reveal a protected party's identity or location.

## Tests

- For each restriction type, an integration test asserts the record is absent from every read path for an unauthorized user (`tests/integration/access_test.go`: seal, expungement, confidential filing and its documents, including websocket events and the public API).
- A sealing test with at least 50,000 cases measures throughput and the time until the last record is hidden.
