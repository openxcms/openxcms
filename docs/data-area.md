# Data binder

Open **View → Data binder** in the workspace or choose **Data** in the documentation binder. The page at [openxcms.org/data/](https://openxcms.org/data/) is for the System Admin only ([ADR 0052](adr/0052-system-admin.md)). In development it signs you in as Maren Solvik without asking and leaves the workspace's user as it was. **Config**, **Data** and **Documentation** beside the name are the same three tabs in both areas. A rectangle marks the open one.

Search for a report by name, group, or description. The binder includes all the [workspace reports](reports.md). The **ClickHouse analytics** group contains clearance rate, case flow by practice, filing cohorts, hearing outcomes and six-week hearing demand. Each result names the engine that handled the court data. PostgreSQL handles these measures when the [warehouse](clickhouse.md) is disabled, unavailable or behind. The demo adds its generated cases in memory.

## Arrange the binder

Clear the search box and choose **Edit layout**. Use the arrows to move a group earlier or later and **Columns** to set its preferred width. Narrow screens show fewer columns. Changes are saved in this browser as you go. Choose **Done** to return to search or **Reset layout** to restore the default arrangement. These preferences have no effect on access or published content.

## Create and schedule

Select **New report** or **New integration**. Select the source listing. For an integration, choose a configured service or **Standalone integration**. Give the definition a name and preview the query. Choose **Configure** to set up sharing and scheduling.

1. Under **Role access**, choose who can open the link. Delivery includes the owner and active System Admins who have a view or edit grant. A private definition goes only to its owner.
2. Under **Schedule delivery**, choose **Data binder** for the **Delivered links** group or **Email link** for individual emails. Email is available when the deployment has a mail service. Both links open the latest version under the recipient's current permissions.
3. For the second Monday of each month, select **Monthly**, **Second**, **Monday** and a time in the displayed court zone. Other options include **Send on save**, **Daily**, **Weekly**, and the first through fifth or last matching weekday of the month.
4. Save and check **Next run** on the definition. Reopen **Edit** to change the schedule or choose **Off** and save to cancel. While scheduled, only its owner can edit it. A clone starts with delivery off.

The schedule delivers links. The workspace computes the report when each recipient opens it. The message contains no report name, SQL, result rows or attachments.

## Save and share

1. Open a tile. Switch between **Dashboard** and **Listing** to inspect one result. The listing shows up to 100 records. **Download CSV** requests up to 10,000 records and exports the chosen columns.
2. Choose **Clone** in either view. Enter a new name without personal or case information. Choose **Configure**, then select the opening view, the figures and charts to display, and the columns to include. Keep at least one dashboard element and one column.
3. Leave every role at **No access** for a private copy. To share, choose **View** or **Edit** for each role. A person with multiple roles receives their highest grant. Select **Save copy**. The new tile appears under **Saved reports**.
4. Open **Edit** to rename a copy or change its layout. Only the owner may change access. If someone saves first, reopen the report before making changes. Cloning a shared copy starts with private permissions and does not change the source.

Sharing includes the layout, listing SQL and backlinks. Only System Admins can open Data, so a grant to another role has no effect by itself. Each person sees only the records they may read. Removing a column does not restrict access to the original report. A shared copy contains no saved results. Two people can open the same layout and see different counts.

## Edit listing SQL

Choose **SQL** on any report. A template or view-only report opens as a new copy. Give it a name. On a copy you can edit, **SQL** opens the current revision. Use **Clone** for an independent version.

Search on the left and check the columns to include. **Data** refreshes automatically and shows up to 100 results. **SQL** shows the editable query. Use **+** under **Criteria** to add a condition. Click a field, operator or value to edit it. Click a connector to change it or use the narrow grouping column to group conditions. **Grouping** edits GROUP BY and HAVING. Under **Sorting Order**, use **+** to add a column or expression. Click a direction to change it or × to remove a term. Clicking a result heading cycles through ascending, descending and unsorted.

A report starts from a full query over the database tables, with its joins and conditions ([ADR 0055](adr/0055-queries-over-the-database.md)). For example, **Active caseload** reads `court_case` and joins the case type, number, caption and first filing. To add a column, find it in the tree and check it. **+** beside `court_id` opens `court`, and checking `name` adds the join and the column. A result column named like one of the report's own keeps its label and format.

Two functions give the court's time. `court_now()` is the present moment and `court_date(instant)` is the calendar day in the court's zone.

```sql
SELECT case_number.number, court_case.state, court_date(court_case.opened_at) AS opened
FROM court_case
LEFT JOIN case_number ON court_case.case_id = case_number.case_id
WHERE julianday(court_case.opened_at) >= julianday(court_now(), '-30 days');
```

The query sees up to 10,000 rows of each table, and only rows you may read. Confidential and sealed cases are left out, so a total can be lower than the dashboard's. Notes under the results say what is missing. The listing displays up to 100 results and the CSV exports up to 10,000. **Protective orders** are in no database table yet: that query reads the report's listing, and `caseId` opens the case's tables. SQL saved earlier, such as `FROM caseFlow`, still runs.

Use **Backlinks** to record a relationship from the selected field to a field on another report. These links document relationships without loading other reports. Keep case data and personal details out of SQL, including aliases and literals, because everyone with access to a copy can inspect its definition.

The visual query builder and SQL editor were adapted from [fiveql.com](https://fiveql.com/). The FiveQL project retains all rights it holds in the original editor. This adaptation uses FiveQL’s local [sql.js runtime](../internal/dataarea/web/sql-js.LICENSE) in a temporary browser worker. See [ADR 0048](adr/0048-listing-sql.md).

## Similar reports and integrations

Open **Similar Reports** or **Similar Integrations** at the top of the definition. It compares the current query with the others and lists up to eight, best match first. Queries that read the same tables rank highest, above all tables few others use. Shared columns count for the rest. Choose one, then **Open** to see it in a new tab. Your definition stays as it is. The list is worked out again when you open it after a change.

## Database tables

Open an integration or start a new report. **Any** lists every table of the workspace database with all its columns. **+** beside a column opens the table its foreign key links to. **♦** marks a backlink, a table that refers to this one, and **+** opens it. Checking the first field chooses the source and closes the other tables. Checking a related field adds a join using the complete foreign key. Checking a **♦** table joins it and selects all its columns, and clearing it removes them. Its box shows a dash while only some are selected. A table joined twice gets a numbered alias, such as `app_user_2`.

Search finds columns by name or property and shows the path to each from the selected table, up to three links away. Choose a result to open the tree there. In the tree, the arrow keys move between rows and open or close them, Space checks a field and Enter shows its properties.

The buttons beside the search box add a column to the source table:

- **ƒ** adds a function column. Type its expression below the tree, then check it.
- **CASE** adds a CASE column with a WHEN and an ELSE row. Select one to edit it. Press the button again to add another WHEN.
- **Subquery** opens a second query in its own tab. Its result becomes one column of the first query. **×** returns there.

The **+** bar under the tree adds a selection area around the query. **Temp Table**, **Temp Table (With)** and **Subquery** read the result as a table whose columns you can check. **Union**, **Intersect** and **Except** open a second tree for the other query. Select an area's name to rename it or change its mode. **Criteria** and **Grouping** follow the area you last used. **Sorting Order** applies to the whole result.

The SQL is the query. Type in the **SQL** tab and the source, tree, areas, criteria, grouping and sorting follow. Checking a box afterwards changes only that column and leaves your other expressions as you wrote them, without comments. A condition with no field, operator and value of its own, such as `EXISTS`, fills one criteria row as text. A join that follows no foreign key works but has no place in the tree. While the SQL is incomplete the tree keeps its last state. In **Criteria**, a joined table chosen as the field reads **Exists** and makes its join an inner join.

### Whose rows you see

**Data** runs the query over the rows you may read. `GET /api/v1/table-rows` in the workspace API gives them from the reporting replica, and the query runs in the browser as it does for a [listing](#edit-listing-sql). The API never receives the SQL. [`internal/api/tables.go`](../internal/api/tables.go) has a rule for every table:

- Rows about a case or filing appear only when the case is open to you. Confidential and sealed cases are left out for everyone, because reading one is audited case by case. Open the case in the workspace instead.
- Only the System Admin gets rows, within the fields its role may view in `ui/roles/clerk.roles.json`.
- Messages, notices and your own role grants show only your rows.
- Docket entries for confidential documents, notices to parties with a restricted name or address, and a case's form answers (`court_case.fields`) are left out.
- Sign-in identifiers, card details and storage references are left out. Audit, queue and migration tables give no rows.
- Each table gives up to 10,000 rows. A note under the results says when a table had more, or when your role leaves a table or column out.

A new table gives no rows until a rule is added, and a test fails until then.

Select a table or field name to see its properties below the tree. Use the object list to switch objects, edit a description, set a column alias, choose the default join type or add an attribute. Personal display settings are saved automatically. Physical names, types and keys are read-only.

In **New report** and **New integration**, **Configure** holds the query name. Save a query on a database table and reopen it from **Saved queries**. Saved queries and display settings are private and hold no rows. Keep identifying information out of both.

The Config DB holds the model. The service copies it from the replica at startup and checks for changes every minute.

- `editor_column` has every table and column with its type, whether it may be empty, and its place in the primary key.
- `editor_link` has every foreign key. It also has references the database keeps without one, such as a defendant's participant key, marked `declared` ([`links.go`](../internal/dataarea/links.go)). A participant can hold several roles in a case, so a join on that key can repeat a row.
- `editor_backlink` gives the same links from the table they point to.
- `editor_attribute` has your changes to a table's or column's properties, saved as you make them. They are yours alone.
- `editor_design` records the revisions of saved queries.

## Integrations

**Outgoing Integrations** send court data to a partner. **Incoming Integrations** receive it. A service that does both, such as **Jail management**, has a tile in each group. A tile opens a page with five tabs ([ADR 0053](adr/0053-integration-pages.md)).

| Tab | Outgoing | Incoming |
| --- | --- | --- |
| **Dashboard** | What it sends, to whom, when, and how the last runs went | What it receives, from whom, when, and how the last runs went |
| **Definition** | The query editor | The name of the process that consumes the data |
| **Target** or **Source** | The recipient, and sFTP or a secure link | The sender, and a RESTful service or sFTP |
| **Schedule** | When it runs and what happens after a failure | The same |
| **Analytics** | Runs by day, processing time, records, reasons for failure and the latest 100 attempts | The same |

In **Definition**, choose a table or listing in **Source** and build the query. **Save** becomes **Review & Publish** once something has changed. It saves at once as a new revision. If someone else published first, reopen the page. Enter the name of a credential in the secret store, never the credential.

### Schedule and repeats

**Hourly** takes the minutes past the hour, **Daily** a time, **Weekly** a day and time, and **Monthly** a week, day and time. Times are in the court's zone.

Check **Repeat if failure** to set the number of attempts, which includes the first, and the duration between them. **Exponential back-off** starts at that duration and doubles it after each attempt. Four attempts starting at 5 minutes wait 5, 10 and 20 minutes. The line under the form shows the result. If every attempt fails, the integration waits for its next scheduled time. A new schedule replaces a repeat that was waiting.

Nothing is exchanged with a partner yet. In development the runs are simulated, and the page says so. The tables are `integration_revision`, `integration_next` and `integration_run` in the configuration database. At first start in development, `internal/dataarea/demo.go` sets up five fictional examples with two weeks of runs. It leaves an integration alone once anyone has published to it.

### Saved integrations

**New integration** saves a named query that can be shared by role. Its tile appears under **Outgoing Integrations** and opens the same five tabs. **Open results** on its page shows the rows and **Download CSV** runs the query with your current access. **Schedule delivery** under **Configure** sends staff a link and is separate from the **Schedule** tab. The same limit of 10,000 rows of each table applies. See [ADR 0049](adr/0049-integration-extracts.md). The System Admin controls [connection settings](configuration-area.md#integrations) in Config.

## Delivery service

Apply the Config DB migrations and grants before restarting `cmd/configsvc`. It checks every 30 seconds. A missed run is delivered once on recovery, then the schedule advances to the next future occurrence. A fifth weekday skips months without that weekday. A local time skipped by daylight saving is omitted and a repeated time runs once. Failed deliveries retry after five minutes. Successful recipients have receipts in `data_link` and are skipped on retry. A revised definition replaces its previous schedule and inbox entry.

Binder delivery works without mail credentials. To enable email set the following in the service environment.

- `OPENXCMS_DATA_ORIGIN` is the trusted HTTPS site origin, such as `https://court.example`.
- `OPENXCMS_DATA_MAIL_URL` is the HTTPS endpoint for the mail provider.
- `OPENXCMS_DATA_MAIL_FROM` is the approved sender address.
- `OPENXCMS_DATA_MAIL_TOKEN` comes from the deployment secret store.

The provider must accept a bearer-authenticated JSON POST with `from`, a one-address `to` array, `subject` and `text`, deduplicate on `Idempotency-Key`, and return 2xx on acceptance. The service looks up current staff email addresses on the replica. In DEV use a test mail sink and fictional staff. The automatic sign-in is for demonstration only. See [ADR 0050](adr/0050-data-link-schedules.md).

## Development

The development nginx site sends `/data/` to `cmd/configsvc`. The [metadata API](../schemas/data.openapi.yaml) at `/data/api/v1/data/` reads staff roles from the workspace replica and saves revisions to `report_copy` in the configuration database. The service passes `/data/api/v1/reports/{id}` and `/data/api/v1/table-rows` to the workspace API (`-workspace`) as the System Admin. It neither uses nor changes the browser's workspace session.

On an existing development host, apply the configuration migration and grants with `OPENXCMS_ENV=DEV scripts/dev-db.sh migrate` before refreshing the units and nginx routes with `scripts/install-dev-service.sh`. Rebuild the generated site with `scripts/deploy-dev.sh`. ClickHouse provisioning is optional and separate. A static preview cannot save layouts. The service requires DEV until workspace sign-in is integrated for production.

[ADR 0046](adr/0046-data-binder.md) describes the design. The [integration test](../tests/integration/data_test.go) covers grants, revocation, retries and conflicts. The [browser test](../tests/e2e/data_test.go) exercises cloning, editing, sharing, keyboard use, translation, downloads and accessibility.
