#!/usr/bin/env bash
# Publishes the release of a version with the assets of a directory.
#
#   scripts/publish-release.sh <version> <dir>
#
# The directory must hold all the assets; only the Android APK may be absent, as
# there is none without the signing key. SHA256SUMS is written there. The tag
# and the release are made by scripts/auto-tag.sh, which must arrive at the same
# version. A release that exists already only gets the upload again.
# Env: GH_TOKEN (not needed with DRY_RUN=1), DRY_RUN=1 to publish nothing.
# Exit code: 0 done, 1 failed, 2 wrong arguments.
set -euo pipefail

if [[ $# -ne 2 || ! $1 =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "usage: $0 <X.Y.Z> <dir>" >&2
  exit 2
fi
tag="v$1" dir=$2
[[ $dir == /* ]] || dir="$PWD/$dir"
cd "$(dirname "${BASH_SOURCE[0]}")/.."

fail() {
  echo "$*" >&2
  exit 1
}

# in byte order, the order of SHA256SUMS
assets=(
  sshdeck-app_darwin_universal.dmg
  sshdeck-app_darwin_universal.zip
  sshdeck-app_linux_amd64.deb
  sshdeck-app_linux_amd64.rpm
  sshdeck-app_linux_amd64.tar.gz
  sshdeck-app_windows_amd64.zip
  sshdeck-app_windows_amd64_setup.exe
  update_linux_amd64
  update_windows_amd64.exe
)
missing=()
for asset in "${assets[@]}"; do
  [[ -f $dir/$asset ]] || missing+=("$asset")
done
((${#missing[@]} == 0)) || fail "missing in $dir: ${missing[*]}"

apk=sshdeck-app_android_arm64.apk
if [[ -f $dir/$apk ]]; then
  assets=("$apk" "${assets[@]}")
else
  echo "no Android APK in this release" >&2
fi

sum=(sha256sum)
command -v sha256sum >/dev/null || sum=(shasum -a 256)
(cd "$dir" && "${sum[@]}" "${assets[@]}" >SHA256SUMS)
assets+=(SHA256SUMS)

if [[ ${DRY_RUN:-} == 1 ]]; then
  echo "would publish $tag"
  printf '%s\n' "${assets[@]}"
  exit 0
fi

if ! gh release view "$tag" >/dev/null 2>&1; then
  # Ask first: a tag cannot be moved, and a release without assets breaks the
  # update check of every installed copy.
  due="$(DRY_RUN=1 GITHUB_OUTPUT='' sh scripts/auto-tag.sh)"
  grep -q "^New tag: ${tag//./\\.} " <<<"$due" || fail "the commits do not call for $tag: $due"
  output="$(mktemp)"
  trap 'rm -f -- "${output:?}"' EXIT
  GITHUB_OUTPUT="$output" sh scripts/auto-tag.sh
  grep -qx "new_tag=$tag" "$output" || fail "scripts/auto-tag.sh did not release $tag"
fi

files=()
for asset in "${assets[@]}"; do
  files+=("$dir/$asset")
done
gh release upload "$tag" "${files[@]}" --clobber
