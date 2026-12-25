# Civil requirements

Civil covers general civil cases (contracts, torts, property), small claims, landlord–tenant cases, debt collection, and miscellaneous civil petitions (name changes, foreign judgments, and appeals from agencies and limited-jurisdiction courts). Civil comes after probate. DC Superior Court put civil, small claims, landlord–tenant, tax, and probate in the same first deployment track, because they share most workflows (DC).

## Typical life of a general civil case

1. **Complaint.** The plaintiff files a complaint and pays the fee or asks for a waiver. The clerk issues a summons for each defendant.
2. **Service.** The sheriff or a process server serves each defendant and files proof. Service starts each defendant's response deadline.
3. **Response or default.** A defendant answers, moves to dismiss, or counterclaims. A defendant who does not respond can be defaulted, and the plaintiff can then ask for a default judgment.
4. **Case management.** The court sets a scheduling order with deadlines for discovery, motions, and alternative dispute resolution. It holds status and pretrial conferences, and decides motions.
5. **Resolution.** Most cases settle, are dismissed, or are decided on summary judgment. The rest go to a bench or jury trial.
6. **Judgment.** The judgment names who owes whom, for which claims, how much, with costs and interest. It is entered and served.
7. **Enforcement.** The creditor asks for writs of execution or garnishment, the sheriff returns them, and payments are recorded until the judgment is satisfied. A judgment can be renewed before it expires, or recorded in another county.
8. **Appeal.** A party appeals. The case may be stayed, and a bond may be posted.

Small claims is a simplified version: a hearing date is set when the case is filed, the parties often have no lawyers, and the defendant may remove the case to the regular civil docket. Landlord–tenant is an expedited version: a short time to the hearing, a judgment for possession, and a writ that lets the sheriff return the property to the landlord.

## Requirements

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| CV-01 | Record claims and counterclaims by party: who asserts each, against whom, on what basis, and the relief sought. Cross-claims and third-party claims add parties to the case. | Matter (claim) | Domain model, NODS |
| CV-02 | Issue a summons per defendant, including reissued and alias summonses, and track each one's service. | Document, ServiceRecord | Practice |
| CV-03 | Calculate each defendant's response deadline from that defendant's effective service date. | Deadline | Domain model |
| CV-04 | Enter a default against a defendant who did not respond, and then a default judgment, after checking service, the deadline, and any required military status affidavit. | Rules, Order | ND-443, Practice |
| CV-05 | Set aside a default or a default judgment, and keep the original. | Order modification | Practice |
| CV-06 | Issue scheduling orders whose deadlines are calculated from court rules, and track compliance. | Deadline | Practice |
| CV-07 | Track motions from filing through response, reply, hearing, and ruling, and report motions pending past the time standard. | Matter (motion), Deadline | ND-674 |
| CV-08 | Refer cases to mediation or arbitration. Record the provider and the result, and enter an arbitration award as judgment if no one asks for a new trial in time. | Task, Deadline | ND-443 |
| CV-09 | Record dispositions per claim: jury trial, bench trial, summary judgment, default judgment, arbitration award, settlement, or dismissal (with or without prejudice). | Disposition | ND-443, NODS |
| CV-10 | Move a small claims case to the regular civil docket when the defendant removes it or a counterclaim exceeds the limit. | CaseRelationship | ND-20, ND-96 |
| CV-11 | Let small claims parties without lawyers file and receive notices without an account in the e-filing system. | Filing channel | Practice |
| CV-12 | Accept filings in bulk from high-volume filers (debt collectors, landlords), with the same per-case review. | Filing, Task | Practice |
| CV-14 | List cases with no service or no activity past a set time, send the notice, and dismiss only on a judge's order. | Deadline, Notice, Order | FL, OH, CS-124 |
| CV-15 | Check a default request for proof of service, a current military status check and the documents debt law requires, and show the judge what is missing. | Rules, Filing | PEW, SLO, CS-125 |
| CV-16 | Keep evidence with each proof of service where the state requires it, such as a photograph with its time and place, and flag it when missing. | ServiceRecord, DocumentVersion | AB747, CS-126 |
| CV-20 | Set the first hearing in a landlord–tenant case when it is filed, within the time the state's rules require. | Opening event, Hearing | Practice |
| CV-21 | Record rent paid into the court while the case is pending, and release it by order. | TrustDeposit | Practice |
| CV-22 | Enter a judgment for possession, with or without money, and issue the writ to the sheriff after any required waiting period. | Order, Writ | Practice |
| CV-23 | Seal or restrict landlord–tenant records where state law requires, such as when the tenant prevailed or the case was dismissed. | Restriction | Practice |
| CV-24 | Refer eligible tenants to legal aid or mediation, and record the referral. | Task, Notice | Practice |
| CV-25 | Record a judgment for possession separately from the money judgment, including unnamed occupants, and pause the case while rental aid is pending. | Judgment, Stay | SLO, TX, CS-130 |
| CV-26 | Seal or open a landlord–tenant record on the date the law sets, without waiting for a clerk. | Restriction, Rules | SLO, CS-131 |
| CV-30 | Record money judgments with several creditors and debtors, the liability of each (joint and several or separate), the principal, costs, fees, and interest. | Judgment | ND-465, ND-467, ND-470 |
| CV-31 | Calculate post-judgment interest at rates that change by effective date. | Judgment, rules | ND-469, ND-633 |
| CV-32 | Show a judgment's outstanding balance. | Judgment | ND-466 |
| CV-33 | Issue writs of execution and garnishment, record the sheriff's returns and the amounts collected, and guide the clerk through these steps in order. | Writ | ND-471, ND-473, ND-487 |
| CV-34 | Record partial and full satisfactions, several at once. Close the judgment automatically when it is fully satisfied. | Judgment | ND-468, ND-475 |
| CV-35 | Discharge a judgment against one debtor without affecting the others. | Judgment | ND-483 |
| CV-36 | Renew a judgment before it expires, and report judgments that lapsed without renewal. | Judgment, Deadline | ND-486, ND-488 |
| CV-37 | Record a judgment transcribed to another county, and register foreign judgments from other states. | CaseRelationship | ND-20, ND-487 |
| CV-38 | Record judgments for specific real or personal property. | Judgment | ND-485 |
| CV-39 | When the court receives notice of a bankruptcy, stay the case against the debtor and record any discharge. | Stay, Judgment | ND-481, HI-CIV |
| CV-40 | Send judgments and satisfactions to title and abstract companies in a standard electronic format. | Outbox | ND-484 |
| CV-41 | Hold settlements for minors in a blocked account or court trust, with interest, until release by order. | TrustDeposit | ND-594 |
| CV-42 | Warn before a judgment or order is entered against a party protected by a stay. | Stay, Judgment | SLO, CS-127 |
| CV-43 | Tell consolidated, coordinated and related cases apart, show the lead case on each, and undo a consolidation. | CaseRelationship | SLO, PHL, CS-128 |
| CV-44 | Add the employer or bank to a garnishment as a party, and follow the writ from application to service, answer and release. | Writ, CaseParticipant | NM, CS-129 |
| CV-45 | Track a foreclosure sale: date, bids, proceeds, surplus money and claims to it. | Judgment, TrustDeposit | FL, IN, CS-132 |
| CV-50 | Accept appeals from limited-jurisdiction courts and agencies, receive the record, and apply the standard of review the case type sets. | CaseTypeVersion, CaseRelationship | HI-APP, ND-532 |
| CV-51 | When a case is appealed, stay it as the rules require. Track the cost or supersedeas bond, and release it when the appeal ends. | Stay, Bond | ND-392, ND-533 |
| CV-52 | Accept name change petitions, with required publication, background checks, and sealing where the petitioner is a survivor of violence. | CaseTypeVersion, Restriction | Practice |
| CV-53 | Report default rates, representation and outcomes by type of filer in debt and eviction cases. | Reports | PEW, NA, CS-133 |
