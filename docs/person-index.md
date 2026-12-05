# Person index

The same person appears in many cases: a defendant in several criminal cases, a respondent in protective orders, a protected person with several appointments over time. Courts need to see those links for criminal history, conflicting orders, and guardianship oversight. A wrong link can be worse than a missing one, because it attaches one person's record to someone else.

## Model

- A `Party` is the person or organization as it appears in one source: a filing, an intake record, a converted case.
- A `Person` is the court's conclusion that several parties are the same individual. Each link between a party and a person records who or what made it, the method, the evidence, and the time.
- Cases always reference parties through `CaseParticipant`. Linking or unlinking parties to a person never rewrites a case.

## Matching

- Automatic matching proposes links using names, date of birth, and identifiers such as a state ID or bar number. Only exact matches on a strong identifier are linked without review.
- All other candidates go to a review queue with the evidence for and against. A clerk confirms or rejects each one.
- Thresholds and identifiers used are versioned configuration.

## Merging and unmerging

- Merging links parties to one person. It never deletes or combines party records.
- Unmerging removes a link, records the reason, and lists every place the incorrect link was used, such as a conflict check, so staff can review the consequences.
- Both operations are audited commands.

## Access

Seeing that two cases share a person can itself disclose restricted information, such as the existence of a sealed case. Person-level views apply the same disclosure rules as case views. A link to a restricted case shows only to users who may see that case.
