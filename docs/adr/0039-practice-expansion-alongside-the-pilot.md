# 0039. Practice areas deepen alongside the pilot

- Status: Accepted
- Date: 2026-12-13
- Amends the sequencing in [ADR 0008](0008-pilot-scope.md)

## Context

[ADR 0008](0008-pilot-scope.md) said to finish one path for Guardian & Conservatorship before starting another practice area. The first Civil and Criminal demos then stopped at review: neither could enter a judgment or a conviction. A review of the [requirements](../requirements/coverage.md) found that most Civil and Criminal requirements had no implementation, and some of them (a deadline for one of several defendants, a record for one count among several) need a shared engine feature that only a second and third practice can test. Waiting for the pilot to finish would leave the engine proven on one practice's shape.

## Decision

- Work on later practice areas may proceed in parallel with the pilot, in the shared engine and in `internal/domain/<practice>` with that practice's configuration. The pilot's milestones keep first priority in the [roadmap](../roadmap.md), and its exit criteria do not change.
- The shared engine stays practice-neutral. A feature that only one practice uses goes in that practice's package. A feature two practices can use goes in the engine, with a test that does not name either.
- Later practices use their own fictional case types (`CV-MULTI`, `CR-FELONY-COUNTS`). They do not replace the demos or the pilot's case types.
- [Requirement coverage](../requirements/coverage.md) states what is built, partly built and missing for Civil, Criminal and Traffic, and a test keeps it in step with the requirements.
- Production use of a later practice still waits for the order in ADR 0008: Probate, then Civil and Family, then Criminal, with Criminal's CJIS review before it handles criminal justice information.

## Consequences

- The engine gains two practice-neutral effects: a deadline can bind one participant, and an event can satisfy one participant's deadline (`satisfyDeadline`). See [case type definitions](../case-type-definitions.md#effects).
- Civil and Criminal records have tables ([migration 0022](../../migrations/primary/0022_civil_and_criminal_records.sql)) and stores in the processor. Their requirements are built in slices, each with simulator scenarios and an integration test.
- Reviews watch for the new packages importing each other and for practice logic in `internal/engine` and `internal/casework`.
- Effort spent here competes with the pilot. The roadmap keeps the pilot's next milestone first, and each expansion item says what it needs from the pilot's team.
