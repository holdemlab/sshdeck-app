#!/usr/bin/env bash
# Builds the Linux desktop app into bin/sshdeck-app.
#
#   [VERSION=X.Y.Z] scripts/build-linux.sh
#
# Without VERSION the build reports the version in the source.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

ldflags="-w -s"
if [[ -n ${VERSION:-} ]]; then
  if [[ ! $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "usage: [VERSION=X.Y.Z] $0" >&2
    exit 2
  fi
  ldflags+=" -X github.com/holdemlab/sshdeck-app/internal/app.Version=$VERSION"
fi

if [[ -f frontend/package-lock.json ]]; then
  PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix frontend ci --no-audit --no-fund
else
  PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix frontend install --no-audit --no-fund
fi
npm --prefix frontend run build

go build -tags production -trimpath -buildvcs=false -ldflags="$ldflags" -o bin/sshdeck-app .
echo "built bin/sshdeck-app"
