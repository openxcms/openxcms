# What the five reference systems tell us about court records

The [canonical model](court-domain-model.md) uses one case record per docket. The sources below explain when work crosses that boundary, who can make a decision, and what evidence survives afterward. Each worked check is a proposed scenario for our CMS. The source links identify the upstream behavior or design that motivated it.

See the [research library](research/README.md) for the five dossiers and their inventories.

## DAWSON — one submission can reach several dockets

The Tax Court's practitioner guide describes a consolidated group with a lead case. A filer can review the target cases and service parties for each case before confirming an eligible group filing. Eligibility depends on both the document and the filer's role. For example, petitioner's counsel enters appearances separately, while respondent's counsel can enter an appearance across the group. Decision documents identified in the guide require separate filing. A receipt identifies the cases reached. [Practitioner Training Guide, “eFiling in Consolidated Cases,” printed pp. 67–72](https://www.ustaxcourt.gov/files/documents/DAWSON_Practitioner_Training_Guide.pdf#page=71)

This changes two relationships in our model. A submission can group several case-specific filings. It records the **selected cases at submission time** so later changes in group membership cannot redirect a retry. Each filing retains its own authorization decision, docket entries, and service targets. A group receipt can enumerate these results. The guide also describes document visibility within consolidated groups and an exception for restricted documents. Our court policy must express any group access grant, its audience, and exceptions. [Practitioner Training Guide, printed pp. 67–69](https://www.ustaxcourt.gov/files/documents/DAWSON_Practitioner_Training_Guide.pdf#page=71)

DAWSON also illustrates why a clerk's pending-work report needs a link back to the official record. A docket-clerk change request specifies that striking an entry removes its associated item from the pending report. For our engine, striking is an authorized event that identifies the entry, the resulting status, and any work it retires. The court controls what remains visible on each rendition of the docket. DAWSON's separation of use cases and persistence makes this consequence testable for every intake channel. [Clerk acceptance criteria, issue 9012](https://github.com/ustaxcourt/ef-cms/issues/9012) · [DAWSON architecture](https://github.com/ustaxcourt/ef-cms/blob/staging/docs/clean-architecture.md)

**Worked check.** Under an illustrative civil policy, counsel submits an eligible brief to cases A and B. A succeeds and B needs reconciliation. Case C joins the group the next day. A retry checks B against current authority, leaves A's entry intact, and uses the original target list. The receipt identifies each outcome. A later strike in B retires only work arising from B's entry.

## HMCTS Core Case Data — permission to start an event and permission to commit it

The CCD data store documents separate operations to start an event for an existing case, validate entered data, and create the event. The start endpoint is scoped to the case and event trigger and returns an event token. Validation and submission have distinct failure responses. The configuration generator's example combines a state transition, a role grant, a required field, and a callback that receives current and previous case details before save. [CCD data store API, event triggers, validation and case events](https://hmcts.github.io/ccd-data-store-api/api/latest/) · [CCD configuration generator, “Setting up case events”](https://github.com/hmcts/dtsse-ccd-config-generator)

The Financial Remedy service generates definitions for consented and contested proceedings. Its release instructions allow a case event and its authorization configuration to differ between test and production. That makes the **published combination** of definitions significant. Our court records which release an event used. An event's field bindings specify what this action may read, require, or change. A display condition controls the form, while the same server-side permissions apply to direct API input. [HMCTS Financial Remedy definitions](https://github.com/hmcts/finrem-ccd-definitions) · [CCD configuration generator, field and role configuration](https://github.com/hmcts/dtsse-ccd-config-generator)

A second implementation shows where to put behavior that exceeds a configurable form. The HMCTS Probate Back Office receives CCD callbacks and supplies probate business logic. In our CMS a versioned rule may invoke a named practice-specific use case, for example to check that a proposed accounting period falls within the appointee’s term. The engine still owns authorization, event sequencing, and commit. [Probate Back Office overview](https://github.com/hmcts/probate-back-office/blob/master/README.md)

**Worked check.** A family clerk begins an event to amend a proposed order. The judge enters the order while the clerk has the form open. On submission the engine checks the current revision, state, role, and writable fields. It returns the conflict and preserves the entered order. Starting or validating a draft creates no official docket entry. The choice of an event token is an adapter detail. The commit-time checks belong to the shared engine.

## Federal OCFS — what a receipt, timeline, and notice can establish

The Federal Courts Software Factory repository exposes a web application, shared code, and a docket API. Its setup instructions describe applying database migrations in the docket API. The feature outline proposes submission confirmations, timeline views, deadline reminders, and document-signature verification. These support distinct questions a court user might ask. The inspected docket router handles to-do records, and its create response returns the saved to-do. The filing receipt is a feature proposal. [OCFS source walkthrough](research/federal-ocfs/README.md). [OCFS repository and setup](https://github.com/federal-courts-software-factory/open-case-filing-system) · [OCFS feature outline, items 2–6 and 14](https://github.com/federal-courts-software-factory/open-case-filing-system/blob/main/FEATURES.md)

| User question | Record our CMS can show |
| --- | --- |
| What did I submit? | The intake receipt identifies the submitting actor, filing ID, received time, and submitted document versions. It remains available if review returns an item. |
| What has the court entered? | A timeline can display received, entered, and scheduled items with their event types and dates. An entry number identifies the official record, and a scheduled date can change. Each viewer's access applies to the timeline. |
| Which version did the officer sign? | A signature assertion identifies the signer, method, and exact version. Any verification result records its method, time, and outcome. Replacing a rendition cannot transfer that verification to the new bytes. |
| Who received the update? | A notice has a triggering record, audience, and delivery outcomes. If a court recognizes the delivery as service, its service record also identifies the legal target, authority, and supporting evidence. |

A separate federal source provides a concrete comparison. In the Western District of Washington's CM/ECF civil opening guide, a filer can complete payment and still need to return to CM/ECF to finish opening the case. The subsequent Notice of Electronic Filing identifies recipients designated for electronic or traditional handling. Our model can therefore show a payment receipt, an intake receipt, and evidence of official entry independently. This is evidence about that court's CM/ECF workflow. OCFS supplies the product ideas above. [Western District of Washington opening guide, §§7.4–7.6](https://www.wawd.uscourts.gov/sites/wawd/files/AttorneysGuideHowtoOpenaCivilCase_0.pdf#page=24)

**Worked check.** A signed probate order is entered. A courtesy alert to a subscriber fails. The docket and the signature evidence remain valid. Staff can retry the alert independently and determine from the service record whether any legally required service is outstanding.

## OASIS ECF — the clerk and the court record can return different results

ECF 5.0 Committee Specification 01 gives the filing assembly, filing review, court record, and service components distinct responsibilities. The sequence below follows §§6.1.4 and 6.1.7–10. It is a mapping for an adapter implementing those operations. [ECF 5.0 CS01, processing rules](https://docs.oasis-open.org/legalxml-courtfiling/ecf/v5.0/cs01/ecf-v5.0-cs01.html)

| Exchange | Durable fact in the CMS |
| --- | --- |
| Filing assembly sends `ReviewFiling`. Review acknowledges receipt. | The filing receives a court-issued filing identifier. It can await manual review. Preserve the original submission and its document versions. |
| The clerk accepts and review sends `RecordDocketing`. | Keep reviewed items, any clerk corrections, and the request to record them. The synchronous acknowledgment establishes receipt of this request. |
| Court record sends `NotifyDocketingComplete`. | Capture acceptance and docket identifiers, or rejection and its explanation. A rejected recording attempt can coexist with the clerk's acceptance. |
| Review sends `NotifyFilingReviewComplete` to filing assembly. | Correlate the result to the original submission. The successful path reports after the record system responds. Clerk rejection or court-approved cancellation can finish review earlier. A cancellation request by itself leaves the prior filing status in effect. |

Three IDs that look alike on a screen have different scopes. The review-issued filing ID follows the transaction. A sender's message ID identifies a particular message, and responses refer back to the original message. An attachment identifier is scoped to its transmission. The same attachment identifier in a later submission can denote different bytes. At the service boundary, record both the party to be served and any attorney or agent through whom delivery was attempted. [ECF 5.0 CS01, §§6.1.2 and 6.2](https://docs.oasis-open.org/legalxml-courtfiling/ecf/v5.0/cs01/ecf-v5.0-cs01.html)

Partners can use different editions. In 4.01 with Errata 02, the review component asks the record component to docket via `RecordFiling`. The corresponding 5.0 operation is `RecordDocketing`. Both map to the same local request to enter reviewed material. The adapter selects the operation and message schema for the partner's agreed edition. [ECF 4.01 with Errata 02, §3.2.6](https://docs.oasis-open.org/legalxml-courtfiling/specs/ecf/v4.01/ecf-v4.01-spec/errata02/ecf-v4.01-spec-errata02-complete.html) · [ECF 5.0 CS01, §6.1.8](https://docs.oasis-open.org/legalxml-courtfiling/ecf/v5.0/cs01/ecf-v5.0-cs01.html)

Case classification also crosses this boundary. ECF lists civil, criminal, and domestic case augmentations among the available XML structures. It directs implementers to use explicit case type and category codes for classification. For a guardianship filing, keep the court’s guardianship code even if the exchange uses a civil augmentation. Map any structured appointment powers the partner needs through the agreed profile. [ECF 5.0 CS01, §§4.2 and 5.2.1](https://docs.oasis-open.org/legalxml-courtfiling/ecf/v5.0/cs01/ecf-v5.0-cs01.html)

**Worked check.** A clerk accepts a civil filing. The court record rejects the docketing request with a reason, and its callback arrives twice. The case shows one unsuccessful recording attempt with that reason. The filer can retrieve the outcome using the filing ID. A successful docket entry requires a subsequent authorized recording.

## California CCMS V4 — one hearing can produce different results on different cases

California's independent V4 assessment traces selected requirements through design and test artifacts. Its examples include hearing multiple cases, finalizing a calendar event, maintaining reserved case numbers, and managing interpreters. These are more specific requirements than a generic calendar of hearings. The assessment establishes that those scenarios were examined during development. The later report to the Legislature describes the decision to halt statewide deployment and the review of potentially reusable components. [Independent quality assessment, §3.2.2](https://www.courts.ca.gov/documents/CCMS-Quality-Assurance-August_2011.pdf) · [December 2012 Judicial Council report on CCMS](https://courts.ca.gov/system/files/file/jc-20121214-itemo.pdf#page=14)

Our model therefore lets a shared sitting include several case-specific hearings. A hearing outcome, order, or continuance is recorded against each affected case. An interpreter request can exist while the coordinator is still looking for an interpreter. A booking records the setting, interpreter, and time actually reserved. Similarly, a number reservation records the issuing series and status before an opening event assigns the number to a case. A reserved number alone cannot inflate the count of opened cases.

The Judicial Council's exchange glossary gives another concrete boundary. California distinguished inbound and outbound partner requests and packaged each exchange with mappings, schemas, examples, and a description of its business rules. Its example of a disposition transaction includes charges, decisions, and sentences. For our criminal profile, the partner message therefore identifies the decided count and any sentence tied to it. A partner delivery failure opens reconciliation work while the court's disposition stays on the record. The state and partner must agree on which event triggers transmission and how an amended disposition is identified. [Judicial Council exchange glossary, entries for CCMS data exchange, service description and transaction data](https://courts.ca.gov/courts.ca.gov/trial-court-funding-workgroup/glossary)

**Worked check.** A court schedules related family and protective proceedings together and requests one interpreter for the shared time slot. The judge enters an order in the family case and continues the protective case. The first case has a completed hearing. The second has a new setting and an interpreter request whose fulfillment must be checked again. Each docket and each statistical report can identify which case was actually heard.

## Decisions a state supplies

| Decision | Why the engine leaves it configurable |
| --- | --- |
| Which filings can span related cases, and which participants may see them? | DAWSON illustrates role- and document-specific exceptions. Preserve case-level targets and access even when the court permits a group action. |
| At what point does a court open a case or assign a number? | Reservation, receipt, opening, and successful docketing can be distinct. Reporting needs the event the state counts as opening. |
| Which delivery methods constitute service, for whom, and when? | A transmission can carry a courtesy notice, a document for counsel, or formal process. A legal consequence needs a court rule and the facts required by that rule. |
| Which partner contract applies on a given date? | An ECF filing profile and a state disposition exchange can consume the same case facts with different identifiers, messages, and disclosure rules. |
