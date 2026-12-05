# 0034. Define demo renditions of the researched official court forms

- Status: Accepted
- Date: 2026-12-04
- Amends: [ADR 0010](0010-state-configuration-packs.md), for the forms in the [legal forms research collection](../research/legal-forms/README.md) only

## Context

The [legal forms research collection](../research/legal-forms/README.md) holds 96 official California and Washington court forms as static SVG page images, one fictional completed `.form` example each. They cover all five practice areas. The forms engine could draw none of them, because ADR 0010 limits this repository to fictional form definitions that do not imitate a real court. The demo showed only ten fictional forms, so it gave no picture of how the engine handles the range of real filings: petitions and responses, declarations, orders, letters, judgments, writs, subpoenas, and notices.

## Decision

- **Every form in the collection has a form definition** in `definitions/forms`, with the collection's name as its code (such as `CA-GC-310`) and edition 1. That is the name and version of its fictional example, so the example opens as a drawn `.form` document.
- **A definition is a demo rendition, not the official form.** It holds the legal facts OPEN x CMS tracks for the form (the fields of its example, plus what packets need to share), not every box of the official layout. Its court is the fictional County of Riverbend in that state. Every page's footer says that it is a demo rendition, that it is not the official form and must not be filed, and where to get the official form.
- **Packets group the forms by use case**, as a filer would meet them: forms filed together, with the court's documents under `issues`. Orders and judgments with no filing form in the collection are court order packets that the judge signs on the order page. The demo's forms page offers every filing packet and lists all 96 forms, each drawn as its fictional completed example.
- **Field text is translated** like every other form, through `ui/i18n/es.json`.
- **Everything else in ADR 0010 stands.** A court's real configuration (its case types, forms with full layouts, fees, calendars, and code lists) belongs in its state's configuration pack. These renditions are test and demo data for the engine and never a court's configuration.

## Consequences

- The engine is exercised by 96 more forms and 66 more packets: different captions, court-use fields, money checks, confidential forms, shared answers across packets, and documents the court issues. `internal/forms` tests that every example fits its definition and draws.
- The filing page and the demo's forms page are larger.
- The renditions name real form numbers and their publishers. The fictional court, the footer notice, and the fictional answers keep them from passing as official forms, but a change to an official form does not reach its rendition. The research catalog's dates show which edition each rendition follows.
- A state's configuration pack may start from these definitions, but must replace them with complete, court-approved definitions of its own.
