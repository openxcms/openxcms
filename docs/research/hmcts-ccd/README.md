# HMCTS Core Case Data — definitions, decisions, and the running record

Core Case Data (CCD) lets HM Courts & Tribunals Service describe a proceeding in configuration, store the resulting cases, and call a specialist service when an event needs business logic. To understand one action, four artifacts matter: the released definition, the case as it stood when the action began, the permissions of the actor, and the event the data store accepted. [Definition store](https://github.com/hmcts/ccd-definition-store-api) · [Data store](https://github.com/hmcts/ccd-data-store-api) · [Configuration generator](https://github.com/hmcts/dtsse-ccd-config-generator)

## What a definition controls

| Element | Meaning in CCD | Consequence when reading a definition |
| --- | --- | --- |
| Jurisdiction and case type | Group and identify the services and case models exposed to a user. | A jurisdiction ID in a CCD route identifies a configuration scope. Translating it into a U.S. court's territorial or subject-matter authority would require additional evidence. |
| Case fields and complex types | Stable field IDs map to types. A field may contain a scalar, list selection, document reference, structured object, or collection of objects. | Compare definitions by ID and type. Two labels can coincide and two successive labels can describe one field. |
| States | Named positions in a case type's workflow. Labels and hints can control presentation. | Determine the current state from the record. The public-facing heading can depend on configuration or case values. |
| Events | A configured event identifies where it may run, the transition it makes, roles allowed to invoke it, fields used, and callbacks. | Reading the list of states alone cannot explain who can move a case or which evidence they must supply. |
| Event pages | Each event can bind fields differently. Required, optional, read-only, defaulted, and conditionally displayed fields support specific user journeys. Complex members can have event-level overrides. | Hidden-value retention is an explicit behavior. A value entered earlier can survive a later change in form visibility. |
| Workbasket, search, tabs | Separate definitions identify query inputs, result columns, case displays, and the history view. | A field can exist in case data without appearing in a specific result set or staff tab. A workbasket row is a view of a case. |
| Access configuration | Event grants, field permissions, state permissions, case roles, access profiles, and case-type-wide access interact. | Inspect generated grants as well as hand-authored ones. A change to one event can affect inferred access to fields used by that event. |

The generator documents these elements with runnable configuration examples, including how event grants inform state and field permissions. Financial Remedy maintains JSON inputs, generates importable workbooks, and has environment-specific release instructions. A source fragment is only part of the effective definition. [Generator reference](https://github.com/hmcts/dtsse-ccd-config-generator#permissions) · [Financial Remedy definitions](https://github.com/hmcts/finrem-ccd-definitions)

## What a case actually stores

The persistence entity has a database ID and a separate case reference. It carries jurisdiction, case type, current state, creation and modification times, and a timestamp for the last **state** modification. It also carries the case classification, case data, a parallel classification structure, supplementary data, a resolved retention date, and a persistence version. Editing a field can make a case recently modified while leaving its time in the current state intact. [CaseDetailsEntity](https://github.com/hmcts/ccd-data-store-api/blob/master/src/main/java/uk/gov/hmcts/ccd/data/casedetails/CaseDetailsEntity.java)

Three identities are easy to conflate. The case reference names the proceeding. The persistence version supports optimistic concurrency. The event history carries the case type version used for an event. One answers “which case,” one “which revision did I read,” and one “which definition described this action.” The research supports recording version provenance. It leaves open how a particular service chooses to migrate in-flight cases. [Case storage](https://github.com/hmcts/ccd-data-store-api/blob/master/src/main/java/uk/gov/hmcts/ccd/data/casedetails/CaseDetailsEntity.java) · [AuditEvent](https://github.com/hmcts/ccd-data-store-api/blob/master/src/main/java/uk/gov/hmcts/ccd/domain/model/std/AuditEvent.java)

| Data structure | Detail with domain consequences |
| --- | --- |
| Collection | Each item has an ID and a value. On creation CCD can assign the ID. Existing items carry their IDs on subsequent writes. This gives an individual beneficiary or address continuity even if someone reorders the list. |
| Complex field | Nested typed fields can themselves hold complex values. Classification follows the data structure, making sensitivity finer than an all-or-nothing case flag. |
| Document | The submitted reference points to previously uploaded document metadata. CCD can return a metadata URL, binary URL, and filename. Access to the bytes is a separate operation. |
| Case link | A link stores the other case's reference. This supplies identity for navigation or relationships. Any disclosure of the linked case still needs the appropriate access decision. |
| Money and order summary | The format documents UK-specific money and a fee breakdown with fee codes and versions. Here an “order summary” can describe charges associated with a transaction. Interpreting the name as a judge's signed order would change its meaning. |
| Lists and dates | Codes distinguish distinct fixed-list choices and multiple selections. Date-only fields and date-time fields have different formats. The distinction matters for deadlines that end on a court date. |

These representations are defined in the data format document. The beneficiary and deadline examples illustrate their consequences. [CCD case data format](https://github.com/hmcts/ccd-data-store-api/blob/master/docs/api/case-data.md)

## Follow an event to its durable history

1. **Discover.** The client obtains available types, a case or draft view, and the relevant trigger. Configuration and the actor's context determine the inputs shown.
2. **Start.** CCD exposes distinct start operations for opening a case and for an event on an existing case. The API returns an event token. A returned form or token establishes that preparation began.
3. **Enter and validate.** Event-specific fields accept data. Validation can return field failures before submission. The caseworker draft endpoints allow saving and resuming work. A stored draft and an accepted case event are separately retrievable objects.
4. **Submit.** Creation and subsequent events have separate submit operations. The generator's pre-submit callback receives current and previous case details, allowing a specialist service to validate or derive data. API responses distinguish accepted creation from a failed submission.
5. **Read the result.** The history object can hold event name, user and proxy identities, time, definition version, state ID and name, case data, classification, and a significant item. An operator can explain which state resulted, whom the action is attributed to, and what information was available for that event.

The [data-store operation inventory](data-store-operations.csv) enumerates all 34 operations in the linked generated API index. It covers callback documents, case-access grants, separate citizen and caseworker flows, drafts, event inspection, query metadata, workbaskets, and profiles. The repository separately links internal and external v1 and v2 contracts. Their endpoints evolve independently of this index. [Generated API index](https://hmcts.github.io/ccd-data-store-api/api/latest/) · [Data-store API contract directory](https://github.com/hmcts/ccd-data-store-api#ccd-data-store-api)

**Example from the architecture.** A clerk begins a family event, validates a monetary schedule, then a second clerk changes the case before submission. A valid schedule establishes input shape. An event token identifies the attempted operation. The version and current permissions still matter at commit. If the event fails, the case history should be checked for a successful event before staff treat the change as effective. This is a reasoning example based on the separate start, validate, and commit interfaces.

## Access, work allocation, activity, and retention

| Component | Responsibility and significance |
| --- | --- |
| Definition store and user profile | The definition service serves case metadata. Profile settings include defaults for the user's workbasket context. Defaults affect where a user starts looking. Authorization governs which records can actually be returned. [Definition API](https://github.com/hmcts/ccd-definition-store-api) · [User profile API](https://github.com/hmcts/ccd-user-profile-api) |
| Role Assignment | Manages case and organizational roles with attributes assigned to actors. Case access control and work allocation both consume these assignments. Being employed as a caseworker and holding a role on one particular case are separately expressible facts. [Role Assignment Service](https://github.com/hmcts/am-role-assignment-service) |
| Document access | The document management proxy applies CCD access policy on upload and download and works with the case data and document stores. Knowing the binary's address is insufficient evidence that the requester can see it. [Case Document Access Management](https://github.com/hmcts/ccd-case-document-am-api) |
| Work allocation | A separate service maintains tasks and checks the caller's permission to interact with a task. Workbasket selection answers which cases match a query. A task carries a distinct unit of actionable work with its own access decision. [Task Management API](https://github.com/hmcts/wa-task-management-api) |
| Case activity | The activity service tracks live viewers and editors. Presence in the editor is operational information. It does not prove that a person submitted a change. [Case Activity API](https://github.com/hmcts/ccd-case-activity-api) |
| Audit of reading | The log-and-audit service accepts information about views and searches for later examination by auditors. A person can access a case without changing it. This is a different evidentiary question from reconstructing the case's event sequence. [Log and Audit case service](https://github.com/hmcts/lau-case-backend) |
| Asynchronous integration | CCD provides a message publisher with broker integration. Receiving or retrying an integration message has its own lifecycle relative to the accepted business event. Inspect a service's subscriber and contract before attributing an external action to a case transition. [CCD Message Publisher](https://github.com/hmcts/ccd-message-publisher) |
| Disposal | The case disposer describes disposal after inactivity following a significant event. The persisted resolved retention date is data that the service can act on. A terminal case state alone is an inadequate description of disposition of the underlying records. [Case disposer](https://github.com/hmcts/ccd-case-disposer) · [Case storage entity](https://github.com/hmcts/ccd-data-store-api/blob/master/src/main/java/uk/gov/hmcts/ccd/data/casedetails/CaseDetailsEntity.java) |

## How services specialize the engine

**Financial Remedy.** The repository has separate consented and contested journeys, tooling to generate and import environment-specific definitions, per-environment callback endpoints, and end-to-end tests. Event configuration and event authorization can both be released conditionally. A test result therefore needs the journey, generated configuration, actor, environment, and case state to be reproducible. [Financial Remedy release and testing instructions](https://github.com/hmcts/finrem-ccd-definitions)

**Probate.** The Probate Back Office identifies itself as the handler of CCD callbacks for probate business logic. Its documentation identifies neighboring citizen, caveat, orchestration, and submission services. A generic state transition can delegate a legal-domain decision to code maintained by the service that understands it. The individual probate service's rules, terminology, and records still need their own evidence. [Probate Back Office](https://github.com/hmcts/probate-back-office)

**Configuration and operations.** The local environment project shows the dependency chain among identity, service authentication, definition import, data storage, and client views. Its setup includes importing a definition and providing valid roles. This explains how a structurally valid event can remain unavailable to a test user. The configuration generator separately supports access-profile mapping, case-type access restriction, workbasket fields, tab layout, and conditional presentation. [CCD Docker environment](https://github.com/hmcts/ccd-docker) · [Generator](https://github.com/hmcts/dtsse-ccd-config-generator)

## Additional published evidence

The [OpenAPI inventory](published-contracts.csv) covers both v1 contracts and v2 external in full. The v2 internal retrieval exposed two operations before truncation. The registry reports 17 paths for that contract. The v2 external operations include case-role changes, linked-case retrieval, document field updates, and retention-related actions. [HMCTS API registry](https://hmcts.github.io/cnp-api-docs/service/ccd-data-store-api/)

In Financial Remedy, the court admits the intervener and adds their representative. The guide describes confidential evidence and sharing with selected interveners. The contested workflow also lets the court control which hearings a user sees. Admission, representation, and visibility each need their own scope. [Managing an intervener case](https://www.gov.uk/government/publications/myhmcts-how-to-use-online-financial-remedy-services/managing-an-intervener-case) · [Managing a contested case](https://www.gov.uk/government/publications/myhmcts-how-to-use-online-financial-remedy-services/managing-a-case-contested)

The probate guide follows an application through missing documents, case matching, a possible caveat, readiness to issue, issuance, and review for reissue. It also describes a new declaration when the case needs correction. The original application, any caveat, the grant issued, and a later declaration each carry their own history. [MyHMCTS probate guide, §§7–8](https://www.gov.uk/government/publications/myhmcts-how-to-apply-for-probate-online/apply-for-probate-with-myhmcts)

**Coverage.** Evidence includes the persisted case and audit models, case-data format, generator sections, published API index, two practice services, and the named access, work, activity, publication, and disposal services. The public inspection establishes architecture and selected implemented behavior. It does not establish every deployed service's effective grants, callback side effects, retention schedule, or case-type-specific migration behavior.
