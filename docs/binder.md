# Documentation binder

The binder is a dashboard of the project's documents: tiles in groups, with search, that open each document rendered in place. It is a **static, read-only site** at https://openxcms.org/docs/. There is no service, no sign-in, and nothing on the page writes anywhere. Groups can be moved and resized, and each browser keeps its own arrangement.

## Parts

| Part | What it is |
| --- | --- |
| `docs/binder.json` | The catalog: branding, groups, and tiles, plus the library of tile drawings. |
| `internal/binder/web/` | The page (`index.html`) and its styles. |
| `internal/binder` | The builder. It embeds the page, checks the catalog, and writes the site. |
| `cmd/binder` | The command: `binder -root . -catalog docs/binder.json -out ../websites/openxcms/docs`. `-check` validates the catalog. |

## The site

`binder -out <dir>` writes:

| File | What it is |
| --- | --- |
| `index.html`, `styles.css` | The page. |
| `data.json` | The catalog, byte for byte. |
| `files/<path>.txt` | A copy of each Markdown, HTML, Text, or JSON document the catalog lists. The added `.txt` makes any web server send it as plain text, and keeps it from being refused for its name, such as `AGENTS.md`. |
| `files/<path>` | A copy of each image (`.svg` or `.png`), under its own name. |

Only the documents the catalog lists are copied, so the site holds no other file of the repository. A rebuild replaces `files/` whole, so a document dropped from the catalog disappears. The page sets its own content security policy in a `<meta>` tag, because a static server sends no headers for it.

`scripts/deploy-dev.sh` builds the site into `../websites/openxcms/docs` (`DOCS_DEST`), which the development host's web server serves as static files. To publish a catalog or document change, rebuild: `go run ./cmd/binder -out ../websites/openxcms/docs`.

## Reading a document

A tile opens its document as a view:

- Markdown is rendered;
- HTML is drawn in place, keeping only safe elements (see below);
- JSON is shown as a tree;
- Text is shown as text.

There are no View or Text tabs. The toolbar holds **Search document…**, on the left, and the document's path and filename. Searching marks the matches in the view.

## Large groups

A group of more than ten tiles shows them collapsed: one line each, with only the title. A title that does not fit ends in an ellipsis, and the tooltip has all of it with the description. This holds for an opened `Group` tile too, and for the [data binder](data-area.md) and the [configuration area](configuration-area.md), which share the rule in `styles.css`. A search that leaves ten or fewer tiles in a group shows those in full. Where a group has an even number of columns, a collapsed tile spans two of them. A narrow page shows a group in fewer columns than it was given, down to two.

## Moving and resizing groups

Hover over a group to show two handles. The bar on the top edge moves the group, and the corner at the bottom right resizes it, one tile column at a time. Other groups make way and settle upward. Escape cancels a drag. Arranging is off while a search or an opened group shows a subset.

The arrangement is kept **in this browser** (`localStorage`, key `openxcms-binder-layout`), by group label, as `{"x", "y", "columns"}`. It is laid over the catalog's own `layout` values, so another browser, or this one after clearing its site data, sees the catalog's arrangement. A group with neither takes the next place in reading order. To change the arrangement everyone starts from, edit the groups' `layout` in `binder.json` and rebuild.

## The catalog

Each group has a `label`, an optional `footer`, and `tiles`. A tile has a `title`, a `type`, a `filename` relative to the repository, a `description`, and `tags` for search. The page replaces the title with the document's first heading when it loads. A tile may name a drawing from `thumbnails` (`"thumbnail": "compass"`). Without one it gets the first unused drawing, counting from a hash of its title.

A link in a Markdown document to another document is resolved against the linking document's folder. If the catalog lists that file, the link opens it in the binder, as its tile does. A relative link to a file the catalog does not list, such as a schema or source file, is shown as dotted-underlined text rather than a link that would fail.

Types:

- `Markdown`: rendered;
- `HTML`: an `.html` page drawn in place. Only headings, paragraphs, lists, tables, links, code, figures, and inline SVG drawing elements are copied into the view, with their drawing attributes. Scripts, styles, forms, frames, event handlers, and `style` attributes are dropped, and a `url()` may only name a fragment, such as an SVG marker. Links resolve as in Markdown. The tile's title is the page's first `<h1>`;
- `Text`: shown as plain text, such as a YAML definition;
- `JSON`: shown as text or as a tree, such as a role file.
- `Image`: an `.svg` or `.png` shown in place. An optional `alt` gives its text alternative; without one, the description is used.
- `Link`: a tile that opens another part of this site instead of a document. It has an `href` and no `filename`. The `href` is a relative address of one folder beside the binder's, such as `../config/`, never an outside address. The **Data** tile opens the [data binder](data-area.md) for staff. The **Configuration** group is one such tile: it opens the [configuration area](configuration-area.md), which shows the deployment's databases and integrations and the court's configuration files, such as its roles and form packets.

- `Group`: a tile that opens tiles of its own. It has a `title`, a `description`, and `tiles`, and groups nest once.

A tile can also be a **reference**: `{"ref": "docs/roadmap.md", "description": "…"}`. It shows the document that another tile lists, with that tile's title, type, drawing and tags, under its own description. It has no title, type or file of its own. Each document has exactly one tile that lists it, so its title and file are kept in one place and it is copied once.

**Practice areas** gathers the documents by area of law: criminal and traffic, civil, family and juvenile, probate, guardianship and conservatorship, and what all of them share. Each area starts with its requirements. Its other tiles are references, with a description that says why the document matters there, or the area's own case type definitions. When you add a document about one practice, list it once and refer to it from its area.

**Sources** has a page for each source of the requirements, with every requirement that cites it. `go run ./cmd/sourcegen` writes the pages into `docs/requirements/sources/` from the requirement documents and `docs/requirements/sources.yaml`; run it after changing either, and add a tile for a new source. The group ends with references to the research material that no requirement cites directly.

A document with diagrams is an HTML page with the diagrams inline as SVG, such as [the architecture](architecture.html), not Markdown with image links and a text copy of each picture. Write its SVG with presentation attributes (`fill`, `stroke`, `font-size`), not a `<style>` element or `class`, and prefix its `id`s so two diagrams on one page do not collide. Each diagram's `<title>` and `<desc>` are its text alternative.

`binder -check` refuses a catalog with any other type, a document listed by two tiles, a reference to a document no tile lists, groups nested more than once, a `Link` tile whose `href` is not of the form `../<folder>/` or that names a file, an `href` on any other tile, an `Image` tile that names anything but an `.svg` or `.png`, an `HTML` tile that names anything but an `.html` file, or a filename that is absolute, leaves the repository, names a hidden file, or does not exist. The build checks the catalog the same way, and also refuses a folder or a file over 4 MiB. Add a tile when you add a document, and run `-check`.

## Running it

```sh
go run ./cmd/binder -check
go run ./cmd/binder -out /tmp/docs && (cd /tmp/docs && python3 -m http.server 8000)   # http://127.0.0.1:8000/
```

## Tests

- `internal/binder`:
  - the catalog in the repository is valid, and the build has a byte-for-byte copy of every document it lists, where the page asks for it, and no other file;
  - a rebuild leaves nothing of an older catalog behind;
  - a bad catalog is refused, including a `Link` tile to an outside, rooted, or `javascript:` address;
  - Data and Configuration each have one link tile and no footer. Their links open `../data/` and `../config/` respectively.
  - the page sends nothing to a server, has no sign-in, tabs, or absolute addresses, and puts its search box left of the path.
- `internal/sources`: the source pages match the requirement documents, every requirement is on at least one page, every page has a tile in Sources, and a code that `sources.yaml` does not list is refused.
- `tests/e2e/binder_test.go`, against the built site served as static files at `/docs/`:
  - the binder opens without signing in, shows the groups, searches, and opens a document rendered and read-only, with no tabs and its search box left of its path;
  - the Configuration group holds one tile, a link to `../config/`;
  - searching the document marks a match;
  - a link in the ADR index opens ADR 0005 in the binder, and no link in it leads outside the binder;
  - the architecture page, an HTML tile, shows its diagrams inline, drops what is not allowed, and opens a linked ADR in the binder;
  - a group of more than ten tiles is collapsed to titles, and a smaller one is not; a phone shows no tile off the page; a source's page opens by keyboard and links to the requirement's document;
  - axe-core scans each of these.
  - With the mouse, a group is resized by its corner and another moved to the top by its bar. Both are kept in the browser and survive a reload; a separate browser sees the catalog's arrangement.
