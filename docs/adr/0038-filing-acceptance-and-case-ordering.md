# 0038. Verify filing evidence and order follow-up work by case

- Status: Accepted
- Date: 2026-12-13
- Builds on [ADR 0022](0022-api-routes-commands-and-derives-new-record-ids.md)

## Context

Clerks can accept filings and also submit case commands. A claim that a filing was reviewed cannot establish which documents the clerk accepted. A follow-up filing can also race another command for the same case if each uses a different queue partition.

## Decision

The API resolves the visible filing on a replica before it queues a filing task. Follow-up tasks use the existing case ID. Opening tasks keep the filing ID even after the case opens, identified by the case ID derived from that filing. This preserves the key on retry. If the replica cannot supply a visible record, the API returns 503 without enqueueing. The processor checks the key against the locked filing.

Only `filing.accept` supplies a filing ID and reviewed items to the case engine. The processor reads the filed forms, checks the packet, derives the opening issue date in court time and verifies docket links against that filing. Direct case commands cannot supply review data or run events that docket the lead document or all filed documents.

Packet version 7 lets a follow-up select an event by current state and require text answers to match the accepted opening forms. The processor uses the locked case state for selection. The pinned definition still governs transitions, deadlines and permissions.

## Consequences

A caller must submit a filing and use its task for acceptance. A failed match leaves the filing in intake. The rejection reveals neither answer. The comparison checks consistency with a filed document and does not establish a person's identity. Simulator fixtures can supply review facts directly because they never write court records.
