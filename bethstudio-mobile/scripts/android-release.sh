#!/bin/bash
# Builds the Beth Studio Android app (Expo, bethstudio-mobile) on MCU's Mac:
# a signed release .apk (install directly) and .aab (Google Play). Local
# build: nothing goes through EAS or GitHub.
#
# Signing follows "Secrets and signing" in AGENTS.md: the keystore and its
# passwords never live in this repository. The script reads
# ~/credenciais-android/android-signing.env (BETHSTUDIO_UPLOAD_STORE_FILE,
# BETHSTUDIO_UPLOAD_STORE_PASSWORD, BETHSTUDIO_UPLOAD_KEY_ALIAS,
# BETHSTUDIO_UPLOAD_KEY_PASSWORD) and hands them to Gradle as
# ORG_GRADLE_PROJECT_* variables; plugins/withAndroidReleaseSigning.js wires
# them into android/app/build.gradle.
#
# Usage (on the Mac, also over ssh):
#   bethstudio-mobile/scripts/android-release.sh
# Env: ANDROID_SIGNING_ENV, OUT_DIR (default ~/bethstudio-android-build),
#      BACKUP_DIR (default /usr/local/mcu/_backup/bethstudio-android),
#      ANDROID_ABIS (default arm64-v8a), ANDROID_HOME, JAVA_HOME (JDK 17),
#      ANDROID_NDK_VERSION (default: the newest complete NDK in the SDK),
#      CMAKE_DIR (a CMake 3.22.1 outside the SDK; written to local.properties).
# The SDK is shared: Gradle must not download an NDK or CMake into it (see
# plugins/withAndroidNdkVersion.js and docs/PUBLICACAO.md).
# The first build writes ~3 GB to GRADLE_USER_HOME and ~2 GB to android/build;
# the script refuses to start with less than MIN_FREE_GB (default 8) free on
# either. On mac12 the internal disk is nearly full: build from the NFS share
# with GRADLE_USER_HOME there too (docs/PUBLICACAO.md, "Android no Mac").
# npm must be on PATH (the Mac's Homebrew npm was broken on 2026-12-19; see
# docs/PUBLICACAO.md).
set -euo pipefail
export PATH="$PATH:/opt/homebrew/bin"

here="$(cd "$(dirname "$0")/.." && pwd)"
env_file="${ANDROID_SIGNING_ENV:-$HOME/credenciais-android/android-signing.env}"
out="${OUT_DIR:-$HOME/bethstudio-android-build}"
backup="${BACKUP_DIR:-/usr/local/mcu/_backup/bethstudio-android}"
abis="${ANDROID_ABIS:-arm64-v8a}"
export ANDROID_HOME="${ANDROID_HOME:-/usr/local/mcu/android-sdk}"
export ANDROID_SDK_ROOT="$ANDROID_HOME"
export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home}"

ndk="${ANDROID_NDK_VERSION:-}"
if [[ -z "$ndk" ]]; then
  for d in "$ANDROID_HOME"/ndk/*/; do [[ -f "$d/source.properties" ]] && ndk="$(basename "$d")"; done
fi
[[ -n "$ndk" && -f "$ANDROID_HOME/ndk/$ndk/source.properties" ]] || { echo "no complete NDK in $ANDROID_HOME/ndk" >&2; exit 1; }

[[ "$(uname -s)" == Darwin ]] || { echo "runs only on macOS" >&2; exit 1; }
gradle_home="${GRADLE_USER_HOME:-$HOME/.gradle}"
mkdir -p "$gradle_home"
for d in "$here" "$gradle_home"; do
  free_gb=$(df -k "$d" | awk 'NR==2 {print int($4/1048576)}')
  [[ "$free_gb" -ge "${MIN_FREE_GB:-8}" ]] || { echo "only ${free_gb} GB free under $d (need ${MIN_FREE_GB:-8})" >&2; exit 1; }
done
command -v npm >/dev/null || { echo "npm not found on PATH" >&2; exit 1; }
"$JAVA_HOME/bin/java" -version 2>&1 | grep -q '"17\.' || { echo "JAVA_HOME must be a JDK 17: $JAVA_HOME" >&2; exit 1; }
[[ -f "$env_file" ]] || { echo "missing $env_file" >&2; exit 1; }
set -a; . "$env_file"; set +a
: "${BETHSTUDIO_UPLOAD_STORE_FILE:?}" "${BETHSTUDIO_UPLOAD_STORE_PASSWORD:?}" "${BETHSTUDIO_UPLOAD_KEY_ALIAS:?}" "${BETHSTUDIO_UPLOAD_KEY_PASSWORD:?}"
repo_root="$(cd "$here/.." && pwd)"
case "$BETHSTUDIO_UPLOAD_STORE_FILE" in "$repo_root"/*) echo "the keystore must not live inside the repository" >&2; exit 1 ;; esac
[[ -f "$BETHSTUDIO_UPLOAD_STORE_FILE" ]] || { echo "keystore not found: $BETHSTUDIO_UPLOAD_STORE_FILE" >&2; exit 1; }
export ORG_GRADLE_PROJECT_BETHSTUDIO_UPLOAD_STORE_FILE="$BETHSTUDIO_UPLOAD_STORE_FILE"
export ORG_GRADLE_PROJECT_BETHSTUDIO_UPLOAD_STORE_PASSWORD="$BETHSTUDIO_UPLOAD_STORE_PASSWORD"
export ORG_GRADLE_PROJECT_BETHSTUDIO_UPLOAD_KEY_ALIAS="$BETHSTUDIO_UPLOAD_KEY_ALIAS"
export ORG_GRADLE_PROJECT_BETHSTUDIO_UPLOAD_KEY_PASSWORD="$BETHSTUDIO_UPLOAD_KEY_PASSWORD"
unset BETHSTUDIO_UPLOAD_STORE_PASSWORD BETHSTUDIO_UPLOAD_KEY_PASSWORD

mkdir -p "$out"
cd "$here"
version=$(node -p 'require("./app.json").expo.version')
code=$(node -p 'require("./app.json").expo.android.versionCode')
echo "==> Beth Studio $version (versionCode $code), ABIs $abis, NDK $ndk"
echo "==> npm ci"
npm ci --no-audit --no-fund >"$out/npm.log" 2>&1 || { tail -30 "$out/npm.log"; exit 1; }
echo "==> expo prebuild (android)"
npx expo prebuild -p android --clean --no-install >"$out/prebuild.log" 2>&1 || { tail -30 "$out/prebuild.log"; exit 1; }
grep -q BETHSTUDIO_UPLOAD_STORE_FILE android/app/build.gradle || { echo "release signing plugin did not run" >&2; exit 1; }
grep -q BETHSTUDIO_NDK_VERSION android/build.gradle || { echo "NDK version plugin did not run" >&2; exit 1; }
if [[ -n "${CMAKE_DIR:-}" ]]; then
  [[ -x "$CMAKE_DIR/bin/cmake" ]] || { echo "no cmake in $CMAKE_DIR/bin" >&2; exit 1; }
  echo "cmake.dir=$CMAKE_DIR" >android/local.properties
fi

echo "==> gradle assembleRelease bundleRelease"
# --no-daemon and an in-process Kotlin compiler: nothing is left running.
# The Expo default (512 MB of Metaspace) ran out in lint with the in-process compiler.
(cd android && ./gradlew --no-daemon -Pkotlin.compiler.execution.strategy=in-process \
  -Dorg.gradle.jvmargs="-Xmx4g -XX:MaxMetaspaceSize=1536m -Dfile.encoding=UTF-8" \
  -PreactNativeArchitectures="$abis" -PBETHSTUDIO_NDK_VERSION="$ndk" assembleRelease bundleRelease) >"$out/gradle.log" 2>&1 \
  || { grep -E "FAILURE|What went wrong|error:|e: " "$out/gradle.log" | head -30; echo "gradle failed: $out/gradle.log" >&2; exit 1; }

apk=android/app/build/outputs/apk/release/app-release.apk
aab=android/app/build/outputs/bundle/release/app-release.aab
name="BethStudio-$version-$code"
cp "$apk" "$out/$name.apk"
cp "$aab" "$out/$name.aab"
mkdir -p "$backup"
cp "$out/$name.apk" "$out/$name.aab" "$backup/"

bt=$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1)
echo "==> apksigner verify"
"$bt/apksigner" verify --print-certs "$out/$name.apk" | grep -E "Signer #1 certificate (DN|SHA-256)"
(cd "$backup" && shasum -a 256 "$name.apk" "$name.aab")
echo "OK: $backup/$name.apk"
echo "OK: $backup/$name.aab"
