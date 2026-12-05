# Brand source files

Every generated page (the home page, clerk workspace, court forms and order pages, public portal, and demo) embeds `logo.svg`, drawn at 24×24 unless a page sizes it. It follows the seven-lobed outline of `logo-source.png` three times: a blue-to-teal outline with a faint fill, an inner lobe at 60%, and a teal core at 28%, as in the home page's hero.

Its colors are CSS custom properties with dark-theme defaults: `--logo-hi` (#9ec5ff), `--logo-mid` (#6aa8ff), and `--logo-core` (#7ee0c3). A light theme sets darker values on `.product-logo` so the mark keeps its contrast.
