# Workspace roles

What a user sees and may do in a workspace depends on their **roles**, such as clerk, examiner, or judge. A clerk processes the work queues. A judge works from the hearing calendar and has no queue. A role decides:
- which views, commands, and dashboard tiles a user gets;
- which **fields** of each kind of record they can view and edit;
- which **records** they can create or delete.

A user holds a role of their own and may hold more through their **groups**. The roles are configured in one JSON file per workspace, and the UI and the API both enforce that file ([ADR 0014](adr/0014-workspace-roles-in-configuration.md), [ADR 0015](adr/0015-field-and-record-rights-in-roles.md)).

| Part | Where |
| --- | --- |
| Role file for the clerk workspace | [`ui/roles/clerk.roles.json`](../ui/roles/clerk.roles.json) |
| Schema | [`schemas/ui-roles.v2.schema.json`](../schemas/ui-roles.v2.schema.json) |
| Loading, validation, combining roles, and derived limits (Go) | `internal/uigen/roles.go` |
| Runtime (hiding, field filtering, and layout) | `internal/uigen/runtime/natui.js`, section "roles" |
| Joining the file with the court's own roles, and enforcement at commit | `internal/access`, `cmd/processor` |
| The court's own roles | `workspace_role` table ([migration 0027](../migrations/primary/0027_user_admin.sql)) |
| API enforcement (development server) | `internal/devserver/roles.go` |
| A user's own role | `user_role` table ([migration 0008](../migrations/primary/0008_user_role.sql)); the preview data's `role` field |
| Roles held through groups | `group_role` table ([migration 0009](../migrations/primary/0009_group_role.sql)); the development server's group seed; the preview data's `roles` field |

A role gives what a user may do in the workspace. It does not give case-level authority. That still comes from `CaseParticipant`, `Appearance`, `JudicialAssignment`, staff assignment, and sealing ([domain model](court-domain-model.md), rule 3). A judge who may open Cases still sees only the cases they are allowed to see.

## User Admin

The **User Admin** menu opens three views, for roles that have them. Now only `system_admin` does ([ADR 0057](adr/0057-user-admin.md)).

| View | What it does |
| --- | --- |
| Users | Add an account, edit its details, set its role, groups, and extra permissions, link another sign-in, and disable or enable it. Accounts are never deleted. |
| User groups | Add, edit, and delete groups, their members, and the roles they give. A group with messages cannot be deleted. |
| Roles | See what every role may do. Copy a role to make one of the court's own, then choose its views, start view, tiles, commands, permissions, and record rights. Built-in roles (the role file's) cannot be changed here. A role in use cannot be deleted. |

Each record lists its changes: who, when, and what. Changes are queued commands, stored on the primary in `app_user`, `app_group`, `user_group`, `user_role`, `group_role`, `user_permission`, and `workspace_role`. They apply to the user's next request; an open page shows its new menus after a reload.

To let another role use part of it, add the views (`users`, `userGroups`, `userRoles`) and commands (`user.*`, `group.*`, `role.*`) to that role in the role file, or to a custom role on the Roles view. Only a System Admin may give, change, or take away a role that administers the system. One active System Admin always remains.

A few case actions ask for a built-in role by name, such as `clerk` for assigning a judge. A copied role does not pass those checks.

## The roles

| Role | Start view | Views | What they do |
| --- | --- | --- | --- |
| `clerk` | Dashboard | All: Dashboard, Work queues, Cases, Parties, Hearings, Payments, Reports, Messages, Deadlines | Process the work queues. They accept and return filings, issue the court's documents, and start new filings. They send reminders of overdue deadlines, set and vacate hearings, add docket entries, record payments, flag, note, annotate, and message. They view and edit every field, and may find a party by address. |
| `examiner` | Dashboard | All but Payments | Review filings in the queues: recommend approval of an account or ask its filer questions (`review.*`). They assign tasks to themselves, flag, note, and message. They do not accept, return, or issue, and do not take payments. They may correct a case's judge and state, and a party's address and phone. |
| `judge` | Hearings | Dashboard, Hearings, Cases, Parties, Reports, Messages, Deadlines | Work from the calendar and the case record. They continue one hearing or a whole calendar (editing their start and status), view history, flag, note, and message. They have no work queues and do not annotate. Their own notes, work, and orders to sign are on the [judges' bench](judges-bench.md), where the judge, not a role, decides who else may look. They do not see a party's address or phone. Their dashboard shows messages, flags, and changes. |
| `court_investigator` | Cases | Dashboard, Cases, Parties, Hearings, Reports, Messages, Deadlines | Visit proposed conservatees and wards for guardianship and conservatorship petitions and report to the court. They read the case record and the calendar, may correct a party's address and phone, flag, note, annotate, and message. They have no work queues, do not docket, and take no payments. |
| `courtroom_clerk` | Hearings | Dashboard, Hearings, Cases, Parties, Reports, Messages, Deadlines | Work in the courtroom: record hearing outcomes, continue one hearing or a whole calendar, and edit a hearing's courtroom, officer, interpreter, and remote link. They add minutes as docket entries, record service, and enter signed orders. They do not set or vacate hearings, have no work queues, and take no payments. |
| `fiscal_clerk` | Payments | Dashboard, Payments, Cases, Parties, Messages | Keep the court's money for every case type: take payments, record fee waivers, and reverse payments in the ledger. They read cases and parties, flag, note, and message. They have no work queues and do not docket or set hearings. |
| `hearing_coordinator` | Hearings | Hearings | Usually **held through a group**. Set, continue, and vacate hearings, and edit their courtroom, officer, interpreter, and remote link. |
| `system_admin` | Dashboard | Dashboard, Hearings, Cases, Parties, Payments, Reports, Messages, Users, User groups, Roles | Manages accounts in [User Admin](#user-admin). The only role that opens the [configuration area](configuration-area.md) and the [data binder](data-area.md). They read the record and messages, and change no court record. |
| `observer` | Dashboard | Dashboard, Messages | The **default role**, for a user with no known role. They see messages only, and no records. |

### Development users

The development users are all fictional. Each has a tile on the demo start page (`/try/`), and a development build switches between them with the avatar menu. They cover each role and, through their job titles, each practice area. A job title such as Civil clerk does not limit the cases a user sees: case-level authority does that (see above).

| User | Job title | Own role | Groups | Roles held |
| --- | --- | --- | --- | --- |
| Rosa Okafor | Probate clerk | clerk | Probate team, Intake desk (`clerk`) | clerk |
| Daniel Whitfield | Probate examiner | examiner | Probate team, Hearing coordinators (`hearing_coordinator`) | examiner + hearing coordinator |
| Celia Moreno | Probate judge | judge | — | judge |
| Grace Mwangi | Court investigator | court_investigator | — | court investigator |
| Amir Haddad | Family courtroom clerk | courtroom_clerk | — | courtroom clerk |
| Lucia Fernandes | Fiscal clerk | fiscal_clerk | — | fiscal clerk |
| Kenji Nakamura | Civil clerk | clerk | — | clerk |
| Valentina Cruz | Criminal clerk | clerk | — | clerk |
| Samuel Osei | Family law judge | judge | — | judge |
| Naomi Turner | Criminal judge | judge | — | judge |
| Maren Solvik | System Admin | system_admin | — | system admin |

The first three come from the dev-seed migrations `0001_users.sql` and `0004_roles.sql`, Maren Solvik from `0010_system_admin.sql` and `0011_rename_system_admin.sql`, and the others from `0008_more_users.sql`. The preview data (`ui/preview/clerk.preview.json`) lists the same users in the same order.

## The file

```json
{
  "$schema": "../../schemas/ui-roles.v2.schema.json",
  "rolesSpec": 2,
  "app": "clerk",
  "defaultRole": "observer",
  "objects": {
    "party": {
      "label": "Party",
      "fields": ["name", "birthYear", "caseCount", "latestCase", "address", "phone", "cases", "notes"],
      "editable": ["name", "birthYear", "address", "phone"]
    },
    "hearing": {
      "label": "Hearing",
      "fields": ["caseCaption", "hearingType", "start", "statusLabel", "interpreterNeeded", "courtroom", "officer", "interpreter", "remote", "matters"],
      "editable": ["start", "statusLabel", "courtroom", "officer", "interpreter", "remote"],
      "deletable": true
    }
  },
  "roles": {
    "judge": {
      "label": "Judge",
      "description": "Works from the hearing calendar and the case record; has no work queues.",
      "startView": "hearings",
      "views": ["dashboard", "hearings", "cases", "parties", "messages"],
      "commands": ["go.*", "app.*", "case.open", "record.history", "flag.*", "note.*", "message.*", "hearing.continue"],
      "tiles": ["messages", "flags", "changes"],
      "objects": {
        "party": { "view": ["name", "birthYear", "caseCount", "latestCase", "cases", "notes"] },
        "hearing": { "view": ["*"], "edit": ["start", "statusLabel"] }
      }
    }
  }
}
```

| Key | Meaning |
| --- | --- |
| `app` | The UI spec's `app.id`. |
| `defaultRole` | The role of a user with no known role. Make it the least privileged role. |
| `objects.<type>` | The **object catalog**: one entry per record type, in snake_case, such as `court_case`. |
| `objects.<type>.fields` | The record's fields, named as the API returns them. |
| `objects.<type>.editable` | The fields that can be changed at all. A role can edit only these. |
| `objects.<type>.deletable` | Whether a record of this type can ever be deleted. Cases and parties cannot: a case is closed, and parties are linked through the person index. |
| `roles.<id>` | A role id in snake_case, matching `user_role` and `group_role`. |
| `label`, `description` | Shown in messages, such as "The Judge role cannot do this". |
| `startView` | The view that opens on sign-in. It must be one of `views`. |
| `views` | The views the role can open. Their order on screen follows the spec's rail. |
| `commands` | Command ids from the spec. `prefix.*` matches every command whose id starts with `prefix.`, and `*` matches all. A command that opens a view (such as `go.queues`) also needs that view. A command with an `effect` also needs the record rights for it. |
| `tiles` | Optional. The dashboard tiles shown, by id. If omitted, the role sees every tile whose `view` it can open, plus tiles that have no view. |
| `permissions` | Optional. Rights the role grants: `annotate`, and `search_addresses` to find a party by address. A user has these in addition to their own grants (`user_permission`). `enabledWhen.permission` in the spec checks them. |
| `objects.<type>.view` | The fields the role sees, or `["*"]` for all. Fields not listed are left out of every API response. |
| `objects.<type>.edit` | The fields the role may change, or `["*"]` for every editable field. Each must also be viewed. |
| `objects.<type>.create`, `.delete` | Whether the role may create, or delete, records of the type. |

A record type a role does not list under `objects` shows no fields and cannot be created, edited, or deleted.

### How the spec connects to record rights

Two keys in the UI spec tie its commands and panes to the object catalog:

```yaml
commands:
  hearing.vacate:
    label: Vacate
    api: hearing.vacate
    confirm: Vacate this hearing and remove it from the calendar?
    effect: { object: hearing, action: delete }
  hearing.continue:
    api: hearing.continue
    effect: { object: hearing, action: edit, fields: [start, statusLabel] }

views:
  hearings:
    panes:
      - id: reading
        type: detail
        source: "/api/v1/hearings/{list.selected.id}"
        object: hearing
```

- **`effect`** says what an `api` command does to records. A role may use the command only if its rights allow that effect: `create`, `delete`, or `edit` of every listed field. The clerk workspace's effects are:
  - `filing.accept` creates a `court_case`;
  - `hearing.set` creates a `hearing`;
  - `hearing.vacate` deletes a `hearing`;
  - `hearing.continue` edits a hearing's `start` and `statusLabel`;
  - `docket.addEntry` creates a `docket_entry`;
  - `payment.record` creates a `payment`.
- **`object`** names the record type a list or detail pane shows. The pane's fields are filtered by it.

## Roles held through groups

A user holds their own role (`user_role`) and every role of every group they belong to (`group_role`). Their rights are the **union** of those roles:
- views, commands, tiles, and permissions are combined;
- for each record type, viewed and edited fields are combined, and so are create and delete.

Their own role decides the start view. Rights only add up: one role cannot take away what another grants.

Daniel is an examiner. Through the Hearing coordinators group, he also holds `hearing_coordinator`, so he can set and vacate hearings. He still cannot accept filings or take payments. His `<html data-role>` is `examiner+hearing_coordinator`, and his role label reads "Probate examiner + Hearing coordinator".

## What the user sees

The runtime applies the signed-in user's combined roles when the page loads, and again after a user switch in a development build.

- **Rail:** views the roles cannot open are removed, and the remaining icons close up. The view shortcuts follow the visible order: for the judge, Ctrl+Shift+2 opens Cases.
- **Menus:** commands the roles cannot use are removed. A menu left empty disappears, such as Case for the judge. Separators appear only between visible items.
- **Command bars, detail actions, compose boxes:** only allowed commands appear, and buttons close up. A command whose `effect` the roles do not allow is not shown, such as Vacate for the judge.
- **Fields:** a list or detail pane with an `object` shows only the fields the roles can view. Field rows, table and thread sections, header chips, row flags, and ` · ` parts of titles, subtitles, and rows that refer to a hidden field are dropped. The judge's party detail shows Name and Born, but not Address or Phone.
- **Annotate:** the dialog offers only fields the roles can edit. The examiner sees Judge and State for a case. With no editable field, Annotate is disabled.
- **Dashboard:** only the roles' tiles are loaded and shown. A tile title links to its view only when the roles can open that view.
- **Navigation:** a link, a search result, or an address such as `#view=queues` that leads to a hidden view does nothing. On load, the start view opens instead.
- **Keyboard shortcuts:** the shortcut list shows only what the roles can use, and hidden commands do not run from the keyboard.

`<html data-role="…">` carries the active role names, joined with `+`, for tests and styling.

## What the API enforces

The API derives its limits from the same role file and UI spec, so hiding is never the only control.

- **Commands:** a command type is allowed when at least one command the roles may use sends it. Flag on tasks and Flag on cases both send `note.flag`, for example. Any other type that the spec sends is **rejected at commit time**, with the reason "The <role> role cannot do this (<type>)". That includes a type whose effect the roles' record rights do not allow, such as `hearing.vacate` for the judge. The rejection arrives as a normal command outcome. Types the workspace spec does not send, such as `filing.submit` from the public forms page, are governed by their own checks.
- **Field edits:** `annotation.set` is rejected for any field the roles cannot edit, with "Your role cannot edit "<field>"".
- **Field reads:** case, party, and hearing reads leave out the fields the roles cannot view. That covers both the lists and the detail. An `annotations` map keeps only viewable fields. Record history and the dashboard's change feeds leave out changes to those fields, because a change shows the old and new values.
- **Reads of hidden views:** a GET for an API path that only hidden views and hidden tiles read returns **HTTP 403**. Those are the views' pane, history, and tile sources, and their rail badges. A path also read by a visible view, or by the shell (search, the user, the status bar, the user's own bookmarks), stays readable. Placeholders such as `{list.selected.id}` match one path segment, so the judge cannot read `/api/v1/tasks/t-101` either.
- **`GET /api/v1/me`** returns the user's own `role`, all the `roles` they hold, a `roleLabel` that names them, and their `permissions`, including those the roles grant.
- **No session:** a request without a session has the default role.

## Common changes

**Hide a field from a role.** Remove it from that role's `objects.<type>.view`, or replace `"*"` with the fields to keep. For example, to stop examiners seeing a party's phone, list the party fields without `phone`, and drop `phone` from `edit` as well.

**Let a role correct a field.** Add the field to `objects.<type>.edit`. It must be in the catalog's `editable` list and in the role's `view`.

**Let a role create or delete records.** Set `create` or `delete` under the type. Delete is allowed only on types the catalog marks `deletable`.

**Give a group a role.** Add a `group_role` row. In development, add the role to the group in `internal/devserver/seed.go` and to `migrations/dev-seed/0005_group_roles.sql`.

**Give a role another command.** Add its id, or a pattern, to the role's `commands`. For example, add `"filing.accept"` to let examiners accept filings. The examiners also need `create` on `court_case`, because accepting a filing opens a case.

**Give a role another view.** Add the view to `views`. Also add the view's `go.*` command, or keep a `go.*` pattern, so that it appears in the View menu. If the view shows records, give the role `view` fields for that type.

**Start a clerk on the queue.** Set `"startView": "queues"`.

**Add a role.** Add an entry under `roles`. Give users or groups that role (`user_role`, `group_role`, and the preview data for development), then run the checks below.

**Add a command, view, or field to the spec.**
- Give a command that creates, deletes, or edits records an `effect`.
- Give a pane of records an `object`.
- Add new fields to the object catalog.
- Decide which roles need them. A role gets only what it lists or matches by pattern. `"*"` (the clerk) picks up new commands and fields automatically.

## Checking and generating

```sh
# Validate the spec and its roles (CI runs this too)
go run ./cmd/uigen -spec ui/specs/clerk.ui.yaml -roles ui/roles/clerk.roles.json -check

# Generate the workspace with roles
go run ./cmd/uigen -spec ui/specs/clerk.ui.yaml -roles ui/roles/clerk.roles.json -api-base /workspace -assets ui/assets -out web/dist/clerk

# The development server enforces them (these are the defaults; -roles "" turns roles off)
OPENXCMS_ENV=DEV go run ./cmd/devserver -base /workspace -web web/dist/clerk -spec ui/specs/clerk.ui.yaml -roles ui/roles/clerk.roles.json
```

Validation reports every problem at once. It rejects:
- a wrong `app`, or an unknown `defaultRole`;
- unknown views or tiles;
- a start view that is not one of the role's views;
- a role with no views;
- command patterns that are malformed or match no command;
- ids and permissions that are not snake_case;
- in the object catalog: duplicate fields, and editable fields that are not fields;
- in a role's record rights:
  - an unknown record type or field;
  - an edit of a field that is not editable;
  - an edit of a field the role does not view;
  - delete on a type that is never deleted;
- a role that opens a view of records but can view none of their fields;
- in the spec:
  - effects and pane objects that name types outside the catalog;
  - edit effects on fields that are not editable;
  - deleting a type that is never deleted;
  - one `api` type with two different effects;
- unknown keys anywhere in the file.

`scripts/deploy-dev.sh` passes the role file automatically. Without `-roles`, the workspace shows everything to everyone.

## Tests

| Level | What it covers |
| --- | --- |
| `internal/uigen/roles_test.go` | The example file validates against the spec and the schema, and each validation error is caught, including those for field and record rights and for spec effects. Each role, including the court investigator, courtroom clerk, and fiscal clerk, is allowed the right commands. The derived command types and forbidden reads are correct. Field view and edit rights, and redaction of records and annotations, work as configured. Create and delete come through command effects. Roles combine as a union. Generate embeds the roles and rejects invalid ones. |
| `internal/uigen/uigen_test.go` | Every development user's roles exist in the role file and in the `user_role` seed. The spec rejects malformed effects and pane objects. |
| `internal/devserver/roles_test.go` | `/me` returns the roles and the permissions they grant. Forbidden reads get 403, and commands outside the roles are rejected. The judge reads a party without address or phone, in the record, its history, its annotations, and the change feed. The examiner can correct a case's judge but not its type. Only roles with the right can vacate or set a hearing, and the judge can continue one. A group's role takes effect, and adding a user to the group gives it to them. Only the fiscal clerk reads the ledgers; the court investigator corrects a party's phone but not a case's judge; the courtroom clerk continues a hearing but cannot set or vacate one. A request with no session gets the default role. |
| `internal/devserver/server_test.go` | The groups and group roles in the SQL seed match the development server's. |
| `tests/e2e/glance_test.go` | The Deadlines view, the hearing filters, the case beside a hearing, and continuing a whole calendar, as users whose roles allow them. |
| `tests/e2e/roles_test.go` | **Judge:** opens on Hearings with a five-icon rail and no gaps, and the shortcuts follow the new order. The Case menu offers only Seal case, Lift seal, and Break-glass access; the File and View menus are trimmed, and the hearing bar keeps Continue but not Set hearing or Vacate. A `#view=queues` link is refused. The dashboard has five tiles, and Quick actions offers only Open case and Hearing calendar. The party detail has no Address or Phone. The axe-core scans pass, and the API returns 403 for the queue. **Clerk:** has the queue and every filing command. **Examiner:** has the queue without filing commands, and the command bar closes up. Through his group he can set and vacate hearings. Annotate offers him only Judge and State. **Court investigator, courtroom clerk, fiscal clerk:** each opens on its own start view with only its views on the rail, has no New filing, and passes the axe-core scan. |
| `tests/integration` | `user_role` accepts one role per user and refuses malformed role names. `group_role` refuses malformed names, unknown groups, and duplicates. A user's roles are their own plus their groups'. |
