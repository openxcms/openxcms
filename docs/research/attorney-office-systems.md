# Survey of attorney office systems

This survey covers the systems that prosecutors, public defenders, and law firms run their own offices on. It was made in December 2026 to decide what the [attorney office service](../attorney-offices.md) must do. The [requirements](../requirements/attorney-offices.md) say where each finding went.

## Enterprise Attorney Manager

Tyler Technologies sells [Enterprise Attorney Manager](https://www.tylertech.com/products/enterprise-justice/enterprise-attorney-manager), formerly Odyssey Attorney Manager, to prosecutors and public defenders. It belongs to the same family as Tyler's court and jail systems, and its main selling point is that the three share information.

| Area | What it offers |
| --- | --- |
| Cases | Criminal and non-criminal, with statuses, witnesses, victims, evidence, and statistics. |
| Summary | One tab with events, upcoming hearings, the stage of each offense, future activity, file tracking, cross-reference numbers, flags, actions due, and related cases. |
| Electronic case file | Scanned documents, pictures, video, and audio. |
| Documents | Word documents such as subpoenas, notices, and plea agreements, filled in without typing again. |
| Charging | Wording for each offense, which the office can change. |
| Court | The clerk's register of actions, one click away. |
| Protection | A "privileged party" layer for sensitive people. |
| Figures | Statistics the office defines, such as those a grant requires. |

Two older pages in the same line add detail. The [Kansas product sheet](https://www.kcdaa.org/resources/Documents/2020%20Fall%20Conference/Odyssey%20Kansas%20Prosecutor%20Product%20Sheet.pdf) adds charging decisions, forfeiture, protection orders, batch work, and pending charges that no other office sees until they are filed. The [Odyssey Prosecutor page](https://ims.tylerhost.net/Products/ProductInfo/Prosecutor.aspx) adds accepting, changing, and rejecting charges at intake, victim assistance, and work product security.

These are sales pages. They name features and do not say how each behaves.

## The specification and the buyers

- **[Prosecutor Case Management System Functional Requirements](https://www.search.org/files/pdf/PCMS_Functional_Specifications.pdf)** (SEARCH and the National District Attorneys Association, 2018). This is the fullest public statement of what such a system must and should do, in 47 sections. It gives the detail the product pages leave out, above all for discovery, evidence, victims, and workflow.
- **[Nevada County, California](https://www.nevadacountyca.gov/DocumentCenter/View/21629/RFP-District-Attorney-and-Public-Defender-Case-Management-System)**. One request for proposals for both the District Attorney and the Public Defender. It is the best source for conflict checks, the do-not-represent list, and expense approvals.
- **[Missouri State Public Defender](https://publicdefender.mo.gov/wp-content/uploads/2025/03/OSPD-RFI-Case-Management-Systems.pdf)** (2025). It states scale and few requirements: about 840 users, and 1.83 GB for the average closed trial case.

## Similar products

| Product | For | What stands out |
| --- | --- | --- |
| [eProsecutor](https://www.journaltech.com/eprosecutor) | Prosecutors | Conflict checks, charging language, electronic discovery, and services to victims. |
| [eDefender](https://www.journaltech.com/edefender) | Public defenders | Conflict checks, time and expenses tied to grants, and a portal for clients. |
| [DEFENDERbyKarpel](https://www.24-7pressrelease.com/press-release/423510/karpel-solutions-launches-defenderbykarpel-criminal-case-management-system) | Defense attorneys | Each person is entered once, with their legal history on one screen. |
| [LegalServer](https://www.legalserver.org/) | Legal aid and defenders | Caseloads against benchmarks, and outcomes for funders. |
| [Filevine](https://filevine.com/practice-types/prosecutor-case-management-software/) | Prosecutors and firms | Chains of deadlines, chain of custody, and filing with the court. |

## What was not read

The pages of Clio, defenderData, TechShare, and New York's comparison of defender systems refused automated reading or were gone. Search summaries describe client portals, trust accounts, and court rules in products for private firms. No requirement rests on those summaries alone, except that AO-82 (invoices and trust accounts) is recorded as common practice. No product was tried out.

## What the survey changed in the design

1. **The office's file is not the court's.** Every product keeps work product apart from the court, even when one vendor sells both. The office service uses its own database and holds only the ID of a court case.
2. **Prosecutors and defenders need the same records.** They differ in roles and stages, not in tables. One set of records serves both, and private firms.
3. **Conflicts, discovery, and custody need rules, not only fields.** The service enforces them: a screened member finds nothing, withheld material cannot be sent, and what was sent cannot change.
4. **Offices want their own words.** Charging language, templates, automatic steps, and the figures to count are the office's own settings.
