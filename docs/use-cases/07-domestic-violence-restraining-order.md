# UC-07. Get a domestic violence restraining order

- **Complexity:** Complex: a same-day temporary order, service on the restrained person, a hearing within weeks, an order after hearing, and strict limits on what anyone outside the case may learn.
- **Practice area:** Family.
- **Actors:** Protected person (Hollis Lake, the filer), restrained person (Cameron Pine), clerk, judge, a process server, the public.
- **Goal:** Get immediate protection, then a longer order after a hearing, without revealing where the protected person lives.
- **Requirements:** protective orders and their public status ([family requirements](../requirements/family.md), [sealing and public access](../sealing-and-public-access.md#the-public-portal)).

## Before you start

- The most recent abuse happened on October 2.
- The protected person may file without a lawyer and without paying a fee.

## Steps

| # | Who | Does | What the system does |
| --- | --- | --- | --- |
| 1 | Protected person | On the court forms page, chooses **Ask for a domestic violence restraining order** (`CA-DV-PACKET`). | Opens the request (`CA-DV-100`). The help on each field says what belongs there, in English or Spanish. |
| 2 | Protected person | Enters both names, the date and description of the most recent abuse, and the orders asked for: no contact and stay away. Submits. | `filing.submit`. The filing joins intake with the caption "Hollis Lake v. Cameron Pine". |
| 3 | Clerk | Assigns the filing and chooses **Issue documents** the same day. | `filing.issue`: assigns a case number with prefix `DV`, and generates the temporary restraining order (`CA-DV-110`) for the judge. The two names come from the request, and the hearing date from the court's setting. |
| 4 | Judge | Reviews the request and the draft TRO the same day, and grants it with a stay-away distance of 100 yards. | The TRO is the court's issued document on the filing. Once granted, it takes effect until the hearing. |
| 5 | Clerk | Chooses **Accept**. | `filing.accept`: opens a case of type "Domestic violence restraining order", with the protected and restrained parties. The request and the TRO are docketed. The case is family, so it is not on the public portal. |
| 6 | Process server | Serves the request and the TRO on the restrained person. | — |
| 7 | Clerk | Records service: personal service on Cameron Pine, the date, and who served. | `service.record`: links the proof to the party. Without proof of service, the hearing cannot go ahead on the merits. |
| 8 | Hearing coordinator | Confirms the hearing on October 20 in the department named on the TRO, with an interpreter if one was requested. | `hearing.set`. The hearing is on the judge's calendar. |
| 9 | Judge | At the hearing, opens the order page and chooses **Sign a restraining order after hearing** (`CA-DV-130-ORDER-PACKET`). Grants no contact and stay away at 100 yards for two years, and signs. | `order.sign`, after a fresh sign-in. The processor stamps the signature and date, and stores the `.form` and its PDF/A copy. |
| 10 | Clerk | Chooses **Enter order**. | `order.enter` dockets the order after hearing. The order's status becomes visible on the public portal as a protective order: number, kind, status, issue and expiry dates, and county. |
| 11 | A landlord or employer | Searches the public portal by **PO #**. | Sees that the order is active, and when it expires. Never sees the parties, the case, the case number, or any address. Federal law (18 U.S.C. § 2265(d)(3)) bars publishing anything likely to reveal the protected person's identity or location. |

## What can go differently

- **The judge denies the temporary order.** The request still goes to a hearing. The clerk issues the notice of the hearing without a TRO.
- **The restrained person cannot be served before the hearing.** The judge continues the hearing and reissues the TRO to the new date.
- **The order is ended early.** In a criminal case the court ends a criminal protective order with **End a criminal protective order** (`CA-CR-165`). Its status changes on the portal the same way.
- **A civil harassment case.** The same flow with **Sign a civil harassment restraining order** (`CA-CH-130`), between people who are not family.

## Result

A family case with two parties, the request, the TRO, the proof of service, the hearing, and the order after hearing on the docket. The order has a PDF/A archival copy. The public sees only the order's status.

## Behind the scenes

[Forms](../forms.md#signing-and-entering-orders), [ADR 0032](../adr/0032-notices-service-archival-documents-and-signed-orders.md) (service, signed orders), [ADR 0028](../adr/0028-sealing-audited-reads-and-the-public-projection.md) (public projection), and [ADR 0034](../adr/0034-demo-renditions-of-official-court-forms.md) (demo renditions of the California forms).

## Try it

At https://openxcms.org/try/forms/, under **Family**, file **Ask for a domestic violence restraining order**. Issue and accept it as **Clerk**. In the public portal, Advanced Search by **PO #** shows how protective orders appear.

## Not built yet

- The judge cannot sign an issued TRO electronically. Only order packets, such as the order after hearing, are signed on the order page, and only once the case is open.
- Protective orders are not sent to the state's registry (CLETS in California). Firearm relinquishment is not tracked.
- The development portal's protective orders are generated fixtures. Entering an order does not yet add it to the public projection.
- Address confidentiality for the protected person is not modeled beyond hiding addresses from the judge's role and the public.
