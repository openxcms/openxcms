# Survey of court systems: accepted proposals

This project's survey of court case management systems. It proposes candidate requirements, CS-01 onward, each with the systems it came from.

**What it contributed.** The proposals accepted provisionally on December 25, 2026. A clerk or judge in each practice still has to confirm them. The survey also lists proposals that are not accepted yet.

- **Cited as:** CS
- **In this project:** [Survey of court case management systems](../../research/court-systems-survey.md)

## Requirements from this source (37)

### Shared requirements (2)

From [Shared requirements](../shared.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| SH-86 | Record one main case type and any number of other legal issues in the case. | CS-141 |
| SH-87 | Record when each lawyer's representation starts, ends or is limited, so that representation at every hearing is known. | CS-142 |

### Civil requirements (10)

From [Civil requirements](../civil.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| CV-14 | List cases with no service or no activity past a set time, send the notice, and dismiss only on a judge's order. | CS-124 |
| CV-15 | Check a default request for proof of service, a current military status check and the documents debt law requires, and show the judge what is missing. | CS-125 |
| CV-16 | Keep evidence with each proof of service where the state requires it, such as a photograph with its time and place, and flag it when missing. | CS-126 |
| CV-25 | Record a judgment for possession separately from the money judgment, including unnamed occupants, and pause the case while rental aid is pending. | CS-130 |
| CV-26 | Seal or open a landlord–tenant record on the date the law sets, without waiting for a clerk. | CS-131 |
| CV-42 | Warn before a judgment or order is entered against a party protected by a stay. | CS-127 |
| CV-43 | Tell consolidated, coordinated and related cases apart, show the lead case on each, and undo a consolidation. | CS-128 |
| CV-44 | Add the employer or bank to a garnishment as a party, and follow the writ from application to service, answer and release. | CS-129 |
| CV-45 | Track a foreclosure sale: date, bids, proceeds, surplus money and claims to it. | CS-132 |
| CV-53 | Report default rates, representation and outcomes by type of filer in debt and eviction cases. | CS-133 |

### Family and juvenile requirements (8)

From [Family and juvenile requirements](../family.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| FM-12 | Record each service or evaluation ordered, for whom, when it is due and what came of it. | CS-143 |
| FM-28 | Prompt before support ends because a child comes of age, and record any exception such as disability or school. | CS-136 |
| FM-48 | Protect people who ask for protection online: a quick exit, drafts that expire, safe contact choices, a warning before download, and access for an advocate. | CS-138 |
| FM-49 | Set a review after each order to surrender firearms. Record compliance, violations and what the court did, and alert the police. | CS-139 |
| FM-50 | Mark a finding of domestic violence in any type of case, and show it to the judge in related cases. | CS-140 |
| JV-16 | Copy one petition to a case for each sibling, and keep each child's findings and orders separate. | CS-134 |
| JV-17 | Record the inquiry into tribal membership, each notice, each answer and each placement finding as fields, with a standard list of tribes. | CS-135 |
| JV-18 | Exchange hearing dates, orders and placement changes with the child welfare agency in both directions. | CS-137 |

### Criminal and traffic requirements (17)

From [Criminal and traffic requirements](../criminal.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| CR-27 | Report each bail decision to the state within its time limit where the state requires it, and list those not yet sent. | CS-122 |
| CR-35 | List warrants still active on closed cases, confirm that the agency received each recall, and show an active warrant whenever the person's record is opened. | CS-112 |
| CR-36 | List each day who is in custody on the court's orders, why, for how long, and the next hearing. Flag anyone held past a release order. | CS-111 |
| CR-38 | Keep time excluded from speedy trial as separate periods, each with its dates, reason, requester and order. | CS-109 |
| CR-39 | Keep a sealed indictment closed to the public until the event the state names, such as arrest, service or arraignment, then open it automatically. | CS-114 |
| CR-40 | Track a search warrant as its own confidential matter, with a timed release that a judge can extend, and link it to a later case. | CS-115 |
| CR-41 | Load the state's charge code table with effective dates, and keep each charge on the version in force on the offense date. | CS-116 |
| CR-42 | Record each victim's requests for notice and redaction, and apply a redaction to related civil and family files too. | CS-121 |
| CR-64 | Check that the parts of a sentence add up, and record which sentence each consecutive sentence follows. | CS-110 |
| CR-65 | Attach each enhancement, prior conviction or special allegation to its count, with its own plea and finding. | CS-113 |
| CR-66 | Add interest to restitution where the state requires it, apply payments in the order the law sets, and report the share collected by the year it was ordered. | CS-117 |
| CR-67 | Match every disposed count to a confirmation from the state repository or the motor vehicle agency. List those never sent, rejected or unmatched until someone resolves them. | CS-107 |
| CR-68 | Record the arrest number, arresting agency and incident number for each charge, or why there was no arrest. Keep each correction with its reason, and prompt until the arrest is recorded and fingerprints are taken. | CS-108 |
| CR-69 | Before a case closes or a courtroom result is final, list everything it leaves open: custody or bail not addressed, an active warrant, a count with no disposition, or a hearing that no longer applies. | CS-106 |
| CR-84 | Find records eligible for automatic clearing, list those that cannot be decided because data is missing, and confirm that the repository cleared each one. | CS-118 |
| CR-85 | Show how long each person has waited for a competency evaluation and for a treatment bed. | CS-119 |
| TR-13 | Let a person ask online for a lower fine because of low income, and apply the judge's decision to the balance. | CS-120 |

This page is generated by `go run ./cmd/sourcegen`. Change the requirement documents or [sources.yaml](../sources.yaml), not this page.
