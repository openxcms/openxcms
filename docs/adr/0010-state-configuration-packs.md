# 0010. Keep each state's configuration in a separate repository

- Status: Accepted
- Date: 2026-12-01
- Amended by: [ADR 0034](0034-demo-renditions-of-official-court-forms.md): demo renditions of the official forms in the legal forms research collection, with a fictional court and a notice on every page, are defined here.

## Context

Local procedure, forms, code lists, calendars, fees, and redaction rules differ by state and often by court. Putting them in the engine repository would mix release cycles and give every state's maintainers write access to the engine.

## Decision

- This repository holds the engine, the definition schema, and fictional example definitions only.
- Each state keeps a **configuration pack** in its own repository: case type versions, form definitions, calendars, code lists, fee schedules, and policy settings.
- A configuration pack declares the definition schema version it targets. The engine validates packs in CI and on publication.

## Consequences

- States release configuration on their own schedule, with their own reviewers.
- The definition schema is a public contract and needs versioning and migration notes.
- Example definitions in this repository must be clearly fictional and must not imitate a real court.
