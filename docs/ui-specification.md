# UI specification

Screens are described in a short YAML file, a **UI spec**, and generated into SVG inside HTML by `uigen`. The spec says *what* is on screen: menus, views, panes, which data each pane shows, and which commands exist. The generator and the runtime decide *how* it looks, so every screen has the same layout, theme, keyboard behavior, and accessibility. [ADR 0012](adr/0012-declarative-ui-spec.md) records the decision.

- Schema: [`schemas/ui-spec.v1.schema.json`](../schemas/ui-spec.v1.schema.json)
- Example: [`ui/specs/clerk.ui.yaml`](../ui/specs/clerk.ui.yaml), the clerk workspace for the guardianship pilot, with fictional preview data in [`ui/preview/clerk.preview.json`](../ui/preview/clerk.preview.json)
- Generator: `cmd/uigen` and `internal/uigen`. The runtime (`natui.js`, `natui.css`) is in `internal/uigen/runtime/`.

## The layout

Every app has the same frame, in dark mode, modeled on a desktop mail client: an icon rail on the left, a text menu bar on top, and three panes.

```text
┌──────────────────────────────────────────────────────────────────────────┐
│ [logo] OPEN x CMS  File Edit View Case Tools Help   [ search…   ]  (RO)│  menu bar (shell.menuBar, search, user)
├────┬─────────────────────────────────────────────────────────────────────┤
│ ▣  │ [ Search cases…        ]  + New filing                               │  view bar (view.search, view.commandBar)
│ ▢  ├──────────────┬──────────────────────┬───────────────────────────────┤
│ ▢  │ nav pane     │ list pane            │ detail pane                   │
│ ▢  │ (folders)    │ (rows, grouped)      │ (header, actions, sections)   │
│    │              │                      │                               │
│ ⚙  │              │                      │                               │
├────┴──────────────┴──────────────────────┴───────────────────────────────┤
│ ● Connected   Replica lag 42 ms                         Court name        │  status bar (shell.statusBar)
└──────────────────────────────────────────────────────────────────────────┘
  rail (shell.rail, shell.railBottom)
```

Selecting an item in a pane loads every pane to its right. Panes can be resized by dragging or with the arrow keys on the divider.

In a window under 960 pixels wide or 420 high, one pane shows at a time: choosing an item opens the next pane, and a button above it leads back ([ADR 0062](adr/0062-workspace-at-any-width-and-session-warning.md)). A view opens at its list pane, or at its first pane if it has none. This needs nothing in the spec.

## File structure

```yaml
uiSpec: 1                  # format version
app: { … }                 # product, title, language, court time zone, currency
theme: dark                # the theme users see first: dark or light
tokens: { … }              # optional color overrides
shell: { … }               # menu bar, search, user, rail, status bar
commands: { … }            # everything a user can do, by id
views: { … }               # screens opened from the rail, by id
```

### `app`

| Key | Meaning |
| --- | --- |
| `id` | Identifier, used for per-user settings such as pane widths. |
| `productName` | Shown next to the logo, for example `OPEN x CMS`. |
| `title` | The app's name, for example `Clerk workspace`. |
| `lang` | Language of the spec's text, for example `en`. |
| `timeZone` | IANA zone of the court calendar. Dates and times are shown in it. |
| `currency` | Default ISO 4217 currency for money values. |
| `logo` | Optional. The default is the inline 24×24 OPEN x CMS mark. Set an image path under `assets/` to use a custom mark. Include that file in the directory passed with `-assets`. |
| `homeHref` | Optional. Makes the logo and product name a link. The generator's `-home-href` flag overrides it. |

### `shell`

| Key | Meaning |
| --- | --- |
| `menuBar` | Text menus. Each has an `id`, a `label`, and `items`: `{ command: id }` or `{ separator: true }`. |
| `search` | The search box: `placeholder`, plus a `lookup` (results on every keypress) with `open` targets, a `command` run on Enter, or both. |
| `user` | The avatar: `source` (API path), `label`, `initials`, and `avatar` (image URL) templates. The picture is drawn at 28 pixels; initials show when there is no image. Optional `devSwitch` (`source`, `session`, `id`, `detail`) lets a developer switch users from the avatar. It is generated only in development builds. |
| `rail` | View icons, top to bottom: `id`, `icon`, `label`, `view` or `command`, and an optional `badge` (`source`, `value`) showing a count such as unread notices. The first nine get Ctrl+Shift+1 to 9. |
| `railBottom` | Icons pinned to the bottom of the rail, such as settings. |
| `statusBar` | `source` plus `left` and `right` items, each with `text` (a template), optional `icon` and `tone`. |

### `commands`

Commands are keyed by a dotted id such as `filing.accept`. Menus, command bars, detail actions, and the rail refer to commands by id, so each command is defined once.

| Key | Meaning |
| --- | --- |
| `label`, `icon` | What the user sees. |
| `shortcut` | Optional, such as `Alt+N`, `Ctrl+Enter`, `F5`, or `Shift+?`. Browser-reserved keys (Ctrl+N, Ctrl+T, Ctrl+W, Ctrl+1–9) are rejected. |
| one of `view`, `action`, `api`, `href`, `form` | `view` opens a view. `action` runs a built-in: `focusSearch`, `refresh`, `print`, `signOut` (posts to `/api/v1/auth/signout`, then goes to the provider's sign-out page or signs in again), `settings`, `shortcuts`, `about`, `history`, `toggleTheme`, `nextItem` (the next row of the view's list, passing those whose `skip` field is truthy), `goToSection` (the section bar), `openWindow` (the selected record in a new window). `api` sends a command of that type to the command API. `href` opens a page in a new tab, such as the court forms page (`forms/`): a relative path, a site path, or an `https://` address. `form: { href, packet, values }` opens a court packet on the forms page in a new tab, with answers filled in from the selected record (below). Without a packet it opens another page with those values in its address: the judges' bench is `form: { href: bench/, values: { case: "{id}" } }`. |
| `confirm` | Optional question asked before an `api` command is sent. |
| `quiet` | Optional. Shows no "sent" or "done" toasts, only failures. Use it for frequent commands such as sending a message. |
| `input` | Optional fixed values sent with an `api` command, such as `table: task`. |
| `annotate` | Optional. Makes an `api` command open a form of the current detail pane's annotatable fields (those whose value is a single binding, such as `{judge}`), filled with what is shown now. It sends `{ table, changes: [{ column, value }] }` for the fields that changed. |
| `dialog` | Optional form shown before an `api` command is sent: `title`, `submit`, and `fields`. A field has `name`, `type`, `label`, and optional `placeholder`, `hint`, and `required`. A `text` field is one line, such as a case number; it and a `textarea` field send their text, trimmed. A `recipients` field has a `lookup` and sends the chosen results as `[{ kind, id }]`. A `date` field sends `YYYY-MM-DD`. A `choice` field is a select: its choices are fixed `options: [{ value, label }]`, or `optionsFrom: { pane, rows, value, label, empty }`, read from what a pane of the view shows now, such as a case's open deadlines. A `checks` field is a list of checkboxes from `optionsFrom` and sends the values checked, as a list; `group` heads its options, and a list of more than ten has a filter box. In a form that changes a record, `optionsFrom.selected` names the row field that is true for the present choices, and `valueFrom: { pane, field }` starts a `text` or `textarea` field with the present value; a `hidden` field sends such a value without showing it, such as the record's revision. The record is read again when the dialog opens. `optionsFrom` and `valueFrom` take an API path as `source` instead of `pane` in a form about no selected record. Such fields are always sent, so a value can be emptied. Field values are added to the command input under each field's name; empty optional fields are left out. Use `confirm` or `dialog`, not both. |
| `each` | Optional, `{ pane, field, in: [values] }`. The `api` command is sent once for each row the pane shows whose field has one of the values, one after the other, each with its own request ID. The user then sees how many were done and why any was refused. |
| `enabledWhen` | Optional. `{ pane: list }` needs a selection in that pane, and a field the row lacks is read from the open record. A detail pane selects nothing and is refused. Add `field` with `in: [values]` or `truthy: true` to check the selected item, and `permission` to require a right from the user source's `permissions` list. |

**Commands that open court forms.** A `form` command names the forms page (`href`, as for `href` commands, with no query or fragment), a `packet` code, and `values`: shared answer keys (such as `case.number`) to templates bound to the item selected in the `enabledWhen` pane. The runtime opens `forms/#packet=GC-ACCOUNT-PACKET&case.number=GC-2027-000142`; the forms page restores the user's draft of that packet, then writes each value into every field with that `shared` key, except court-use fields, and saves the draft. The filer still reviews and submits the packet; nothing is filed by opening it. In the clerk workspace, **File an account** on a selected case opens the account packet with the case number filled in.

**Themes.** `theme` is the theme users see first. Each user may switch between dark and light with the `toggleTheme` action (View ▸ Light or dark theme, and the clerk spec's toggle at the bottom of the rail, above Settings); the browser remembers the choice in `localStorage` as `openxcms.theme`. `tokens` override colors of the spec's own theme. Both themes keep every text token at 4.5:1 on every background, text on accent, warning, and danger fills at 4.5:1, and the focus ring at 3:1; `TestTokenContrast` checks them. The court forms and order pages follow the same choice ([forms and UX](forms-and-ux.md#accessibility)).

### `views` and panes

A view has a `label` and `panes`, left to right. Every pane but the last has a `width` from 160 to 640 pixels. The last pane fills the remaining space.

The bar above the panes holds the view's **`search`**, its **`commandBar`** (command ids), or both. A view with neither has no bar. In the clerk workspace, every record view has a search; Cases also has **New filing** beside its search. Other commands are in the menus and in each record's actions. A command bar button the user's roles do not allow is hidden.

**`search: { placeholder, lookup, open }`** is a search box for the view's own kind of record, such as cases in Cases. It works like the menu bar's search: `lookup` gives results on every keypress, from a `source` with `{query}` as its only placeholder, and choosing one opens it with the first matching `open` target. The placeholder is also the box's accessible name, and it is translated. In the clerk workspace each box asks `/api/v1/search` for one `kind`: `task` in Work queues, `case` in Cases, `party` in Parties, `hearing` in Hearings, and `account` in Payments.

Each pane has an `id`, a `type`, a `label` (its accessible name), and a `source`. The source is an API path. It may contain `{pane.selected.field}`, naming an **earlier** pane in the same view. The pane loads when that pane has a selection.

| Type | Data from `source` | Spec keys |
| --- | --- | --- |
| `nav` | An array of folders, or none with fixed `items` | `item: { id, label, count, icon }` templates, optional `groupBy` and `filters`. The first item is selected on load. With `items: [{ id, label, group, icon }]` in place of a `source`, the entries are given in the spec and translated with it, such as the report catalog. |
| `list` | An array of rows | `row: { primary, secondary, preview, meta, bold, flags, badges }`, optional `groupBy` and `empty`. Each row's `id` field identifies it. |
| `calendar` | `{ week, items }` for the week from `?week=YYYY-MM-DD`, or the current week without it; `{ month, week, items }` for the month of `?month=YYYY-MM-DD` | `calendar: { start, days, firstHour, lastHour, minutes }` and `row: { primary, secondary }`, optional `empty`. A week grid: a column per day from `week`, a row per hour, each item at its `start` in the court's time zone, drawn `minutes` long; items at the same time share the column. Items outside the hours are listed under the grid. Previous, This, and Next buttons reload the source. The user can choose week, month, or agenda, and the browser remembers it. `calendar.color` names the field that gives an item its color, which a key explains. Items are options of a listbox in time order (arrow keys, Home, End), chosen like a list's rows. The source has no query of its own. |
| `detail` | One object | `header: { title, subtitle, chips }`, `actions` (command ids), `sections`, optional `empty`. |
| `report` | One report: `{ asOf, stats, series, rows, total, shown }` | `reports`, one for each item of the `nav` pane before it, optional `empty`. See [Reports](#reports). |

A nav pane immediately before a list can define `filters.fields`. Each control has a label, a query parameter `name`, a record `field`, and a type of `from`, `to`, or `select`. The `filters.optionsSource` returns choices keyed by record field. Changing a control sends all active parameters to both pane sources. The API counts and lists cases visible to the user that meet every criterion. Filing date bounds are inclusive. [Case list API](../schemas/case-lists.openapi.yaml)

`flags` are icons shown on a row when a field is truthy: `{ when, icon, tone, label }`. The `label` is read by screen readers. `badges` and `chips` are text pills: `{ text, tone, when }`. A list whose rows a detail pane bookmarks (its `bookmark.id` names the list's selection, such as `{list.selected.id}`) shows a filled ribbon, in the accent color, at the far right of each row the user has bookmarked, read as "Bookmarked". The ribbons follow the Bookmark button at once.

Detail sections:

| Section `type` | Keys | Shows |
| --- | --- | --- |
| `fields` | `fields: [{ label, value, open }]` | Label and value pairs, two columns when wide. A field with `open` makes its value a link to a related record, such as a hearing's case. |

A link to a related record is drawn in the accent color, is reached with Tab, and opens with a click or Enter: it switches to the target's view and selects the record there. Where the target's `id` binds to nothing, or the role cannot see the target's view, the value is plain text. In the clerk workspace, a case links to its parties and hearings; a party to its cases; and a hearing, task, or payment account to its case.
| `table` | `rows` (field path to an array), `columns: [{ label, value, width, align, href, open }]` | A table. Exactly one column omits `width` and fills the rest. A column with `href` (a template, such as `{document}`) links each cell to that API path (`/api/...`) in a new tab, such as a filed document. A column with `open` (a list of targets, as for search) links each cell to a related record, bound against the row: a party's case opens in Cases. A column has `href` or `open`, not both. |
| `timeline` | `items` (field path to an array), `entry: { when, text }` | A dated list with a connecting line. |
| `text` | `text` | Wrapped paragraphs. |
| `thread` | `items`, `entry: { author, text, when, mine, refs, tag }`, optional `empty` | Chat bubbles: the viewer's own entries (`mine` truthy) on the right. `refs: { items, label, icon, open }` draws each entry's references as chips that open them. `tag` marks an entry next to its author and time, in the warning color; flags use it ("Flagged to …"). |

**`sectionBar: true`** puts a bar over a detail pane's sections, with each section's title and the number of its rows. Choosing one scrolls to it. A section with **`hideEmpty: true`** is left out, with its button, when it has no rows, so one spec serves every type of case. A table with **`filter`** (the box's label) gets a box that filters its rows and a button that turns their order; the browser remembers the order.

**`attention`** is a band over the sections for what must not be missed: a list of `{ rows or when, icon, tone, text, open }`. `rows` names an array and gives a line for each of its items; `when` names a field and gives one line when it is truthy. It is not shown when no line applies.

**Dates by letter.** In a date box, T is today, Y yesterday, W a week later, Shift+W a week earlier, B the first of the month, E its last day, and N the next Monday. + and - move a day.

**A record's address.** `#view=cases&list=<id>` opens a view with a record selected. A reader whose role does not allow the record sees nothing of it.

A detail pane can end with a **`compose`** box: `placeholder`, `command` (an `api` command), optional `input` (fixed values sent with the text, such as `table: court_case`), and optional `attach: { label, lookup }`. Attach adds a (+) button that looks up items and sends them as the input's `references`. Enter sends. The command input is `{ text, references?, ...input }`.

### History and time slices

A detail pane can have **`history`**: `source` (an API path returning the record's changes, newest first) and `entry: { when, who, what, at }`, where `at` is the field path of a change's instant. A command with `action: history` (on the command bar or in the pane's actions) lists the changes. Choosing one reloads the detail with `?asOf=<that instant>` and shows a banner, "As it was on …", with **Show current** to return. Selecting another record also returns to the present. Annotate is disabled during a time slice.

### Annotations

A detail pane's **`annotations: { field, table }`** says where the record's annotations are in its data (`{ column: { value, by, at } }`) and the table they are stored against. A field whose value is a single binding and has an annotation shows the annotation instead, in yellow, with a hover note naming who made it, when, and the recorded value. Annotations never change the recorded value ([ADR 0013](adr/0013-annotations-overlay-the-record.md)).

### Bookmarks

**`shell.bookmarks: { source, command }`** turns on bookmarks: the user's own marks on records, kept by the server as user notes. A bookmark is never shared: no other user sees it, and it is never a notice or part of a notes thread. `source` is an API path returning the user's bookmarks, each with `table` and `row`; `command` is an `api` command sent with `{ table, row, on }`. Put the command in a detail pane's `actions`, beside Flag: it is a **Bookmark** button with the ribbon icon. It toggles the record of the view's detail pane with **`bookmark: { table, id }`**: an outlined ribbon when the record is not bookmarked, a filled ribbon and `aria-pressed="true"` when it is. Clicking or pressing Space or Enter turns it on or off at once, sends the command, and then shows what the server kept. `table` is the table the bookmark is stored against (it must match the pane's `object`), and `id` names an earlier pane's selection, such as `{list.selected.id}`. A view that uses the command must have a pane with `bookmark`. The button appears only when the role may use the command. A dashboard tile with `source` set to the same path, and `groupBy`, lists the bookmarks by kind.

### Dashboards

Each user can arrange the tiles: move, hide, show, and reset. The arrangement stays in the browser.

A pane of type **`tiles`** (no `source`) shows a grid of cards, each with its own data: `{ id, title, icon, view, source, limit, empty, groupBy, item: { primary, secondary, meta, icon, bold }, open }`. A tile may instead have **`commands`** (command ids, no `source` or `item`): a card of large buttons for everyday processes, each with its icon, label, and shortcut. Each command must need no selected record: it opens a view, runs a built-in action, or opens a page (`api` commands and commands with `enabledWhen` are refused). Buttons the user's roles do not allow are left out, and a tile left with none is not shown. The clerk dashboard opens with **Quick actions**: New filing, Open case, Review filings, Hearing calendar, and Take a payment. The examiner gets Open case, Review filings, and Hearing calendar; the judge, Open case and Hearing calendar. A tile's title opens `view`; each line opens its item through the `open` targets. With `groupBy` (a field path), the items follow a heading for each value of that field, indented under it, in the order the source gives them. Tiles reload when the server reports their source changed. Each role starts on its `startView` (see [Roles](#roles)); clerks and examiners start on the Dashboard.

### Reports

A pane of type **`report`** follows a `nav` pane with fixed `items` and has one entry in `reports` for each item, by `id`. Its title is the item's label. Each report is `{ id, description, stats, charts, listing }`:

- `stats: [{ label, value, hint, tone }]` are the dashboard's figures. `value` and `hint` are templates, such as `{stats.rate|percent}`. An empty value shows a dash.
- `charts: [{ title, type, items, label, value | series, format }]` are bar charts. `type: bars` runs a bar across for each point; `type: columns` stands one up for each, as a time series does. `items` is the field path of the points, `label` a template for each point, and `value` the field of its value. With `series: [{ label, value }]` (up to three), each point has several values, drawn in their own colors with a legend. `format` is `number` (the default) or `percent`.
- `listing` is a `table` section: `{ type: table, title, rows, columns, empty }`. Its columns may `open` the record a row names.

The user switches between **Dashboard** and **Listing** with tabs (a `tablist`, with arrow keys), and the choice is kept for each report. In a chart, each point is a list item named by its label and values, so a screen reader reads the chart as a list. **Download CSV** loads the source with `?rows=all` and saves the listing's columns, as shown. The clerk workspace's Reports view and its eighteen reports are described in [reports](reports.md).

### Roles

What each user sees depends on the roles they hold, directly and through their groups. Roles are configured in a JSON file next to the spec: `ui/roles/clerk.roles.json` ([schema](../schemas/ui-roles.v2.schema.json), [ADR 0014](adr/0014-workspace-roles-in-configuration.md), [ADR 0015](adr/0015-field-and-record-rights-in-roles.md)). The [roles guide](roles.md) covers the roles, field and record rights, groups, common changes, enforcement, and tests.

```json
{
  "rolesSpec": 2, "app": "clerk", "defaultRole": "observer",
  "objects": {
    "party": { "label": "Party", "fields": ["name", "birthYear", "address", "phone", "cases", "notes"],
               "editable": ["name", "birthYear", "address", "phone"] }
  },
  "roles": {
    "judge": { "label": "Judge", "description": "…", "startView": "hearings",
               "views": ["dashboard", "hearings", "cases", "parties", "messages"],
               "commands": ["go.*", "app.*", "case.open", "record.history", "flag.*", "note.*", "message.*", "hearing.continue"],
               "tiles": ["messages", "flags", "changes"],
               "objects": { "party": { "view": ["name", "birthYear", "cases", "notes"] } } }
  }
}
```

| Key | Meaning |
| --- | --- |
| `views` | Views the role can open. Other views leave the rail, the View menu, and the keyboard shortcuts; links and `#view=` addresses to them do nothing. |
| `commands` | Command ids, `prefix.*`, or `*`. Other commands leave menus, command bars, detail actions, compose boxes, and the shortcut list. A command that opens a view also needs that view, and a command with an `effect` also needs the record rights for it. |
| `tiles` | Dashboard tiles shown. Omitted: every tile whose `view` the role can open. |
| `startView` | Opens on sign-in. |
| `permissions` | Rights the role grants, such as `annotate`, checked by `enabledWhen.permission`. |
| `objects` | Per record type: `view` and `edit` fields (or `*`), and `create` and `delete`. |
| `defaultRole` | The role of a user whose role is missing or unknown. |

Two spec keys connect commands and panes to the record rights:

- **`effect`** on an `api` command: `{ object, action, fields }`. `action` is `create`, `delete`, or `edit`; only `edit` lists the fields it changes. Commands that send the same `api` type must have the same effect. Example: `hearing.vacate` has `effect: { object: hearing, action: delete }`.
- **`object`** on a `list` or `detail` pane: the record type it shows, such as `court_case`. Fields the user's roles cannot view leave the pane. Their field rows, table and thread sections, chips, flags, and ` · ` parts of titles, subtitles, and rows that show them are all dropped. Annotate offers only the fields the roles can edit. On a pane with `annotations`, `object` must equal `annotations.table`.

The user source (`/api/v1/me`) returns `role` and `roles`; the runtime combines them as the API does. The rail closes up and its shortcuts (Ctrl+Shift+1…) follow the visible order; menus with no allowed items disappear, and separators appear only between visible items. The API enforces the same file ([development server](dev-server.md)): it rejects command types the roles do not send and effects they do not allow, refuses reads that only hidden views use, and leaves out fields the roles cannot view.

### Lookups and open targets

A **`lookup`** is an instant search: `source` contains `{query}` as its only placeholder and returns an array, drawn with the `title`, `subtitle`, `kind`, and `icon` templates. A request is sent on every keypress, and older requests are cancelled. Enter picks the highlighted result, waiting for the current request if one is in flight.

An **`open`** list says where a chosen item opens: `{ when: { field, equals }, view, pane, id }`. The first target whose `when` matches the item is used, and only the last may omit `when`. Opening selects the item, identified by the `id` template, in that pane, which loads the panes to its right.

### Templates and formatters

Text that shows data is a template: literal text with `{field}` or `{field|formatter}` bindings. Field paths may be nested (`fee.amount`).

| Formatter | Input | Output |
| --- | --- | --- |
| `date` | `2027-03-16` (a local date, never shifted) or an instant | Mar 16, 2027 |
| `datetime` | An instant with offset | Mar 16, 2027, 8:14 AM in the court's time zone |
| `time` | An instant | 8:14 AM in the court's time zone |
| `money` | `{ amount, currency }` in minor units, or an integer in `app.currency` | $435.00 |
| `number` | A number | Locale-formatted |
| `percent` | A fraction, such as `0.97` | 97% (at most one decimal) |
| `month` | `2027-03` | Mar 2027 |

Missing values render as empty text. Separators left dangling at the ends are trimmed.

### Tones and icons

Tones are `neutral`, `accent`, `success`, `warning`, and `danger`. Icons come from the built-in set in [`internal/uigen/icons.go`](../internal/uigen/icons.go). Add an icon there before using it.

## Contract with the back end

The runtime expects these endpoints. In preview mode it reads preview data instead and simulates commands.

| Purpose | Request | Response |
| --- | --- | --- |
| Pane, user, and status data | `GET <source>` with `Accept: application/json` | JSON: an array for nav and list panes, an object otherwise. |
| Read your own write | Header `X-Consistency-Token: <lsn>` on reads after a committed command | The API waits for the replica to replay that LSN ([ADR 0002](adr/0002-command-processor-owns-the-primary.md)). |
| Send a command | `POST /api/v1/commands` with `{ type, requestId, target, input }` | `{ commandId }`, as soon as the command is queued. `target` holds the view and the selected id in each pane. |
| Recover a command result | `GET /api/v1/commands/{commandId}` | The submitting user receives the same final outcome as on the websocket. HTTP 202 means pending. HTTP 404 means the result is unavailable. |
| Live updates | WebSocket `wss://<host><apiBase>/api/v1/events` | `{ type: "commandOutcome", commandId, outcome: "committed" \| "rejected" \| "conflict" \| "reconciliationPending", reason, lsn }`; `{ type: "changed", paths: [...] }` (a path ending in `*` stands for all that start so), which reloads every pane and badge whose resolved source is listed, without redrawing unchanged data; `{ type: "notice", text }`, shown as a toast; `{ type: "recordChanged", rows: [{ table, row }], lsn }` for records the page subscribed to (below). The page sends `{ type: "subscribe", pane, rows: [{ table, row }] }`. After a reconnect the UI subscribes again and reloads the current view. Contract: `schemas/events.v1.9.schema.json`. |
| Development user switch | `POST <devSwitch.session>` with `{ userId }` | Sets the session. The page then reloads. Development builds only. |

When an outcome is `reconciliationPending`, keep the request ID and direct the user to staff for verification. A lost acknowledgment may conceal a successful commit.

The client associates each submission with the server-issued command ID in the acceptance response. An outcome can arrive before that response. The UI checks outstanding IDs after reconnecting or when an outcome is delayed. Each ID leaves the pending count once. See the [command API, version 1.18](../schemas/commands.openapi.yaml).

If the acceptance reply is lost, the workspace shows the outcome as unknown. **Retry** resends the original request ID, target, and input. An identified user who reloads the same tab and repeats an identical pending submission also reuses its ID. Tab storage holds a digest and the unresolved request ID. When tab storage is unavailable, recovery lasts for the lifetime of the page. After a final outcome, an intentional repeat gets a new ID.

The development server retains command results in memory for its running session. An identical retry by the same user returns the original result. Reusing the request ID with a different command type, target or input produces a conflict.

Draft text and attachments stay with the selected record or conversation for the lifetime of the page. In the generated development dataset, Rosa can access the confidential cases. Other accounts see the nonconfidential cases and their parties. Each note inherits its parent record's visibility across detail panes, recent notes, unread counts and websocket notifications.

### Live record updates

Each list and detail subscribes over the websocket to the records it shows ([ADR 0019](adr/0019-record-change-subscriptions.md)). A list subscribes to its rows when a detail pane bookmarks them (its `bookmark.id` names the list's selection), and a detail to the record named by its `bookmark`. A pane sends its rows again whenever they change, and an empty list when it shows none.

When another user changes a record on screen, the server sends `recordChanged`, and the page reloads the panes that show it (once for events 250 ms apart), keeping scroll, selection, and focus. Then it highlights what changed: the record's row in a list, and in a detail the field values and table rows that differ, or the title if nothing shown differs. The highlight is the accent color at low opacity, rising in 0.3 s and fading over 2 s, once. With reduced motion it appears without the fade and clears after 2 s. A changed detail is also announced politely to screen readers: "Updated by another user". Changes that arrive while the user's own command is pending, or within 2 s of its result, are not highlighted.

## Generating

```sh
# Check a spec and its roles
go run ./cmd/uigen -spec ui/specs/clerk.ui.yaml -roles ui/roles/clerk.roles.json -check

# Generate with fictional preview data (no back end needed)
go run ./cmd/uigen -spec ui/specs/clerk.ui.yaml -preview ui/preview/clerk.preview.json -out web/dist/clerk

# Generate for an API served under /workspace, with images, as a development build (OPENXCMS_ENV=DEV or -dev)
go run ./cmd/uigen -spec ui/specs/clerk.ui.yaml -roles ui/roles/clerk.roles.json -api-base /workspace -assets ui/assets -out web/dist/clerk

# Generate a translated build
go run ./cmd/uigen -spec ui/specs/clerk.ui.yaml -extract > ui/i18n/es.json   # then translate the values
go run ./cmd/uigen -spec ui/specs/clerk.ui.yaml -catalog ui/i18n/es.json -out web/dist/clerk-es
```

Output is `index.html` (shell SVG, menus, and the configuration), `theme.css`, `natui.css`, `natui.js`, and anything under `assets/`. Asset URLs carry a content hash (`natui.js?v=…`), so a new deploy is never served from a stale cache. Do not edit generated files.

**Development builds** (`OPENXCMS_ENV=DEV` when generating, or `-dev`) add development-only features, currently the user switcher. Production builds leave them out entirely.

**Translation:** catalogs are keyed by the English text, so the spec stays readable. Translations must keep every `{placeholder}`. A missing entry falls back to English.

**Preview data** is a JSON object keyed by resolved API path, such as `"/api/v1/tasks/t-101"`. It must be fictional.

## Development deployment

`scripts/deploy-dev.sh` runs the tests and generates the clerk workspace into `../websites/openxcms/workspace`, served at `https://openxcms.org/workspace/`, with the [development server](dev-server.md) behind `/workspace/api/`. `PREVIEW=1` deploys a static build with preview data instead. The [demo start page](dev-server.md#demo-start-page) is the site's home page at https://openxcms.org/, and the OPEN x CMS logo and title go back to it (`-home-href /`).

## Guarantees

- **Validation:** `uigen` rejects unknown keys, unknown commands, views, panes, icons, and formatters, placeholders that name a later pane, reserved shortcuts, and unreachable views. All problems are reported at once.
- **Safety:** data reaches the page only through `textContent` and `setAttribute`, never as markup. Spec text is HTML-escaped by the generator.
- **Accessibility:** menus, tabs, trees, list boxes, tables, dialogs, and toolbars carry ARIA roles. Everything is reachable by keyboard: Alt or F10 for the menu bar, arrow keys within menus, the rail, folders, and rows, and Enter to activate. Focus is always visible. Theme tokens meet WCAG 2.1 AA contrast, enforced by `TestTokenContrast`. axe-core reports no WCAG 2.1 A or AA violations on the example.
- **Per-user settings:** pane widths are stored in the browser's local storage, which is optional. The page works without it.

## Formerly deferred

Nothing is deferred now. Version 1 gained commands that open court forms, the `calendar` pane type, the light theme, and per-user unread state for work-queue tasks ([ADR 0027](adr/0027-court-proceedings-reads-and-annotations-on-the-write-path.md)). A task is new (its row `bold` field, `isNew`) to each user until that user opens it; the API keeps who opened what in the annotation database (`user_record_seen`).
