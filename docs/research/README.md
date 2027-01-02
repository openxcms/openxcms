# Court systems research library

These five dossiers preserve the vocabulary and boundaries of their respective sources. Start with the question in the middle column. Each dossier identifies its primary materials and where the evidence ends. The [canonical court-domain model](../court-domain-model.md) remains the shared project reference.

| Source | Question the material can answer | Research material |
| --- | --- | --- |
| U.S. Tax Court DAWSON | What happens to a real case from petition through trial, service, decision, and public access? | [Workflows, records, and architecture](dawson/README.md) · [Published API inventory](dawson/api-inventory.csv) |
| HMCTS Core Case Data | How does one engine interpret a case definition while preserving permissions, history, and service-specific behavior? | [Definitions, execution, and platform boundaries](hmcts-ccd/README.md) |
| Federal Courts Software Factory OCFS | Which parts of the filing-system proposal can be traced through a running application's source? | [Source walkthrough and complete feature-outline review](federal-ocfs/README.md) |
| OASIS LegalXML ECF | What do the participants in an electronic filing exchange promise each other? | [Editions, operations, and message semantics](oasis-ecf/README.md) · [5.0 distribution index](oasis-ecf/distribution.csv) |
| California CCMS V4 | What did the state design, test, estimate, and ultimately decide about statewide deployment? | [Requirements, evidence, and program history](california-ccms-v4/README.md) |

The [state court legal forms collection](legal-forms/README.md) contains SVG renditions of blank official forms across the five practice areas and shared court procedures.

The [NCSC guardianship monitoring review](guardianship-monitoring.md) maps the June 2024 guide to pilot requirements and distinguishes court follow-up from personal flags.

The [survey of court case management systems](court-systems-survey.md) lists systems and documentation from the United States, other countries, and international courts, each with its source, the date found, and a suggested priority. It also proposes candidate requirements.

The [survey of attorney office systems](attorney-office-systems.md) covers what prosecutors, defenders, and firms run their own offices on, starting from Tyler's Enterprise Attorney Manager.

The [survey of judges' tools](judge-tools.md) covers what judges use on the bench and in chambers, starting from Tyler's Judge Edition.

The [survey of supervision systems](supervision-systems.md) covers probation, parole, pretrial services, diversion, and specialty courts, starting from Tyler's Enterprise Supervision.

The [review of user interface examples](ui-examples.md) describes the screens of court systems for each type of case.

The [NODS follow-up](nods.md) compares case-level and aggregate reporting and proposes pilot checks. The [probate worksheet](nods-probate.json) groups NCSC item numbers by the court records that could supply them.

## Reading the evidence

A source file supports a claim about that revision. A court guide describes the behavior taught to users. An acceptance criterion records intended behavior, while an assessment records what its reviewers examined. A standard defines obligations that depend on edition, profile, actor, and court policy. The dossiers identify those distinctions at the point where they matter. Scenarios labeled as analysis illustrate consequences of the evidence.

Review date for this collection is 2026-12-01. The corpus comprises the linked materials. Public guides and reports, repository branches, and standards editions have different lifecycles. In particular, the V4 final functional design and the public assessment *of* that design are different artifacts.
