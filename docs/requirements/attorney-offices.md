# Attorney office requirements

What prosecutors, public defenders, and law firms expect of the system their own office runs on. A court's system holds the court's record. An attorney's office keeps something else: its own matters, people, strategy, evidence, and deadlines. That is the office's work product, so it lives in an [annotation database](../adr/0018-annotation-databases.md) and never in the court's record ([ADR 0059](../adr/0059-attorney-offices.md)).

The starting point is Tyler Technologies' Enterprise Attorney Manager, formerly Odyssey Attorney Manager. The other sources are a national specification for prosecutors, a county's request for proposals, and similar products. The [survey](../research/attorney-office-systems.md) describes each one and says how it was read. How the service works is in [attorney offices](../attorney-offices.md).

## Typical life of a matter

1. **Intake.** The office receives a referral, an appointment, or a new client. It searches for conflicts before it accepts.
2. **Decision.** A prosecutor files, changes, or declines the charges referred. A defender or firm accepts or declines the client.
3. **Assignment.** A lead attorney and a team take the matter. Members with a conflict are screened from it.
4. **Preparation.** Tasks and deadlines follow the stage. Investigators and experts work. Evidence arrives, and its custody is recorded.
5. **Discovery.** The office decides what to disclose, numbers it, sends it, and keeps exactly what was sent. What it withholds is listed with the reason.
6. **Hearings and trial.** Witnesses are subpoenaed. The court's hearings and the office's own events share one calendar.
7. **Resolution.** The outcome is recorded, with restitution, conditions, or diversion to follow up.
8. **Reporting.** Caseload, time, services to victims, and grant figures go to those who fund and oversee the office.

## Requirements

**Built** means the service does it and a test covers it. **Partial** means part of it works, and the row says what is missing. **Not built** means nothing implements it yet. Unless a row says otherwise, the evidence is [the integration tests](../../tests/integration/office_test.go) and [the browser test](../../tests/e2e/office_test.go).

### Matters and intake

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-01 | Open a matter for any kind of case, criminal or not, before or without a court case, with the office's own number. | Built | `matter`: 11 practices, 9 sides, a yearly number for each office. | TEAM, PCMS-1a |
| AO-02 | Record who referred the matter and when, and accept, decline, or return the referral with a reason. | Partial | Referral, status, outcome, and reason. A returned referral has no status of its own. | ODYP, PCMS-1a, NVC |
| AO-03 | Decide each referred charge: accept, change, add, hold, divert, or decline, with the reason and date. Keep what was referred. | Built | `charge.decision`, with `referredAs` beside the charge filed. A decision not to file needs a reason. | ODYP, KDAA, PCMS-1a |
| AO-04 | Start each charge from the office's own wording for the offense, and let the attorney change it in the matter. | Built | Office setup, Offenses. Fields such as the defendant's name are filled in when a document is drafted. | TEAM, KDAA, ODYP |
| AO-05 | Follow a charge from arrest to filing to final disposition and sentence. | Built | `charge`, and the report "Charges from arrest to outcome". | TEAM, NVC, PCMS-3a |
| AO-06 | Show a matter on one page: status, people, upcoming events, deadlines, related matters, other numbers, and flags. | Built | The Summary tab. | TEAM |
| AO-07 | Link related matters: codefendants, the same incident, the same person, an appeal. | Built | `related`. | TEAM, NVC, PCMS-1a |
| AO-08 | Record where the paper file is and who has it. | Partial | `fileLocation` and `fileHolder`, with changes in the activity log. There is no bar code reader. | TEAM, ODYP, NVC |
| AO-09 | Close a matter with an outcome, and reopen it without losing its history. | Built | Closing needs an outcome. | PCMS-3a, NVC |
| AO-10 | Change many matters at once: status, stage, unit, or a new task. | Built | Every selected matter changes, or none does. | KDAA, NVC |
| AO-11 | Handle asset forfeiture, protection orders, and juvenile matters. | Partial | Practices and conditions cover them. Juvenile detention hearings and property forfeited have no fields of their own. | KDAA, PCMS-4c, PCMS-4d, PCMS-6a |
| AO-12 | Handle warrants, extradition, jury selection, and jury instructions. | Not built | A task, event, or note can stand in for them. | PCMS-2a, PCMS-2c, PCMS-6b, PCMS-6c |

### People and conflicts

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-20 | Keep one record for each person or organization, with other names, and show every matter they are in. | Built | `contact`, with the history of earlier details. | KARPEL, NVC |
| AO-21 | Record each person's role in a matter: defendant, victim, witness, officer, expert, counsel, and others. | Built | `participant`, 19 roles. | TEAM, PCMS-5g, KARPEL |
| AO-22 | Search for conflicts of interest before accepting a matter, matching other names and near spellings. Keep the search and the decision. | Built | Conflict check. Adding a person to a matter also searches. An attorney decides. | NVC, PCMS-6d, EDEF, EPRO |
| AO-23 | Keep a do-not-represent list. | Built | An attorney lists a person by hand, and only an attorney may add a listed person as a client. | NVC |
| AO-24 | Screen a member from a matter so that they cannot find out it exists. | Built | `screen`. A conflict search tells a screened member only how many matches they may not see. | Practice, PCMS-6d |
| AO-25 | Protect a victim's identity and details, and use a pseudonym. | Built | Members who do not work with victims see only the pseudonym, in lists, searches, exports, and drafts' titles. | KDAA, PCMS-5e, TEAM |
| AO-26 | Warn that a witness has credibility information to disclose (Brady and Giglio material). | Built | Adding the witness to a matter makes a disclosure task. | PCMS-5a, PCMS-5g |
| AO-27 | Show a person's earlier matters and charges. | Built | The person's page. State and national criminal history is not searched. | ODYP, PCMS-1a, KARPEL |

### Assignment and workflow

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-30 | Assign a lead and a team, and keep who had the matter when. | Built | `assignment`, with dates. | PCMS-7c |
| AO-31 | Transfer a caseload from one member to another, with the open work. | Built | Matters, Transfer. | ODYP, PCMS-7c |
| AO-32 | Weigh matters, and compare caseloads. | Built | `weight`, and the Caseload report. Comparison with a published standard is left to the reader. | LSERVER, PCMS-7c, NVC |
| AO-33 | Make tasks and deadlines by themselves when a matter reaches a stage. | Built | Office setup, Automatic steps. | FILEV, LSERVER, PCMS-7c, EPRO |
| AO-34 | Compute deadlines on the court's calendar, and show how. | Built | `internal/calendar`. A limitation period is never extended past its day. | FILEV, Practice |
| AO-35 | Show each member what waits for them today. | Built | My day: events, tasks, overdue deadlines, flags, approvals, new assignments. | TEAM, EDEF, EPRO |
| AO-36 | Require a second person to approve expenses, requests, and the destruction of evidence. | Built | An attorney approves, and nobody approves their own request. | NVC, PCMS-5b, PCMS-7c |
| AO-37 | Tell members about deadlines and assignments by email or text message. | Not built | My day shows them. | PCMS-7c, NVC, EDEF |

### Calendar

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-40 | Put the court's hearings, the office's events, deadlines, and tasks on one calendar, for a member or the office. | Built | A hearing in a sealed or confidential case is seen by opening the case, which the court audits. | TEAM, KDAA, NVC |
| AO-41 | Point out when someone is due in two places. | Built | Calendar and My day. | PCMS-7c, NVC |
| AO-42 | Share the calendar with Outlook and other calendars. | Partial | A calendar file can be downloaded. It does not update by itself. | NVC |

### Documents

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-50 | Keep an electronic case file: scans, documents, pictures, video, and audio. | Partial | Stored write-once by its SHA-256, up to 50 MiB a file, so a long video does not fit. Missouri's defenders average 1.83 GB a case. The public demonstration refuses files. | TEAM, KARPEL, NVC, OSPD |
| AO-51 | Keep every version, and lock a final document. | Built | Only an attorney reopens a final document. | PCMS-7b |
| AO-52 | Draft Word documents from the office's templates without typing the facts again: subpoenas, notices, letters, plea agreements, charging documents. | Built | Draft documents. A template can ask questions while drafting. | TEAM, KDAA, EPRO, EDEF, KARPEL, PCMS-7b |
| AO-53 | Draft for everyone in a role, or for many matters at once. | Built | Draft documents, from the list of matters. | KDAA, NVC |
| AO-54 | Track service of subpoenas and notices: method, attempts, result, and date. | Built | `paper`. | ODYP, PCMS-5g, NVC |
| AO-55 | Search the text inside documents. | Not built | Search covers titles, folders, file names, and notes. | PCMS-7b, EPRO |
| AO-56 | Track motions: who filed, response due, hearing, ruling. | Built | `motion`. | PCMS-5d |
| AO-57 | Sign documents electronically. | Not built |  | PCMS-7b |

### Evidence and discovery

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-60 | List evidence with its source, place, and status, and keep a chain of custody that cannot be rewritten. | Built | `evidence` and its custody. The database refuses changes to custody. | PCMS-5b, FILEV |
| AO-61 | Mark each item as to be disclosed or not, and keep work product out of anything sent. | Built | The service refuses to add withheld items to a production. | PCMS-5a, ODYP |
| AO-62 | Number what is produced, log what was sent to whom and when, and keep it exactly as sent. | Partial | Each item has a control number, the version sent, and its digest. Pages are not stamped. | PCMS-5a, NVC |
| AO-63 | Give discovery to the other side electronically. | Partial | A ZIP package with an index. The office sends it. There is no portal. | PCMS-5a, KARPEL, EPRO, EDEF, NVC |
| AO-64 | List what is withheld, with the reason. | Built | The report "Withheld documents". | Practice |
| AO-65 | Redact documents. | Partial | A redacted copy is linked to its original. It is made in another program. | PCMS-5a, NVC |
| AO-66 | Track requests to investigators, experts, and laboratories. | Built | Tasks by kind, with approval and results. | PCMS-5c, NVC |

### Victims, restitution, and programs

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-70 | Record services to victims: information, notices, accompaniment, compensation claims, referrals. | Built | `victimService`, and its report. | ODYP, PCMS-5e, EPRO |
| AO-71 | Record whether a victim wants notices, and how. | Partial | Recorded. The service does not send them. | PCMS-5e |
| AO-72 | Track restitution claimed, ordered, and paid. | Built | `restitution`, in whole cents. | PCMS-5f, NVC |
| AO-73 | Track diversion, deferred prosecution, bail, probation, and protection orders by condition. | Built | `condition`. | PCMS-5h, PCMS-6a, KDAA |

### Time, money, and figures

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-80 | Record time by matter and category. | Built | `time`. Members enter only their own. | PCMS-7d, EDEF |
| AO-81 | Record expenses and their funding, approval, and payment. | Built | `expense`. | NVC, EDEF |
| AO-82 | Send invoices and keep client trust accounts. | Not built | Time and expenses can be downloaded as spreadsheets. | Practice |
| AO-83 | Report on caseload, charging decisions, outcomes, deadlines, time, cost, and services. | Built | 12 reports, each also a spreadsheet. | TEAM, PCMS-7e, NVC, LSERVER |
| AO-84 | Let the office define its own figures, such as those a grant requires. | Built | Office setup, Questions to count. | TEAM, EDEF |

### The court and other partners

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-90 | Show the court's register of actions, parties, hearings, and documents from inside the matter. | Built | Read live, as the person signed in, and never copied. | TEAM, KDAA |
| AO-91 | File documents and charges with the court from the matter. | Not built | The external service sends the court no commands ([ADR 0030](../adr/0030-external-reader-service-appearances-and-enrollment.md)). | ODYP, FILEV |
| AO-92 | Receive arrest reports and custody status from police and jails. | Not built | Entered by hand. | TEAM, KARPEL, PCMS-1c, PCMS-7a |
| AO-93 | Give clients a portal. | Not built |  | EDEF, EPRO |

### Security and administration

| ID | Requirement | Status | How, and what is missing | Source |
| --- | --- | --- | --- | --- |
| AO-100 | Keep each office's work product from the court and from every other office. | Built | A separate database from the court's, and row security between offices. | ODYP, TEAM, Project |
| AO-101 | Let offices share one service, each experiencing it as its own, or give an office its own service and database. | Built | The same program and tables. An operator moves an office with `-move-office`. | Project |
| AO-102 | Give each role its rights, and restrict sensitive matters to their team. | Built | Six roles, and `restricted`. | PCMS-8a, NVC |
| AO-103 | Log who changed what, and what it said before. | Built | The Activity tab. The database refuses changes to the log. | PCMS-7b, PCMS-8b, NVC |
| AO-104 | Hide pending charges from everyone outside the office until they are filed. | Built | The court and other offices never see a matter. | KDAA |
| AO-105 | Keep notes, private notes, flags, call records, and bookmarks. | Built | Notes on a matter, a person, or the court's case. | NVC, EDEF |
| AO-106 | Take the office's data out. | Built | A matter as JSON, and every report as a spreadsheet. | PCMS-7e, NVC |
| AO-107 | Use the system in Spanish, by keyboard, and with a screen reader. | Built | Automated accessibility checks run on every view. | Project |
| AO-108 | Destroy or seal the office's records when a court orders expungement. | Partial | The link to an expunged case stops working at once. The office's own matter stays until the office acts. | PCMS-7b, NVC |
