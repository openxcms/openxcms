# 0006. Define court-generated forms in SVG; accept filed documents as received

- Status: Accepted
- Date: 2026-12-01

## Context

The project requires forms in SVG, with PDF produced only from SVG. Taken literally, that would reject the PDFs attorneys file, which many states' e-filing rules require. Form fields built only from SVG elements are hard to make accessible, and state and local governments must meet WCAG 2.1 AA under the DOJ ADA Title II rule. SVG also has no reliable text wrapping or page breaks.

## Decision

- Court-generated forms and templates are defined in SVG. Each `FormDefinition` generates its SVG layout and its HTML input screen.
- Input uses native HTML form controls. Output is rendered from the SVG, and archival copies are produced as PDF/A from that SVG.
- Overflowing text is laid out and paginated server-side in Go.
- Documents that filers submit are accepted in the formats court policy allows and stored as received.

## Consequences

- One source definition drives screen, print, and archive renditions.
- Statewide mandated forms must be reproduced faithfully. See [forms and user experience](../forms-and-ux.md) for the legal-acceptance check and pixel comparison.
- A PDF/A renderer from SVG must be chosen or built in Go.
