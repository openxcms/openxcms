# 0016. Public pages have their own generators and read only the public projection

- Status: Accepted
- Date: 2026-12-02

## Context

[ADR 0012](0012-declarative-ui-spec.md) generates the staff workspace from a UI spec: an icon rail, a menu bar, and nav, list, and reading panes drawn in SVG. Pages for the public do not fit that shell. Filers fill in court forms ([ADR 0006](0006-svg-court-forms.md)), and anyone may search the court's public records on a portal shaped like a web search engine: a search box with suggestions, a results list, and one record per page. These pages must work for people who have never seen the system, on phones, with screen readers, and without signing in.

The [public view](../sealing-and-public-access.md#public-view) rules apply to the portal: it reads a separate public projection, records are confidential by default, and public search must not reveal that a restricted record exists. Protective orders need particular care. Federal law (18 U.S.C. § 2265(d)(3)) bars publishing information on the internet that is likely to reveal the identity or location of a protected party.

## Decision

- **Public pages are not workspace specs.** Each kind of public page has a small generator with its own YAML spec, schema checks at generation, and a runtime without a framework: `cmd/formgen` (court forms), `cmd/portalgen` (the public portal, `ui/portal/portal.yaml`), and `cmd/demogen` (the development demo start page). They are HTML with native controls, use the workspace's dark tokens and brand mark, and take their text from catalogs keyed by English text. ADR 0012 still governs the staff workspace.
- **The portal reads only the public API** (`/api/v1/public/…`, [contract](../../schemas/public.openapi.yaml), [schema](../../schemas/public.v1.schema.json)). It needs no session, and it ignores any session it is sent. Every response comes from the **public projection**, a read model built from committed data. The projection holds only the fields the court's publication policy discloses, and every object in the contract is closed (`additionalProperties: false`).
- **The policy is configuration.** By default, criminal, civil, and probate cases are public, unless a case is marked confidential. Family, juvenile, and guardianship and conservatorship cases are not. A record that is not published answers 404, exactly like a record that does not exist, and it is absent from search, from party case lists, and from hearing lists.
- **Protective orders are published as status only:** the order number, the kind of order, the status, the issue and expiry dates, and the county. The portal never shows an order's parties, its case, or the case number.

## Consequences

- The workspace generator stays focused on staff screens. Each public generator is small, and a change to one cannot break the workspace.
- Brand tokens and some runtime code (date formatting, search suggestions) are repeated across the generators. Move them to a shared package when a third copy appears.
- In production, the public projection is built from the outbox and refreshed as commands commit. Sealing a record removes it from the projection in the same way as from every other read path. The development server builds its projection once, from generated data.
- A court that publishes more, such as guardianship case status, changes its policy configuration, not code.
