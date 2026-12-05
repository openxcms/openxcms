# State court legal forms

This research collection contains SVG renditions of 118 blank official forms across the five OpenXCMS practice areas and shared court procedures. The [form catalog](catalog.md) links each set of local SVG pages to its fictional completed example, official listing, and source PDF and records the date shown by the issuing court. The collection was retrieved December 4–5, 2026. Check the issuing court's listing for revisions before relying on a form.

| Folder | Forms | Workflows illustrated |
| --- | ---: | --- |
| [Criminal](criminal/) | 13 | Plea and waiver, restitution, protective orders and termination, determinate and indeterminate sentencing, post-conviction dismissal, appeal |
| [Civil](civil/) | 22 | Complaint and answer, summons and service, default, dismissal, small claims, eviction, judgments, appeals, enforcement and satisfaction, name changes |
| [Family](family/) | 22 | Dissolution, parentage, custody, financial disclosure, adoption orders, parentage judgments, support withholding, domestic violence restraining orders |
| [Probate](probate/) | 16 | Estate opening, appointment and letters, notice, inventory, creditor claim decisions, spousal property orders, discharge |
| [Guardianship and conservatorship](guardianship-conservatorship/) | 37 | Minor and temporary guardianship, conservatorship, confidential screening and capacity assessment, appointment and letters, court investigations, medical-consent orders, reporting, accounting, transfer orders, termination and discharge, supported decision-making |
| [Shared](shared/) | 8 | Fee waivers, declarations, disability accommodations, media access, subpoenas |

## Sources

- [California Judicial Council forms by category](https://selfhelp.courts.ca.gov/find-forms/all-by-category) provides the core examples in every folder. Individual form pages also link to available translations.
- [Washington Courts guardianship, conservatorship, and other protective arrangement forms](https://www.courts.wa.gov/forms/?fa=forms.contribute&formID=139) provides examples of conservatorship inventory, planning, substantial-change reporting, interstate transfer, and supported decision-making.
- [Massachusetts Probate and Family Court guardianship and conservatorship forms](https://www.mass.gov/lists/probate-and-family-court-forms-for-guardianship-and-conservatorship) and [New York Courts Family Court forms](https://www.nycourts.gov/family-forms) are additional official catalogs for comparative research.

## Selection

Keep one set of SVG pages for each selected form and use one copy of a form that spans multiple practice areas. Keep related forms when they record different legal acts. A petition requests relief, an order records the court's decision, and letters evidence the resulting authority. Keep variants when they show a distinct procedure, such as an eviction answer alongside a contract answer, or a civil restraining order alongside a criminal protective order. A Washington conservatorship inventory and a California decedent-estate inventory concern different fiduciary proceedings.

The collection uses English source forms and links to the court's catalog for other formats and translations. These copies are research references.

## Demo renditions

Each form also has a demo rendition in [definitions/forms](../../../definitions/forms/), coded as its directory here (such as `ca-gc-310.form.yaml`), which the engine fills, files, issues, and draws ([ADR 0034](../../adr/0034-demo-renditions-of-official-court-forms.md)). A rendition holds the legal facts OPEN x CMS tracks, not every box of the official form, names a fictional county court, and says on every page that it is not the official form. The demo's forms page at `/try/forms/` offers the renditions in packets by use case and draws each fictional example below.

## PDF to SVG conversion

Each form has its own directory with one SVG per source page, numbered in reading order. These are static visual renditions. Interactive PDF fields, signatures, accessibility tags, and other PDF behaviors require the official source.

From the repository root, run the following with Poppler tools (`pdfinfo`, `pdftotext`, and `pdftocairo`) and `xmllint` installed.

```sh
scripts/convert-legal-forms.sh path/to/form.pdf
scripts/convert-legal-forms.sh --remove-originals path/to/form.pdf
```

The script checks the source page count, renders and validates each SVG, and publishes each completed form directory. It rejects differing existing output and checks for the standard XFA fallback message. With `--remove-originals`, it removes the input PDFs only after every form in the invocation passes. Use the same Poppler version when comparing previously generated output.

Run `sha256sum -c SHA256SUMS` from this folder to verify the local SVGs. `SOURCE-PDF-SHA256SUMS` records the digests of the original downloads for provenance.
