# UC-11. File a criminal complaint and a plea form

A fictional prosecutor files a complaint against Ellis Morrow. The court keeps the original allegation and each plea form on one docket. The example covers intake for one defendant and one felony count, through referral for judicial review ([CR-01, CR-03 and CR-10](../requirements/criminal.md)).

## Try it

Use a development build with the [example definitions](../forms.md#civil-and-criminal-examples) published. Use fictional data throughout. The demo allows a signed-in user to play the filer. Valentina Cruz is the Criminal clerk.

| Step | Who | Action and result |
| --- | --- | --- |
| 1 | Prosecutor | Open **Forms**, then **Criminal** and **File a criminal complaint**. Name the prosecuting authority and the defendant. Identify the filer separately. |
| 2 | Prosecutor | For count 1 enter a fictional offense, statute and edition, date, location and supporting facts. Submit the complaint. Keep the receipt so the clerk can find it in Intake. |
| 3 | Clerk | Review the complaint and choose **Accept**. The court opens a case in the `CR-FELONY` series, records the two participants, links the complaint to the docket and creates a task to arrange arraignment. Find the number in **Cases** under **Criminal**. |
| 4 | Defendant | Open **File a felony plea form** (`CA-CR-PLEA-PACKET`). Use that case number, the same defendant and charge, count 1, one plea choice and the date. Complete the rights section and submit. |
| 5 | Clerk | Check the person and allegation against the complaint. The processor also compares both answers with the filed complaint, ignoring case and extra whitespace. Accepting the filing adds a new docket entry. The case shows **Plea under review**. A judge still needs to decide whether to accept the plea. |

## What can go differently

- An alleged offense date after the court's current date prevents opening. The clerk may return the complaint for correction.
- A plea form for a Civil case, a different defendant or charge, a different count, both choices together, or a date before the alleged offense or after today fails at acceptance. The filing stays in intake. The case and docket are unchanged.
- A revised form gets a new docket entry with its own document. Both versions remain available. Only one task for review of the plea filings stays open.

## Behind the scenes

The [criminal definition](../../definitions/examples/criminal-felony.v1.yaml) supplies the roles and checks. The [scenario](../../definitions/examples/criminal-felony.v1.scenario.yaml) exercises rejection and revision. The [integration test](../../tests/integration/practice_examples_test.go) follows the API command through the queue, processor and replica. The plea choice stays on the filed form. Docket text describes the filing without announcing a finding.

## Not built yet

The example creates no formal plea, finding, conviction or sentence. The [court model](../court-domain-model.md#practice-specific-records) calls for separate charge, plea and disposition histories per defendant and count. Those records, agency verification, multi-count processing, sentencing, partner reporting and production criminal justice controls are outside this demo. The [pilot](../pilot-scope.md) remains Guardian & Conservatorship.
