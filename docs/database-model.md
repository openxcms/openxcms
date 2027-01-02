# Candidate database model

Use **DAWSON’s PostgreSQL schema as the starting reference for a shared relational court database**. Its published ERD connects cases and docket entries to trial sessions, deadlines, minutes, correspondence, and staff work. The project publishes migration code and a column dictionary under its CC0 dedication. Use our canonical model to decide which relationships to carry over. [DAWSON ERD](https://github.com/ustaxcourt/ef-cms/blob/staging/docs/postgres/schema/erd.mmd) · [Data dictionary](https://github.com/ustaxcourt/ef-cms/blob/staging/docs/postgres/schema/data-dictionary.csv) · [DAWSON repository and dedication](https://github.com/ustaxcourt/ef-cms)

## Proposed relational structure

| Area | Initial tables and relationships |
| --- | --- |
| Court and configuration | `court`, `jurisdiction`, `court_jurisdiction`, `case_type`, `case_type_version`, `event_definition`. Each case event records the definition version used. |
| Case and people | `court_case`, `case_number`, `case_relationship`, `participant`, `case_participation`, `representation`. Use an internal case ID. Scope recognizable numbers by issuing court and series. Store an attorney’s representation of a particular party separately from the attorney’s identity. |
| Intake and official record | `submission` → `filing` → `filing_document`. Record review decisions and recording attempts against the filing. Link successful entry to `docket_entry`. Use `document_version` for the exact bytes received, signed, or released, and link judicial orders and service attempts to the relevant versions. |
| Proceedings and staff work | `calendar_session` → `hearing` → `hearing_outcome`. Each hearing belongs to a case, and a session can host several hearings. Keep `task`, `deadline`, and `case_event` as separately identifiable records. |
| Money and audit | `obligation` (one fee owed by one payer on a case), `payment` (with its receipt number, and for a card only the processor's transaction ID, token, and last four digits), `ledger_transaction`, and `ledger_entry` (balanced, signed lines on `ledger_account` codes) track what was owed, received, applied, waived, and reversed. All four are append-only, and the views `obligation_balance` and `payment_unapplied` compute balances ([ADR 0031](adr/0031-court-ledger-fees-waivers-and-payments.md)). Record business changes in `case_event` and access or administrative actions in `audit_entry`. |
| Notices, service, and orders | `party_address` is the historized address of record. `party_notice` is a notice sent to a participant: electronically through counsel, by mail, or not at all for lack of an address. `service_record` records its service, by the court's mail service or from a proof of service. `court_order` is a signed order: its `.form` document, archival rendition, signature, and the events that signed and entered it. For fee waivers it also records the decision and any partial limit. `waiver_scope` links the order to covered obligations and `available_waiver` calculates remaining relief ([ADR 0043](adr/0043-payment-and-waiver-authority.md)). `document_version.source_version_id` and `rendition` link archival, public, and redacted renditions to their source ([ADR 0032](adr/0032-notices-service-archival-documents-and-signed-orders.md)). |
| Access and public view | `disclosure_restriction` holds within-case restrictions (`kind` `confidential`) and whole-case seals and expungements (`kind` `seal` or `expunge`, target `case`), each in force until an event ends it (`ended_event_id`). `access_grant` holds time-limited break-glass grants with their reasons. `case_disclosure` and `filing_disclosure` are the one read rule every read path applies. `public_case`, `public_party`, `public_hearing`, and `public_docket` are the public projection, kept by the processor under the publication policy recorded in `public_projection_state` ([ADR 0028](adr/0028-sealing-audited-reads-and-the-public-projection.md)). `appearance` holds counsel's appearances, entered and withdrawn by court events. An active one admits the attorney through `case_disclosure`, and the external reader service reads through the `external_*` functions only ([ADR 0030](adr/0030-external-reader-service-appearances-and-enrollment.md)). |

DAWSON keys its case by docket number. In a statewide design, use a stable internal key for references and keep the court-issued number and its issuing scope independently. Keep identity, relationships, and official results relational. Use validated JSONB for versioned local form fields whose structure varies by case type. The configuration approach follows CCD’s separation of typed case data and event definitions. [DAWSON ERD](https://github.com/ustaxcourt/ef-cms/blob/staging/docs/postgres/schema/erd.mmd) · [HMCTS CCD data format](https://github.com/hmcts/ccd-data-store-api/blob/master/docs/api/case-data.md)

## Users, groups, messages, and permissions

Migrations in `migrations/primary/` (development seed data in `migrations/dev-seed/`, applied only when `OPENXCMS_ENV=DEV`):

| Table | Purpose |
| --- | --- |
| `app_user` | People who sign in: OIDC issuer and subject (one sign-in, one account), display name, initials, role title, avatar image, status, and `kind`: `staff` for the workspace or `external` for the reader service. Enrolled and changed only by the `account.*` commands ([ADR 0030](adr/0030-external-reader-service-appearances-and-enrollment.md)). Authority in a case comes from roles, assignments, and appearances, not from this row. Sessions are not here: they live in the queue database's `web_session` ([ADR 0029](adr/0029-oidc-sign-in-and-server-side-sessions.md)). |
| `app_group`, `user_group` | Groups, and the users in each (`user_group` connects users to groups). Changed by the `group.*` commands. |
| `message`, `message_reference`, `message_read` | A message goes to exactly one user or one group. It can carry up to five references to cases or parties. `message_read` records how far each user has read each conversation. |
| `user_permission` | Rights beyond case-level authority, such as `annotate`. In development Rosa and Daniel hold it. |
| `user_role` | Each user's workspace role, such as `clerk`, `examiner`, or `judge`. The role file (`ui/roles/*.roles.json`, [ADR 0014](adr/0014-workspace-roles-in-configuration.md)) says what each role sees and may do; a user without a row has its default role. |
| `group_role` | Workspace roles held through a group: every member holds them too. A user's rights are the union of their own role and their groups' roles ([ADR 0015](adr/0015-field-and-record-rights-in-roles.md)). |
| `workspace_role` | The court's own roles, made in User Admin: one role definition each, as the role file writes it, with a revision ([ADR 0057](adr/0057-user-admin.md)). The role file's roles are not repeated here. |
| `access_change` | What each User Admin command changed on an account, group, or role, for the record's change list. Append-only; the matching `audit_entry` says that it happened. |

`message_reference` points at rows through `table_name` and `row_id` rather than foreign keys; a CHECK lists the tables (`court_case`, `party`). A reference is disclosed only to users who may see the row it points at. Messages about cases may be public records or discoverable, so their retention is an open decision.

## Annotation database: notes, flags, annotations, and bookmarks

Users' own material about court records is **not the court record**, so it is not on the primary. It lives in an **annotation database**, a separate PostgreSQL database with its own migration set, `migrations/annotation/` ([ADR 0018](adr/0018-annotation-databases.md)).

- **Written directly, not through the event queue.** The API writes an annotation database in one transaction. It does not use the command queue, the command processor, or the replica. These are not official transactions: no case event, audit entry, revision, or outbox, and no legal effect. Before writing, the API checks against the replica that the user may see the record the row points at. For an annotation, it also checks that the user holds `annotate` and may edit the field. The answer is the result, with no pending state.
- **One per organization.** The court's staff share the court's annotation database. Every other organization whose users work in the system has its **own** annotation database, created from the same migrations. Examples are a law firm, a prosecutor's office, a public defender's office, and an agency. A lawyer's notes and bookmarks on a case go to their firm's annotation database, never to the court's. The court's staff and services never read them. Each annotation database has its own credentials, backups, retention, and deletion.
- **Attorney offices share one, or have their own.** Outside offices keep their whole office file here: matters, people, evidence, discovery, and time, in the `office_*` tables. Offices that share a database are kept apart by `office_id` and forced row security ([ADR 0059](adr/0059-attorney-offices.md), [attorney offices](attorney-offices.md)).
- **The judges have their own annotation database** ([ADR 0065](adr/0065-judges-bench.md), [migration 0010](../migrations/annotation/0010_judges.sql)). The `judge_*` tables hold notes and marks, folders, work, matters under advisement, watched cases, phrases, links, step-aside names, blocks of time, calendar marks, prepared orders, and grants. Forced row security keeps each judge's private rows to that judge.
- **Supervision agencies are offices too.** Their terms, assessments, contacts, drug tests, consents, phases, and violations are more `office_*` tables ([migration 0008](../migrations/annotation/0008_supervision_offices.sql), [ADR 0060](adr/0060-supervision-offices.md)).
- **No foreign keys out.** Rows identify court records by `table_name` and `row_id`, and users and groups by ID. The court's records and the organization's users live in other databases. A row is shown only to users of its organization who may see the record it points at *now*: sealing a case hides its notes, with no change to the annotation database.

| Table | Purpose |
| --- | --- |
| `user_note`, `user_note_seen` | A note a user attaches to a row of a court table: `table_name`, `row_id`, the text, the time, and the user. A note the viewer has not seen counts as an unread notice. |
| `user_note.column_name` | An **annotation** is a note with a column name: a user's value for one field of one row, shown in yellow in place of the recorded value. It never changes the record ([ADR 0013](adr/0013-annotations-overlay-the-record.md)). An empty value removes it. |
| `user_note.is_flag`, `user_note_recipient` | A **flag** is a note with `is_flag` set, raised with the Flag button. It can name users and groups of the same organization in `user_note_recipient`; with none it is flagged to all of the organization's users. Everyone who may see the row sees the flag, but only its recipients (or, with none, everyone) count it as unread. Notes and flags can also be attached to tasks. |
| `user_note.is_bookmark` | A **bookmark** is a note with `is_bookmark` set and no text: a user's own mark on a case, party, hearing, task, or payment account, listed on their dashboard. It is disclosed only to its author, is never a notice, and is not shown in the record's notes. One per user and row; removing a bookmark deletes the row. |

| `user_notice_seen` | Which court notices (`user_notice` on the primary) each user has seen. Unseen notices count in the Messages badge and show as the "Court notices" conversation ([ADR 0027](adr/0027-court-proceedings-reads-and-annotations-on-the-write-path.md)). |
| `user_record_seen` | Which records each user has opened, by `table_name` and `row_id`, such as work-queue tasks: a task is new (bold) to a user until they open it. |
| `user_task_pause` | A task a user set aside: until which day, and their own note. Only they see it. The task itself does not change ([ADR 0063](adr/0063-practice-facts-and-personal-work-tools.md)). |

On the primary, `user_notice` holds the court's notices to a user, written by the command processor in the transaction of the command that caused them (such as a filing returned to its filer) and published as `user.notice` through the outbox. Notices are court communications, so they stay on the primary; only whether a user has seen one is the user's own state.

A CHECK lists the tables a row may point at: `court_case`, `party`, and, for notes, `task`. Bookmarks may also point at `hearing` and `account`. Notes may be public records or discoverable, so their retention is an open decision, now made per organization.

## Historized attributes

Party names, addresses, contacts, and identifiers, case-specific participant contacts, attorney admissions, and case captions are kept in history tables with a valid-time range and a recorded-time range. Rows are never overwritten, so the court can show every version with the dates it applied, and what the record said before a correction. See [historization](historization.md) and [ADR 0011](adr/0011-bitemporal-historization.md).

## Identifiers, lists, and search

`as_id(text)` reads an identifier a user sent, and answers null for text that is not one. Queries compare the `uuid` column with it, so the indexes serve. Indexes cover cases by opening and filing, parties' participations, sessions by start, and hearings by session. Trigram indexes on party names, captions, and case numbers serve search ([ADR 0066](adr/0066-faster-reads-and-tests.md)).

## Practice-specific tables

Shared: `case_standing` (migration 0028) keeps the orders that stand until they end: warrants, bonds, protection orders with their service, and letters ([ADR 0064](adr/0064-standing-orders-concerns-and-stamps.md)).

| Practice | First records to model |
| --- | --- |
| Criminal | Count and count-specific dispositions and sentences. Retain superseded or amended counts. Built: `criminal_count`, `criminal_count_change`, `criminal_plea`, `criminal_sentence` (migration 0022), and `criminal_arrest`, which keeps every correction (migration 0025), and `criminal_excluded_time` (migration 0026). |
| Civil | Claim, claim parties, and claim-specific relief or disposition. Built so far: `civil_service` (one row per defendant), `civil_judgment` with `civil_judgment_debtor` and `civil_judgment_payment`, and `civil_writ`. Claims are not modeled yet. |
| Family | Person subject to the proceeding and the subject and effective period of each custody, support, or protective order. |
| Probate | Estate, fiduciary appointment, issued authority, inventory, and accounting. |
| Guardianship and conservatorship | Protected person, appointment, granted powers, effective period, and oversight obligations with linked reports and review outcomes. Multiple appointments can exist for one person. |

Use NCSC’s [National Open Court Data Standards](https://www.ncsc.org/our-centers-projects/national-open-court-data-standards) to check reporting grain and terminology. Its [guardianship monitoring guide](https://www.ncsc.org/sites/default/files/media/document/Report_NODS-for-Guardianship-Cases-2024_0.pdf#page=28) calls for comparing the inventory at appointment with later accountings. The [pilot review](research/guardianship-monitoring.md) maps the guide to court records and explains how to derive reporting flags independently of user notes.

Use [OASIS ECF](research/oasis-ecf/operations.md) to check the filing exchange, including separate receipt, review, and docketing outcomes.

Validate the design with cases that break simple assumptions. One submission reaches two dockets and only one records successfully. One sitting decides one case and continues another. One criminal case resolves two counts differently. One conservatorship changes fiduciaries while an annual report is overdue. Each scenario should be explainable from durable records within the five practices’ shared docket and case engine. This document proposes table boundaries. Column types, constraints, and migrations still need validation against those scenarios. [Canonical court-domain model](court-domain-model.md)
