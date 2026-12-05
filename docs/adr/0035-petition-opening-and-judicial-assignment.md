# 0035. Select the opening from the petition and name the assigned judicial officer on issued documents

- Status: Accepted
- Amends [ADR 0024](0024-gateway-and-filing-intake-on-the-write-path.md) and [ADR 0025](0025-filing-into-open-cases-review-issue-docket-hearing.md)
- Date: 2026-12-04

## Context

One petition can request authority over the person, the estate, or both. The opening event, participants, and case number series must agree with the request. The court also needs to issue some documents before a case exists. An officer named on a document must come from the assignment that applied when the court issued it.

## Decision

Packet version 6 allows a court to select the opening case type and participant roles from the exact set of options checked on a required shared answer. The packet specifies every allowed combination. Both number reservation and acceptance resolve the same filed answers. Each resulting case pins its own published definition.

A clerk can designate a presiding judicial officer on an opening filing before issuance. Acceptance records that designation as the initial case assignment. A later assignment ends the prior interval and starts another through an audited case command. Eligible judicial officers hold the judge role directly or through a group and have an active staff account.

A court can require assignment before issuance by setting `requireAssignedJudge` on a packet. Otherwise a document may issue with “To be assigned” while the assignment is pending. An order signed later records the identity of the signing officer.

## Consequences

The pilot court publishes three example case types. Existing fixed-opening packets continue to resolve their configured case type. Reassignment affects subsequent issuance and preserves the bytes and signatures of previously issued documents.
