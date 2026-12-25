# 0044. Map court records to NODS and CSP with versioned reporting rules

- Status: Accepted
- Date: 2026-12-22
- Extends [ADR 0042](0042-reports-as-dashboard-or-listing.md).

## Context

One petition can ask for both guardianship and conservatorship. The National Open Court Data Standards (NODS) identify the combination. The Court Statistics Project (CSP) counts it once as a guardianship. A decision can leave the case under continuing supervision. The [worked example and sources](../research/nods.md#one-case-three-reporting-questions) show why a single case type and a single end date cannot answer all three questions.

## Decision

Use NODS as the reporting vocabulary and item numbering system across all five practices. Keep local case types and workflow states authoritative. Each deployment supplies a versioned mapping for its courts, keyed by practice and pinned case type code and version. Map the NODS classification and CSP type separately. Report the mapping version with the results. Leave unsupported items absent and count unmapped cases.

Keep the initial decision, dated changes in statistical status and final closure distinct. A statistical classification never closes a case, ends an appointment or changes how the operational caseload counts terminal states. Preserve repeated hearing dates, obligations and filings. Only the court's recorded resolution of a duty can take it off the open list.

Apply the Reports role grant and the existing disclosure rules on replica reads. Use only committed court facts. Annotations remain private to their organization under [ADR 0018](0018-annotation-databases.md). The reports grant no additional access to records or authority to release data.

## Consequences

The court can change its reporting mapping without republishing case types. Retain earlier versions in the state configuration pack and record which version produced a comparison. The [staff reports](../reports.md#national-reporting-and-fiduciary-oversight) support local reconciliation. A period return, public dataset or NIEMOpen exchange requires its own selection, disclosure and validation rules.
