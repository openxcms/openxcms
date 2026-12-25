# 0041. Keep the deployment's configuration in a configuration database, viewed and changed at /config/

- Status: Accepted, decisions 4 and 6 superseded by [ADR 0052](0052-system-admin.md)
- Date: 2026-12-16

## Context

How a deployment is set up is spread across files and people's heads: `scripts/dev-db.sh`, systemd units, environment files, the operations and cloud documents, and settings typed into each PostgreSQL server. Several decisions call for settings that someone must choose and then keep: each replica's job ([ADR 0037](0037-specialized-read-replicas.md)), the public replica's subscription ([ADR 0040](0040-public-replica-by-logical-replication.md)), WAL limits for replication slots, backup schedules, recovery targets, session timeouts (engineering backlog item 13), and the partner integrations on the roadmap. Nobody can see them in one place, and there is no record of who changed one, when, or why.

The [documentation binder](../binder.md) shows the project's documents as tiles in groups, with search, and opens each in place. The same shape suits configuration: a tile for each database and each integration, opening to its facts and settings.

Configuration is not the court record. A change to a WAL limit is not a court transaction, so it does not belong on the command path or the primary. It still needs an audit trail.

## Decision

1. **A configuration database, `config`, on a PostgreSQL server of its own.** Its migrations are a separate set (`migrations/config/`). It holds the catalog's items (`config_item`), each setting's current value (`config_value`), and every change (`config_change`), append-only. Each change row records the change set, the old and new values, the new revision, the reason, the user, and the time. A server of its own keeps the configuration readable when the court's databases are down, which is when it is most needed.
2. **The catalog says what may be configured.** `ui/config/catalog.yaml` lists:
   - the areas, today *Databases* and *Integrations*;
   - their items;
   - for each kind of item, its settings in sections, each with a type, a default, help, and how it takes effect.

   The catalog is reviewed like code, and the database holds only values. Types are text, number (with unit and bounds), boolean, choice, choices, schedule (cron), url (https only), and secret reference. A secret reference is the name of a secret in the secret store, never the secret itself. A setting may be **per replica**, such as the primary's WAL retention limit for each replica.
3. **A service of its own, `cmd/configsvc`, serves the page and its API at `/config/`.** The page looks like the binder and shares its stylesheet. It shows areas and tiles with search, and each item's facts, settings, and history. It uses native form controls.
4. **Staff view, deployment managers change.** Any active staff member may view the configuration. Only a holder of the `deployment_manager` role, held directly or through a group, may change it. That role is separate from `configuration_manager`, which publishes case types. Every save needs a reason. The service checks each value against the catalog, and checks that the revision the editor saw is still current, or it saves nothing (409). A repeated request ID saves once. The service's database role may insert into and read `config_change`, but not update or delete it.
5. **It never connects to the primary.** It reads users and roles from the workspace replica. Changes are **recorded, not yet applied**: each setting says how it takes effect, such as "ALTER SYSTEM on the primary, then a reload", and the page says that the deployment applies them. A reconciler is the next step. It would compare the recorded values with each server and apply them through the deployment's own tools, which for the primary means the processor deployment.
6. **Sign-in is the development user switcher for now.** The workspace's development cookie is scoped to `/workspace/`, so the area has its own cookie, scoped to `/config/`, with `SameSite=Strict`. The service refuses to start unless `OPENXCMS_ENV=DEV`. OIDC sign-in through `internal/websession`, with MFA, comes before any production use.

## Consequences

- One place shows how the deployment is set up, and the history records each change and its reason.
- The development host runs a sixth PostgreSQL cluster (5438) and another service behind nginx.
- Until the reconciler exists, a recorded value and a server's actual setting can differ. The page says so on every item.
- The page is in English only, like the binder. It is an operations tool for deployment staff, not a page for court users or the public. Moving its labels into the translation catalogs, with Spanish, remains open work.
- In development anyone can sign in as any fictional user, including a deployment manager, as in the workspace. The data is fictional, and nothing is applied to a server.
- Steps, tests, and open work are in [the configuration area](../configuration-area.md).
