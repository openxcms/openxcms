# ADR 0023: Case commands run through the engine in the command processor

- Status: Accepted
- Date: 2026-12-03

## Context

Roadmap step 3 puts the case engine (`internal/engine`) on the write path. The engine decides what an event does: whether it is allowed, the new state, fields, docket entries, tasks, deadlines, restrictions, notices, and practice records. Something has to turn those decisions into court-record rows, and the engine must stay practice-neutral and free of database access, so the simulator (`cmd/defsim`) can run the same rules with no database.

## Decision

1. **Three command types** reach the processor: `caseType.publish`, `case.open`, and `case.event` (`internal/casework`). The API routes them (ADR 0022) and derives a new case's ID from the user and request ID, as it does for filings. A case's ID is the partition key of every command on it; publications of one case type share the partition `caseType:<court>:<caseType>`.
2. **One transaction per command.** The handler loads the case and locks it, loads the pinned case type version from `case_type_version.definition` (validated again and checked against its digest), runs `Version.Apply`, and writes the outcome: `court_case`, `case_event` (with the engine's whole outcome as JSON), `docket_entry` and its documents, `task`, `deadline` with its trace, `disclosure_restriction`, `case_participation` and `party`, notices through the outbox, and the audit entry.
3. **Practice records go through a `RecordStore`** per record kind, registered by the processor. Guardianship's store (`internal/domain/guardianship`) writes `gc_appointment`. The engine knows only `Record{Kind, ID, Value}`.
4. **Engine input conventions.** New participants arrive as `input.participants: [{ id, role, name?, partyId? }]`; `id` is the case's own key for the participant. Money arrives as `"<amount> <CUR>"` and is stored as `{ minor, currency }`. Dates in CEL are ISO `YYYY-MM-DD` strings, compared as strings; `today` is the court calendar's date. Numbers in input must be whole.
5. **Actor roles.** A user acts in a case with the case type's staff and judicial roles that they hold as workspace roles, directly or through a group. Participant and appearance roles follow once users are linked to parties.
6. **Publication** needs the workspace role `configuration_manager`. Two versions of a case type effective on one day are refused by the table's exclusion constraint (validation check 6).
7. **Case numbers** are `<case type code>-<year>-<NNNNNN>`, in a gapless series per court, case type, and year, issued in the opening transaction. Real numbering formats come from configuration packs later.
8. **Court calendars** load from `<dir>/<code>.calendar.yaml` (`-calendars`), the configuration pack layout.

## Consequences

- The simulator and the processor apply the same definition the same way; scenarios in `definitions/` are the first test of a definition change.
- A rejected event is a normal outcome with the engine's message; it never changes the record.
- Events that close deadlines (an accounting satisfying its due date) are not yet modeled: open deadlines stay open until a later change adds a `satisfyDeadline` effect.
