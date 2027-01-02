# 0014. Workspace roles are configuration, enforced by the API

- Status: Accepted, extended by [0057](0057-user-admin.md), amended by [0015](0015-field-and-record-rights-in-roles.md) (field and record rights; roles held through groups)
- Date: 2026-12-02

## Context

Different staff do different work in one workspace. A clerk processes the work queues: accepting and returning filings, issuing the court's documents, taking payments. An examiner reviews the same filings but does not accept them. A judge works from the hearing calendar and the case record and has no queue. Showing everyone every view and command clutters the screen and invites mistakes. Courts also divide this work differently, so the division must not be written into code.

## Decision

- Each workspace has a role file (`ui/roles/<app>.roles.json`, [schema](../../schemas/ui-roles.v2.schema.json), [guide](../roles.md)) next to its UI spec. For each role it lists the views, the commands (ids or `prefix.*` patterns), the dashboard tiles, the start view, and the permissions the role grants. `defaultRole` applies to a user with no known role and should be the least privileged.
- A user's role is data (`user_role`); the file says what roles mean. A state's configuration pack can ship its own role file ([ADR 0010](0010-state-configuration-packs.md)).
- `uigen` validates the file against the spec and embeds it. The runtime shows the signed-in user only their role's views, commands, menus, and tiles, and lays the shell out without gaps.
- **Hiding is not the control.** The API derives the same limits from the same file and spec: a command type that none of the role's commands sends is rejected at commit time, and an API path read only by the role's hidden views and tiles is refused. Case-level authority (participation, assignment, sealing) still applies on top.

## Consequences

- A court changes who sees what by editing one JSON file, which CI validates with the spec.
- Every new command or view must be placed in the roles that need it; a role only gets what it lists (or matches by pattern).
- Read limits are derived from view sources, so a path shared by an allowed view stays readable. Finer read rules belong to the query service's access checks, not to the role file.
