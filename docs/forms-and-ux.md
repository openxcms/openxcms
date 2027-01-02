# Forms and user experience

## Generated front end

The front end is generated from case type versions and form definitions, as HTML, CSS, and JavaScript with SVG for form layouts. It uses native web components and no framework unless one is approved by an ADR. See [ADR 0006](adr/0006-svg-court-forms.md). Court forms, packets, filing, and the documents the court issues are described in [forms](forms.md).

## Legal acceptance of SVG renditions

Many states mandate official statewide forms with exact layouts. Before a form goes into production:

1. Confirm in writing with the court that a rendition generated from SVG is acceptable for filing and for the record.
2. Compare the generated PDF/A with the official form, page by page, with an automated visual diff and a fixed tolerance. Run this check in CI for every form edition.
3. Record the official form's edition and revision date in the form definition.

## Accessibility

All screens and generated forms meet **WCAG 2.1 AA**, which the DOJ ADA Title II rule requires of state and local governments.

- Form input uses native HTML controls with labels, error messages tied to fields, and full keyboard operation. Each invalid answer is described by its line in the error summary until it is fixed.
- **Two layouts.** A court form opens as the court's pages, or in the simple layout: one column that wraps to any width, text size, and spacing ([ADR 0061](adr/0061-accessible-forms.md)). Windows narrower than 900 pixels, and zoomed ones, always get the simple layout.
- **The workspace at any width.** In a window under 960 pixels wide or 420 high, including a zoomed one, a view shows one pane at a time, the bars wrap, and the page scrolls ([ADR 0062](adr/0062-workspace-at-any-width-and-session-warning.md)). `TestWorkspaceReflows` checks the views at 720 and 320 pixels.
- **Finding the way in a case.** The section bar lists the parts of a case with their counts. Alt+G moves to it, and arrow keys choose a part. [User interface requirements](requirements/ui.md) ranks what the screens do and what is still missing.
- **Time limits.** Two minutes before a session ends, the page offers to stay signed in. Refusals, failures, and notices stay until the user dismisses them with the button or Escape.
- **Headings.** Each workspace view has one level 1 heading, with panes, records, and tiles at level 2 and sections at level 3.
- **Names.** A control's accessible name holds the words it shows, in their order, so that speech input users can say what they see. Add what only a picture shows after them. `TestNamesHoldWhatIsShown` checks this.
- Automated checks (axe-core) run in the end-to-end tests. `TestEveryFormIsAccessible` scans every packet in both layouts. They catch only part of the problems, so each release also gets a manual screen-reader test of the main paths.
- Issued documents, and the PDF/A copies made from them, mark their headings and say in words whether each option is selected. PDF/A copies made before ADR 0061 are untagged.
- **Dark and light themes.** The court forms page and the judges' order page follow the theme the user chose in the workspace (View ▸ Light or dark theme, or the theme toggle at the bottom of the rail, kept in the browser as `openxcms.theme`), and offer the same toggle in their own top bar. The demo start page and the public portal follow the same choice. Without a choice they all start dark, like the workspace. The fillable forms change with the page: dark paper with light ink in the dark theme, white paper with dark ink in the light theme. Printing always gives white paper. `TestFormThemeContrast` checks every text color at 4.5:1 and every line, outline, and focus ring at 3:1 against the backgrounds they are drawn on, in both themes and in print; the end-to-end test runs axe-core on an open packet in each theme.
- **Issued and filed documents stay paper.** A filed or issued document (`.form` drawn as a standalone SVG) is the court's rendition and the source of its PDF/A copy, so it is always dark ink on white, whatever the theme.

## Language and self-represented litigants

Most people in family, probate, and guardianship cases have no lawyer.

- Internationalization from the first screen: every label, message, notice, and form instruction comes from translation catalogs. Spanish is required for the pilot. The court decides which other languages to add.
- A notice or form in another language records which language version the recipient received.
- Public text is written in plain language and reviewed with the court's self-help center.
- Error messages explain what to do next, not only what went wrong.

## Performance budgets

Clerks enter minutes live in court. These budgets are measured at the 95th percentile on the pilot court's network:

| Interaction | Budget |
| --- | --- |
| Read API response | 200 ms |
| Command outcome delivered over the websocket | 1 s |
| Case or docket screen fully usable | 1.5 s |
| Reading your own write after a command (replica wait) | 500 ms |

## Unreliable networks

Courtroom networks drop. A draft that is being entered (a minute entry, a form) is kept in the browser until its command outcome arrives, and the websocket reconnects and resumes. A command is never sent twice with different request IDs: retrying after a reconnect reuses the original request ID, so the processor discards the duplicate.
