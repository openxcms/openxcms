# 0005. Use a transactional outbox, delivered through the queue database

- Status: Accepted
- Date: 2026-12-01

## Context

Domain rule 1 says a required notification is recorded in the same commit as the change and delivered afterwards. Sending from inside the transaction risks sending for a change that rolls back. A separate relay reading the outbox on the primary would break [ADR 0002](0002-command-processor-owns-the-primary.md).

## Decision

- The processor writes outgoing messages (notices, partner exchanges, websocket events) to an outbox table on the primary in the same transaction as the change.
- After commit, the processor copies outbox rows to the `delivery` table in the queue database and marks them handed off.
- `cmd/delivery` sends from the queue database and records each attempt.

## Consequences

- No message is sent for a change that did not commit.
- Delivery is at least once. Receivers and websocket clients must tolerate duplicates, identified by message ID.
- A failed delivery never changes the court record. Delivery that has legal effect is tracked through `ServiceRecord`.
