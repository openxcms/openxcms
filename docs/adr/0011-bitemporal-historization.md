# 0011. Historize changeable attributes with valid time and recorded time

- Status: Accepted
- Date: 2026-12-01

## Context

Parties change their names and addresses, attorneys' standing changes, and captions are amended. A court must show every version with the dates it applied: the name in effect when a document was filed, the address used for service, the caption on an earlier order. Clerks also correct mistakes, and the record must show what it said before a correction.

Overwriting current values loses this history. Keeping only an effective-date history cannot distinguish "the name changed" from "we fixed a typo".

## Decision

- Historize selected attributes of long-lived records in separate tables with two half-open ranges: `valid_during` (when the fact was true or legally effective) and `recorded_during` (when the court's record said so).
- The initial set is party names, addresses, contacts, and identifiers; case-specific participant contacts; attorney admissions; and case captions. The list and the table pattern are in [historization](../historization.md).
- A GiST exclusion constraint over both ranges prevents conflicting values, such as two legal names for the same day at the same recorded instant.
- Rows are never updated in place, except to close recorded time. Changes are audited commands with a source and authority.

## Consequences

- The court can answer "what is it now", "what was it on date D", and "what did the record say at instant T".
- Writes are more complex: one change closes a row and inserts one or two rows. Shared helper code in `internal/store` implements the change, correction, and retroactive-change operations, so no use case writes history rows by hand.
- Each historized table needs `btree_gist`, a `<table>_current` view, and a trigger that rejects other updates.
- Former values can be sensitive. Each history row carries its own disclosure restriction.
