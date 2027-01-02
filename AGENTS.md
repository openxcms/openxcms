# State court case management system

We are building one open-source case management system (CMS) for U.S. state courts. It combines five areas of practice in one product.

- Criminal CMS
- Civil CMS
- Family CMS
- Probate CMS
- Guardian & Conservatorship CMS

Use the [canonical court-domain model](docs/court-domain-model.md) for shared vocabulary, relationships, and workflow boundaries. All five areas use the same case engine, docket, filing, scheduling, and audit concepts. Model a difference in local procedure through a versioned court or case type definition. Add a practice-specific entity when the court needs to track a distinct legal fact, such as a criminal count or the scope of a fiduciary appointment.

## Current scope: the pilot

Build **Guardian & Conservatorship for one pilot court**, end to end, first ([ADR 0008](docs/adr/0008-pilot-scope.md), [pilot scope](docs/pilot-scope.md)). Probate comes next, then civil and family, then criminal. Later practices may deepen alongside the pilot ([ADR 0039](docs/adr/0039-practice-expansion-alongside-the-pilot.md)), and [requirement coverage](docs/requirements/coverage.md) says where each stands. Keep the shared engine practice-neutral: practice-specific code lives only in `internal/domain/<practice>` and in configuration.

## Decisions and design documents

Accepted [architecture decision records](docs/adr/README.md) are binding. Do not work against one. To change a decision, write a new ADR that supersedes it. Record any new significant decision as an ADR.

| Topic | Document |
| --- | --- |
| The architecture on one page | [architecture.html](docs/architecture.html) |
| Running it on AWS or Azure | [cloud-aws.md](docs/cloud-aws.md), [cloud-azure.md](docs/cloud-azure.md) |
| What to build next | [roadmap.md](docs/roadmap.md) |
| Use case requirements and workflows, by practice area | [requirements/](docs/requirements/README.md) |
| Step-by-step workflows across the five practice areas | [use-cases/](docs/use-cases/README.md) |
| Case type definition format, CEL rules, simulator | [case-type-definitions.md](docs/case-type-definitions.md) |
| Database tables | [database-model.md](docs/database-model.md) |
| Name, address, and other attribute history | [historization.md](docs/historization.md) |
| Calendars and deadline calculation | [calendars-and-deadlines.md](docs/calendars-and-deadlines.md) |
| Person index (same person across cases) | [person-index.md](docs/person-index.md) |
| Sealing, redaction, public access, the public portal | [sealing-and-public-access.md](docs/sealing-and-public-access.md) |
| Money, ledger, payments | [financial.md](docs/financial.md) |
| UI spec format and generator | [ui-specification.md](docs/ui-specification.md) |
| Court form and packet definitions, filing, issued documents | [forms.md](docs/forms.md) |
| Attorney offices: the service prosecutors, defenders, and firms run their own work on, shared or their own | [attorney-offices.md](docs/attorney-offices.md) |
| The judges' bench: a judge's own notes, marks, work, matters under advisement, and orders to sign | [judges-bench.md](docs/judges-bench.md) |
| Supervision agencies: the same service for probation, parole, pretrial, diversion, and specialty courts | [supervision-agencies.md](docs/supervision-agencies.md) |
| Workspace roles: what each user role sees and may do, down to fields and records | [roles.md](docs/roles.md) |
| Reports: caseload, court performance, and calendar figures, each a dashboard or a listing | [reports.md](docs/reports.md) |
| Forms, accessibility, language, performance budgets | [forms-and-ux.md](docs/forms-and-ux.md) |
| Legacy data conversion | [data-conversion.md](docs/data-conversion.md) |
| The documentation binder: every document as a tile, a public, read-only static site at openxcms.org/docs | [binder.md](docs/binder.md) |
| The configuration area: databases and integrations as tiles, opened only by the System Admin, and the court's configuration files, read-only, at openxcms.org/config | [configuration-area.md](docs/configuration-area.md) |
| Backup, recovery, observability | [operations.md](docs/operations.md) |
| Threats and security controls | [threat-model.md](docs/threat-model.md) |
| Evidence behind the model | [reference-systems.md](docs/reference-systems.md), [research library](docs/research/README.md) |

# Architecture

## Stack

- **Back end:** Go only.
- **Database:** PostgreSQL, with one primary, a synchronous standby for failover, and a pool of read replicas, each with one job: workspace, public, reader, and reporting ([ADR 0037](docs/adr/0037-specialized-read-replicas.md)). All are streaming replicas except the public replica, a separate server that receives only the public projection's tables and columns by logical replication ([ADR 0040](docs/adr/0040-public-replica-by-logical-replication.md)). The development setup has one streaming replica that plays the workspace, reader, and reporting roles, and its own public replica.
- **Command transport:** a PostgreSQL-backed queue in a **separate queue database** (its own PostgreSQL instance, not the primary). No separate message broker.
- **Annotation databases:** users' notes, flags, annotations, and bookmarks are not court transactions. They live in an **annotation database**, one per organization: the court's staff have one, and attorney offices share one unless an office asks for its own ([ADR 0059](docs/adr/0059-attorney-offices.md)). The API writes them directly, without the queue ([ADR 0018](docs/adr/0018-annotation-databases.md)).
- **Front end:** SVG in HTML, generated by `cmd/uigen` from YAML UI specs in `ui/specs/` ([UI specification](docs/ui-specification.md), [ADR 0012](docs/adr/0012-declarative-ui-spec.md)). Dark mode, with an icon rail on the left, a text menu bar on top, and nav, list, and reading panes. No frameworks. Change screens by editing the spec, not the generated files; change shared behavior in `internal/uigen`. What each role (clerk, examiner, judge) sees and may do is configured in `ui/roles/*.roles.json` and enforced by the API too. That covers views and commands, the fields of each record type a role may view and edit, and the records it may create or delete. Users hold roles directly and through groups ([roles](docs/roles.md), [ADR 0014](docs/adr/0014-workspace-roles-in-configuration.md), [ADR 0015](docs/adr/0015-field-and-record-rights-in-roles.md)).
- **Transport:** HTTPS for API calls and secure websockets (`wss://`) for command results and live updates. Every call from the front end goes to the API.

## Write path (commands)

The queue database serves as an append-only, application-level write-ahead log (WAL), or commit log, for court-record commands. The caller assigns every new logical write a unique `requestId` (such as a UUID) before submission. The submitting authority and `requestId` together form the idempotency key. A retry with the same key and content recovers the original `commandId` and its status.

1. The API authenticates the caller, checks the request shape, gives the command a command ID, and inserts it into the `command` table in the **queue database**. That insert is the API's only database write for a command. Its only other writes go to annotation databases, which hold no court record (see [Annotation databases](#annotation-databases-not-the-court-record)). The API never connects to the primary.
2. The **command processor** is the only component that connects to the primary. It claims commands from the queue database and processes each one in one primary transaction. It resolves the pinned case type version, authorizes the actor, checks the expected case revision, evaluates guards, and commits the event, the new state, its effects, and the audit reference together (domain model rule 1).
3. After the primary commits, the processor records the outcome (committed, rejected with a reason, or conflict, plus the commit LSN) against the command ID in the queue database. Claims, attempt counts, and outcomes are processing metadata. The accepted command and its position in the partition stay immutable until retention purges the processed entry.
4. No API or query path ever connects to the primary.

Queue requirements:

- **Durability:** the API tells the client that a command was accepted only after the insert commits. The queue database uses `synchronous_commit = on` and has its own standby in production. Preserving acknowledged writes through promotion requires synchronous replication to an eligible standby and fencing the old writer on each database cluster.
- **Claiming:** processors claim work with `SELECT … FOR UPDATE SKIP LOCKED`. `LISTEN`/`NOTIFY` wakes idle processors, with polling as the fallback.
- **Ordering per case:** each command carries a partition key: the case ID, or for pre-case work the filing ID. Commands hash into a fixed number of partitions. A processor must hold a partition's advisory lock before it claims commands from that partition, and processes them in sequence order. On takeover the primary must prevent a stale worker from committing out of order, even if that worker's primary session survives the loss of its queue lock.
- **Delivery is at least once.** The primary and the queue database are committed separately, so a crash between the two commits causes redelivery. The processor removes duplicates on the primary by submitting authority and request ID. Reuse of a request ID with different content is a conflict.
- **Failed commands:** after the configured number of attempts, mark the command `dead` with its last error. Treat each dead command as reconciliation work, never discard it silently.
- **Retention:** keep processed command rows for a configured window, then purge them. The durable record of what happened is `case_event` and `audit_entry` on the primary, not the queue.

Track partition handover, ambiguous commits, outbox replay, and standby promotion in the [open production write-path checks](docs/operations.md#open-work-before-enabling-production-writes).

Outgoing messages (notices, partner exchanges, websocket events) use a **transactional outbox**. The processor writes them to an outbox table on the primary in the same transaction as the change. After commit, the processor copies them to the `delivery` table in the queue database and marks them handed off. Delivery workers send them from there and record each attempt. Because the processor is the only component that reads the outbox, this keeps the rule that only the processor touches the primary.

Why PostgreSQL instead of a broker: court write volume (filings, docket entries, orders, payments) is far below what a `SKIP LOCKED` queue handles. A queue in PostgreSQL also gives one fewer system to run, secure, and back up, and lets us inspect queued commands with SQL. Revisit only if measured load requires it.

## Annotation databases (not the court record)

Notes, flags, annotations, and bookmarks (`user_note`, `user_note_seen`, `user_note_recipient`) are an organization's own material about court records, not court transactions. They live in an **annotation database** (migrations in `migrations/annotation/`), not on the primary ([ADR 0018](docs/adr/0018-annotation-databases.md)).

- **Written directly.** The API writes an annotation database in one transaction, with no queue, no command processor, and no replica wait. Before writing, it authenticates the user and checks against the replica that the user may see the record, and for an annotation, may edit the field. The answer is the result. A request ID per user makes repeats harmless.
- **Never the record.** No `case_event`, `audit_entry`, revision, or outbox. Exports, documents, notices to parties, reports, and case type rules never read an annotation database. Never route a court transaction through one.
- **One per organization.** The court's staff share the court's annotation database. Attorney offices share one service (`cmd/counsel`) and one annotation database, where forced row security keeps each office to itself. An office may ask for its own service and database, from the same program and migrations, with its own credentials, backups, retention, and deletion ([ADR 0059](docs/adr/0059-attorney-offices.md), [attorney offices](docs/attorney-offices.md)). Users read and write only their own organization's. Court staff never read another organization's: a lawyer's notes are their work product.
- **Judges have their own.** The judges' annotation database holds each judge's bench. Forced row security keeps private rows to that judge, and only the judge lets anyone in ([ADR 0065](docs/adr/0065-judges-bench.md), [judges' bench](docs/judges-bench.md)). Never move a judge's papers into the staff's database.
- **References by ID.** Rows name court records by `table_name` and `row_id`, and users and groups by ID, with no foreign keys across databases. A row is shown only to users of its organization who may see the record now, so sealing a case hides its notes.

## Read path (queries)

- All API reads go to a replica.
- **Reading your own write:** the command result includes the commit LSN. A read that carries that LSN as a consistency token waits until the replica has replayed it (`pg_last_wal_replay_lsn()`), up to a timeout. A clerk who dockets an entry must see it on the next read.
- **CQRS here** means separate write and read paths. Reads start against the normalized schema on the replica. Add a read projection only when a screen or report needs one, and build it from committed data.
- **The query service enforces access** (domain model rule 3). Filter docket text, search results, calendars, exports, websocket events, and document downloads, not only documents.
- **Reads that require an audit entry:** access to sealed or restricted material produces an audit command. Release the material only after that audit command has been committed to the queue database.

## Command results in the UI

The API answers a command with its command ID right away. The final outcome (committed, rejected with a reason, or conflict) arrives over the websocket, correlated by command ID, together with the commit LSN. The API learns outcomes from the queue database through `LISTEN`/`NOTIFY` on command completion. The UI shows the command as pending until the outcome arrives. Rejections from commit-time checks are normal results, not transport errors.

## Persistence conventions

- Keep current-state tables plus an append-only `case_event` table, written in the same transaction. Do not use full event sourcing.
- Keep identity, relationships, and official results relational. Use validated JSONB only for versioned local form fields whose shape varies by case type.
- References between records use internal IDs. Court-issued numbers are attributes scoped by issuing authority and series.
- Store document bytes in object storage with object lock (WORM), not PostgreSQL. A `DocumentVersion` row holds the storage reference, media type, and SHA-256 digest. Versions are immutable.
- Record instants as `timestamptz` and keep the court calendar's time zone. Keep date-only legal obligations as local dates. Compute deadlines only through `internal/calendar`.
- Store money as integer minor units with a currency code, in a double-entry ledger. Never use floating point for money. Card data never enters the system.
- Never merge or delete `Party` records to link people. Use the person index.
- **Historized attributes** (party names, addresses, contacts, identifiers, participant contacts, attorney admissions, case captions) live in history tables with `valid_during` and `recorded_during` ranges. Never overwrite them. Use the shared change, correction, and retroactive-change helpers. See [historization](docs/historization.md).

## Case type definitions

- Definitions are YAML files that conform to [`schemas/case-type-definition.v1.schema.json`](schemas/case-type-definition.v1.schema.json). Guards and conditions are CEL expressions ([ADR 0007](docs/adr/0007-cel-for-definition-rules.md)).
- Behavior an expression cannot express goes in a named, versioned Go use case that a definition calls with an `invoke` effect. Do not hard-code one court's procedure in the engine.
- This repository holds only fictional example definitions, plus demo renditions of the researched official court forms, which name a fictional court and say they are not the official forms ([ADR 0034](docs/adr/0034-demo-renditions-of-official-court-forms.md)). Real state configuration lives in each state's configuration pack repository ([ADR 0010](docs/adr/0010-state-configuration-packs.md)).

## Forms and documents

- **Court-generated forms and templates are defined in SVG.** Each `FormDefinition` in a case type version generates its SVG layout and its HTML input screen.
- **Input uses native HTML form controls**, positioned over or beside the SVG layout. Do not build input fields from SVG elements alone.
- **Accessibility:** all UI must meet WCAG 2.1 AA, as the DOJ ADA Title II rule requires of state and local governments.
- **Language:** every label, message, notice, and form instruction comes from translation catalogs. Spanish is required for the pilot.
- **Performance budgets** (95th percentile): read 200 ms, command outcome over the websocket 1 s, reading your own write 500 ms. See [forms and UX](docs/forms-and-ux.md).
- **Output:** the court's official rendition is generated from the SVG. Produce PDF only from SVG, as PDF/A for archival copies. Text that overflows a fixed layout (declarations, narratives) is laid out and paginated server-side in Go.
- **Filed documents are an exception.** Documents that filers submit, including PDFs, are accepted in the formats court policy allows and stored as received. Signed, redacted, and public renditions are separate `DocumentVersion`s linked to their source.

## Security

- Authenticate users through OIDC. Derive case-level authority from `CaseParticipant`, `Appearance`, `JudicialAssignment`, and staff roles, evaluated at commit time and again at the point of disclosure.
- Encrypt data in transit and at rest. Never put secrets, case data, or personal data in logs. Use the correlation ID for tracing.
- Criminal case data must meet the FBI CJIS Security Policy wherever the deployment handles criminal justice information.
- Require MFA for staff and attorneys. Access to restricted material outside a user's normal authority uses audited "break-glass" access with a stated reason. See the [threat model](docs/threat-model.md).
- Sealing, including bulk sealing, runs as ordinary audited commands. Never bypass the engine with a bulk update.
- Use only fictional data in code, tests, fixtures, and examples.

## Observability

Propagate the correlation ID through API, queue, processor, outbox, and delivery with OpenTelemetry. Expose the metrics listed in [operations](docs/operations.md): oldest command age per partition, dead commands, replica lag, and undelivered message age.

# Working in this repository

## Target layout

Create code in this layout when it is first needed.

```text
cmd/api/            HTTPS + websocket API (reads replica, enqueues commands)
cmd/reader/         external reader service: read-only API for attorneys, limited to their appearances
cmd/counsel/        office service: attorney offices' matters, evidence, and discovery, and supervision agencies' cases, contacts, and tests
cmd/processor/      command processor (the only primary connection)
cmd/delivery/       sends outgoing messages from the queue database
cmd/defsim/         case type definition simulator
cmd/uigen/          UI generator: UI spec → SVG-in-HTML front end
cmd/formgen/        court forms filing page, the judges' order page (-orders), and SVG documents from form definitions
cmd/demogen/        demo start page: a tile per development user, Forms, public portal
cmd/splashgen/      the openxcms.org home page: Try it, Documentation, Download
cmd/portalgen/      public portal: search, records, and advanced search over the public API
cmd/devserver/      development stand-in API (OPENXCMS_ENV=DEV only), see docs/dev-server.md
cmd/migrate/        applies a migration set: primary, queue, annotation, or dev-seed
cmd/binder/         builds the documentation binder: a static, read-only site of the project's documents as tiles, see docs/binder.md
cmd/sourcegen/      writes a page per source of the requirements into docs/requirements/sources/
cmd/benchgen/       the judges' bench page, see docs/judges-bench.md
cmd/configsvc/      the configuration area at /config/: databases and integrations, their settings and change history, see docs/configuration-area.md
internal/queue/     queue database: commands, partitions, delivery
internal/processor/ the command processor's core: leases, fencing, receipts, outcomes, outbox handoff
internal/api/       the production API's handlers, outcome push, and metrics
internal/delivery/  the delivery worker: sends handed-off messages, records attempts
internal/tracing/   OpenTelemetry trace context across API, queue, processor, outbox, delivery
internal/oidc/      provider-neutral OpenID Connect client; devissuer/ is a development provider for tests
internal/websession/ OIDC sign-in and server-side sessions, shared by the API and the reader service
internal/reader/    the external reader service's handlers, over the external_* database functions
internal/office/    the office service's records, rules, and handlers, see docs/attorney-offices.md and docs/supervision-agencies.md; web/ holds its page
internal/bench/     the judges' bench: records, rules, and handlers the API mounts at /api/v1/bench; web/ holds its page
internal/ical/      calendar files (.ics)
internal/plaintext/ text the databases can hold: refuses null bytes and broken UTF-8 in addresses and JSON bodies
internal/access/    what a user's roles allow: the role file joined with the court's own roles, enforced by the API and the processor
internal/accounts/  User Admin's commands: accounts, groups, and the court's own roles
internal/intake/    filing commands applied on the primary (practice-neutral)
internal/casework/  case commands: run the engine, write its outcome on the primary (practice-neutral)
internal/history/   historized attributes: change, correction, retroactive change
internal/defsim/    the definition simulator behind cmd/defsim
internal/migrate/   the migration tool
internal/objstore/  document bytes, write-once by SHA-256, and staged uploads
internal/engine/    case engine: definitions, events, guards, rules
internal/calendar/  court calendars and deadline calculation (no database access)
internal/domain/    shared and practice-specific domain records
internal/ledger/    double-entry ledger for court money
internal/pdfa/      PDF/A-2b archival copies drawn from the court's SVG
internal/reports/   the workspace's reports: figures, chart series, and listing rows from the cases a viewer may see (no database access)
internal/publicview/ the public projection: the processor keeps public_* tables under the court's publication policy
internal/publicreplica/ the public replica: what the primary publishes to it (tables, columns), publish and subscribe
internal/uigen/     UI spec parsing, validation, rendering; runtime/ holds natui.js and natui.css
internal/webclient/ the command transport (commands.js) shared by the generated browser pages
internal/devdata/   generated fictional cases and parties, and their search index
internal/devserver/ the development server's handlers
internal/binder/    the binder's builder; web/ holds its page and styles
internal/sources/   the source pages behind cmd/sourcegen, from the requirement documents and sources.yaml
internal/configarea/ the configuration area: catalog, value checks, the config database, its handlers; web/ holds its page
internal/testenv/   OPENXCMS_ENV=DEV test gate
internal/store/     database access (primary and replica kept separate)
internal/demo/      demo start page and court forms use-case page generation
internal/splash/    the home page's generation; its page template and styles
internal/portal/    public portal generation; runtime/ holds portal.js and portal.css
internal/forms/     court form definitions → fillable SVG, filed and issued SVG documents (PDF/A later)
migrations/primary/   schema migrations for the primary, applied in file-name order
migrations/queue/   schema migrations for the queue database
migrations/annotation/  schema migrations for each annotation database (notes, flags, annotations, bookmarks, and attorney offices)
migrations/public/  schema migrations for the public replica: only the public projection's tables
migrations/config/  schema migrations for the configuration database (config): settings, values, and their history
migrations/dev-seed/  fictional seed data, applied only when OPENXCMS_ENV=DEV
ui/specs/           UI specs (*.ui.yaml)
ui/roles/           what each user role sees and may do (*.roles.json), per UI spec
ui/caselists/       the workspace's case lists, shared by the API and the demo
ui/i18n/            translation catalogs (es.json)
ui/preview/         fictional preview data for UI specs
ui/demo/            the demo start page spec (demo.yaml)
ui/splash/          the home page spec (splash.yaml): every text on openxcms.org's front page
ui/portal/          the public portal spec (portal.yaml)
ui/config/          the configuration area's catalog (catalog.yaml): what may be configured
ui/assets/          images copied into generated UIs (the logo, development avatars)
ui/brand/           full-size brand source files (logo)
tests/e2e/          browser tests (Go, chromedp) against the development server
tests/integration/  database tests against PostgreSQL
deploy/dev/         development host service and nginx files
scripts/            development scripts (deploy-dev.sh)
web/                generated front end (web/dist/ is not committed)
schemas/            definition schema and message schemas
definitions/        fictional example case type definitions and scenarios (examples/)
definitions/forms/  fictional court forms (*.form.yaml) and packets (*.packet.yaml)
definitions/calendars/  fictional court calendars (*.calendar.yaml)
docs/binder.json    the binder's catalog: its groups and tiles
docs/               domain model, design documents, ADRs, research
```

Keep the primary, replica, queue-database, and annotation-database connection types separate. Only `cmd/processor` may construct a primary connection, and code review enforces this. Only the API and `cmd/counsel` construct annotation-database connections: the API for the court's staff and, on a separate connection, for the judges; `cmd/counsel` for the signed-in person's office.

## Libraries and tools

- Database access: `pgx`, with `sqlc` for typed queries.
- Migrations: one tool, with separate migration sets for the primary, the queue database, and annotation databases. Only the processor deployment runs primary migrations. Annotation migrations run on every organization's annotation database.
- API contract: an OpenAPI document for HTTP endpoints, plus versioned JSON schemas for commands and websocket events. Change a contract only with a version bump.

## Tests

**Write tests for every step.** Each change comes with the tests that cover it, at every level that applies:

- **Unit tests** for functions and types in isolation.
- **Integration tests** against the real path: API → queue database → processor → primary → replica → API read.
- **End-to-end tests** that drive the generated UI in a browser, including keyboard use and an axe-core accessibility scan.
- **Others as they apply:** definition simulator scenarios, contract tests for API and message schemas, migration tests, and conversion reconciliation tests.

**Tests run only when the environment variable `OPENXCMS_ENV` is `DEV`.** With any other value, or unset, every test suite skips itself.

- Go test packages call `testenv.Main` from `TestMain` (`internal/testenv`).
- End-to-end tests (`tests/e2e`) need Chrome or Chromium on PATH, or `OPENXCMS_CHROME` set to the binary; they skip otherwise. Set `OPENXCMS_AXE` to the local axe-core `axe.min.js` for the accessibility scan. CI supplies both dependencies.
- Database tests (`tests/integration`) need `OPENXCMS_TEST_DATABASE_URL`, and the write path tests also `OPENXCMS_TEST_QUEUE_URL` and `OPENXCMS_TEST_REPLICA_URL`, and the public replica test `OPENXCMS_TEST_PUBLIC_URL` and `OPENXCMS_TEST_PUBLICATION_SOURCE`, and the configuration tests `OPENXCMS_TEST_CONFIG_URL` (`source <(scripts/dev-db.sh env)` sets them all); they create and drop their own schemas, and skip otherwise.
- Python end-to-end suites skip in `conftest.py` unless `OPENXCMS_ENV` is `DEV`.
- For now `OPENXCMS_ENV` is `DEV` everywhere: `.claude/settings.json` sets it for Claude Code sessions, and `scripts/deploy-dev.sh` sets it when unset.

General rules:

- Write unit and integration tests in Go (`go test ./...`). Use Python only for black-box end-to-end tests against a running system.
- Run integration tests against the real path: API → queue database → processor → primary → replica → API read.
- Every scenario in the "Validate the design" paragraph of `docs/database-model.md` and every worked check in `docs/reference-systems.md` becomes an integration test.
- Cover duplicate delivery (including a crash between the primary and queue commits), out-of-order retries, partition lock handover, revision conflicts, and replica lag in tests.
- `scripts/unit-coverage.sh` runs the unit tests and fails if a function listed in `scripts/unit-coverage.txt` is no longer covered in full. The list holds functions that need no database: text, dates, money, rules, and validators. After adding or renaming one, run it with `-update`. Database handlers are covered by the integration tests instead.
- The integration tests also run every command, page, and office or bench write with its first query failing, then its answer being unreadable, then the second query, and so on (`tests/integration/faults_test.go`, `unreadable_test.go`). A failure must be reported as one (an error for the processor to retry, or a 5xx answer), never shown as missing data or as the user's mistake. `OPENXCMS_TEST_FAULTS=off` leaves this out for a quicker run.
- PostgreSQL stores no null byte and no broken UTF-8. A service checks addresses and JSON bodies with `internal/plaintext` before a query sees them, and answers 400 (`tests/integration/text_test.go`).
- `scripts/test-integration.sh` runs the integration tests in two halves at once, balanced by how long each took the last time. Tests never depend on being the only ones on the databases: channels and sessions are shared.
- Load specs, form libraries, and other slow fixtures with `testenv.Loaded`, which reads them once and gives each test its own copy. `newWritePath` and `officeDB` prepare the next test's schemas while the current one runs.
- `OPENXCMS_TEST_SCALE=50000 go test ./tests/integration -run TestPagesAtScale` holds the workspace's pages to their time at a full court's size. Compare IDs with `as_id`, never `id::text`, and keep the ordinary-case shortcut equal to `case_disclosure` ([ADR 0066](docs/adr/0066-faster-reads-and-tests.md)).
- Test text at its edges in `strings_test.go`: other alphabets, exact limits counted in characters, control and direction marks, quotes and markup, and dates that do not exist.
- Every definition change is validated against the schema and its simulator scenarios in CI.
- For each restriction type, test that restricted records are absent from every read path for an unauthorized user.
- Run automated accessibility checks (axe-core) in the end-to-end tests.
- `OPENXCMS_ENV=DEV go test ./internal/uigen/` validates every example UI spec and checks theme contrast. Run `go run ./cmd/uigen -spec <file> -check` after editing a spec.

## Development databases

PostgreSQL 19 ([ADR 0036](docs/adr/0036-postgresql-19.md)) runs as six local clusters, each its own instance: primary (5433), its streaming replica (5434), the queue database (5435), the court's annotation database (5436), the public replica (5437), which receives only the public projection by logical replication ([public replica](docs/public-replica.md)), and the configuration database `config` (5438, [configuration area](docs/configuration-area.md)), with production-like roles ([ADR 0021](docs/adr/0021-development-databases-without-containers.md)). As root:

```sh
OPENXCMS_ENV=DEV scripts/dev-db.sh create   # create, start, set roles, migrate, write /var/lib/openxcms/dev-db.env
scripts/dev-db.sh status | start | stop
OPENXCMS_ENV=DEV scripts/dev-db.sh migrate  # apply new migrations (cmd/migrate, every set)
scripts/dev-db.sh upgrade                 # move the clusters to a new PostgreSQL major version (pg_upgrade)
source <(scripts/dev-db.sh env)           # connection URLs for the processor and the tests
OPENXCMS_ENV=DEV go test ./tests/integration/
go run ./cmd/processor                    # the command processor, against the development databases
go run ./cmd/api -fallback http://127.0.0.1:9095  # the API on 127.0.0.1:8095 (metrics 127.0.0.1:9195), in front of the development server
go run ./cmd/delivery                     # sends handed-off messages (development senders log IDs only)
go run ./cmd/reader -oidc-issuer … -oidc-client-id … -oidc-redirect … -oidc-amr hwk  # the external reader service, given an identity provider
go run ./cmd/counsel -dev -clock-shift 2472h  # the attorney office service on 127.0.0.1:8098, with two fictional offices
scripts/dev-db.sh destroy --yes           # delete every development database
scripts/dev-clickhouse.sh start | stop | status  # ClickHouse reporting, only when working on it; reports use PostgreSQL without it
```

## Development deployment

`scripts/deploy-dev.sh` tests and generates the development site into `../websites/openxcms`, served at https://openxcms.org/. It applies new migrations and restarts the services behind `/workspace/api/`: the API (`cmd/api`), which passes what the write path does not cover to the [development server](docs/dev-server.md) ([ADR 0024](docs/adr/0024-gateway-and-filing-intake-on-the-write-path.md)), the processor, and the delivery worker. It then publishes the example case types (`scripts/publish-dev-case-types.sh`). One-time setup, as root: `OPENXCMS_ENV=DEV scripts/dev-db.sh create`, then `scripts/install-dev-service.sh`, which also installs the openxcms.org nginx site. `PREVIEW=1` deploys a static build with simulated commands instead. The site holds:

- the [home page](docs/dev-server.md#home-page) at https://openxcms.org/: what OPEN x CMS is, with Try it, Documentation, and Download;
- the [demo start page](docs/dev-server.md#demo-start-page) at https://openxcms.org/try/ (Try it): a tile for each development user (opening the workspace as that user), Forms (a page of form use cases), and the [public portal](docs/sealing-and-public-access.md#the-public-portal);
- the clerk workspace at https://openxcms.org/workspace/, with the court forms page (`forms/`), the judges' order page (`orders/`), the judges' bench (`bench/`), and the public portal (`portal/`);
- the [documentation binder](docs/binder.md) at https://openxcms.org/docs/;
- the [attorney offices](docs/attorney-offices.md) at https://openxcms.org/counsel/ (`cmd/counsel`), with two fictional offices and no uploads;
- the [configuration area](docs/configuration-area.md) at https://openxcms.org/config/ (`cmd/configsvc`): the databases and integrations, opened only by the System Admin, and the court's configuration files (roles, form packets), read-only. The binder's Configuration tile links to it.

The OPEN x CMS logo and title on the workspace, forms, orders, and portal pages link to the demo start page, and its logo links to the home page. Development builds (`OPENXCMS_ENV=DEV`) include the user switcher; production builds do not.

## Definition of done

A change is done when:

- it follows the canonical domain model or updates that model in the same change;
- it follows the accepted ADRs, or adds one that supersedes them;
- its tests pass;
- its contracts (OpenAPI and message schemas) are updated;
- it never reads the primary outside the command processor.

## Commits

Commit all changes automatically. When a change is done, commit it without waiting to be asked: the code, its tests, and its documentation in one commit, with a message that says what changed and why. Never commit secrets or build outputs; add new binaries and generated files to `.gitignore` instead.

# Open decisions

Record each decision as an ADR once made.

- **Pilot court:** which court, its legacy system, its mandated forms, and its recovery targets. See [pilot scope](docs/pilot-scope.md).
- **Identity providers:** for staff, attorneys, and the public.
- **Tenancy:** one deployment per state, or many courts sharing one database. This affects every key and every access check.
- **Retention and destruction:** how retention schedules and destruction orders remove or redact records, audit entries, and object-storage bytes.
- **Messages and notes:** retention, records status, and who may read notes on restricted records.
