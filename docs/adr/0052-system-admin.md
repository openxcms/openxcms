# 0052. Open the configuration area and the data binder to the System Admin only

- Status: Accepted
- Date: 2026-12-23
- Supersedes decisions 4 and 6 of [ADR 0041](0041-configuration-area-and-database.md), who may open the binder in decisions 3 and 5 of [ADR 0046](0046-data-binder.md), and the deployment manager role in [ADR 0050](0050-data-link-schedules.md).

## Context

Any staff member could view the configuration, and any with Reports could open the data binder. Both areas asked the visitor to choose a development user. They are administration tools and need one account.

## Decision

1. A `system_admin` role opens `/config/` and `/data/`. The services refuse every other role on each request, including reads and the table rows of the query editor. The role replaces `deployment_manager`.
2. In development both areas sign the visitor in as the System Admin, Maren Solvik, without asking. They set no cookie. The data binder reads its results from the workspace API as that account, through `cmd/configsvc`, so the workspace keeps its own user.
3. The role reads cases, parties, hearings and payments under the usual disclosure rules. It changes no court record.
4. Scheduled links go only to staff who can open the data binder.

5. A saved report or integration whose owner can no longer open the binder passes to a System Admin. It keeps its grants. Its delivery schedule is off until the new owner turns it on.

## Consequences

Sharing a saved report with another role has no effect until its members also hold `system_admin`. Anyone who reaches the development site opens both areas as the System Admin, so it must hold only fictional data. `cmd/configsvc` still refuses to start outside development. Production needs OIDC sign-in with MFA, and must pass that identity to the workspace API.
