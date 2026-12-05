# Court calendars and deadlines

Wrong due dates destroy a court's trust in a system quickly. Deadline calculation is a standalone Go package (`internal/calendar`) with no database access, and every result can be explained and recomputed. This implements domain rule 4, "Preserve the court's clock".

## Court calendars

A **court calendar** is versioned configuration in the state's configuration pack. Each version has:

- the court's IANA time zone, such as `America/Chicago`;
- weekly closed days;
- holidays, with the authority for each;
- the effective interval of the version.

**Closures** (weather, emergencies, system outages) are not calendar edits. They are recorded by an audited event with the closure interval, scope (court, location, or filing channel), and authority. Each closure creates a new calendar version effective from its start.

## Calculation

A calculation takes a trigger date or instant, an offset, a counting method, a roll rule, and a calendar version. It returns the due date or instant plus a trace.

- **Counting methods:** calendar days, court days, months, and years. Month arithmetic clamps to the last day of a short month (January 31 plus one month is February 28 or 29).
- **Roll rules:** none, next court day, or previous court day.
- **Due at a time:** obligations due at a time of day (such as an e-filing cutoff) are kept as instants in the court's zone. Date-only obligations stay local dates.
- **Trace:** each result records the inputs, calendar version, rule version, and every day skipped and why. The trace is stored with the deadline.

## Changes after a deadline exists

- An order that extends, suspends, or tolls a deadline creates a new calculation. The original remains on record.
- When a new calendar version or closure affects existing deadlines, the engine finds them, recalculates, and records each change with the cause. It never silently rewrites a due date.
- Recalculation produces a list for clerk review when the court's policy requires it.

## Testing

- Table-driven tests for every counting method and roll rule.
- Boundary cases: month ends, leap days, daylight-saving transitions, a holiday on a weekend, a closure that starts mid-day, consecutive closed days.
- Property tests: rolling forward never returns a closed day, and adding court days is monotonic.
- Every rule in the pilot court's configuration pack has scenario tests with dates checked by court staff.
