# Query workspace: what came from FiveQL

The query editor in the [Data binder](data-area.md) was adapted from [fiveql.com](https://fiveql.com/). This page maps FiveQL's requirements and its test suites to the editor here. The AI features, the graph, connections to other database servers, uploads and the Windows download were [left out on request](#what-was-left-out).

## Requirements

| FiveQL | Here |
| --- | --- |
| Selection Area: tables, columns, links and backlinks as a tree, with search | The same, from the Config DB's copy of the schema |
| Function, CASE and subquery columns | The same |
| Temp Table, Subquery, Union, Intersect and Except areas, with bars that resize them | The same, and **Temp Table (With)**. The bars also work from the keyboard |
| Typed SQL updates the Selection Area | The SQL is the only state. The tree, criteria, grouping and sort are read from it, and the tree opens to every column returned. Table aliases, self-joins and joins without a foreign key are shown too |
| Criteria: AND, OR and NOT groups made by dragging, `(None)`, lists of values, **Exists** rows | The same. Values come from the column itself, within the rows the viewer may read |
| Grouping: GROUP BY and HAVING | The same |
| Sorting Order, and sorting by result heading | The same, with NULLS FIRST and LAST kept |
| Property editor, Alias, Default Join Type, added attributes | The same, saved for each user |
| Visibility eye: fold lookup and link tables | The same. A link table is recognized by its key, or marked by hand |
| Query tabs, closing, naming | The same. The first tab is the definition being edited |
| Saved queries, found by search | Reports, integrations and saved queries, opened in a tab |
| Save by itself after four idle seconds, only SQL that compiles | A private draft ([ADR 0056](adr/0056-query-drafts.md)). Sharing uses roles, so a query has no public address |
| Copy a shared query when it is edited | **Clone** saves a copy; **Modify** changes the original |
| Session key | The workspace sign-in |
| Uploaded SQLite databases | Left out on request. The data area takes no files |
| Links guessed from names such as `BookKey` | Not needed. The links come from the court's foreign keys and `editor_link` |
| Instructive table with descriptions and links | The Config DB tables `editor_link` and `editor_attribute`. |
| Default Join Type | A property of each table |
| Take a Tour | The same, over the areas shown here |
| Light and dark theme | The same. The choice is shared with the workspace |
| AI prompt, AI relationship discovery, graph | Left out on request |

## What was left out

- **Connections to other database servers.** FiveQL sends typed SQL to a server that runs it. Here no service may run typed SQL, and rows come only through the access rules ([ADR 0055](adr/0055-queries-over-the-database.md)). Such a connection would go around sealing and roles. The System Admin manages the product's connections in [Config](configuration-area.md).
- **Uploaded databases.** A file from a user's computer may hold case data outside the court's controls, so no page of the data area accepts one (`TestNoUploads`).
- **Desktop download.** FiveQL offers its page as a Windows program. This editor needs the court's sign-in and data, so it runs from the court's site.

## Tests

FiveQL's suites were rewritten against the shipped files and run in a browser, in [`workspace_test.go`](../tests/e2e/workspace_test.go) unless named otherwise.

| FiveQL suite | Here |
| --- | --- |
| `criteria-trees`: 5,521 trees of up to five conditions with every truth value | `TestCriteriaTrees` |
| `criteria-trees`: dragging, crossing ranges, connector cycle, removing groups | `TestCriteriaGroups` |
| `criteria-trees`: a new row keeps the groups | `TestCriteriaKeepTheQuery` in [`data_test.go`](../tests/e2e/data_test.go) |
| `criteria-trees`: the page holds the same code as its source file | Not needed. There is one copy of the code |
| `hash-query-selection`: a loaded query restores the tree | `TestSelectionFollowsTypedSQL`, `TestQueryDrafts` |
| `query-tabs` | `TestQueryTabs`, `TestTourAndPanelSize` |
| `query-persistence`: idle delay, invalid SQL, composition, tabs | `TestQueryDrafts` |
| `query-persistence`: storage IDs, copies of shared queries, page addresses | `TestDataArea` and [`data_test.go`](../tests/integration/data_test.go) in the integration tests, over revisions and roles |
| `test_query_store`, `test_query_api`: ownership, conflicts, unsafe records | `TestEditorDesignsArePrivate` in [`editor_schema_test.go`](../tests/integration/editor_schema_test.go), and `data_test.go` |
| `remote-criteria`: joins, criteria and sort edits reach the query | `TestDataEditorTools`, `TestSortingShowsAndFollows` |
| `test_remote_db`: read-only, one statement, row limits | `TestDataEditorTools`, `TestPartialReportQueries` |
| `visibility-demo`: folding keeps the selection, link tables in the tour | `TestFoldedTables` |
| `session-key` | Not applicable. Sign-in has its own tests |
| `ai-prompt`, `connection-inference`, `query-sync`, `test_ai` | Left out with the AI features |

`TestCriteriaValuesAndOperators`, `TestGroupingConditions`, `TestModifyKeepsTheName` and `TestDataLightTheme` cover behavior FiveQL had no tests for.
