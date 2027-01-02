# Attorney offices

The attorney office service gives prosecutors, public defenders, and law firms a place to run their own work beside the court: matters, people, conflicts, deadlines, documents, evidence, discovery, time, and reports. It is separate from the court's record. The court cannot read it. [ADR 0059](adr/0059-attorney-offices.md) records the decision, and the [requirements](requirements/attorney-offices.md) say what is built.

On the development site it is at [openxcms.org/counsel/](https://openxcms.org/counsel/), with two sample offices and fictional people. Choose a person at the top of the page. The demonstration takes no files.

## Shared, or an office's own

| | Shared (the default) | The office's own |
| --- | --- | --- |
| Service | One, for all offices that share | One for the office |
| Annotation database | One. Each row belongs to one office, and the database enforces it | One for the office |
| Files | One directory for each office | The office's own store |
| Backups and keys | Shared | The office's own |
| What the office's people see | Only their office | The same |

Nobody in a shared service can tell that it is shared. If a person belongs to two offices, a menu lets them change between the two, and each shows only itself.

## What is in it

| View | What it does |
| --- | --- |
| My day | The next seven days, overdue deadlines, tasks, flags, requests to approve, conflicts to decide, and new assignments. |
| Matters | The office's files. Filter, bookmark, and select several to change, transfer, add a task to, or draft documents for. |
| Calendar | The court's hearings and the office's events, deadlines, and tasks. It points out when someone is due in two places. |
| People | Each person or organization once, with every matter they are in. |
| Conflict check | Searches names and other names, with near spellings. An attorney decides, and the search is kept. |
| Reports | 12 reports, each also a spreadsheet. |
| Office setup | Members, templates, offenses and their wording, automatic steps, and the questions to count. |

A matter has tabs for its team, people, charges, dates and tasks, motions, documents, evidence, discovery, victims, conditions, time and expenses, and activity.

## Workflows

**Take a new matter.** Run a conflict check on the names. Add the matter. Whoever adds it joins the team, as lead if they are an attorney. The steps the office set up for the first stage make their tasks and deadlines. Adding each person searches for conflicts again.

**Decide charges.** Add each charge as it was referred. If the office has wording for the offense, the charge starts with it. Accept, change, add, hold, divert, or decline it. Declining or diverting needs a reason.

**Move to the next stage.** Change the matter's stage. The office's steps for that stage, practice, and side run. Deadlines are computed on the court's calendar.

**Produce discovery.**

1. Mark each document and evidence item as to be disclosed, or not, with the reason.
2. Add a production, and add items to it. The service refuses work product and anything marked not to be disclosed.
3. An attorney marks it as sent. Each item gets a control number, such as `2027-00001-000003`, and the version sent is fixed.
4. Download the package, a ZIP file with an index, and give it to the other side.

**Subpoena every witness.** Choose Draft documents in the matter, or select several matters. Choose the template, the role, and how to track service. Each witness gets a Word document and a paper to serve.

**Screen a member.** An administrator adds the screen in the Team tab. The member leaves the team that day and can no longer find the matter anywhere.

**Link the court's case.** Change the matter and choose a case you appear in. Read the court's record from the Summary tab. If you withdraw, or the court seals the case, access ends at once. The office's own matter stays.

## Who may do what

| Role | May |
| --- | --- |
| Administrator | Everything, including members, screens, automatic steps, and questions to count. |
| Attorney | Matters and all their records. Approves requests, decides conflicts, and sends productions. |
| Paralegal | Matters and their records, without approving or sending. |
| Investigator, staff | Read matters, and add people, events, tasks, documents, evidence, conditions, papers, time, and expenses. |
| Advocate | The same, and victims' services and restitution. |

Investigators and staff see a protected person only by pseudonym. A restricted matter is seen only by its team and administrators. When someone outside the team opens a matter, the activity log says so.

## Templates

A template is text with fields in double braces. Office setup lists them all.

- `{{matter.title}}`, `{{contact.name}}`, `{{people.defendant}}`, `{{charges}}`, `{{court.number}}`, `{{today}}` and others are filled in.
- `{{ask.Appear on}}` asks for "Appear on" while drafting.
- A line that begins with `#` is a heading.

A field with no value leaves a blank line to fill in. A field that does not exist is an error, so a misspelled name never reaches a letter.

## Run it

```sh
OPENXCMS_ENV=DEV scripts/dev-db.sh migrate         # makes the shared database and its role
source <(scripts/dev-db.sh env)
OPENXCMS_ENV=DEV go run ./cmd/counsel -dev -clock-shift 2472h   # http://127.0.0.1:8098/
```

`-dev` lets a visitor choose a fictional person and makes the two sample offices once. It runs only when `OPENXCMS_ENV` is `DEV`. Otherwise the service needs an OIDC client of its own, with MFA, like the [external reader service](authentication.md).

| Variable | Holds |
| --- | --- |
| `OPENXCMS_OFFICES_URL` | The annotation database, as the role `openxcms_office` |
| `OPENXCMS_OFFICE_FILES` | The directory of the offices' files |
| `OPENXCMS_EXTERNAL_URL` | The court's replica, `external_*` functions only |
| `OPENXCMS_QUEUE_READER_URL` | Sessions, and audits of restricted reads |
| `OPENXCMS_OBJECTS` | The court's documents, read only |
| `OPENXCMS_COUNSEL_OIDC_CLIENT_SECRET` | The OIDC client's secret |

### Add an office

The person must have an external account with the court ([enrollment](authentication.md)). Then:

```sh
counsel -create-office "Example Law Office" -admin <account ID>
```

It prints the office's ID. The administrator signs in and adds the other members by account ID, which each person sees on the page before they belong to an office.

### Give an office its own service

1. Make a database, and run `cmd/migrate -set annotation` on it.
2. Give the service's role the same rights as `grants_offices` in `scripts/dev-db.sh`.
3. Move the office. Use the owner of each database, because the service's role may not set sequences or close an office:

   ```sh
   OPENXCMS_OFFICES_URL=<shared, as owner> OPENXCMS_OFFICES_TO_URL=<own, as owner> \
   OPENXCMS_OFFICE_FILES_TO=<directory> counsel -move-office <office ID>
   ```

4. Start `counsel` with the new database and directory, its own address, and its own OIDC client.
5. After the new service has a tested backup, delete the closed copy and its files, as the shared database's owner: `counsel -delete-moved-office <office ID>`. The command refuses an office that has not moved.

An office that leaves is moved the same way, to a database it takes with it.

If the move fails, nothing is closed and the office stays where it was. Files already copied are harmless, because they are stored by their content.

## How it is built

- `internal/office` holds the service. `kinds.go` lists every kind of record, its fields, and who may read and write it. The checks, the SQL, and the page's forms come from that list.
- `migrations/annotation/0007_attorney_offices.sql` holds the tables. `internal/office/web` holds the page, in English and Spanish.
- [office.openapi.yaml](../schemas/office.openapi.yaml) is the contract. The court's record comes from the reader's own endpoints ([reader.openapi.yaml](../schemas/reader.openapi.yaml)), which the same service answers.
- Every change carries a request ID, so sending it twice does it once. It also carries the revision it was based on, so one person cannot overwrite another's change unseen.

To add a field, add a column in a new migration, the field in `kinds.go`, and its words in `web/messages.json`. Tests fail if one is missing.

## Limits

- Files are at most 50 MiB.
- Search covers titles, names, numbers, folders, file names, and notes, not the text inside files.
- The list of matters shows 500 at a time.
- It sends no email or text messages, and files nothing with the court.
