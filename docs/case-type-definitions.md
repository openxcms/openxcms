# Case type definitions

A case type version is the published, immutable definition the engine runs for a case: its states, events, rules, roles, fields, and forms. This document specifies the file format (schema version 1), the expression language, validation, publication, and the simulator. It implements `CaseTypeVersion` and its children from the [canonical court-domain model](court-domain-model.md).

- Schema: [`schemas/case-type-definition.v1.schema.json`](../schemas/case-type-definition.v1.schema.json)
- Example: [`definitions/examples/conservatorship-estate.v3.yaml`](../definitions/examples/conservatorship-estate.v3.yaml). It is fictional and follows the guardianship worked example in the domain model.
- Decisions: [ADR 0007 (CEL)](adr/0007-cel-for-definition-rules.md), [ADR 0010 (configuration packs)](adr/0010-state-configuration-packs.md).

## File format

Definitions are YAML files, one case type version per file, kept in a state's configuration pack. Quote dates (`"2027-01-01"`) so YAML reads them as strings.

| Section | Contents |
| --- | --- |
| `schemaVersion`, `celEnvironment` | The format version and the CEL environment version the expressions are checked against. |
| `caseType` | Stable code, practice area, and local title. |
| `version` | Version number, effective interval, initial state, optional `basedOn` for a local variation, and a change note. |
| `roles` | Role codes and their kind: `staff`, `judicial_officer`, `participant`, `appearance`, or `system`. |
| `codeLists` | Local code values, each optionally mapped to a statewide or national reporting code. The original local value is always preserved. |
| `fields` | Typed case fields. Values are stored in validated JSONB on the case. Identity and relationships stay relational. |
| `fields[].publicSearch` | On a text field, `true` lets the [public search](sealing-and-public-access.md#the-public-portal) find a public case by the value, such as a citation number. The value itself is not shown. |
| `states` | Case-level states, with a meaning and a `terminal` flag. |
| `events` | Permitted actions: source states, resulting state or `keep`, permitted actor roles, input form, field bindings, guard, and ordered effects. An empty `from` list means the event creates the case. |
| `rules` | Named rules with an authority reference, optional condition, and a typed result. |
| `forms` | Form code, edition, SVG template, and bound fields. See [ADR 0006](adr/0006-svg-court-forms.md). |

### Effects

Effects run in order inside the command transaction.

| Effect | What it does |
| --- | --- |
| `docketEntry` | Creates the next docket entry for the case with the given text, linked to the chosen document versions. |
| `openTask`, `completeTasks` | Opens a task in a work queue, or completes open tasks in a queue for this case. |
| `deadline` | Creates a deadline from a `dueDate` rule, keeping the rule and calendar versions used. An optional `participant` expression (such as `input.defendant`) binds it to one participant, so each defendant has their own. |
| `satisfyDeadline` | Meets the open deadlines of a rule, or only the named `participant`'s. It does nothing when none is open, as when an answer comes before service. |
| `notice` | Writes an outbox message for the given audience. Delivery happens after commit. |
| `applyRule` | Evaluates a rule now, such as a disclosure restriction. |
| `invoke` | Calls a named, versioned Go use case, such as `guardianship.CreateAppointment`, for behavior an expression cannot express. |

### Rule results

| Result | Meaning |
| --- | --- |
| `dueDate` | Computes a due date from a CEL expression, an offset, a calendar (`court` or `calendar_days`), and a roll direction. See [calendars and deadlines](calendars-and-deadlines.md). |
| `restrictDisclosure` | Limits who may see a field or document. Enforced at the point of disclosure. |
| `requireDocument` | Blocks the event unless a document of the given kind is present. |
| `routeWork` | Sends work to a queue. |

## Expressions (CEL environment 1)

Guards, conditions, field validation, and `dueDate.from` are CEL expressions. They must evaluate without side effects and terminate.

| Variable | Type | Contents |
| --- | --- | --- |
| `case` | object | Current state, revision, typed fields, participants with roles, open deadlines (rule, due date, responsible role, and the participant it binds). Absent for a creation event. |
| `input` | object | Event answers. Only [filing acceptance](adr/0038-filing-acceptance-and-case-ordering.md) can supply `input.filing`, including reviewed items and the opening issue date when available. Simulator scenarios supply these facts as fixtures. |
| `actor` | object | The acting account's roles in this case and its office. |
| `now` | timestamp | The command's received time. |
| `today` | date | `now` as a local date in the court calendar's time zone. |

Functions added to standard CEL: `codeList(name)` returns a list's codes, and `courtDays(from, to)` counts court days. Adding a variable or function creates a new environment version.

## Validation

A definition is valid only when every check passes. CI runs the checks on every change to a configuration pack, and the publication command runs them again.

1. **Structure:** the file conforms to the JSON Schema.
2. **References:** every state, role, field, rule, form, code list, and use case referenced exists. `keep` is reserved and cannot be a state code.
3. **Expressions:** every CEL expression compiles and type-checks against the declared environment.
4. **Reachability:** every state is reachable from the initial state, and every non-terminal state has an outgoing event.
5. **Bindings:** every `required` field is writable by at least one role permitted to submit the event.
6. **Effective dates:** no two adopted versions for the same court, jurisdiction, and case type overlap, except that an open-ended version runs until the next one starts ([ADR 0054](adr/0054-successor-versions.md)). `go run ./cmd/defsim -check` runs this check across the files it is given, taken as one court's versions, and the publication command enforces it again.
7. **Forms:** every template exists, and every form field maps to a definition field.

## Publication and local variation

- A version is published by an audited configuration command. Publication resolves any `basedOn` variation into one complete version, computes a SHA-256 digest of the resolved content, and stores both. The digest identifies the version a case pins.
- A published version never changes. A fix is a new version.
- Moving an open case to a new version requires an explicit migration event with the state and field mapping and an effective date, as the domain model specifies.

## Simulator

The simulator runs a scripted case through a definition without a database, so court staff can test configuration before publication. It is planned as `cmd/defsim`.

```yaml
# scenario: appointment and first accounting deadline
definition: conservatorship-estate.v3.yaml
court: { timeZone: America/Los_Angeles, calendar: example-2027 }
steps:
  - event: open_on_acceptance
    actor: clerk
    at: "2027-02-01T09:00:00-08:00"
    input: { estate_value_estimate: "125000.00 USD", filing: { items: [{ lead: true, review: accepted }] } }
  - event: enter_appointment_order
    actor: clerk
    at: "2027-03-15T14:30:00-07:00"
    input: { order: { signed: true, entryDate: "2027-03-15" }, appointees: [p2], powers: [manage_bank_accounts] }
expect:
  state: under_supervision
  docketEntries: 2
  deadlines:
    - rule: annual_accounting_due
      due: "2028-03-15"
```

The simulator reports each step's state change, docket entries, tasks, deadlines, notices, and any guard that failed, with the expression and the values it saw. Scenario files live beside the definitions and run in CI.
