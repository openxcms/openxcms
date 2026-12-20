# Brand source files

Every generated page (the home page, clerk workspace, court forms and order pages, public portal, and demo) embeds `logo.svg`, drawn at 24×24 unless a page sizes it. It follows the seven-lobed outline of `logo-source.png` three times: a blue-to-teal outline with a faint fill, an inner lobe at 60%, and a teal core at 28%, as in the home page's hero.

Its colors are CSS custom properties with dark-theme defaults: `--logo-hi` (#9ec5ff), `--logo-mid` (#6aa8ff), and `--logo-core` (#7ee0c3). A light theme sets darker values on `.product-logo` so the mark keeps its contrast.

## GitHub images

`github/` holds the images for the project's GitHub pages, made from the flower artwork (`flower.png`, 626×630):

- `org-avatar.png` (626×626): the openxcms organization's profile picture, a centered square crop. Set it under the organization's settings, Profile picture; only an organization owner can.
- `repo-social-preview.png` (1280×640): the repository's social preview, the flower centered with the sides filled from its own background. Set it under the repository's Settings, Social preview; a repository admin can.

GitHub has no API for either image, so both are uploaded in the web UI.
