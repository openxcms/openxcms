# 0063. Practice facts on the case page, and tools that stay personal

- Status: Accepted
- Date: 2026-12-29
- Extends [ADR 0012](0012-declarative-ui-spec.md) and [ADR 0018](0018-annotation-databases.md)

## Context

A [review of other courts' screens](../research/ui-examples.md) found needs the workspace did not meet. A criminal case should show its charges and a guardianship its appointments, while the shared code must not know either ([AGENTS.md](../../AGENTS.md)). Staff also need to set a task aside, and to move a whole calendar of hearings.

## Decision

1. **Each practice package gives its own facts.** `domain.View` asks the practice of the case for its records. The API passes them on without reading them, after the role's field rights are applied. The UI spec names the sections, and a section with no records is hidden.
2. **What needs attention is worked out on the server.** Overdue deadlines, hearings with no outcome, the next hearing, and flags come with the case, under the reader's own access.
3. **Setting a task aside is personal.** The day and the note are in the annotation database (`user_task_pause`), written directly. The task keeps its place, its owner, and its due date for everyone else.
4. **A batch is many commands.** Continue all sends one `hearing.continue` for each hearing, and Send reminders one `deadline.remind` for each overdue case, each with its own request ID. One refusal does not undo the others, and the user sees how many failed. There is no bulk command and no bulk update.
5. **Related cases have a limit.** They come from the same party record. A party in more than 25 cases is left out, because a collection company would relate thousands.
6. **Preferences such as docket order stay in the browser.** They hold no case data.

## Consequences

- A new practice adds its facts in its own package and its sections in the spec. The API does not change.
- Moving a full calendar puts one command per case in the queue. The order within each case is kept.
- A task set aside on one device is set aside on all. The docket order is not shared between devices.
- Party records that were never linked do not show as related. The person index remains the place to compare them.
