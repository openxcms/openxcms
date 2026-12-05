# 0013. Annotations overlay the record; they never change it

- Status: Accepted
- Date: 2026-12-01

## Context

Users with the annotate right can give a different value for any field of a case or party, for example when they know a recorded judge or address is out of date. The value should appear where the field is shown. But the recorded value is the court's official record, which changes only through audited commands with authority (domain model rule 1). An annotation must not be mistaken for, or silently replace, the record.

## Decision

- An annotation is a user note with a column name: `user_note` (`table_name`, `row_id`, `column_name`, the value, the time, the user). The newest one for a field is in effect; an empty value removes it.
- The UI shows an annotation **in place of** the recorded value, in yellow, and hovering shows who made it, when, and the recorded value.
- The recorded value is unchanged. Exports, documents, notices, and reports use recorded values. An annotation does not satisfy a guard or rule in a case type definition.
- Only users with the `annotate` permission (`user_permission`) may annotate. Annotations are part of the record's history and of time slices: a slice before an annotation does not show it.

## Consequences

- People see corrections where they look, without bypassing the command path that changes the record.
- Annotations can disagree with the record for a long time. A dashboard tile lists the latest ones so that clerks can make the real correction through the proper command, after which the annotation can be removed.
- Screen readers and printed renditions must distinguish annotated values; the UI announces "annotated by" with each one.
