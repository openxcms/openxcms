# UC-10. Seal a case, and open it again with break-glass access

- **Complexity:** Complex: one command that must take effect on every read path, audited reads afterwards, and an emergency path around the restriction that leaves its own trail for review.
- **Practice area:** Any. Sealing is practice-neutral.
- **Actors:** Judge (orders the seal), clerk (enters it), a second clerk outside the case's staff, a supervisor reviewing access, the public.
- **Goal:** Seal a case on a judge's order so that only its audience can see it, and let a staff member reach it in an emergency, with a stated reason and a record of every read.
- **Requirements:** domain rule 3, access at the point of disclosure ([court domain model](../court-domain-model.md)), [sealing and public access](../sealing-and-public-access.md), and [threat model](../threat-model.md) (break-glass).

## Before you start

- The case is on the write path, such as one opened in UC-05 or UC-08. It is public: its parties and docket show on the portal.
- The judge has granted a motion to seal.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Clerk | Opens the case, chooses **Case > Seal case**, and cites the authority: the order granting the motion, entered on the case. | Sends `case.seal` with the authority. |
| 2 | — | — | In one primary transaction the processor records the restriction, a `case_event`, and an `audit_entry`. It also removes the case's rows from the public projection (`public_case`, `public_party`, `public_hearing`, `public_docket`). |
| 3 | Clerk | Sees the case with a "Sealed" chip. | The commit LSN comes back with the outcome. The next read waits for the replica, so the clerk sees the chip at once. |
| 4 | The public | Search the portal for the case's caption or a party's name. | No result, and the case's address answers 404, as if it never existed. |
| 5 | Other users with the case on screen | — | Users outside the seal's audience get `recordChanged`, reload, and find the case gone. No one else is told. Their notes and bookmarks on it are hidden too (UC-03). |
| 6 | A clerk outside the audience | Searches for a party's name, then for the exact case number. | Search by caption or name leaves the case out. The exact number finds it as "Sealed case", without its caption or contents. |
| 7 | Clerk in the audience | Opens the case. | Before releasing it, the API queues an `audit.read` command and waits for the queue to accept it. The processor records `read.sealed.case` in `audit_entry`. If the audit command cannot be queued, the read answers 503 and nothing is shown. |
| 8 | Clerk outside the audience | Must act on the case at once, for example to answer an emergency hearing request. Chooses **Case > Break-glass access**, enters the case number and a reason of at least 10 characters, and confirms. | `access.breakGlass` grants that user two hours of audited access to the case. It publishes the access for review and tells the user when the access ends. |
| 9 | Clerk outside the audience | Opens the case, its docket, and a document. | Each read is audited, as in step 7, under the break-glass grant. |
| 10 | Supervisor | Reviews break-glass use. | The grant was published through the outbox as `access.breakGlass`, with the user, the case, and the reason. The reads during the two hours are in `audit_entry`. |
| 11 | — | Two hours pass. | The grant expires. The next read is refused, and the case disappears from the user's screen. |
| 12 | Judge and clerk | Months later, the judge orders the case unsealed. The clerk runs **Case > Unseal case**, citing that order. | `case.unseal` restores ordinary access and rebuilds the case's public rows in the same transaction. |

## What can go differently

- **The case is expunged** (`case.expunge`). No one is admitted, and break-glass cannot open it.
- **The case is confidential, not sealed**, such as a guardianship. Its docket can stay public while confidential documents are restricted. Reads of the restricted documents are audited the same way.
- **Thousands of cases at once.** A "Clean Slate" law seals eligible criminal records automatically. The court reviews a recorded eligibility run, then queues one `case.seal` per case, each citing its authority. There is no bulk update path around the engine.
- **The reason is too short.** The command is rejected with that reason, and no access is granted.

## Result

The restriction, the seal's authority, and every read of the sealed case, ordinary or break-glass, are in the primary's `case_event` and `audit_entry`. The public projection holds nothing of the case while it is sealed.

## Behind the scenes

[Sealing and public access](../sealing-and-public-access.md#on-the-write-path), [ADR 0028](../adr/0028-sealing-audited-reads-and-the-public-projection.md), and [ADR 0019](../adr/0019-record-change-subscriptions.md) (screens that lose access). One rule decides each case's and filing's disclosure, the primary's `case_disclosure` and `filing_disclosure` functions, which every API read path calls on the replica.

## Try it

Sealing needs a case on the write path. Open one in UC-08, then use the Case menu as **Clerk**. The development server refuses to seal its generated example cases.

## Not built yet

- A review screen for break-glass grants. The grants reach reviewers only as published messages and audit entries.
- The bulk sealing eligibility run and its review.
- Sealing a single document or docket entry rather than the whole case.
- Redacted public renditions of documents.
- A test with 50,000 sealed cases that measures how long until the last record is hidden.
