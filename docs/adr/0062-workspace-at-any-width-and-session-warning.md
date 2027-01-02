# 0062. Show one pane at a time in narrow windows, and warn before a session ends

- Status: Accepted
- Date: 2026-12-29

## Context

WCAG 2.1 AA, which the DOJ ADA Title II rule requires, asks that a page work at 200% zoom and at 320 CSS pixels without sideways scrolling (1.4.4, 1.4.10), that a user be warned before a time limit and be able to extend it (2.2.1), and that headings be marked as headings (1.3.1). The workspace drew fixed panes side by side in a window that did not scroll. At 200% zoom on a 1440-pixel screen, most views ran off the edge and could not be reached. Sessions ended after 30 idle minutes with no warning, and the filing page then deleted the filer's draft. Refusals disappeared after four seconds, cut to one line.

## Decision

1. **One pane at a time.** In a window under 960 pixels wide or 420 high, a view shows one of its panes. Choosing an item with a click, Enter, or Space opens the next pane, and a button leads back. Arrow keys only move the selection. Focus follows the pane. A wider window is unchanged.
2. **The page scrolls as a whole** in such a window. The menu bar, command bars, and status bar wrap. The overlay that holds menus and dialogs grows with the page, so one taller than the window can be scrolled.
3. **Text wraps instead of being cut** in a narrow detail pane, report, or dashboard tile. In any window, a table whose columns do not fit its card is drawn as one short list per row. A week without room for its columns is a list by day.
4. **A warning two minutes before a session ends**, on the workspace, the forms and order pages, and the attorney offices' page. It offers to stay signed in. `GET /auth/session` says when the session ends without extending it, and `POST /auth/session` restarts the idle limit. Near the absolute limit, which no one can extend, the warning offers a new sign-in instead. The limits themselves do not change.
5. **When a session has ended, the page is covered**, since it may be on a shared workstation.
6. **A filing draft outlasts a session that ran out.** It stays in that browser tab's session storage, tied to the user, and returns only when the same person signs in there. Signing out, or anyone else signing in, deletes it.
7. **A message the user must act on stays** until dismissed, with its button or Escape: refusals, failures, and notices. It is shown in full. Progress and success still pass by themselves.
8. **Headings.** Each view has one level 1 heading. Panes, records, and tiles are level 2, and sections level 3.

## Consequences

- New pane types and overlays must work at 320 pixels. `TestWorkspaceReflows` opens each view the sample clerk and judge see, at two sizes, and fails on anything past an edge.
- List rows still shorten long text, as they do in a wide window. The record's own pane shows it in full.
- Until the tab closes, answers of a filer who walked away can be read from the browser's storage by someone with its developer tools. A court that does not accept this must lock its workstations, or supersede point 6.
