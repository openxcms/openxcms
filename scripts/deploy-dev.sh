#!/usr/bin/env bash
# Deploy OPEN x CMS for development testing at https://openxcms.org/.
#
#  - runs the tests (OPENXCMS_ENV=DEV),
#  - generates the home page into ../websites/openxcms (https://openxcms.org/, cmd/splashgen),
#    with Try it, Documentation, and Download,
#  - generates the demo start page into its try/ directory (https://openxcms.org/try/),
#    with a tile per development user, Forms, and the public portal,
#  - generates the UI into ../websites/openxcms/workspace, talking to the API at /workspace/api,
#  - generates the court forms page into its forms/ directory (New filing opens it),
#    and the judges' order page into its orders/ directory,
#  - generates the public portal into its portal/ directory (https://openxcms.org/workspace/portal/),
#  - builds the documentation binder into ../websites/openxcms/docs (https://openxcms.org/docs/),
#  - applies new database migrations, builds the development server, processor,
#    delivery worker, and API, restarts their services if they are installed,
#    and publishes the example case types (scripts/publish-dev-case-types.sh).
#
# Set PREVIEW=1 for a static build with preview data and simulated commands (no server).
# Set DOWNLOAD_HREF to the source repository once it is public; until then
# Download goes to the home page's own download section.
# In the workspace, forms, orders, and portal pages, the logo and product name
# link to the demo start page at /try/; its logo links to the home page.
set -euo pipefail
cd "$(dirname "$0")/.."

SITE="${1:-../websites/openxcms}"        # the site root, served at https://openxcms.org/
DEST="$SITE/workspace"
DOCS_DEST="$SITE/docs"
HOME_HREF="${HOME_HREF:-/try/}"         # where the workspace, forms, orders, and portal logos lead
export OPENXCMS_ENV="${OPENXCMS_ENV:-DEV}"   # DEV runs the tests and builds development features (user switcher)

go test ./...

args=(-spec ui/specs/clerk.ui.yaml -roles ui/roles/clerk.roles.json -home-href "$HOME_HREF" -assets ui/assets -out "$DEST")
if [[ "${PREVIEW:-}" == 1 ]]; then
  args+=(-preview ui/preview/clerk.preview.json)
else
  args+=(-api-base /workspace)
fi
go run ./cmd/uigen "${args[@]}"

forms_args=(-out "$DEST/forms" -home-href "$HOME_HREF")
[[ "${PREVIEW:-}" == 1 ]] || forms_args+=(-api-base /workspace)
go run ./cmd/formgen "${forms_args[@]}"
# The judges' order page: sign an order for the case the workspace names.
orders_args=(-orders -out "$DEST/orders" -home-href "$HOME_HREF")
[[ "${PREVIEW:-}" == 1 ]] || orders_args+=(-api-base /workspace)
go run ./cmd/formgen "${orders_args[@]}"

portal_args=(-out "$DEST/portal" -home-href "$HOME_HREF")
[[ "${PREVIEW:-}" == 1 ]] || portal_args+=(-api-base /workspace)
go run ./cmd/portalgen "${portal_args[@]}"

# The judges' bench (ADR 0065), a page of the workspace.
go run ./cmd/benchgen -out "$DEST/bench" -home-href "$HOME_HREF"

# The documentation binder: a static, read-only site at /docs/.
go run ./cmd/binder -out "$DOCS_DEST"

# The home page at the site root, and the demo start page (Try it) at /try/.
go run ./cmd/splashgen -out "$SITE" -try-href /try/ -docs-href /docs/ -download-href "${DOWNLOAD_HREF:-}"
go run ./cmd/demogen -out "$SITE/try" -workspace-href /workspace/ -forms-href /workspace/forms/ -home-href /
# The demo used to be the site root: remove what it left there (nginx redirects /forms/).
rm -rf "$SITE/forms" "$SITE/demo.css"

[[ -f /var/lib/openxcms/dev-db.env ]] && scripts/dev-db.sh migrate
for cmd in devserver processor delivery api configsvc counsel olap; do go build -o "bin/$cmd" "./cmd/$cmd"; done
if systemctl list-unit-files openxcms-api.service >/dev/null 2>&1; then
  for u in openxcms-devserver openxcms-processor openxcms-delivery openxcms-api; do systemctl restart "$u.service"; done
  echo "Restarted openxcms-devserver, openxcms-processor, openxcms-delivery, and openxcms-api"
  if systemctl list-unit-files openxcms-config.service >/dev/null 2>&1; then
    systemctl restart openxcms-config.service && echo "Restarted openxcms-config"
  else
    echo "The configuration area is not installed: rerun scripts/install-dev-service.sh"
  fi
  if systemctl cat openxcms-counsel.service >/dev/null 2>&1; then
    systemctl restart openxcms-counsel.service && echo "Restarted openxcms-counsel"
  else
    echo "The attorney office service is not installed: rerun scripts/install-dev-service.sh"
  fi
  scripts/publish-dev-case-types.sh
  if systemctl is-active --quiet openxcms-olap.service; then systemctl restart openxcms-olap.service; fi
else
  echo "The services are not installed: run scripts/install-dev-service.sh once"
fi
echo "Deployed to $SITE (https://openxcms.org/): the home page at /, the demo at /try/, the workspace at /workspace/, the docs at /docs/, the configuration area at /config/, the data binder at /data/, and the attorney office at /counsel/"
