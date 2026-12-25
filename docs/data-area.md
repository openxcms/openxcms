# Data binder

Open **View → Data binder** in the workspace or choose **Data** in the documentation binder. The page at [openxcms.org/data/](https://openxcms.org/data/) uses the workspace account. In development you can select a fictional user such as Rosa Okafor. Changing users here also changes the workspace session.

Search for a report by name, group, or description. The binder includes all the [workspace reports](reports.md). The **ClickHouse analytics** group contains clearance rate, case flow by practice, filing cohorts, hearing outcomes and six-week hearing demand. Each result names the engine that handled the court data. PostgreSQL handles these measures when the [warehouse](clickhouse.md) is disabled, unavailable or behind. The demo adds its generated cases in memory.

## Save and share

1. Open a tile. Switch between **Dashboard** and **Listing** to inspect one result. The listing shows up to 100 records. **Download CSV** requests up to 10,000 records and exports the chosen columns.
2. Choose **Clone** in either view. Enter a new name without personal or case information. Choose the opening view, the figures and charts to display, and the columns to include. Keep at least one dashboard element and one column.
3. Leave every role at **No access** for a private copy. To share, choose **View** or **Edit** for each role. A person with multiple roles receives their highest grant. Select **Save copy**. The new tile appears under **Saved reports**.
4. Open **Edit** to rename a copy or change its layout. Only the owner may change access. If someone saves first, reopen the report before making changes. Cloning a shared copy starts with private permissions and does not change the source.

Sharing includes the layout, listing SQL and backlinks. Every user still needs the Reports view and sees only the records they may read. Removing a column does not restrict access to the original report. A shared copy contains no saved results. For example, two clerks can open the same layout and see different counts.

## Edit listing SQL

Choose **SQL** on any report. A template or view-only report opens as a new copy. Give it a name. On a copy you can edit, **SQL** opens the current revision. Use **Clone** for an independent version.

Choose listing columns, pick a field and operator, enter a value and choose **Add filter**. Choose a direction and **Add sort** to order rows. Use **Summarize** to group by the selected field and aggregate another column. You can also type one SQLite SELECT directly. **Reset to selected columns** rebuilds the query and clears custom clauses. **Preview rows** shows up to ten results. Save to use the query for the listing and CSV. The dashboard keeps the original figures.

For example, open **Case flow by practice** and enter

```sql
SELECT practice, SUM(filed) AS filings
FROM caseFlow
GROUP BY practice
ORDER BY filings DESC;
```

The table name and available fields come from the report. The query sees up to 10,000 authorized input rows. Counts and sums apply to those rows. The listing displays up to 100 results and the CSV exports up to 10,000. Use **Backlinks** to record a relationship from the selected field to a field on another report. These links document relationships without loading other reports. Keep case data and personal details out of SQL, including aliases and literals, because everyone with access to a copy can inspect its definition.

The visual query builder and SQL editor were adapted from [fiveql.com](https://fiveql.com/). The FiveQL project retains all rights it holds in the original editor. This adaptation uses FiveQL’s local [sql.js runtime](../internal/dataarea/web/sql-js.LICENSE) in a temporary browser worker. See [ADR 0048](adr/0048-listing-sql.md).

## Integration extracts

1. In **Integrations**, open a service such as **E-filing**. Choose the report listing to use as the source and select **Build SQL with FiveQL**.
2. Give the extract a name. Select columns, add filters and sorting, or edit the SELECT directly. **Preview rows** checks the query against your authorized listing. You can add backlinks and share the definition by role just as you can for reports.
3. Choose **Save integration**. Open the result from **Saved integrations** or the service tile. **SQL** reopens the builder. **Download CSV** runs the query again with your current access. Start a new extract to use another service or source.

The configuration database keeps each revision with its service ID, source, SQL, backlinks, ownership and grants. An extract has no dashboard. The same 10,000 source row limit applies. Saving, previewing and downloading are local staff actions. They never enable the integration or transmit data to a partner. Deployment managers control [connection settings](configuration-area.md#integrations). See [ADR 0049](adr/0049-integration-extracts.md).

## Development

The development nginx site sends `/data/` and `/workspace/api/v1/data/` to `cmd/configsvc`. The [metadata API](../schemas/data.openapi.yaml) reads staff roles from the workspace replica and saves revisions to `report_copy` in the configuration database. The page requests results from `/workspace/api/v1/reports/{id}` on the workspace API. Both services receive the same workspace cookie on API calls. The separate configuration sign-in cannot grant access to reports.

On an existing development host, apply the configuration migration and grants with `OPENXCMS_ENV=DEV scripts/dev-db.sh migrate` before refreshing the units and nginx routes with `scripts/install-dev-service.sh`. Rebuild the generated site with `scripts/deploy-dev.sh`. ClickHouse provisioning is optional and separate. A static preview cannot save layouts. The service requires DEV until workspace sign-in is integrated for production.

[ADR 0046](adr/0046-data-binder.md) describes the design. The [integration test](../tests/integration/data_test.go) covers grants, revocation, retries and conflicts. The [browser test](../tests/e2e/data_test.go) exercises cloning, editing, sharing, keyboard use, translation, downloads and accessibility.
