# Historized attributes

Some facts about long-lived records change over time, and the court must be able to show every version with the dates it applied. When a party changes their name, the court keeps the former name, the new name, and the date the change took effect. Addresses, contact details, and similar attributes work the same way. [ADR 0011](adr/0011-bitemporal-historization.md) records the decision.

## Two time axes

Each historized row carries two date spans.

| Axis | Column | Question it answers | Example |
| --- | --- | --- | --- |
| Valid time | `valid_during` | When was this true in the world, or legally effective? | The name-change order took effect on 2027-03-01. |
| Recorded time | `recorded_during` | When did the court's record say this? | The clerk entered the order on 2027-04-10 at 10:42. |

Both are half-open ranges, `[from, to)`. An open upper bound means "still valid" or "still recorded". Valid time is a `daterange` when the law works in dates (name changes, address effective dates) and a `tstzrange` when it works in instants. Recorded time is always a `tstzrange` set by the command processor's commit time.

With both axes the court can answer:

- What is the party's legal name today?
- What was their legal name on the day a document was filed?
- What did the record **say** their name was when an order was entered, even if the record was later corrected?

## Which records are historized

Historize an attribute when it describes a long-lived record, can change during that record's life, and the court may need its earlier values.

| Table | Attribute group | Notes |
| --- | --- | --- |
| `party_name` | Legal name, former names, aliases (AKA), preferred name, organization name | Each name has a `name_type`. Only the legal name is limited to one at a time. |
| `party_address` | Residence, mailing, and other addresses, by `purpose` | Confidential addresses carry a disclosure restriction. |
| `party_contact` | Phone numbers and email addresses, by `purpose` | |
| `party_identifier` | Identifiers such as a state ID, each with its issuing authority | Usually corrections rather than changes, so valid time is often unbounded. |
| `participation_contact` | Case-specific name, service address, and contact for one participant in one case | Matches the domain model's case-specific service contacts. |
| `attorney_admission` | Bar admission and standing by issuing authority | Supports checking standing on the date of an appearance. |
| `case_caption` | The case caption | Amended by order. Earlier captions remain on earlier documents. |

These records are **not** historized with this pattern, because they already keep their history:

- `case_event`, `docket_entry`, and `audit_entry` are append-only.
- `document_version` and published case type versions are immutable.
- Records with their own effective interval, such as `case_participation`, `appearance`, and `judicial_assignment`, record each assignment as its own row.

## Table pattern

Each historized table follows the same shape. Example for party names:

```sql
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE party_name (
    party_name_id    uuid        PRIMARY KEY,
    party_id         uuid        NOT NULL REFERENCES party,
    name_type        text        NOT NULL,   -- legal, former, alias, preferred, organization
    given_names      text,
    family_name      text,
    full_name        text        NOT NULL,
    valid_during     daterange   NOT NULL,
    recorded_during  tstzrange   NOT NULL,
    source_kind      text        NOT NULL,   -- order, filing, clerk_entry, conversion
    source_id        uuid,                   -- the order, filing, or converted record
    authority        text,                   -- why this value is the court's record
    restriction_id   uuid,                   -- disclosure restriction, if any
    command_id       uuid        NOT NULL,   -- the command that recorded it
    CHECK (NOT isempty(valid_during)),
    CHECK (NOT isempty(recorded_during)),
    -- At any recorded instant, a party has at most one legal name for any day.
    EXCLUDE USING gist (
        party_id        WITH =,
        valid_during    WITH &&,
        recorded_during WITH &&
    ) WHERE (name_type = 'legal')
);
```

The exclusion constraint covers both axes. PostgreSQL 18's `WITHOUT OVERLAPS` handles one time axis, so it is not enough here.

## Rules

1. **Never change a fact in place.** The only permitted `UPDATE` closes a row's recorded time: it changes `upper(recorded_during)` from open to the commit instant. A trigger rejects every other `UPDATE`. `DELETE` is not granted.
2. **Every change is an audited command** processed by the command processor ([ADR 0002](adr/0002-command-processor-owns-the-primary.md)). It records its source (order, filing, clerk entry, conversion) and the authority for the change.
3. **Recorded time comes from the commit.** All rows written by one command share the same recorded instant.
4. **Court-ordered destruction is the only exception** to rule 1. It runs as its own audited command and removes or redacts the rows the order names.

## Operations

All examples happen in one command transaction at commit instant `T`.

**A change takes effect on date `D`** (a name-change order effective 2027-03-01):

1. Close the recorded time of the current legal-name row at `T`.
2. Insert the old name, valid from its original start to `D`, recorded from `T`.
3. Insert the new name, valid from `D` with an open end, recorded from `T`.

The old row stays as the record of what the court said before `T`.

**A correction** (the clerk mistyped the name):

1. Close the recorded time of the wrong row at `T`.
2. Insert the corrected row with the same valid time, recorded from `T`.

The legal history is unchanged, and the audit shows what the record said before the correction.

**A retroactive change** (an order dated earlier than the day it is entered) works like a change on date `D` with `D` in the past.

## Queries

The current value, using today's date in the court calendar's time zone:

```sql
SELECT full_name
FROM party_name
WHERE party_id = $1
  AND name_type = 'legal'
  AND valid_during @> $2::date          -- today in the court's time zone
  AND upper_inf(recorded_during);
```

The value in effect on a date, as the record stands now: replace `$2` with that date.

The value as the record stood at an instant (what the court's record said when an order was entered):

```sql
  AND valid_during @> $2::date
  AND recorded_during @> $3::timestamptz
```

The full history, for a history view: all rows for the party, ordered by `lower(valid_during)` and `lower(recorded_during)`.

Each historized table has a `<table>_current` view for current values. Read paths use the view unless they need history.

## Disclosure

Former names and addresses can be sensitive, for example a name change granted to protect a victim. Each historized row can carry its own disclosure restriction. The query service applies it to every read path, including history views and the person index. The existence of a restricted former name must not be visible to someone who may not see it.

## Documents and captions

Signed and filed documents keep the names they were produced with, because a `DocumentVersion` is immutable. Screens show the current name, and can show "formerly" with earlier names when the viewer may see them. A service record keeps the destination address as used, which may differ from today's address.

## Person index

Former names and aliases are inputs to matching in the [person index](person-index.md). Matching uses all name rows the matcher may see, not just current names.

## Tests

- Exclusion constraint: two overlapping legal names recorded at the same time are rejected.
- A change, a correction, and a retroactive change each produce the expected rows, and the three queries above return the expected values before and after.
- A trigger test confirms that any `UPDATE` other than closing recorded time fails.
- A restricted former name is absent from every read path for an unauthorized user.
