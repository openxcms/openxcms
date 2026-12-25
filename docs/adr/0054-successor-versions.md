# 0054. Let an open-ended case type version run until its successor starts

- Status: Accepted
- Date: 2026-12-23

## Context

A published case type version never changes. A database constraint also refused any two versions of a case type whose dates overlap. An open-ended version therefore blocked every later one: its end date could not be added. The fix that ends an appointment on discharge was edited into the published `GC-CONS-ESTATE` version 3 and never reached the court.

## Decision

1. An open-ended version is in effect until a version with a higher number starts. A new case takes the version with the latest start on or before the court's date.
2. Publication refuses every other overlap: the same start date, a higher number that starts earlier, or a start inside a version that has an end date. `defsim -check` applies the same rule.
3. Published rows stay as they are. `case_type_version.effective` keeps the declared dates. A unique index stops two versions from starting on the same day.
4. Open cases stay on the version they pinned.

## Consequences

A court can publish a correction without knowing the end date in advance. A reader of `case_type_version` must not take an open upper bound to mean the version is still in effect. `GC-CONS-ESTATE` version 3 is restored and version 4 ends the appointment. Cases already on version 3 need the explicit migration event before a discharge ends their appointment.
