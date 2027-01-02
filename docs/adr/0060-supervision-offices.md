# 0060. Supervision agencies are a type of office, in the same service

- Status: Accepted
- Date: 2026-12-29
- Extends [ADR 0059](0059-attorney-offices.md)

## Context

Probation, parole, pretrial, diversion, and specialty court agencies need what an attorney's office needs: people, a file for each case, a team, dates, documents, and an activity log. They also need records no law office keeps, such as assessments, contacts, drug tests, and phases. Their files are not the court's record. Like attorneys, some agencies will share a service and some will need their own.

## Decision

1. **An office has a type: law or supervision.** Both use `cmd/counsel`, the same annotation database, and the same row security. The type decides which records, roles, rules, and reports the office has. It is set when the office is created.
2. **An agency shares a service by default and may ask for its own**, as ADR 0059 decides for attorneys. An operator makes either type with `cmd/counsel -create-office -office-type`.
3. **The service computes what can be computed.** The end of a term, the level from an assessment, and when a contact is due are never typed. A supervisor approves an override.
4. **Some rules are enforced, not advised.** Treatment details need a consent in force. Only a court or a board can order jail. A violation is not marked revoked unless admitted or proven. A phase needs its days and sobriety, or a reason.
5. **The service suggests, and a person decides.** The agency's guide proposes responses. No assessment instrument is included, and no score comes from a model we made.
6. **The supervised person has a page, not a role in the office.** Their account opens one case and a few fields. It never shows notes, violations, or assessments.
7. **Nothing here changes the court's record.** An officer reads a linked court case only if the court's own rules let them.

## Consequences

- A fix to matters, documents, or row security reaches both types of office.
- One program holds two sets of rules. `internal/office/supervise.go` and `supervision.go` hold those of supervision, and a kind of record names its office type.
- Criminal justice and health information raise the bar for a shared database. An agency whose auditor does not accept it uses its own.
- Reminders, device feeds, laboratories, online payments, and the interstate compact need outside systems. [Requirements](../requirements/supervision.md) lists them as not built.
