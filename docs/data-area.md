# Data binder

Open **View → Data binder** in the workspace or choose **Data** in the documentation binder. The page at [openxcms.org/data/](https://openxcms.org/data/) uses the workspace account. In development you can select a fictional user such as Rosa Okafor. Changing users here also changes the workspace session.

Search for a report by name, group, or description. The binder includes all the [workspace reports](reports.md). The **ClickHouse analytics** group contains clearance rate, case flow by practice, filing cohorts, hearing outcomes and six-week hearing demand. Each result names the engine that handled the court data. PostgreSQL handles these measures when the [warehouse](clickhouse.md) is disabled, unavailable or behind. The demo adds its generated cases in memory.

## Save and share

1. Open a tile. Switch between **Dashboard** and **Listing** to inspect one result. The listing shows up to 100 records. **Download CSV** requests up to 10,000 records and exports the chosen columns.
2. Choose **Clone** in either view. Enter a new name without personal or case information. Choose the opening view, the figures and charts to display, and the columns to include. Keep at least one dashboard element and one column.
3. Leave every role at **No access** for a private copy. To share, choose **View** or **Edit** for each role. A person with multiple roles receives their highest grant. Select **Save copy**. The new tile appears under **Saved reports**.
4. Open **Edit** to rename a copy or change its layout. Only the owner may change access. If someone saves first, reopen the report before making changes. Cloning a shared copy starts with private permissions and does not change the source.

Sharing applies to the **layout**. Every user still needs the Reports view and sees only the records they may read. Removing a column does not restrict access to the original report. A shared copy contains no saved results. For example, two clerks can open the same layout and see different counts.

## Development

The development nginx site sends `/data/` and `/workspace/api/v1/data/` to `cmd/configsvc`. The [metadata API](../schemas/data.openapi.yaml) reads staff roles from the workspace replica and saves revisions to `report_copy` in the configuration database. The page requests results from `/workspace/api/v1/reports/{id}` on the workspace API. Both services receive the same workspace cookie on API calls. The separate configuration sign-in cannot grant access to reports.

On an existing development host, apply the configuration migration and grants with `OPENXCMS_ENV=DEV scripts/dev-db.sh migrate` before refreshing the units and nginx routes with `scripts/install-dev-service.sh`. Rebuild the generated site with `scripts/deploy-dev.sh`. ClickHouse provisioning is optional and separate. A static preview cannot save layouts. The service requires DEV until workspace sign-in is integrated for production.

[ADR 0046](adr/0046-data-binder.md) describes the design. The [integration test](../tests/integration/data_test.go) covers grants, revocation, retries and conflicts. The [browser test](../tests/e2e/data_test.go) exercises cloning, editing, sharing, keyboard use, translation, downloads and accessibility.
