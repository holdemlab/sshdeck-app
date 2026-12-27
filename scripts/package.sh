#!/usr/bin/env bash
# Builds the release assets of one platform into dist/ and prints their paths.
#
#   VERSION=X.Y.Z scripts/package.sh <linux|windows|darwin|android>
#
# linux needs a linux/amd64 host, darwin a Mac, windows runs anywhere with
# makensis; these need the CLI of scripts/install-wails3.sh.
# android builds nothing: it signs bin/sshdeck.apk, made by
# scripts/build-android.sh with the same VERSION. It needs the SDK's build tools,
# a JDK, the release key in ANDROID_KEYSTORE_FILE, ANDROID_KEYSTORE_PASSWORD,
# ANDROID_KEY_ALIAS and ANDROID_KEY_PASSWORD, and the SHA-256 of its certificate
# in ANDROID_CERT_SHA256.
# Exit code: 0 done, 2 wrong arguments, 3 a needed tool or host is missing.
set -euo pipefail

usage() {
  echo "usage: VERSION=X.Y.Z $0 <linux|windows|darwin|android>" >&2
  exit 2
}

missing() {
  echo "missing $1" >&2
  exit 3
}

need() {
  local tool
  for tool in "$@"; do
    command -v "$tool" >/dev/null || missing "$tool"
  done
}

[[ $# -eq 1 && ${VERSION:-} =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || usage
target=$1
case $target in
  linux | windows | darwin | android) ;;
  *) usage ;;
esac
cd "$(dirname "${BASH_SOURCE[0]}")/.."
root=$PWD
wails3="$root/.tools/bin/wails3"

if [[ $target == darwin && $(uname -s) != Darwin ]]; then
  missing "a macOS host"
fi
if [[ $target == linux && $(uname -s)-$(uname -m) != Linux-x86_64 ]]; then
  missing "a linux/amd64 host"
fi
if [[ $target != android && ! -x $wails3 ]]; then
  missing ".tools/bin/wails3: run scripts/install-wails3.sh"
fi
if [[ $target == android ]]; then
  [[ -f bin/sshdeck.apk ]] || missing "bin/sshdeck.apk: run scripts/build-android.sh"
  [[ -f ${ANDROID_KEYSTORE_FILE:-} ]] || missing ANDROID_KEYSTORE_FILE
  for name in ANDROID_KEYSTORE_PASSWORD ANDROID_KEY_ALIAS ANDROID_KEY_PASSWORD; do
    [[ -n ${!name:-} ]] || missing "$name"
  done
  # as keytool prints it, or as apksigner does
  cert="$(printf '%s' "${ANDROID_CERT_SHA256:-}" | tr -d ':' | tr 'A-F' 'a-f')"
  [[ $cert =~ ^[0-9a-f]{64}$ ]] || missing ANDROID_CERT_SHA256
  # of the newest build tools
  tools="$(find "${ANDROID_HOME:-$HOME/Android/Sdk}/build-tools" -mindepth 1 -maxdepth 1 -type d 2>/dev/null |
    sort -V | tail -n 1 || true)"
  for name in apksigner aapt2; do
    [[ -x $tools/$name ]] || missing "$name"
  done
fi
case $target in
  windows) need makensis zip unzip go npm ;;
  darwin) need lipo codesign ditto xattr go npm ;;
  linux) need go npm ;;
esac

# Only the paths of the assets go to stdout.
exec 3>&1 1>&2

stamp="-X github.com/holdemlab/sshdeck-app/internal/app.Version=$VERSION"
tmp="$(mktemp -d)"
# The .syso of the Windows build must not stay in the source directory.
trap 'rm -rf -- "${tmp:?}"; rm -f ./wails_windows_amd64.syso' EXIT
mkdir -p dist bin

# render FILE: a copy of a build asset with the version in it.
render() {
  sed "s/@VERSION@/$VERSION/g" "$1" >"$tmp/${1##*/}"
}

frontend() {
  if [[ -f frontend/package-lock.json ]]; then
    PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix frontend ci --no-audit --no-fund
  else
    PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix frontend install --no-audit --no-fund
  fi
  npm --prefix frontend run build
}

package_linux() {
  local format tar=dist/sshdeck-app_linux_amd64.tar.gz
  rm -f dist/update_linux_amd64 dist/sshdeck-app_linux_amd64.{tar.gz,deb,rpm}
  VERSION="$VERSION" bash scripts/build-linux.sh

  install -m 0755 bin/sshdeck-app dist/update_linux_amd64

  mkdir "$tmp/portable"
  install -m 0755 bin/sshdeck-app "$tmp/portable/sshdeck-app"
  install -m 0644 LICENSE "$tmp/portable/LICENSE"
  tar -C "$tmp/portable" --owner=0 --group=0 -czf "$tar" LICENSE sshdeck-app
  if [[ $(tar -tzf "$tar") != $'LICENSE\nsshdeck-app' ]]; then
    echo "$tar does not hold exactly LICENSE and sshdeck-app"
    exit 1
  fi

  render build/linux/nfpm/nfpm.yaml
  for format in deb rpm; do
    "$wails3" tool package -name sshdeck-app -format "$format" -config "$tmp/nfpm.yaml" -out dist
    mv -f "dist/sshdeck-app.$format" "dist/sshdeck-app_linux_amd64.$format"
  done

  printf '%s\n' dist/update_linux_amd64 "$tar" dist/sshdeck-app_linux_amd64.deb dist/sshdeck-app_linux_amd64.rpm >&3
}

package_windows() {
  local zip=dist/sshdeck-app_windows_amd64.zip setup=dist/sshdeck-app_windows_amd64_setup.exe
  rm -f dist/update_windows_amd64.exe dist/sshdeck-app_windows_amd64.zip dist/sshdeck-app_windows_amd64_setup.exe
  frontend

  render build/windows/info.json
  "$wails3" generate syso -arch amd64 -icon build/windows/icon.ico -manifest build/windows/wails.exe.manifest \
    -info "$tmp/info.json" -out wails_windows_amd64.syso
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags production -trimpath -buildvcs=false \
    -ldflags="-w -s -H windowsgui $stamp" -o bin/sshdeck-app.exe .

  cp bin/sshdeck-app.exe dist/update_windows_amd64.exe
  mkdir "$tmp/portable"
  cp bin/sshdeck-app.exe "$tmp/portable/sshdeck-app.exe"
  cp LICENSE "$tmp/portable/LICENSE.txt"
  (cd "$tmp/portable" && zip -q -X "$root/$zip" sshdeck-app.exe LICENSE.txt)
  if [[ $(unzip -Z1 "$zip" | wc -l) -ne 2 ]]; then
    echo "$zip does not hold exactly two entries"
    exit 1
  fi

  "$wails3" generate webview2bootstrapper -dir build/windows/nsis
  rm -f bin/sshdeck-app-amd64-installer.exe
  makensis -DWAILS_INSTALL_SCOPE=user -DREQUEST_EXECUTION_LEVEL=user -DINFO_PRODUCTVERSION="$VERSION" \
    -DARG_WAILS_AMD64_BINARY="$root/bin/sshdeck-app.exe" build/windows/nsis/project.nsi
  mv -f bin/sshdeck-app-amd64-installer.exe "$setup"

  printf '%s\n' dist/update_windows_amd64.exe "$zip" "$setup" >&3
}

package_darwin() {
  local arch app=bin/sshdeck.app
  local zip=dist/sshdeck-app_darwin_universal.zip dmg=dist/sshdeck-app_darwin_universal.dmg
  rm -f dist/sshdeck-app_darwin_universal.{zip,dmg} bin/sshdeck.dmg
  frontend

  for arch in arm64 amd64; do
    GOOS=darwin GOARCH="$arch" CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=12.0 \
      CGO_CFLAGS=-mmacosx-version-min=12.0 CGO_LDFLAGS=-mmacosx-version-min=12.0 \
      go build -tags production -trimpath -buildvcs=false -ldflags="-w -s $stamp" -o "$tmp/sshdeck-app-$arch" .
  done

  rm -rf bin/sshdeck.app
  mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
  lipo -create -output "$app/Contents/MacOS/sshdeck-app" "$tmp/sshdeck-app-arm64" "$tmp/sshdeck-app-amd64"
  render build/darwin/Info.plist
  cp "$tmp/Info.plist" "$app/Contents/Info.plist"
  cp build/darwin/icons.icns "$app/Contents/Resources/icons.icns"
  cp LICENSE "$app/Contents/Resources/LICENSE"
  xattr -cr "$app"
  codesign --force --deep --sign - "$app" # ad-hoc: no certificate
  codesign --verify --deep --strict "$app"

  ditto -c -k --keepParent "$app" "$zip"
  "$wails3" tool package --format dmg --name sshdeck --out bin --files "LICENSE=LICENSE"
  mv -f bin/sshdeck.dmg "$dmg"

  printf '%s\n' "$zip" "$dmg" >&3
}

package_android() {
  local badging certs got apk=dist/sshdeck-app_android_arm64.apk signed="$tmp/signed.apk"
  rm -f "$apk"

  badging="$("$tools/aapt2" dump badging bin/sshdeck.apk)" || exit 1
  if [[ $(grep '^package:' <<<"$badging" || true) != *" versionName='$VERSION'"* ]]; then
    echo "bin/sshdeck.apk is not version $VERSION"
    exit 1
  fi

  # Replaces the debug signature of the build. apksigner reads the passwords
  # from the environment: a command line is visible to other processes.
  "$tools/apksigner" sign --ks "$ANDROID_KEYSTORE_FILE" --ks-key-alias "$ANDROID_KEY_ALIAS" \
    --ks-pass env:ANDROID_KEYSTORE_PASSWORD --key-pass env:ANDROID_KEY_PASSWORD --out "$signed" bin/sshdeck.apk || exit 1
  certs="$("$tools/apksigner" verify --print-certs "$signed")" || exit 1
  got="$(sed -n 's/.*certificate SHA-256 digest: //p' <<<"$certs" | tr 'A-F' 'a-f' | sort -u)"
  if [[ $got != "$cert" ]]; then
    echo "the signed APK does not have the expected certificate"
    exit 1
  fi

  install -m 0644 "$signed" "$apk"
  printf '%s\n' "$apk" >&3
}

"package_$target"
