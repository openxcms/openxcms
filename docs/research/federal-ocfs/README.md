# Federal OCFS — the prototype and the filing-system proposal

The Open Case Filing System studied here is the Federal Courts Software Factory project. Its public feature outline describes an ambitious filing product. The source supplies a much smaller, inspectable application. At revision `f42bcef1fd4197d4b9f3c22935f631667522ca50`, the docket router registers a health check and five operations on to-do records. This is the strongest evidence of what a client can ask that API to do. [Repository](https://github.com/federal-courts-software-factory/open-case-filing-system) · [Pinned router](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/f42bcef1fd4197d4b9f3c22935f631667522ca50/docket-api/src/api/router.rs)

## Trace one write from screen to storage

1. The web page contains a form for a title and content. Its HTTP attributes point to the local docket API. A list on the page periodically requests the current to-dos. This demonstrates submission and refresh across an HTTP boundary. [Web page](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/web/dist/index.html)
2. The API process connects to a SurrealDB context and constructs an Axum router. The create handler accepts a to-do, checks for an existing title, initializes completion and timestamps, then calls the repository. The success result is HTTP 201 with the saved object. The title check explains the prototype's idea of a duplicate. Two legally distinct motions can have identical titles, so the check supplies no evidence of filing identity. [API startup](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/main.rs) · [Create command](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/application/commands/create_todo_command.rs)
3. The domain type carries a storage ID, title, content, completion flag, and creation and update times. The repository selects and writes against the to-do table. The exported database contains one schemaless to-do table populated with examples. A record in this export has neither a court nor a case association. [Domain model](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/domain/models/todo.rs) · [Repository](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/infrastructure/data/repositories/todo_repository.rs) · [Database export](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/database.surql)
4. An update loads the identified record and accepts title, content, and an optional completion value. A deletion checks for the record, removes it, and returns HTTP 204 on success. These operations establish a mutable task lifecycle. A permanent court entry would need independently evidenced correction, strike, and retention semantics. [Update request](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/application/commands/requests/update_todo_request.rs) · [Update command](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/application/commands/update_todo_command.rs) · [Delete command](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/application/commands/delete_todo_command.rs)

### What the read paths tell the caller

The list handler initializes an empty collection and fills it on a successful repository read. It then constructs a success response with a count. Consequently an empty result alone cannot distinguish an empty store from every failure to read it. The single-record handler wraps the repository result with HTTP 200. A court search or a check for outstanding orders would need an unambiguous distinction among no match, access-limited results, and an unavailable source. That is an inference from these handlers. [List query](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/application/queries/get_all_todos_query.rs) · [Single-record query](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/application/queries/get_todo_by_id_query.rs)

## Architecture and evidence of maturity

| Artifact | What can be established |
| --- | --- |
| Rust workspace | The manifest includes a docket API, web server, common library, and Tauri application. The API library names API, application, domain, and infrastructure modules. The create handler directly constructs the concrete repository. Layer names alone do not establish a replaceable persistence interface. [Workspace](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/Cargo.toml) · [API library](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/docket-api/src/lib.rs) |
| Web and desktop | The web entry point exercises the common library. The common example adds one to a number and has a unit test. The Tauri entry point registers a greeting command. These paths demonstrate packaging and integration at prototype scale. [Common source and test](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/common/src/lib.rs) · [Web entry point](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/web/src/main.rs) · [Desktop entry point](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/web/src-tauri/src/main.rs) |
| Persistence and operations | The README discusses PostgreSQL, SQLx migrations, local containers, environment promotion, and deployment tooling. The source path traced above selects SurrealDB. The README is evidence of intended setup and project history. The executable entry point and repository identify the persistence dependency of the inspected path. [Project setup](https://github.com/federal-courts-software-factory/open-case-filing-system#installation) · [Build tasks](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/makefile.toml) |
| API collection | The published Postman collection has five docket-API requests and eighteen database requests. The former exercise to-do creation, retrieval, update, and deletion. The latter concern database administration and data access. Counting all 23 as court operations would substantially exaggerate the prototype. [Postman collection](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/postman.json) |
| Reuse | The repository includes a CC0 1.0 dedication. Its stated ambition is a candidate replacement for federal CM/ECF. Operational claims about federal courts require evidence from the court operating the service. [Project overview](https://github.com/federal-courts-software-factory/open-case-filing-system#about-the-project) · [License](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/LICENSE) |

## All 18 proposed capabilities

The numbers follow the project's feature outline. The right column identifies a question each proposal leaves for a designer. It is analysis, not an assertion about delivered software. [Original feature outline](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/FEATURES.md)

| Item | Proposal in plain language | Domain question |
| --- | --- | --- |
| 1 | Search cases, people, and documents and produce reports | What is the unit counted when one person appears in several roles or cases? |
| 2 | Send updates and reminders | Which delivery results are informational, and which can establish legal service? |
| 3 | Sign and verify documents | Which exact version did a signer attest to, and what evidence supports verification? |
| 4 | Show the case timeline | Which date orders the view when occurrence, receipt, and official entry differ? |
| 5 | Connect to legal research sources | Which authority and edition did a user consult, and did anything enter the case record? |
| 6 | Receive and validate electronic filings | What does a receipt establish before a clerk or record system accepts the submission? |
| 7 | Offer dashboards by user role | Are displayed items derived from a case, a queue assignment, a deadline, or a calendar? |
| 8 | Control access to sensitive material | What role, relationship, target, action, and effective restriction authorize disclosure? |
| 9 | Assign cases and arrange hearings | Who holds the case assignment when a different officer presides over one hearing? |
| 10 | Track court money and integrate billing | Who owns the obligation, who received funds, and which transactions belong to counsel? |
| 11 | Support mobile access | Which case actions, documents, and notices may be accessed on that channel? |
| 12 | Analyze trends and predict outcomes or resource demand | What is an observed disposition, what is an estimate, and who can see either? |
| 13 | Support multiple languages | Which rendition is authoritative and which language did a party receive? |
| 14 | Version, edit, and share documents | At what point does a working draft acquire a fixed filed or signed identity? |
| 15 | Provide a client workspace | Which communications belong to a client and counsel, and which are filed with the court? |
| 16 | Train and assist users | Which materials and support records can be used without disclosing case content? |
| 17 | Keep up with changes in law and procedure | Which effective rule and form edition governed an action already taken? |
| 18 | Restore operations and data after disruption | How would staff reconcile docket entries, document bytes, receipts, and pending work after recovery? |

## What this source establishes about filing

The demonstration returns a saved to-do. A submission receipt, court filing identifier, docket number, and proof of service would each answer a different question. None appears in the registered routes examined here. The Western District of Washington's actual CM/ECF guide illustrates the distinction: returning from payment, completing case opening, and receiving the electronic filing notice are separate steps. That guide documents the district's CM/ECF process. [District court guide, §§7.4–7.6](https://www.wawd.uscourts.gov/sites/wawd/files/AttorneysGuideHowtoOpenaCivilCase_0.pdf#page=24)

**Coverage.** The review followed every route in the inspected docket router, the command and query handlers behind the five data operations, the domain model, repository, database export, full request collection, application entry points, workspace, setup material, and all feature-outline items. Build and deployment descriptions are documentary evidence. Runtime deployment, court acceptance, and any unpublished branches remain unverified.
