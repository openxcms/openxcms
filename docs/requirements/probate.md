# Probate requirements

Probate is the second practice area after the pilot. It covers decedent estates, wills, trusts under court supervision, and, in many states, involuntary mental health commitments, which share the probate court's judges and staff. Probate shares the Appointment and accounting records with guardianship (see [Practice-specific records](../court-domain-model.md#practice-specific-records)); each appointment names its subject, an estate or a protected person.

## Typical life of an estate

1. **Will lodged.** Whoever holds the will deposits it with the court after the death, often before any case exists.
2. **Petition.** A family member or named executor petitions to admit the will and appoint a personal representative, or, without a will, to appoint an administrator and decide the heirs. Many states offer informal probate before a registrar and formal probate before a judge. Small estates may use an affidavit instead.
3. **Notice.** Heirs and devisees get notice of the petition. Notice to creditors is published and mailed to known creditors, which starts the creditor claim period.
4. **Appointment.** The order admits the will, appoints the personal representative, and sets or waives bond. Letters testamentary or of administration issue.
5. **Administration.** The representative files an inventory and appraisal, collects assets, and pays or rejects creditor claims. A rejected claim can become a contested matter. Selling real property may need court approval.
6. **Contests.** A will contest, a challenge to heirship, or a dispute over a claim becomes a contested matter with its own hearings, discovery, and judgment, much like a civil case.
7. **Closing.** The representative files a final accounting and a petition for distribution. The court orders distribution, receipts from the beneficiaries are filed, and the court discharges the representative.

## Typical life of a commitment

1. A peace officer or clinician places a person in emergency detention, or someone petitions for involuntary treatment.
2. The court appoints counsel, orders examinations, and must hold a hearing within a short statutory time.
3. The court orders treatment (inpatient or outpatient) for a set term, or dismisses.
4. The treating facility asks for renewal before the term ends. The person can ask for release at any time. Each renewal has its own hearing.

## Requirements

| ID | Requirement | Built on | Source |
| --- | --- | --- | --- |
| PB-01 | Lodge an original will without a case, index it by the testator's name, and retrieve it when a case is opened. | Filing under court intake | ND-262 |
| PB-02 | Open testate and intestate estates, formal and informal, and small estate proceedings, each as its own case type. | CaseTypeVersion | DC, CA |
| PB-03 | Record the decedent, date of death, and domicile, and keep the decedent out of party lists that expect a living litigant. | CaseParticipant role | Domain model |
| PB-04 | Record heirs, devisees, and beneficiaries, their relationships to the decedent, and their shares. | CaseParticipant, BeneficialInterest | Practice |
| PB-05 | Generate notice to heirs and devisees, and track publication of notice to creditors with its first publication date. | Notice, ServiceRecord | Practice |
| PB-06 | Calculate the creditor claim deadline from first publication or from the date of death, whichever the state's rule uses. | Deadline, `internal/calendar` | Practice |
| PB-07 | Appoint a personal representative, record the type of letters, and issue them. Co-representatives and successors keep their own terms. | Appointment | Domain model |
| PB-08 | Set, waive, increase, or release the representative's bond, and calculate the amount from the estate's value. | Bond, rules | HI-CIV |
| PB-10 | Record creditor claims: claimant, amount, priority class, and whether the representative allowed or rejected it. Keep each claim distinct from fees owed to the court. | Matter (claim) | Domain model |
| PB-11 | Turn a rejected claim, will contest, or heirship dispute into a contested matter with its own hearings and judgment, inside the estate case or as a linked case. | Matter, CaseRelationship | Practice |
| PB-12 | Accept inventories, appraisals, and accountings as structured data and as documents, and review them as for guardianships. | OversightReport | GC-22 |
| PB-13 | Require court approval for sales of real property and other acts the state lists, and record the approval. | Matter, Order | Practice |
| PB-14 | Record the court's approval of fees for the representative and the attorneys. | Order | Practice |
| PB-15 | Order distribution: who receives which assets or amounts. Track beneficiary receipts until all are filed. | Order terms, Deadline | Practice |
| PB-16 | Discharge the representative and close the estate. Reopen it when assets are discovered later. | EventDefinition | ND-68 |
| PB-17 | Accept a small estate affidavit or summary administration without appointing a representative. | CaseTypeVersion | Practice |
| PB-18 | Handle ancillary probate for a decedent domiciled in another state, linked to the domicile state's proceeding. | CaseRelationship | Practice |
| PB-20 | Supervise trusts: petitions for instructions, trustee appointment and removal, and trust accountings. | Appointment (trust subject), OversightReport | ND-602 |
| PB-21 | Record spousal elections and family allowances as matters with their own orders. | Matter | Practice |
| PB-22 | Watch estates for inactivity, and set status hearings when a case exceeds its time standard. | Rules, SH-62 | ND-107 |
| PB-30 | Open involuntary commitment cases from an emergency detention or petition, and calculate the statutory hearing deadline in hours or court days. | Deadline, `internal/calendar` | DC, Practice |
| PB-31 | Appoint counsel and examiners for the respondent, and schedule the hearing at the treating facility when the court sits there. | Appointment, Hearing location | Practice |
| PB-32 | Record the commitment order's type, facility, and term. Track renewal petitions and release requests. | Order terms, Deadline | Practice |
| PB-33 | Keep commitment cases confidential by case type. Report adjudications that restrict firearm rights where state law requires. | Restriction, outbox | SH-76, Practice |
| PB-34 | Hold estate funds or a beneficiary's share in a court trust account until an order releases them, such as a missing heir's or a minor's share. | TrustDeposit | ND-594, HI-CIV |
