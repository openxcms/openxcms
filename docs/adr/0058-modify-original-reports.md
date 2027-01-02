# 0058. Modify changes the original report

- Status: Accepted
- Date: 2026-12-27
- Amends [ADR 0046](0046-data-binder.md)

## Context

**Modify** on a built-in report saved a new copy, because ADR 0046 allowed a template only to be copied. Someone who chooses Modify expects to change the report they opened. **Clone** already makes a copy.

## Decision

1. Modify edits the report that is open, and its buttons are **Publish** and **Cancel**. Publishing changes it for everyone who opens it in the Data binder.
2. A System Admin may publish a built-in report. Its figures, charts, columns, opening view and query can change. Its name, translations and access cannot.
3. Each publish adds a revision to `report_copy`, under an ID derived from the report's own ID. It is refused if someone else published first. The standard definition stays in the workspace spec and is used until a revision exists. A query equal to the standard one is not stored.
4. A viewer who may not edit a saved report is offered Clone, not Modify.
5. Unsaved work in a clone is kept as its own draft, so it never reappears under Modify.

## Consequences

The workspace's own Reports view still shows the standard report, because its measures come from the API and not from typed SQL. Every query still runs over the rows the viewer may read, so publishing grants no access. A new report started from a built-in source begins from the standard definition. There is no button yet to go back to an earlier revision.
