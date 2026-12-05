# Fictional completed forms

The [catalog](../catalog.md) pairs each set of reference SVG pages with one
fictional completed form. The examples follow the OpenXCMS
[completed-form schema](../../../../schemas/completed-form.v1.schema.json).
All names, events, case numbers, and transaction IDs are invented.

The `name` matches the reference SVG directory. Version 1 identifies the
example's research mapping. The court's publication date appears separately
in the catalog. Field IDs and checkbox values describe the sampled answers
for each form and serve as fixture keys for this collection.

The reference SVGs are static page renditions. Each example is a `.form`
document of the demo rendition with the same name and edition in
[definitions/forms](../../../../definitions/forms/)
([ADR 0034](../../../adr/0034-demo-renditions-of-official-court-forms.md)),
so `go run ./cmd/formgen -show <example>.form` draws it as SVG, and the demo's
forms page lists each one drawn.
