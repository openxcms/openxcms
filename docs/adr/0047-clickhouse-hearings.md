# 0047. Include hearing settings in the ClickHouse case projection

- Status: Accepted
- Date: 2026-12-22
- Supersedes the field limit in decision 2 of [ADR 0045](0045-clickhouse-reporting.md). Its remaining restrictions and disclosure rules continue to apply.

## Context

A court scheduling staff for the next six weeks needs to count both settings and distinct cases. Reviewing continuances requires keeping the original setting and its replacement separate. A second warehouse table would need to show that a missing setting means a case has no settings, even during a refresh.

## Decision

1. Keep one row per non-expunged case. Add paired arrays of hearing start instants and outcome codes. A setting with no recorded outcome has the code `scheduled`. Omit hearing IDs, purposes, notes, locations, judicial officers and participant details. The existing filing and disposition instants suffice for filing cohorts.
2. Read both arrays in hearing ID order in the same reporting snapshot as the case revision. Check their lengths and reconcile the number of settings before exchanging the whole table. Empty arrays affirm that the case has no hearings.
3. Require every change to a setting or outcome to advance the case revision. The existing scheduling and outcome commands do this. A future operation that edits a shared session in place must advance every affected case revision or disable this projection until it can enforce equivalent freshness.
4. Aggregate within the viewer's current visible revisions. Count a case once per seven-day window with at least one scheduled hearing. Use the scheduled instant for past outcomes. Include cases with empty arrays when checking revision coverage.

## Consequences

One atomic exchange updates all five aggregates. Ordinary flow queries still read only case columns. Full refresh cost now grows with hearing volume. Monitor batch size, refresh time, query latency and fallback counts, and test with representative court data before production. See the [warehouse runbook](../clickhouse.md).
