#!/usr/bin/env bash
# The whole test suite.
#
#   bash scripts/test.sh [all|static|go|web|cross|native|e2e|android|vuln]
#
# One line per lane (PASS, FAIL or SKIP); a log is printed only on failure.
# VERBOSE=1 streams it. UI=skip leaves out the browser tests. "android" and
# "vuln" (needs the network) run only when named. Exit code: 0 passed, 1 failed,
# 2 unknown argument.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

LOGS="$PWD/.test-logs"
SKIPPED=77

lane_static() {
  local unformatted script
  unformatted="$(gofmt -l . 2>/dev/null | grep -v '^frontend/' || true)"
  if [[ -n $unformatted ]]; then
    printf 'gofmt is needed:\n%s\n' "$unformatted"
    return 1
  fi
  go mod tidy -diff
  for script in scripts/*.sh; do
    [[ $script == scripts/auto-tag.sh ]] || bash -n "$script"
  done
  sh -n scripts/auto-tag.sh # POSIX sh, not bash
  python3 -c 'import yaml,sys; yaml.safe_load(open(sys.argv[1]))' .github/workflows/ci.yml
}

lane_vuln() {
  go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 . ./internal/...
}

lane_go() {
  go vet ./internal/...
  go test -race -count=1 -timeout 120s ./internal/...
}

lane_web() {
  cd frontend
  if [[ ! -d node_modules ]]; then
    if [[ -f package-lock.json ]]; then
      PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci --no-audit --no-fund
    else
      PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm install --no-audit --no-fund
    fi
  fi
  npm test
  npm run build
}

lane_cross() {
  GOOS=android GOARCH=arm64 CGO_ENABLED=0 go vet . ./internal/...
  CGO_ENABLED=0 go vet -tags server .
}

lane_native() {
  mkdir -p "$LOGS/bin"
  go build -o "$LOGS/bin/sshdeck-app" .
}

lane_e2e() {
  CGO_ENABLED=0 go test -count=1 -timeout 120s -tags server .
  CGO_ENABLED=0 go test -count=1 -timeout 240s -tags e2e ./e2e/...
}

lane_android() {
  local rc=0 out sdk aapt2 perms badging got
  out="$(bash scripts/build-android.sh 2>&1)" || rc=$?
  printf '%s\n' "$out"
  if [[ $rc -eq 3 ]]; then
    printf '%s\n' "$out" | tail -n 1 >"$LOGS/android.skip"
    exit "$SKIPPED"
  fi
  [[ $rc -eq 0 ]]
  sdk="${ANDROID_HOME:-$HOME/Android/Sdk}"
  aapt2="$(find "$sdk/build-tools" -maxdepth 2 -name aapt2 | sort -V | tail -n 1)"
  perms="$("$aapt2" dump permissions bin/sshdeck.apk)"
  badging="$("$aapt2" dump badging bin/sshdeck.apk)"
  got="$(printf '%s\n' "$perms" | sed -n "s/^uses-permission[^:]*: name='\(android\.permission\.[^']*\)'.*/\1/p" | LC_ALL=C sort -u)"
  diff <(printf '%s\n' "$got") internal/repocheck/testdata/android_permissions.golden
  grep -q "^package: name='io\.github\.holdemlab\.sshdeck'" <<<"$badging"
  grep -q "^application-label:'sshdeck'" <<<"$badging"
  grep -Eq "^(minSdkVersion|sdkVersion):'35'" <<<"$badging"
  SSHDECK_APK="$PWD/bin/sshdeck.apk" go test -count=1 -run '^TestAPKHoldsTheFonts$' ./internal/repocheck
}

# run_lane NAME: runs a lane into its log and returns its exit code.
run_lane() {
  local rc
  set +e
  if [[ ${VERBOSE:-} == 1 ]]; then
    (set -euo pipefail; "lane_$1") 2>&1 | tee "$LOGS/$1.log"
    rc=${PIPESTATUS[0]}
  else
    (set -euo pipefail; "lane_$1") >"$LOGS/$1.log" 2>&1
    rc=$?
  fi
  set -e
  return "$rc"
}

failed=0
declare -A status

report() { # NAME EXIT-CODE
  case $2 in
    0) echo "PASS $1" ;;
    "$SKIPPED") echo "SKIP $1 ($(cat "$LOGS/$1.skip"))" ;;
    *)
      echo "FAIL $1"
      [[ ${VERBOSE:-} == 1 ]] || cat "$LOGS/$1.log"
      failed=1
      ;;
  esac
  if [[ $1 == e2e && ${UI:-} == skip ]]; then echo "SKIP ui (UI=skip)"; fi
}

# parallel NAME...: runs the lanes at once, reports them in the given order.
parallel() {
  local name rc
  local -A pid
  for name in "$@"; do
    run_lane "$name" &
    pid[$name]=$!
  done
  for name in "$@"; do
    rc=0
    wait "${pid[$name]}" || rc=$?
    status[$name]=$rc
    report "$name" "$rc"
  done
}

target="${1:-all}"
case $target in
  all | static | go | web | cross | native | e2e | android | vuln) ;;
  *)
    echo "usage: $0 [all|static|go|web|cross|native|e2e|android|vuln]" >&2
    exit 2
    ;;
esac
mkdir -p "$LOGS"

if [[ $target == all ]]; then
  parallel static go web
  if [[ ${status[web]} -eq 0 ]]; then
    parallel cross native e2e
  else
    for name in cross native e2e; do echo "FAIL $name (web failed)"; done
    failed=1
  fi
else
  parallel "$target"
fi
exit "$failed"
