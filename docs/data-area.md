# Data binder

Open **View → Data binder** in the workspace or choose **Data** in the documentation binder. The page at [openxcms.org/data/](https://openxcms.org/data/) uses the workspace account. In development you can select a fictional user such as Rosa Okafor. Changing users here also changes the workspace session.

Search for a report by name, group, or description. The binder includes all the [workspace reports](reports.md). The **ClickHouse analytics** group contains clearance rate, case flow by practice, filing cohorts, hearing outcomes and six-week hearing demand. Each result names the engine that handled the court data. PostgreSQL handles these measures when the [warehouse](clickhouse.md) is disabled, unavailable or behind. The demo adds its generated cases in memory.

## Arrange the binder

Clear the search box and choose **Edit layout**. Use the arrows to move a group earlier or later and **Columns** to set its preferred width. Narrow screens show fewer columns. Changes are saved in this browser as you go. Choose **Done** to return to search or **Reset layout** to restore the default arrangement. These preferences have no effect on access or published content.

## Create and schedule

A deployment manager with Reports access (Daniel Whitfield in development) can select **New report** or **New integration**. Select the source listing. For an integration, choose a configured service or **Standalone integration**. Give the definition a name and preview the query. Choose **Configure** to set up sharing and scheduling.

1. Under **Role access**, choose who can open the link. Delivery includes the owner and active staff with Reports who have a view or edit grant. A private definition goes only to its owner.
2. Under **Schedule delivery**, choose **Data binder** for the **Delivered links** group or **Email link** for individual emails. Email is available when the deployment has a mail service. Both links open the latest version under the recipient's current permissions.
3. For the second Monday of each month, select **Monthly**, **Second**, **Monday** and a time in the displayed court zone. Other options include **Send on save**, **Daily**, **Weekly**, and the first through fifth or last matching weekday of the month.
4. Save and check **Next run** on the definition. Reopen **Edit** to change the schedule or choose **Off** and save to cancel. While scheduled, only the administrator who owns the definition can edit it. A clone starts with delivery off.

The schedule delivers links. The workspace computes the report when each recipient opens it. The message contains no report name, SQL, result rows or attachments.

## Save and share

1. Open a tile. Switch between **Dashboard** and **Listing** to inspect one result. The listing shows up to 100 records. **Download CSV** requests up to 10,000 records and exports the chosen columns.
2. Choose **Clone** in either view. Enter a new name without personal or case information. Choose **Configure**, then select the opening view, the figures and charts to display, and the columns to include. Keep at least one dashboard element and one column.
3. Leave every role at **No access** for a private copy. To share, choose **View** or **Edit** for each role. A person with multiple roles receives their highest grant. Select **Save copy**. The new tile appears under **Saved reports**.
4. Open **Edit** to rename a copy or change its layout. Only the owner may change access. If someone saves first, reopen the report before making changes. Cloning a shared copy starts with private permissions and does not change the source.

Sharing includes the layout, listing SQL and backlinks. Every user still needs the Reports view and sees only the records they may read. Removing a column does not restrict access to the original report. A shared copy contains no saved results. For example, two clerks can open the same layout and see different counts.

## Edit listing SQL

Choose **SQL** on any report. A template or view-only report opens as a new copy. Give it a name. On a copy you can edit, **SQL** opens the current revision. Use **Clone** for an independent version.

Search the field list on the left and check the columns to include. **Data** previews up to ten rows. **SQL** shows the editable query. **Graph** charts the first numeric field in the preview, with labels from the first column when available. In **Criteria**, pick a field and operator, enter a value and choose **Add filter**. Choose a direction and **Add sort** to order rows. Use **Summarize** to group by the selected field and aggregate another column. You can also type one SQLite SELECT directly. **Reset to selected columns** rebuilds the query and clears custom clauses. **Preview rows** shows up to ten results. Save to use the query for the listing and CSV. The dashboard keeps the original figures.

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

1. In **Integrations**, open a service such as **E-filing**. The editor opens immediately. Choose a listing in **Source** above the editor. New extracts start with no source selected.
2. Give the extract a name. Select columns, add filters and sorting, or edit the SELECT directly. **Preview rows** checks the query against your authorized listing. You can add backlinks and share the definition by role just as you can for reports.
3. Choose **Save integration**. Your editable tiles in **Saved integrations** reopen the editor with the saved source selected. **Cancel** opens the saved result. View-only tiles open the result directly. **Download CSV** runs the query again with your current access. Start a new extract to use another service or source.

The configuration database keeps each revision with its service ID, source, SQL, backlinks, ownership and grants. An extract has no dashboard. The same 10,000 source row limit applies. Staff can schedule internal links separately. They never enable the integration or transmit data to a partner. Deployment managers control [connection settings](configuration-area.md#integrations). See [ADR 0049](adr/0049-integration-extracts.md).

## Delivery service

Apply the Config DB migrations and grants before restarting `cmd/configsvc`. It checks every 30 seconds. A missed run is delivered once on recovery, then the schedule advances to the next future occurrence. A fifth weekday skips months without that weekday. A local time skipped by daylight saving is omitted and a repeated time runs once. Failed deliveries retry after five minutes. Successful recipients have receipts in `data_link` and are skipped on retry. A revised definition replaces its previous schedule and inbox entry.

Binder delivery works without mail credentials. To enable email set the following in the service environment.

- `OPENXCMS_DATA_ORIGIN` is the trusted HTTPS site origin, such as `https://court.example`.
- `OPENXCMS_DATA_MAIL_URL` is the HTTPS endpoint for the mail provider.
- `OPENXCMS_DATA_MAIL_FROM` is the approved sender address.
- `OPENXCMS_DATA_MAIL_TOKEN` comes from the deployment secret store.

The provider must accept a bearer-authenticated JSON POST with `from`, a one-address `to` array, `subject` and `text`, deduplicate on `Idempotency-Key`, and return 2xx on acceptance. The service looks up current staff email addresses on the replica. In DEV use a test mail sink and fictional staff. The development switcher is for demonstration only. See [ADR 0050](adr/0050-data-link-schedules.md).

## Development

The development nginx site sends `/data/` and `/workspace/api/v1/data/` to `cmd/configsvc`. The [metadata API](../schemas/data.openapi.yaml) reads staff roles from the workspace replica and saves revisions to `report_copy` in the configuration database. The page requests results from `/workspace/api/v1/reports/{id}` on the workspace API. Both services receive the same workspace cookie on API calls. The separate configuration sign-in cannot grant access to reports.

On an existing development host, apply the configuration migration and grants with `OPENXCMS_ENV=DEV scripts/dev-db.sh migrate` before refreshing the units and nginx routes with `scripts/install-dev-service.sh`. Rebuild the generated site with `scripts/deploy-dev.sh`. ClickHouse provisioning is optional and separate. A static preview cannot save layouts. The service requires DEV until workspace sign-in is integrated for production.

[ADR 0046](adr/0046-data-binder.md) describes the design. The [integration test](../tests/integration/data_test.go) covers grants, revocation, retries and conflicts. The [browser test](../tests/e2e/data_test.go) exercises cloning, editing, sharing, keyboard use, translation, downloads and accessibility.
