# 0015. Roles give field and record rights, and groups hold roles

- Status: Accepted
- Date: 2026-12-02
- Amends: [0014](0014-workspace-roles-in-configuration.md)

## Context

[ADR 0014](0014-workspace-roles-in-configuration.md) lets a role file decide which views, commands, and tiles each role has. That is too coarse for court work. A judge needs a party's name and cases but has no need for their home address or phone. An examiner may correct a case's judge but must not change its case type. Some staff set and vacate hearings without being clerks. Courts also give such duties to a team, not to a person, so a role must be assignable to a group as well as to a user.

## Decision

- The role file (version 2, [`schemas/ui-roles.v2.schema.json`](../../schemas/ui-roles.v2.schema.json)) has an **object catalog**. Each record type, such as `court_case`, `party`, or `hearing`, lists its fields. It also lists which fields can be edited at all, and whether a record of that type can ever be deleted. Cases and parties cannot be deleted (AGENTS.md).
- Each role lists its rights per record type: `view` and `edit` (field names, or `*`), `create`, and `delete`. A field a role edits must also be one it views. A type the role does not list shows nothing and allows nothing.
- The UI spec says what each `api` command does to records (`effect: { object, action: create | delete | edit, fields }`) and which record type a list or detail pane shows (`object`). A command whose effect the role's rights do not allow is not offered and is rejected at commit time.
- **Groups hold roles** (`group_role`), as users do (`user_role`). A user's rights are the **union** of their own role and their groups' roles. Their own role decides the start view.
- **Hiding is not the control.** The API leaves fields the caller cannot view out of record reads, record history, annotations, and the change feeds. It rejects edits to fields the caller cannot edit, and creations or deletions the caller is not allowed.

## Consequences

- A court sets field-level and record-level rights in one validated file. CI catches a right on an unknown field, an edit without a view, and a delete on a type that is never deleted.
- Every `api` command that creates, deletes, or edits records needs an `effect`, or the roles cannot limit it. Every record pane needs an `object`, or its fields are not filtered.
- Rights only add up: no role can take away what another of the user's roles grants. A restriction must come from case-level authority or sealing, which still apply on top ([domain model](../court-domain-model.md), rule 3).
- The development server filters JSON responses by record type. The production query service must apply the same filter in its read models.
