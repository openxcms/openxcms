# 0008. Pilot completed in stages

- Status: Accepted. [ADR 0039](0039-practice-expansion-alongside-the-pilot.md) amends its sequencing: later practices may deepen alongside the pilot.
- Date: 2026-12-01

## Context

The pilot will build all five practice areas, but one at a time.  The first will be Guardian & Conservatorship.


## Decision

- Build one complete path for Guardian & Conservatorship at one pilot court before starting another practice area.
- Probate follows, because it shares appointments and accountings with guardianship.
- Civil and family follow probate. Criminal comes last because it carries the most partner integrations and CJIS obligations.

Guardianship is first because volumes are lower, the domain model already has a worked guardianship example, appointment monitoring is a well-defined set of deadlines and reports, and partner integrations are few.

## Consequences

- The shared engine is proven on real work before it carries five practices.
- Shared concepts (case, docket, filing, hearing, order, deadline, service, audit) must stay practice-neutral even though only one practice uses them at first. Reviews check for guardianship-specific logic leaking into the engine.
- Scope and the pilot court are described in [pilot scope](../pilot-scope.md).
