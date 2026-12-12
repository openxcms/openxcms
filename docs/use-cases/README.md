# Use cases

Each use case follows one process step by step: who acts, what they do, and what OPEN x CMS does in reply, from the first action to the record it leaves. They run from simple, one person and one command, to complex, several roles over weeks, with orders, deadlines, and restricted records.

The [requirements](../requirements/README.md) say *what* a court needs, area by area. These documents show *how* the parts fit together in one process. Each one names the requirements it covers and the design documents behind each step. It also says how to try the process in the demo at https://openxcms.org/try/, and what is not built yet.

| # | Use case | Practice area | Complexity |
| --- | --- | --- | --- |
| [UC-01](01-look-up-a-public-case.md) | Look up a case on the public portal | Any | Simple |
| [UC-02](02-docket-an-entry.md) | Docket an entry and see it at once | Any | Simple |
| [UC-03](03-note-flag-and-bookmark.md) | Note, flag, and bookmark a case | Any | Simple |
| [UC-04](04-waive-fees-in-an-open-case.md) | Ask the court to waive fees in an open case | Any | Simple |
| [UC-05](05-civil-lawsuit-to-default.md) | Start a civil lawsuit, serve it, and ask for a default | Civil | Medium |
| [UC-06](06-review-a-conservators-account.md) | Review and accept a conservator's account | Guardianship and conservatorship | Medium |
| [UC-07](07-domestic-violence-restraining-order.md) | Get a domestic violence restraining order | Family | Complex |
| [UC-08](08-appoint-a-conservator.md) | Appoint a conservator, from petition to letters | Guardianship and conservatorship | Complex |
| [UC-09](09-probate-an-estate.md) | Probate an estate, from petition to discharge | Probate | Complex |
| [UC-10](10-seal-a-case-and-break-glass.md) | Seal a case, and open it again with break-glass access | Any | Complex |
| [UC-11](11-criminal-complaint-and-plea.md) | File a criminal complaint and a plea form | Criminal | Medium |

## How to read them

- **Actors** include court staff, judicial officers, filers, parties and the public. The [demo users](../roles.md#development-users) include Kenji Nakamura (Civil clerk), Valentina Cruz (Criminal clerk), Rosa Okafor (Probate clerk), Daniel Whitfield (examiner) and Celia Moreno (judge).
- **Steps** are numbered. Each says who acts, what they do, and what the system does, naming the command where there is one, such as `filing.accept`.
- **Behind the scenes** traces the path a step takes ([architecture](../architecture.html)). A command goes from the API to the queue database, then to the command processor and the primary. Its outcome comes back over the websocket, and the next read waits for the replica to replay the commit.
- **Not built yet** is honest about the gap between the use case and the code today. Some steps run only in the [development server](../dev-server.md), and some are only designed.

All names, case numbers, and events are fictional.
