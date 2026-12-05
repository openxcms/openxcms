# Data conversion

Every court that adopts this system brings years of records from a legacy system. California's State Auditor identified conversion as a central risk in CCMS V4. Conversion is therefore designed from the first release, not left to the end. See the [CCMS V4 dossier](research/california-ccms-v4/README.md).

## Principles

1. **Preserve provenance.** Every converted record keeps its source system, source identifiers, extract identifier, and extract time. Legacy case numbers become aliases on the case, scoped to their issuing series.
2. **Do not invent history.** Converted records are entered by a `conversion` event type. Imported events keep their original dates but are marked as converted. They do not claim to have passed this system's guards.
3. **Keep original values.** Legacy codes are kept as received and mapped to the court's adopted codes through a versioned mapping. A value with no mapping goes to a reconciliation queue instead of being guessed.
4. **Go through the engine.** Converted data enters through the queue and the command processor, like every other write, in batches. No script writes to the primary directly.
5. **Reconcile before go-live.** Conversion is accepted only when the reconciliation report agrees with the legacy system.

## Pipeline

| Stage | What happens |
| --- | --- |
| Extract | The court provides an extract. Its files are stored immutably with a digest. |
| Stage | The extract is loaded into a staging schema in a separate database, never the primary. |
| Map | Versioned mappings translate codes, roles, case types, and statuses. Unmapped values are listed. |
| Validate | Every staged case is checked: required participants present, dates in order, docket entries numbered, balances adding up. |
| Load | Each case becomes a batch of `conversion` commands, partitioned by case like any other commands. |
| Reconcile | The report compares legacy and converted totals per court and case type: cases, open cases, docket entries, open deadlines, appointments in effect, balances owed. |

## Documents

Legacy documents are imported as `DocumentVersion`s with their original bytes and a digest computed at extract time. A document whose bytes do not match its recorded digest is flagged, not repaired.

## Rehearsal

Run the full conversion against production-sized extracts at least three times before go-live. Time each run, because the go-live window depends on it. Keep the reconciliation reports as part of the court's acceptance record.
