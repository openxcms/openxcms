# Hawaii: case system requirements

Hawaii State Judiciary, RFP J12282, Appendix 4: Judiciary Integrated Case Management Functional Requirements.

**What it contributed.** About 1,200 functions and reports for traffic, criminal, civil, appellate, and family divisions, plus jury, probation, and e-filing. Cited by prefix, such as HI-CRM or HI-PRB.

- **Cited as:** HI
- **How much was read:** Read
- **Read it:** [Appendix 4](https://www.courts.state.hi.us/docs/financial_svcs/Solicitations/RFPs/technical_consulting/Attachment_10-Aequitas_Requirements.pdf)

## Requirements from this source (64)

### Shared requirements (37)

From [Shared requirements](../shared.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| SH-03 | Accept initiating filings by paper, e-filing, and batch electronic transfer from partner agencies (police citations, prosecutor charging documents, agency petitions), with quality-control review before acceptance. | HI-CRM, HI-FAM |
| SH-04 | Give each case a unique number that does not change when the court location, division, or county is reorganized. Keep earlier and imported numbers as searchable aliases. | HI-CRM |
| SH-09 | Prevent duplicate cases and duplicate citations, and let a clerk create a shell case that is completed later. | HI-CRM |
| SH-13 | Link the same person across cases without merging records, and undo a wrong link. | HI-CRM "merge/unmerge person records" |
| SH-14 | Mark a participant as a security risk, and show that warning wherever the person appears. | HI-PRB |
| SH-16 | Record disability accommodations for participants and apply them when scheduling. | HI-CRM, HI-CIV |
| SH-20 | Define recurring calendar blocks by case type or event (for example, arraignments every weekday morning), with or without an assigned judge and courtroom. | HI-CRM |
| SH-23 | Detect and resolve conflicts for judges, attorneys, parties, interpreters, and rooms. | HI-CRM, HI-CIV |
| SH-24 | Schedule events automatically from a preceding event (for example, a plea change sets a sentencing hearing), and send notices and reminders. | HI-CRM |
| SH-26 | Record hearing minutes and results per case, including cases heard together. | HI-CRM, HI-CIV |
| SH-27 | Publish public calendars that exclude confidential case types and restricted participants. | HI-FAM |
| SH-28 | Calendar transport of people in custody to court, with the detention facility. | HI-CRM, HI-FAM |
| SH-31 | Generate and route documents automatically when an event happens (for example, a judgment produces a commitment order to the jail). | HI-CRM |
| SH-34 | Record exhibits and evidence: who offered and owns each, where it is held, and its return or destruction under court rules. | HI-CRM, HI-CIV |
| SH-36 | Endorse and sign orders electronically, including the court seal. | HI-CRM |
| SH-41 | Issue the warrant and send it electronically to law enforcement and the state warrant registry. | HI-CRM |
| SH-53 | Set up payment plans, track missed payments, and act on them (notice, show-cause hearing, or warrant). | HI-PRB |
| SH-54 | Waive or reduce fees for indigence, and record the order or rule that authorizes it. | HI-CRM, HI-FAM |
| SH-56 | Hold money in trust for a case (minor's settlements, deposits, disputed rent), with interest where required, and release it by order. | HI-CIV |
| SH-59 | Report unclaimed funds and transfer them to the state when the holding period ends. | HI-ADM |
| SH-63 | Transfer a case to another division, court, or case type, and keep its history. | HI-CRM |
| SH-75 | Apply retention schedules and destruction orders. Never destroy a case with open money, bonds, trust funds, or license suspensions. List what was destroyed. | HI-GEN |
| SH-76 | Handle confidential case types (juvenile, adoption, mental health) with access rules that follow the case type. | HI-FAM |
| SH-80 | Report filings, dispositions, pending caseload, clearance, and age by court, judge, and case type. Include five-year and 13-month trends. | HI-ADM |
| SH-85 | Report courtroom use. | HI-CRM |
| SH-90 | Build the master jury list from source lists, and summon jurors. | HI-JRY |
| SH-91 | Record questionnaire answers, and excuse or postpone jurors with a reason. | HI-JRY |
| SH-92 | Select jurors for petit and grand jury panels, and move jurors between panels. | HI-JRY |
| SH-93 | Record attendance, and pay mileage and per diem. | HI-JRY |
| SH-94 | Record each jury trial's outcome and cost. | HI-JRY |
| SH-101 | Accept citations, arrests, and bookings from law enforcement. Return dispositions to the state criminal history repository. | HI-CRM |
| SH-102 | Receive charging documents and give case inquiry to prosecutors and public defenders. | HI-CRM |
| SH-103 | Report license suspensions, convictions, and reinstatements to the motor vehicle agency. | HI-TRF |
| SH-104 | Receive proof of service from the sheriff and process servers. | HI-CIV |
| SH-106 | Send appeals and the record on appeal to the appellate court. | HI-CRM, HI-CIV |
| SH-107 | Send commitments and release orders to detention facilities, and juvenile matters to the youth services agency. | HI-CRM, HI-FAM |
| SH-108 | Provide public case and calendar inquiry, filtered by access rules. | HI-CRM |

### Guardian & Conservatorship requirements (1)

From [Guardian & Conservatorship requirements](../guardianship.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| GC-43 | Calculate the bond required from the estate's value, and change it when an accounting shows the value changed. | HI-CIV "Calculate bond requirements (Probate)" |

### Probate requirements (2)

From [Probate requirements](../probate.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| PB-08 | Set, waive, increase, or release the representative's bond, and calculate the amount from the estate's value. | HI-CIV |
| PB-34 | Hold estate funds or a beneficiary's share in a court trust account until an order releases them, such as a missing heir's or a minor's share. | HI-CIV |

### Civil requirements (2)

From [Civil requirements](../civil.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| CV-39 | When the court receives notice of a bankruptcy, stay the case against the debtor and record any discharge. | HI-CIV |
| CV-50 | Accept appeals from limited-jurisdiction courts and agencies, receive the record, and apply the standard of review the case type sets. | HI-APP |

### Family and juvenile requirements (6)

From [Family and juvenile requirements](../family.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| FM-02 | Link all cases that involve the same family across family, juvenile, and criminal divisions, so that one judge can see them ("one family, one judge") within each viewer's access rights. | HI-FAM |
| JV-01 | Accept delinquency referrals from police and dependency petitions from the child welfare agency electronically, with intake review. | HI-FAM |
| JV-07 | Appoint a guardian ad litem or court appointed special advocate, and counsel for parents and children. | HI-FAM |
| JV-14 | Issue transport orders for a detained youth. | HI-FAM |
| JV-15 | Record restitution ordered against a youth and the youth's parents. | HI-FAM |
| JV-24 | Assign probation or protective supervision, record conditions and compliance, and report violations to the court. | HI-FAM, HI-PRB |

### Criminal and traffic requirements (16)

From [Criminal and traffic requirements](../criminal.md).

| ID | Requirement | Cited as |
| --- | --- | --- |
| CR-01 | Accept charging documents from prosecutors and arrest and booking data from police electronically, with quality-control review. | HI-CRM |
| CR-03 | Record charges per defendant and count: statute and its edition, offense level and degree, offense date, and the state's offense code. Several statutes can apply to one count. | HI-CRM |
| CR-09 | Determine indigence, appoint the public defender or other counsel, and record any fee ordered for counsel. | HI-CRM |
| CR-13 | Record victims, their rights to notice, and notify them of hearings and outcomes when they ask to be notified. | HI-PRB |
| CR-18 | Handle wiretap orders under their own confidentiality rules. | HI-CRM |
| CR-26 | Exonerate the bond when the case ends, and refund it. | HI-CRM |
| CR-30 | Issue a bench warrant when the defendant fails to appear, and send it to law enforcement and the state warrant registry. | HI-CRM |
| CR-53 | Order a presentence investigation, track its due date, and keep the report confidential. | HI-PRB |
| CR-58 | Send judgment and commitment orders to the jail or the department of corrections, and receive prisoner transport and release information. | HI-CRM |
| CR-70 | Open a probation case at sentencing, assign an officer, and keep the officer assignment history and caseloads. | HI-PRB, HI-CRM |
| CR-71 | Record supervision conditions linked to the charges they relate to, and track compliance with each. | HI-PRB |
| CR-72 | Record drug tests, treatment, and their results. | HI-PRB |
| CR-75 | Transfer supervision to another county or state. | HI-PRB |
| CR-76 | Record risk and needs assessments, and high-risk designations (gang involvement, violence, weapons, domestic abuse). | HI-PRB |
| CR-81 | Send appeals and the record on appeal to the appellate court, and apply its mandate. | HI-CRM |
| TR-05 | Track citation books issued to officers. | HI-CRM |

This page is generated by `go run ./cmd/sourcegen`. Change the requirement documents or [sources.yaml](../sources.yaml), not this page.
