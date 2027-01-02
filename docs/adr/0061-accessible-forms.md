# 0061. Give every court form a simple layout, and tag its documents

- Status: Accepted
- Date: 2026-12-29
- Extends [ADR 0006](0006-svg-court-forms.md) and [ADR 0032](0032-notices-service-archival-documents-and-signed-orders.md).

## Context

State and local governments must meet WCAG 2.1 AA under the DOJ ADA Title II rule. The automated scan passed on the court forms, but it measures only part of the standard. A review found failures it cannot see:

- A form is drawn as a fixed page. In a narrow or zoomed window the page shrank, so zooming did not enlarge the text (1.4.4) and a phone showed text a few pixels high (1.4.10).
- Section headings were plain text (1.3.1). A required group of checkboxes was marked only by an asterisk that screen readers skip (3.3.2).
- A completed form drew its marks without words, so a screen reader read every option and never said which one was selected (1.1.1).
- Footer notices were cut short, and words joined at line breaks.
- The archival PDF had no tags.

## Decision

1. `internal/forms` renders each form twice from one definition: the court's pages in SVG, and a **simple layout**, one column of HTML that wraps to any width, text size, and spacing.
2. Each answer has one control. The page's script moves it between the layouts, so its answer, label, error, and focus stay with it. Nothing is entered or checked twice.
3. A window narrower than 900 CSS pixels always gets the simple layout. Wider, the reader chooses, and the browser remembers. A page is drawn at full size or not at all. Print is always the court's pages.
4. A filed or issued document names its language and pages, marks its headings, and says in words whether each option is selected.
5. `internal/pdfa` tags the PDF from those same roles: headings, paragraphs, and images with a text alternative, in reading order. Lines and boxes are artifacts. The file still declares PDF/A-2b. It claims neither PDF/A-2a nor PDF/UA until a validator confirms them.

## Consequences

- A new kind of field needs a place in both layouts. `TestSimpleLayoutIsTheWholeForm` fails when a control has none.
- Documents drawn on request from their `.form` get these changes at once. Archival PDFs already stored are immutable and stay untagged. A person who needs an accessible copy of one can open the document itself.
- PDFs that filers attach are stored as received and may not be accessible.
- Automated tests do not replace a manual screen-reader test of each release.
