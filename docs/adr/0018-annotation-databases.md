# 0018. Notes, flags, annotations, and bookmarks live in annotation databases, written directly

- Status: Accepted
- Date: 2026-12-03
- Amends: [ADR 0003](0003-postgresql-command-queue.md) (the queue insert is no longer the API's only database write)
- Amended by: [ADR 0065](0065-judges-bench.md) (judges have a database of their own), [ADR 0059](0059-attorney-offices.md) (attorney offices may share an annotation database, and `cmd/counsel` writes it)

## Context

Users keep their own material about court records: notes, flags, annotations ([ADR 0013](0013-annotations-overlay-the-record.md)), and bookmarks. None of it is a court transaction. It does not change the record, has no legal effect, is never docketed, and never satisfies a rule in a case type definition.

Until now these rows were `user_note` tables on the primary. So they went through the full write path: the queue, the command processor, one primary transaction, and the replica ([ADR 0002](0002-command-processor-owns-the-primary.md), [ADR 0003](0003-postgresql-command-queue.md)). That path exists to keep the court record correct: ordered, deduplicated, revision-checked, audited, and recoverable. Bookmarking a case does not need any of that. It does add queue load, processor work, replica lag, and an asynchronous outcome to every click.

The court's staff are not the only users who annotate. Lawyers, prosecutors, public defenders, and agencies will keep notes and bookmarks on the cases they can see. Their notes are their own work product. They must not sit in the court's database, its backups, or its staff's reach. A law firm's notes about a case are no more the court's than its paper files are.

## Decision

- **An annotation database** holds an organization's own material about court records:
  - `user_note`: notes, flags, annotations, and bookmarks;
  - `user_note_seen`: who has seen which notes;
  - `user_task_pause`: a task a user set aside, until which day, with their note ([ADR 0063](0063-practice-facts-and-personal-work-tools.md));
  - `user_note_recipient`: the users and groups a flag is flagged to.

  Its schema is the migration set `migrations/annotation/`. It is a database of its own, separate from the primary, the replicas, and the queue database.
- **It is not the court record.** Nothing in it is a court transaction. It has no `case_event`, no `audit_entry`, no case revision, and no outbox. Exports, documents, notices to parties, reports, and case type rules use the record, never an annotation database. Annotations still only overlay the record ([ADR 0013](0013-annotations-overlay-the-record.md)).
- **The API writes it directly**, without the command queue or the command processor, in one transaction on that database. The API first authenticates the user. It then checks, against the replica, that the user may see the record the row points at, and for an annotation, that the user holds the `annotate` permission and may edit the field. A request ID per user (`UNIQUE (user_id, request_id)`) makes a repeated request harmless. The answer is the result: there is no pending state and no consistency token. After the commit, the API tells the user's other sessions, and anyone a note or flag notifies, that the data changed. API instances learn of each other's writes through `LISTEN`/`NOTIFY` on the annotation database.
- **One annotation database per organization.** The court's staff share the court's annotation database. Each outside organization that uses the system has its own, created from the same migration set: a law firm, a prosecutor's or public defender's office, an agency. A user reads and writes only their own organization's annotation database. Court staff, and the court's services acting for them, never read another organization's. A flag can be flagged only to users and groups of the author's organization. Each database has its own credentials, backups, retention, and deletion.
- **References by ID only.** Rows name court records by `table_name` and `row_id`, and users and groups by ID. There are no foreign keys into the court's database or into a user directory, which live elsewhere. A row is disclosed only to users of its organization who may see the record it points at *now* (domain rule 3). If a case is later sealed, its notes are hidden from everyone who can no longer see the case, without touching the annotation database.
- **What stays on the primary:** users, groups, roles, and permissions (`app_user`, `app_group`, `user_group`, `user_role`, `group_role`, `user_permission`). They are access control for the court record. Messages also stay for now (`message`, `message_reference`, `message_read`), because they are communication between court staff that may be a public record. Moving them is a separate decision.

## Consequences

- Notes, flags, annotations, and bookmarks are instant. They add no queue or processor load and do not wait for the replica.
- **The write path has a second, deliberate exception.** "The queue insert is the API's only database write" now reads "the API writes only the queue database and annotation databases". The API still never connects to the primary ([ADR 0002](0002-command-processor-owns-the-primary.md)). Code keeps annotation-database connections a separate type, as it does for the primary, replica, and queue connections. Code review must refuse any court transaction routed through an annotation database.
- An annotation database is not reconciled with the primary. After a restore of either, rows may point at records that do not exist yet or no longer exist. The visibility check hides them; nothing breaks. Restore drills restore annotation databases independently.
- Lawyers' work product stays out of the court's database and backups. Hosting several organizations' annotation databases is now an operational task: provisioning one per organization, its credentials, its encryption, and its deletion when the organization leaves.
- Annotations are no longer audited with the record. Who wrote what, and when, is in the annotation database itself (`user_id`, `created_at`), and annotations remain in the record's history view and time slices. If a court needs annotations audited like the record, they must go back through the command path for that court.
- Retention and discoverability of notes are still an open decision, now per organization.
- The development server keeps annotation data in memory, separate from its stand-in court records. The workspace still sends notes, flags, annotations, and bookmarks as commands on `POST /api/v1/commands`, and the development server applies them at once. Moving them to direct annotation endpoints in the API contract is follow-up work.
