#!/usr/bin/env bash
# Runs the app as a local web server, for development in a browser only: the
# whole API is open to anyone who can reach localhost.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

[[ -d frontend/node_modules ]] || PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix frontend ci --no-audit --no-fund
npm --prefix frontend run build

SSHDECK_APP_DIR="${SSHDECK_APP_DIR:-$PWD/.tools/dev-data}" CGO_ENABLED=0 go run -tags server .
