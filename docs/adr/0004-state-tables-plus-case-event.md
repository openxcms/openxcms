# 0004. Keep state tables plus an append-only `case_event`, not event sourcing

- Status: Accepted
- Date: 2026-12-01

## Context

The domain model requires a case event history, an official docket, and an audit trail that stay distinguishable. Full event sourcing would derive current state by replaying events. That complicates queries, reporting, schema changes, and court-ordered destruction, where a record must be removed rather than replayed.

## Decision

The command processor writes current-state tables and an append-only `case_event` row in the same transaction. `case_event` records the definition version, actor, prior and resulting states, and affected record IDs. The docket and audit trail are separate tables.

## Consequences

- Queries and reports read ordinary relational tables.
- The event history explains workflow but is not the only source of truth. Tests must check that state and events agree.
- Destruction and redaction orders operate on rows, with their own audited events.
