# 0059. Attorney offices share one service and one annotation database, or ask for their own

- Status: Accepted
- Date: 2026-12-28
- Amends [ADR 0018](0018-annotation-databases.md) (one annotation database per organization) and extends [ADR 0030](0030-external-reader-service-appearances-and-enrollment.md)

## Context

ADR 0018 promised attorneys an annotation database for their own material, one for each organization. The external reader service (ADR 0030) let them read the cases they appear in, and nothing more. A prosecutor's office, a public defender, or a law firm needs a whole office system: matters, people, conflicts, deadlines, evidence, discovery, and time ([requirements](../requirements/attorney-offices.md)).

One database and one service for each small firm would be costly to run, and most firms would not ask for it. A large office may require it.

## Decision

1. **Offices share one service and one annotation database by default. An office may ask for its own.** The program (`cmd/counsel`), tables, and page are the same in both. An office that shares is never told that others exist: another office answers 404, its people never appear, and its matter numbers start at 1.
2. **The database keeps offices apart, not only the program.** Every row carries its `office_id`. Row security is forced on every table and reads the office from a setting that lasts one transaction. With no office named, a query finds nothing. References between records include the office, so one office's record cannot point into another's. Each office's files are in a directory of their own.
3. **Membership and role come from the office.** The person signs in with the court's provider for external accounts. The office's own list says who belongs and as what: administrator, attorney, paralegal, investigator, advocate, or staff. An office's administrator maintains it. A person may belong to several offices and changes between them.
4. **A matter is the office's file. It names a court case only by ID.** What the court says about the case is read from the court's replica, as the person asking, each time, through the `external_*` functions. It is never stored. A colleague without an appearance sees the matter and not the case. Reading a sealed or confidential case is audited by the court first, as in ADR 0030.
5. **It is not the court record.** Nothing here is docketed, and the court never reads it. The service sends the court no command except the audit of a read.
6. **Rules that protect people are enforced by the service:** an ethical screen hides that a matter exists. Work product cannot be produced. What was sent cannot be changed. The chain of custody and the activity log can only grow. Nobody approves their own request. A protected person appears by pseudonym to members who do not work with victims.
7. **An operator moves an office** with `cmd/counsel -move-office`. It copies every row and file in one transaction, checks the counts, and closes the office in the old database. The old copy stays closed until the operator deletes it with `-delete-moved-office`, which refuses an office that has not moved.
8. **The office accepts files, unlike the data binder.** An electronic case file is the first thing such an office needs. The public demonstration runs with `-no-uploads`.

## Consequences

- One mistake in a query cannot show one office another's work, because PostgreSQL applies the office to every statement. The service's database role must never own the tables or have `BYPASSRLS`.
- Offices that share a database share its backups. An office whose contract or law requires separate backups, keys, or deletion needs its own database.
- `migrations/annotation` holds these tables for every annotation database. The court's own has them empty, and the court's API role has no rights to them.
- The first version sends no messages, files nothing with the court, and has no portal for clients. [Requirements](../requirements/attorney-offices.md) lists what is missing.
