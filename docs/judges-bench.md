# The judges' bench

The bench is a judge's own screen for the courtroom and chambers. It puts the court's record beside the judge's own papers: notes, marks on documents, folders, work, matters under advisement, and orders being prepared. The record comes from the court. The papers belong to the judge. [ADR 0065](adr/0065-judges-bench.md) records the decision, and the [requirements](requirements/judges.md) say what is built.

On the development site it is at [openxcms.org/workspace/bench/](https://openxcms.org/workspace/bench/). In the workspace, choose View, Judge's bench, or on a case, "Open on the bench".

## Who sees what

| | The judge | Someone the judge lets in | Everyone else |
| --- | --- | --- | --- |
| Private records | Yes | No | No |
| Shared records | Yes | Yes, until the grant ends | No |
| Watched cases, step-aside names | Yes | No | No |
| Add and change | Yes | If the judge allows it | No |
| Sign, share, copy, erase | Yes | No | No |

- Notes, folders, work, matters, phrases, and links start private. The judge chooses to share each one.
- Orders being prepared, blocks of time, and marks on the calendar are shown to everyone the judge lets in.
- To anyone else, a bench does not exist. The System Admin has no way in either.
- A record about a case disappears while its reader may not see the case. The page says how many are hidden.

The judge's database holds this rule, not only the program: PostgreSQL refuses rows the reader may not have.

## What is in it

| View | What it does |
| --- | --- |
| Day | The day's hearings with line numbers, checked in, heard, and a short note. The judge's own time. A calendar file. |
| My desk | Orders to sign, work, matters under advisement, and watched cases with something new. |
| A case | Summary, notes, up to three documents, and the docket. Prepare an order. Tell the clerk about an error. |
| Under advisement | How long each matter has waited, and the monthly report. |
| Folders | Cases and documents grouped as the judge likes. |
| My tools | Text size and other settings, phrases, links, the judge's time, and names to step aside for. |
| Sharing | Who is let in, until when, a copy of everything, and erase. |

## Orders

1. From a case, choose the form and open it. The order page fills in what the court knows.
2. Choose **Keep on the bench**. An unfinished order is kept as being prepared. A complete one is ready to sign.
3. On My desk, preview it, then sign it alone or with others.

Signing is the court's own `order.sign` command. The bench adds nothing to it, and the clerk enters the order as always. Each signature has a fixed request ID, so pressing twice signs once. A prepared order is not an order: it has no number, nobody is notified, and it is not on the docket.

## The record, and what is not

Checked in and heard are the bench's working marks. Attendance and results are recorded in the workspace. Nothing on the bench is docketed, reported, or sent to a party, and no rule reads it. Opening a sealed case or its documents from the bench is audited like anywhere else.

A judge's notes may still be asked for in a lawsuit or under a records law. The court's counsel decides that, not the software.

## Run it

The bench is part of the API (`internal/bench`). It is on when `OPENXCMS_JUDGES_URL` names the judges' annotation database. Without it, the routes are absent.

- `scripts/dev-db.sh create` or `migrate` makes the development database `openxcms_annotation_judges` and its role `openxcms_judges`.
- The role must not own the tables, be a superuser, or have `BYPASSRLS`. Any of these would switch the protection off.
- Give it its own credentials, encryption key, and backups. Backups hold private notes: limit who can restore them.
- `go run ./cmd/benchgen -out <directory>` writes the page. `scripts/deploy-dev.sh` puts it beside the workspace.
- When a judge leaves, the judge takes a copy and erases the bench. A judge who has lost the judge role can no longer open it, so do this first. Erased rows remain in backups until the backups expire.

The contract is [`schemas/bench.openapi.yaml`](../schemas/bench.openapi.yaml).
