#!/usr/bin/env bash
# One-time setup on the development host: installs the development
# databases, command processor, delivery worker, API, development server, and
# configuration area as services, and the openxcms.org nginx site, which
# serves the static files in ../websites/openxcms, routes /config/ and /data/ to the
# configuration area, routes /counsel/ to the attorney office service, and routes /workspace/api/ to the API (the API
# passes what the write path does not cover to the development server,
# ADR 0024). Run scripts/dev-db.sh create once before this. Rerun after
# changing deploy/dev/.
set -euo pipefail
cd "$(dirname "$0")/.."
# nginx loads sites-enabled; on this host its files are copies, not symlinks.
SITES=(/etc/nginx/sites-available/openxcms.org /etc/nginx/sites-enabled/openxcms.org)

UNITS=(openxcms-dev-db openxcms-devserver openxcms-processor openxcms-delivery openxcms-api openxcms-config openxcms-counsel)
[[ -f /var/lib/openxcms/dev-db.env ]] || { echo "run OPENXCMS_ENV=DEV scripts/dev-db.sh create first" >&2; exit 1; }
for cmd in devserver processor delivery api configsvc counsel olap; do go build -o "bin/$cmd" "./cmd/$cmd"; done
for u in "${UNITS[@]}"; do install -m 0644 "deploy/dev/$u.service" "/etc/systemd/system/$u.service"; done
# The ClickHouse loader is installed but not started: scripts/dev-clickhouse.sh.
install -m 0644 deploy/dev/openxcms-olap.service /etc/systemd/system/openxcms-olap.service
for SITE in "${SITES[@]}"; do install -m 0644 deploy/dev/nginx-openxcms.org.conf "$SITE"; done
nginx -t
systemctl daemon-reload
for u in "${UNITS[@]}"; do systemctl enable "$u.service"; systemctl restart "$u.service"; done
OPENXCMS_ENV=DEV scripts/publish-dev-case-types.sh
systemctl reload nginx
echo "${UNITS[*]} installed; https://openxcms.org/ configured; nginx reloaded"
