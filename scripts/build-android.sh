#!/usr/bin/env bash
# Builds the Android APK into bin/sshdeck.apk.
#
#   [VERSION=X.Y.Z] scripts/build-android.sh [--debug] [--install]
#
# VERSION stamps a release: the app's version and the APK's versionName and
# versionCode.
# Exit code 2: wrong arguments or VERSION. Exit code 3: the SDK, the NDK or a JDK is missing.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

usage() {
  echo "usage: [VERSION=X.Y.Z] $0 [--debug] [--install]" >&2
  exit 2
}

debug=0 install=0
for arg in "$@"; do
  case $arg in
    --debug) debug=1 ;;
    --install) install=1 ;;
    *) usage ;;
  esac
done

stamp='' props=()
if [[ -n ${VERSION:-} ]]; then
  [[ $VERSION =~ ^([0-9]{1,9})\.([0-9]{1,9})\.([0-9]{1,9})$ ]] || usage
  # decimal, whatever zeros lead
  major=$((10#${BASH_REMATCH[1]})) minor=$((10#${BASH_REMATCH[2]})) patch=$((10#${BASH_REMATCH[3]}))
  # versionCode must grow with the version and stay below Android's limit
  ((major <= 2099 && minor <= 999 && patch <= 999)) || usage
  stamp=" -X github.com/holdemlab/sshdeck-app/internal/app.Version=$VERSION"
  props=("-PappVersionName=$VERSION" "-PappVersionCode=$((major * 1000000 + minor * 1000 + patch))")
fi

missing() {
  echo "missing $1"
  exit 3
}

export ANDROID_HOME="${ANDROID_HOME:-$HOME/Android/Sdk}"
[[ -d $ANDROID_HOME ]] || missing "the Android SDK (set ANDROID_HOME)"
ndk="${ANDROID_NDK_HOME:-$(find "$ANDROID_HOME/ndk" -mindepth 1 -maxdepth 1 -type d 2>/dev/null | sort -V | tail -n 1)}"
# The number is the libc API level for linking, not minSdk; NDK 26 has no 35.
cc="$ndk/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android21-clang"
[[ -n $ndk && -x $cc ]] || missing "the Android NDK (set ANDROID_NDK_HOME)"
if [[ -z ${JAVA_HOME:-} && -d /usr/local/android-studio/jbr ]]; then
  JAVA_HOME=/usr/local/android-studio/jbr
fi
if [[ -n ${JAVA_HOME:-} ]]; then
  export JAVA_HOME
else
  command -v java >/dev/null || missing "a JDK (set JAVA_HOME)"
fi

if [[ -f frontend/package-lock.json ]]; then
  PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix frontend ci --no-audit --no-fund
else
  PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix frontend install --no-audit --no-fund
fi
npm --prefix frontend run build

tags=production,android task=assembleRelease apk=release/app-release.apk
if [[ $debug -eq 1 ]]; then
  tags=android,debug task=assembleDebug apk=debug/app-debug.apk
  echo "WARNING: a debug build logs call payloads; never use it with real passwords."
fi

CGO_ENABLED=1 GOOS=android GOARCH=arm64 CC="$cc" go build -buildmode=c-shared -tags "$tags" -trimpath -buildvcs=false \
  -ldflags="-w -s$stamp" -o build/android/app/src/main/jniLibs/arm64-v8a/libwails.so .
rm -f build/android/app/src/main/jniLibs/arm64-v8a/libwails.h

(cd build/android && ./gradlew --quiet "${props[@]}" "$task")
mkdir -p bin
cp "build/android/app/build/outputs/apk/$apk" bin/sshdeck.apk
echo "built bin/sshdeck.apk"

if [[ $install -eq 1 ]]; then
  adb="$ANDROID_HOME/platform-tools"
  PATH="$PATH:$adb"
  adb install -r bin/sshdeck.apk
  adb shell am start -n io.github.holdemlab.sshdeck/com.wails.app.MainActivity
fi
