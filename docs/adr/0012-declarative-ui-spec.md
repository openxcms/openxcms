# 0012. Generate the UI from a declarative UI spec

- Status: Accepted; public pages (court forms, portal, demo) are generated separately, see [0016](0016-public-pages-and-public-projection.md)
- Date: 2026-12-01

## Context

The front end must be SVG in HTML, CSS, and JavaScript, generated, without a framework. Five practice areas and many court roles each need several screens. Hand-writing each screen in SVG would give inconsistent layouts, keyboard behavior, and accessibility, and would be hard for people and coding agents to change safely.

## Decision

- Each app is described by a YAML **UI spec** (format version 1): menus, rail, views, panes, data sources, templates, and commands. See [UI specification](../ui-specification.md).
- `cmd/uigen` (Go) validates the spec and generates the HTML page with the SVG shell, menus, and command bars, plus a theme stylesheet.
- A small runtime (`natui.js`, `natui.css`, embedded in the generator) loads data from the API, draws nav, list, and detail panes as SVG, and handles selection, menus, shortcuts, splitters, and commands.
- The layout is a dark, desktop-mail-client style: icon rail on the left, text menu bar on top, nav, list, and reading panes.
- Text is localized at generation time from catalogs keyed by English text.

## Consequences

- A new screen is a few dozen lines of YAML, and a spec error fails at generation, not in the browser.
- Layout, accessibility, and security rules live in one generator and runtime, so fixes apply everywhere.
- Screens that do not fit the three pane types (calendar grids, form entry) need new pane or section types in the format, with a version bump when they are not backward compatible.
- Data-driven drawing happens in JavaScript at run time, because pane contents come from the API.
