# UC-05. Start a civil lawsuit, serve it, and ask for a default

This fictional example follows one plaintiff, Avery Lark, and one defendant, Northwind Cartworks. It demonstrates summons issuance, a response deadline and the first checks on a request for default ([CV-02 through CV-04](../requirements/civil.md)). The example stops at review. Only a separate decision could enter default or award a judgment.

## Try it

In a development build with the [example definitions](../forms.md#civil-and-criminal-examples) published, open **Forms** in the demo. Use only fictional information. Kenji Nakamura is the demo's Civil clerk. The dates below match the [runnable scenario](../../definitions/examples/civil-general.v1.scenario.yaml). For a live demo, use dates within the court's calendar and check the due date shown on the case.

| Step | Who | Action and result |
| --- | --- | --- |
| 1 | Plaintiff | Under **Civil**, choose **Start a civil lawsuit** (`CV-COMPLAINT-PACKET`) or **Sue for personal injury or property damage** (`CA-CV-PI-PACKET`). Fill in the cover sheet, complaint and summons. The parties' names carry across the packet. Submit it and keep the filing receipt. |
| 2 | Clerk | Check the filing in Intake. **Issue documents** reserves a number in the `CV-GENERAL` series and fills in the summons. **Accept** reuses that number, opens the case with both parties and links the documents to the first docket entry. Accepting directly issues the documents in the same transaction. |
| 3 | Process server | Personally deliver the summons and complaint on June 4, 2027. This step takes place outside the system. |
| 4 | Plaintiff | Choose **Prove the summons was served**. Supply the case number and complete the proof. Check both **Summons** and **Complaint**, and select **Personal service**. |
| 5 | Clerk | Match the case, recipient, documents and date against the issuance. Accept the proof on June 8. The example counts 30 calendar days from June 4. July 4 is a Sunday and the example court is closed July 5, so the response is due July 6. |
| 6 | Plaintiff and clerk | If no answer arrives, submit **Ask for a default** with **Entry of default** selected. The clerk can accept it starting July 7, if the response deadline remains open and has passed. The case shows **Default requested** and the processor creates a review task. |

## What can go differently

- **The defendant answers.** Use **Answer a civil complaint** (`CV-ANSWER-PACKET`) or, for a contract, **Answer a contract lawsuit**. The clerk can accept an answer before the proof, during the response period or while a default request awaits review. Acceptance adds an entry, closes any open default review task and blocks a new request. If a response deadline is open, the clerk separately chooses **Mark deadline met** after checking the answer.
- **An answer arrives before proof.** The clerk can docket one later proof without starting a response clock. The case stays answered and a default request remains unavailable. See the [scenario](../../definitions/examples/civil-answer-before-proof.scenario.yaml).
- **The proof is incomplete.** The example requires personal service of both documents. It rejects a date before summons issuance, a future date, another service method or a second proof that would restart the clock. The clerk checks who was served and can return an incorrect proof with a reason.
- **The deadline changes.** The clerk can extend the deadline with a reason. The default check uses the current open deadline on the day of acceptance. A request made on the due date cannot be accepted that day.
- **The plaintiff requests dismissal.** **Dismiss a case** records the request and creates a review task. The clerk checks the scope and affected claims. The case stays in its current state.
- **The plaintiff asks for a fee waiver.** Include the optional request when filing. The court generates the corresponding draft order only if the request was included.

## After review

In the longer [civil workflow](../requirements/civil.md), the court decides whether to enter a default and separately considers judgment. The demo library includes **Sign a civil judgment** (`CA-JUD-100`), **Give notice of a judgment or order** (`CA-CIV-130`) and **Get a writ to collect a judgment** (`CA-EJ-130`). These forms illustrate later steps. The example definition stops before those decisions.

## Behind the scenes

The [civil definition](../../definitions/examples/civil-general.v1.yaml) runs on acceptance under the case's pinned version. It uses the [court calendar](../calendars-and-deadlines.md) for the deadline and keeps the calculation trace. The [integration test](../../tests/integration/practice_examples_test.go) checks the issued number, docket links, response clock and guard against premature default requests.

## Not built yet

Multiple defendants with separate service clocks, independently decidable claims, a service registry for this proof, affidavit checks, entry of default, judgment and enforcement remain outside this example. The research forms are [demo renditions](../adr/0034-demo-renditions-of-official-court-forms.md). These dates and rules describe only the fictional court.
