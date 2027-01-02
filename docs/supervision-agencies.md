# Supervision agencies

The supervision agency service gives probation, parole, pretrial services, diversion, and specialty court agencies a place to run their own work: people, terms, assessments, contacts, tests, treatment, and violations. It is the same program and database as the [attorney offices](attorney-offices.md), with its own records and rules ([ADR 0060](adr/0060-supervision-offices.md)). [Requirements](requirements/supervision.md) lists what is built and what is missing.

On the development site, choose one of the people of the sample agency at the top of [openxcms.org/counsel/](https://openxcms.org/counsel/). All the people are fictional. The demonstration takes no files.

## Shared, or an agency's own

Agencies share one service and one annotation database by default. The database keeps each to itself, so an agency works as if it had its own. An agency may ask for its own service and database, for example because of its CJIS or health privacy rules. The program is the same, and an operator can move an agency from one to the other. See [shared, or an office's own](attorney-offices.md#shared-or-an-offices-own).

## Who may do what

| Role | May |
| --- | --- |
| Administrator | Everything, including members, instruments, contact standards, and program phases. |
| Supervisor | The same cases as an officer. Approves overrides that someone else asked for, and sets the agency's standards. |
| Officer, case manager | Every case that is not restricted, and all its records. They may add and close cases. They cannot approve an override. |
| Support staff | People, dates, and documents. Not assessments, tests, treatment, or violations. |
| The supervised person | Only their own page: conditions, shared appointments, hours, what they owe, and the check-in. |

Restricted cases are open only to their own team and an administrator. A member who is screened from a case cannot find it.

## Workflows

**Take a new case.** Add the person, then the case with its program. Add the term with its start and length. The service computes when it ends. Choose Assign to give the case to the officer with the lightest load.

**Assess.** Choose an instrument and answer its questions. The score sets the level, and the level sets how often the person must be seen. To use another level, give a reason. It takes effect when a supervisor approves it.

**Work a day.** My day lists contacts due, tests to collect, missed contacts, terms that end, assessments to repeat, open alerts, and violations with no answer.

**Test at random.** Choose Draw, the group, and how many. The service picks by chance and records how many people were in the group.

**Record treatment.** Add the person's written consent, then the referral. The service refuses attendance or results of a substance use program when no consent is in force.

**Answer a violation.** Record it, then what was found. The case shows what the agency's guide suggests. An officer decides. Only a court or a board can order jail.

**Advance a phase.** The case shows the days and sobriety still needed. An earlier advance needs a reason, which is kept.

**Pause a term.** Add an adjustment, such as time the person absconded. The end date moves. It is empty while the clock is stopped.

**Close.** Choose the outcome. An active warrant stops it. A successful ending also needs every condition settled, nothing owed, and no violation pending.

## The supervised person's page

An officer gives the person's account access to one case. The person signs in and sees that case only, in English or Spanish. A check-in is recorded as a contact. If they moved, changed work, met the police, or asked for help, the officer gets a task the same day.

## What it is not

- **It is not the court's record.** A revocation, a warrant, or a new condition is the court's or the board's. The agency's note of it proves nothing.
- **It is not the official account of money.** The [court's ledger](financial.md) is.
- **It is not connected to devices, laboratories, jails, or treatment providers.** Officers type what those tell them.
- **It has not had a CJIS or health privacy review.** Use only fictional data until it has.
