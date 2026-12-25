# The configuration area

The configuration area at https://openxcms.org/config/ shows how the deployment is set up: its databases, its integrations, and the court's configuration files, as tiles in groups, like the [documentation binder](binder.md). The binder's **Configuration** tile links here. Opening a tile shows the item's facts, its settings, and the history of changes. Only the System Admin may open it. A change needs a reason, and every change is recorded ([ADR 0041](adr/0041-configuration-area-and-database.md)).

## Arrange the binder

Clear the search box and choose **Edit layout**. Use the arrows to move a group earlier or later and **Columns** to set its preferred width. Narrow screens show fewer columns. Changes are saved in this browser as you go. Choose **Done** to return to search or **Reset layout** to restore the default arrangement. These preferences have no effect on access or published content.

## Parts

| Part | What it is |
| --- | --- |
| [`ui/config/catalog.yaml`](../ui/config/catalog.yaml) | The catalog: areas, items, and each kind of item's settings, with type, default, help, and how each takes effect. Reviewed like code. |
| `config`, port 5438 in development | The configuration database ([`migrations/config/`](../migrations/config/)): items, current values, and every change. |
| `internal/configarea` | Loads and checks the catalog, checks values, reads and records them, and serves the page and its API. `web/` holds the page. |
| `cmd/configsvc` | The service, on 127.0.0.1:8097, behind nginx at `/config/`. |
| `deploy/dev/openxcms-config.service` | Its systemd unit on the development host. |

## What it holds

### Databases

| Item | Facts shown | Settings |
| --- | --- | --- |
| **Primary** | Address, database, who connects, what it feeds | **For each replica:** WAL retention limit, what happens when it is passed (alert, or invalidate the slot and rebuild), lag alert. **WAL:** level, size between checkpoints, checkpoint interval, compression. **Durability:** synchronous commit, synchronous standby, failover slots. **Backup and recovery:** base backup schedule, WAL archiving, retention, recovery point and time objectives, restore drill. **Connections:** maximum connections, the processor's statement and lock timeouts, idle-in-transaction timeout, minimum TLS version. **Logging:** slow statements, statement kinds (never `mod` or `all`, which would write case data), connections, lock waits, retention. **Maintenance window.** |
| **Workspace replica** | Address, what it replicates, connection settings, roles | Serves (Workspace, Reader service, Reporting, Portal), network zone, replay delay, hot standby feedback, replication slot, backup (rebuilt from the primary, or snapshots), snapshot schedule, connections, statement timeout |
| **ClickHouse analytics** | [Case and hearing projection](clickhouse.md), loader and disclosure rule | Enablement, HTTPS endpoint, separate reader and loader credential references, refresh interval |
| **Public replica** | Address, database, the published tables and columns, connection setting, role | Serves (Portal, bulk data), network zone, TLS on the subscription, tables copied at once, stop on error, backup (resubscribed from the primary), connections, statement timeout, public searches per address |
| **Queue database**, **Court annotations**, **Configuration database** | Address, database, what it holds | Backup schedule, backup retention, row retention, synchronous standby, connections |

PostgreSQL applies one slot WAL limit to every slot (`max_slot_wal_keep_size`), so the primary's page shows the value to apply: the largest of the per-replica limits. A replica that passes its own, smaller limit raises an alert, or has its slot invalidated if its action says so.

### Integrations

Staff with Reports can prepare [SQL extracts in the Data binder](data-area.md#integration-extracts) for each listed service. The binder receives the service ID and title. Connection settings stay in Configuration.

E-filing (OASIS ECF), the criminal history repository, the motor vehicle agency, jail management, mail and notices, email, the payment processor, staff sign-in, attorney sign-in, document storage, the form finder, and telemetry. Each has a status (enabled, disabled, planned), a partner environment, an endpoint (https only), an authentication method, a credential, a timeout, a batch schedule, the attempts before a message is dead, the first retry delay, and a partner contact. The credential is a **secret reference**: the name of a secret in the secret store, such as `kv/efile/client`, never the secret itself.

### Configuration files

Examples of what a court configures, shown read-only: the workspace roles (`ui/roles/clerk.roles.json`), the guardianship petition packet (`definitions/forms/1-guardianship.packet.yaml`), and the conservator's account packet (`definitions/forms/4-account.packet.yaml`). These were the binder's Configuration group.

A file item names a `file` instead of a `kind`. Its path is relative to the catalog's `root` (`../..`, the repository), which is relative to the catalog file. The path must be clean, stay inside the root, and name no hidden file. The service reads each file once, at start-up, up to 1 MiB, and refuses to start if one is missing. Its page shows the path, the format (JSON, YAML, or Text), and the text, with no **Edit** button, settings, or history. A file is changed by review where it is kept, such as the court's configuration pack ([ADR 0010](adr/0010-state-configuration-packs.md)), never on the page: a save to a file item is refused (400).

## How a change is made

1. The System Admin opens an item and chooses **Edit**. The settings become native form controls.
2. They change values, give a reason, and choose **Save changes**.
3. The service checks each value against the catalog: type, bounds, options, cron fields, https, and the shape of a secret name. It also checks that each setting's revision is still the one the editor saw. If anything fails, nothing is saved: the page shows the error at the field, or reports a conflict (409) if someone else saved first.
4. In one transaction, it writes a `config_change` row for each setting that changed, and the new value in `config_value`. A setting left as it was is not a change. A repeated request ID saves once.
5. The page shows the new values and the history: when, which setting, from, to, who, and why.

`config_change` is append-only. The service's role may insert into it and read it, but not update or delete it.

**Changes are recorded, not applied.** Each setting says how it takes effect, such as "ALTER SYSTEM on the primary, then a reload" or "the backup job". Applying them is the deployment's job until the reconciler below exists.

## Who may do what

Only the `system_admin` role opens the area, to view or to change ([ADR 0052](adr/0052-system-admin.md)). The API refuses everyone else: 401 without a sign-in, 403 for any other role.

In development the area signs you in as the System Admin, Maren Solvik ([seeded](../migrations/dev-seed/0010_system_admin.sql), then [renamed](../migrations/dev-seed/0011_rename_system_admin.sql)), without asking. It sets no cookie, so the workspace keeps its own user. `system_admin` is not `configuration_manager`, which publishes case types.

**Config**, **Data** and **Documentation** beside the name are the same three tabs in both areas. A rectangle marks the open one.

The API refuses a POST unless it is JSON and any `Origin` header is this host. The page has a strict content security policy, with no inline script. It sets every server text as text, never as markup, which a unit test checks.

## API

All under `/config/api/`, as JSON, never cached.

| Method and path | What it does |
| --- | --- |
| `GET me` | Whether the System Admin is signed in, and who |
| `GET catalog` | The brand, the notice, and the areas with their tiles, without values (401 or 403 for anyone else) |
| `GET items/{id}` | An item's facts, worked-out values, settings with current values and revisions, and the last 50 changes. For a file item, `file`: its path, format, and text, with no settings or history. |
| `POST items/{id}` | A save: `{requestId, reason, changes: [{key, value, revision}]}`. Answers with the item as it now is, 400 with the refused `key`, 403, or 409. |

## Running it

```sh
OPENXCMS_ENV=DEV scripts/dev-db.sh migrate        # creates the config cluster (5438) and database the first time
source <(scripts/dev-db.sh env)
OPENXCMS_ENV=DEV go run ./cmd/configsvc           # http://127.0.0.1:8097/config/
```

On the development host, `scripts/install-dev-service.sh` installs the unit and the nginx route once, and `scripts/deploy-dev.sh` rebuilds and restarts it.

## Changing the catalog

Add a setting to a kind, or an item to an area, in `ui/config/catalog.yaml`, and restart the service. A file item's text is also read at start-up, so restart after its file changes. An integration also needs `directions`: `outgoing`, `incoming`, or both, for its page in the [data binder](data-area.md#integrations). At start-up it adds new items to `config_item` and retires items the catalog no longer names. A retired item is kept, with its history. A new setting shows its default, at revision 0, until someone changes it. Do not rename a setting's key: its history and value stay under the old key. Add a new setting and retire the old one instead.

## Tests

- **Unit** (`internal/configarea`):
  - the repository's catalog is valid, the primary has per-replica settings, and each file item holds its file byte for byte;
  - bad catalogs are refused, including a file item with a kind or defaults, or a file path that is absolute, unclean, outside the root, or hidden;
  - a file item whose file is missing or a folder is refused;
  - each type's checks and the cron fields work;
  - the slot limit to apply is worked out correctly;
  - the routes refuse a signed-out viewer, every role but the System Admin, a non-JSON or cross-site POST, an unknown item, and a save to a file item;
  - a file item is served with its text, without the database;
  - the headers are strict, and the page never writes markup.
- **Integration** (`tests/integration/config_test.go`):
  - a save records history with the old value, new value, revision, user, and reason;
  - a repeated request saves once, and a stale revision or refused value saves nothing;
  - choices in another order are no change;
  - a dropped item is retired with its history kept;
  - through the service, with the seeded users on the replica: the visitor is Maren Solvik without a cookie, and no other user holds the role;
  - a stale save gets 409, and disabling the account ends access.
- **End to end** (`tests/e2e/config_test.go`), in Chrome with an axe-core scan at each step:
  - it opens as the System Admin without a picker, with the area links;
  - the two areas, and search;
  - open a tile by keyboard;
  - the public replica's facts and settings;
  - a configuration file's text, read-only, with no form or history, and an item with settings after it;
  - edit the primary by keyboard: a value below its minimum is refused at the field, which takes focus; a valid value saves, and the history and slot limit update.

## Open work

- [ ] **Apply the changes:** a reconciler that compares recorded values with each server, shows drift on the page, and applies them through the deployment's tools. For the primary, that is the processor deployment, as with its migrations. Each setting's "takes effect" names the step.
- [ ] **Live status** on each database's page: replay or subscription lag, WAL retained by its slot, last backup. This reads the replicas and the metrics, never the primary.
- [ ] **OIDC sign-in with MFA** through `internal/websession`, so the service can run outside development.
- [ ] **Translation catalogs and Spanish** for the page's labels.
- [ ] **Approval for risky changes**, such as a second person for anything that needs a restart of the primary.
- [ ] **Export and import** of the values, so a state's configuration pack can hold them ([ADR 0010](adr/0010-state-configuration-packs.md)).
- [ ] **More areas**, such as courts and calendars, retention schedules, and the public portal's policy.
