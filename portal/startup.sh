#!/usr/bin/env bash
# Local development: start Postgres, build the UI, and run the portal in dev mode.
# Dev mode uses well-known local credentials and a 2FA bypass — local use only.
set -euo pipefail
cd "$(dirname "$0")"

docker compose up -d --wait postgres

[ -d ui/node_modules ] || npm --prefix ui ci
npm --prefix ui run build

echo "Portal: http://localhost:${PORT:-9500}  (admin@kintsugi.local / kintsugi-dev / code 000000)"
KINTSUGI_DEV_MODE=true DEV_BYPASS_2FA=true exec go run ./cmd/server
