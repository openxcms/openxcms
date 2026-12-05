# 0002. Only the command processor connects to the primary

- Status: Accepted
- Date: 2026-12-01

## Context

The project separates writes from reads (CQRS). The original rule said nothing may read the primary. But committing a court event correctly requires a consistent read at commit time: the case revision, guard inputs, per-case docket numbering, request-ID deduplication, and the rule that a case number is assigned once in its series. Replicas lag, so doing those checks against a replica could assign the same number twice or accept a stale transition.

## Decision

- The command processor is the only component that connects to the primary. It reads and writes inside one transaction per command.
- No API or query path connects to the primary. All API reads go to replicas.
- Reading your own write uses the commit LSN as a consistency token. A read that carries the token waits until the replica has replayed it, up to a timeout.
- Code keeps primary, replica, and queue-database connection types separate. Only `cmd/processor` constructs a primary connection.

## Consequences

- Commit-time checks are correct without distributed locking.
- Every write is asynchronous from the API's point of view. The UI must show pending commands and receive outcomes over the websocket.
- Reads that themselves require an audit entry (sealed material) produce a command before the material is released.
