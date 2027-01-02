# ClickHouse for cases and hearings

The [data binder](data-area.md) and workspace share five aggregate [reports](reports.md). Every report also works without ClickHouse.

| Report | Question | API ID |
| --- | --- | --- |
| Clearance rate | How many dispositions were there per filing in the last twelve months? | `clearance` |
| Case flow by practice | Where did filings exceed dispositions? | `caseFlow` |
| Filing cohorts | How many cases filed in each recent month are still pending? | `filingCohorts` |
| Hearing outcomes | What share of settings with outcomes went ahead each month? | `hearingOutcomes` |
| Six-week hearing demand | How many settings and distinct cases appear on each week's calendar? | `hearingDemand` |

NODS case registers, fiduciary work lists, case detail and other reports keep their PostgreSQL paths.

## Provision the database

Use one private database per deployment on a ClickHouse server with the [Atomic database engine](https://clickhouse.com/docs/sql-reference/statements/exchange). The integration test runs ClickHouse 26.8 LTS. Use a dedicated server or network boundary appropriate for restricted court data. Encrypt storage, restrict network access to the two services, and exclude request bodies, input rows and credentials from logs and traces.

Provision separate loader and reader accounts through the deployment's secret store. The following example assumes the accounts already exist. Apply the reader grant after the loader creates the table. Use the [read-only profile](https://clickhouse.com/docs/operations/settings/permissions-for-queries) with `readonly=1` and only the stated [grant](https://clickhouse.com/docs/sql-reference/statements/grant) for the reader.

```sql
CREATE DATABASE IF NOT EXISTS openxcms_analytics ENGINE = Atomic;
GRANT SELECT, INSERT, CREATE TABLE, DROP TABLE ON openxcms_analytics.* TO flow_loader;
-- After the first refresh
GRANT SELECT ON openxcms_analytics.case_flow_v1 TO flow_reader;
```

## Start the loader and the API

| Process | Settings |
| --- | --- |
| Both | `OPENXCMS_CLICKHOUSE_URL` such as `https://analytics.example.invalid:8443/openxcms_analytics`. Include the database in the path. Use separate credentials. Plain HTTP is accepted only for DEV on loopback. |
| Loader only | `OPENXCMS_CLICKHOUSE_LOADER_USER` and `OPENXCMS_CLICKHOUSE_LOADER_PASSWORD`. Give it `OPENXCMS_REPORTING_URL` for the PostgreSQL reporting standby using a read-only role. It checks that the server is in recovery before reading court data. |
| API only | `OPENXCMS_CLICKHOUSE_USER` and `OPENXCMS_CLICKHOUSE_PASSWORD` for the reader. Retain the existing PostgreSQL reporting and workspace connections. Leave the ClickHouse URL unset to disable it. |

Run one loader per database. With the loader environment set, run `go run ./cmd/olap` once and check the row count and replay position. After granting the reader access, start the API with its own environment. Run the loader on a schedule or use `go run ./cmd/olap -interval 5m` to wait five minutes between attempts. The interval is an example. Measure the court's update volume and refresh time before choosing it.

The [configuration area](configuration-area.md) records settings for the System Admin. The deployment applies them. For the optional development systemd setup, supply separate root-only files under `/var/lib/openxcms/`. Put only the loader settings and both URLs in `olap-loader.env`. Put only the ClickHouse endpoint and reader settings in `olap-reader.env`. The development installer includes [openxcms-olap.service](../deploy/dev/openxcms-olap.service) but does not start it. It does not install a database server. `scripts/dev-clickhouse.sh start` runs the server and the loader, `stop` stops both and keeps them from starting with the host. Reports come from PostgreSQL meanwhile.

## What is stored and checked

The [schema](../internal/olap/schema.sql) has one row per case. The loader reads internal ID, revision, practice and filing and disposition instants in Unix microseconds. Under [ADR 0047](adr/0047-clickhouse-hearings.md), the row also contains each hearing start in microseconds paired with its setting status. These arrays have equal lengths, including zero for cases without hearings. No hearing IDs, notes, purposes, locations or people are stored. Filing uses opening receipt or case opening time. Disposition uses the last transition into the current terminal state. Reopening clears that date. A full refresh excludes expunged cases. It also removes old records after deletion or correction. Sealed and confidential facts require restricted storage.

The loader streams batches into a unique staging table, checks the case count, unique IDs and hearing count against its source snapshot, then uses [EXCHANGE TABLES](https://clickhouse.com/docs/sql-reference/statements/exchange) to publish in one operation. The old table is dropped. A failed load before exchange leaves the previous version in place. After an interrupted run, inspect orphaned `case_flow_load_*` tables and retire them under the court's retention policy when no load is active. Account for delayed physical deletion in ClickHouse and any infrastructure snapshots.

**Upgrading an existing deployment.** Ensure the loader can read `hearing`, `calendar_session` and `hearing_outcome` on the reporting standby. Configure encrypted storage as the default for newly created MergeTree tables, including staging. Replace the old loader and run one refresh. It builds the expanded schema in staging and exchanges it with `case_flow_v1`, retaining the table name and existing reader grant. Check the logged `rows`, `hearings` and `replayLSN`. Deploy the current API and binder together. Hearing queries fall back to PostgreSQL if the old schema is still present. Stop the new API's ClickHouse reads before rolling back the loader, since an older loader can omit the arrays.

The API sends the current viewer's visible IDs and revisions as a request-scoped [external table](https://clickhouse.com/docs/engines/table-engines/special/external-data) over the [HTTP interface](https://clickhouse.com/docs/interfaces/http). ClickHouse returns counts by practice. The API rejects missing revisions, inconsistent totals or malformed results and falls back to its original PostgreSQL snapshot. The two-second ClickHouse timeout also triggers fallback. Disclosure checks are mandatory even if PostgreSQL is unavailable. A consistency token or `lsn` query parameter selects the workspace replica directly. Development fixtures are combined in memory and never loaded into ClickHouse.

## Verify and recover

1. As authorized staff, open **Reports → Court performance → Case flow by practice**. Inspect `GET /api/v1/reports/{id}` for each ID above. Check `engine`, `replayLSN` and `asOf`. The LSN describes the PostgreSQL disclosure snapshot. With matching revisions, the engine is `clickhouse`. Repeat with a consistency token for a PostgreSQL comparison at the same data state.
2. Monitor the loader's last successful refresh, duration and row count. Check `openxcms_olap_queries_total` on the internal API metrics listener. Persistent `incomplete` outcomes suggest changed revisions or a lagging refresh. Investigate `error` outcomes for timeouts, credentials, schema or connectivity. Benchmark with representative court volumes. Each query still checks every visible key.
3. For rollback, remove the API's ClickHouse URL and restart it. Stop the loader. After a source restore, fork, or switch to another deployment, keep the reader disabled until a full rebuild and reconciliation. IDs and revisions can recur across restored histories.
4. To test locally, set the [development database variables](../AGENTS.md#development-databases) and `OPENXCMS_TEST_CLICKHOUSE_BIN` to an absolute ClickHouse binary path. Run `OPENXCMS_ENV=DEV go test -count=1 ./tests/integration -run TestClickHouseReporting`. The test starts a temporary loopback server with isolated data and credentials. CI verifies the pinned package before extracting the binary.
