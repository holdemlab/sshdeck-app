#!/usr/bin/env bash
# Installs the wails3 CLI into the project (optional: "wails3 doctor").
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

GOBIN="$PWD/.tools/bin" go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
