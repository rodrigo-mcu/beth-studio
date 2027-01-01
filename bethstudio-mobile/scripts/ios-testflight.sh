#!/bin/bash
# Builds the Beth Studio iPhone app (Expo, bethstudio-mobile) on MCU's Mac and
# sends it to TestFlight. Local build: nothing goes through EAS or GitHub.
#
# Signing follows "Secrets and signing" in AGENTS.md: no key, certificate or ID
# lives in this repository. The script reads ~/credenciais-apple/apple-api.env
# (APPLE_API_KEY_ID, APPLE_API_ISSUER_ID, APPLE_API_KEY_PATH, APPLE_TEAM_ID) and
# uses Xcode's cloud-managed signing with that App Store Connect API key.
#
# Usage (on the Mac, also over ssh):
#   bethstudio-mobile/scripts/ios-testflight.sh              # build the .ipa
#   bethstudio-mobile/scripts/ios-testflight.sh --upload     # build + upload to TestFlight
#   bethstudio-mobile/scripts/ios-testflight.sh --upload-only <file.ipa>
# Env: BUILD_NUMBER (default: unix minutes, always growing), OUT_DIR,
#      SIGN_KEYCHAIN (default ~/Library/Keychains/mcu-build.keychain-db),
#      DERIVED_DATA (default: Xcode's own folder; set it when the internal disk is full).
set -euo pipefail
export PATH="/opt/homebrew/bin:/opt/homebrew/opt/npm/bin:$HOME/.gem/bin:$PATH"

here="$(cd "$(dirname "$0")/.." && pwd)"
env_file="${APPLE_ENV:-$HOME/credenciais-apple/apple-api.env}"
out="${OUT_DIR:-$HOME/bethstudio-ios-build}"
sign_kc="${SIGN_KEYCHAIN:-$HOME/Library/Keychains/mcu-build.keychain-db}"
login_kc="$HOME/Library/Keychains/login.keychain-db"
upload=0
upload_only=""
case "${1:-}" in
  --upload) upload=1 ;;
  --upload-only) upload_only="${2:?--upload-only needs an .ipa}" ;;
  "") ;;
  *) echo "unknown option: $1" >&2; exit 2 ;;
esac

[[ "$(uname -s)" == Darwin ]] || { echo "runs only on macOS" >&2; exit 1; }
[[ -f "$env_file" ]] || { echo "missing $env_file" >&2; exit 1; }
set -a; . "$env_file"; set +a
: "${APPLE_API_KEY_ID:?}" "${APPLE_API_ISSUER_ID:?}" "${APPLE_API_KEY_PATH:?}" "${APPLE_TEAM_ID:?}"
case "$APPLE_API_KEY_PATH" in "$here"/*) echo "the API key must not live inside the repository" >&2; exit 1 ;; esac
mask() { sed -E "s/${APPLE_API_ISSUER_ID}/<ISSUER>/g"; }
auth=(-authenticationKeyPath "$APPLE_API_KEY_PATH" -authenticationKeyID "$APPLE_API_KEY_ID" -authenticationKeyIssuerID "$APPLE_API_ISSUER_ID")

send() {
  local ipa="$1"
  # altool looks for the key only in ~/.appstoreconnect/private_keys: a link, not a copy.
  mkdir -p "$HOME/.appstoreconnect/private_keys"
  ln -sf "$APPLE_API_KEY_PATH" "$HOME/.appstoreconnect/private_keys/AuthKey_${APPLE_API_KEY_ID}.p8"
  echo "==> upload $(basename "$ipa")"
  # altool can exit 0 after a failed upload (it only prints the error), so
  # success is its exit code AND the "UPLOAD SUCCEEDED" line in its output.
  local log st
  log="$(mktemp)"
  set +e
  xcrun altool --upload-app -t ios -f "$ipa" --apiKey "$APPLE_API_KEY_ID" --apiIssuer "$APPLE_API_ISSUER_ID" 2>&1 | mask | tee "$log"
  st=${PIPESTATUS[0]}
  set -e
  if [[ "$st" -ne 0 ]] || ! grep -q "UPLOAD SUCCEEDED" "$log"; then
    rm -f "$log"
    echo "upload failed (altool exit $st, no UPLOAD SUCCEEDED in its output)" >&2
    exit 1
  fi
  rm -f "$log"
  echo "OK: sent. App Store Connect processes it for a few minutes before TestFlight shows it."
}

if [[ -n "$upload_only" ]]; then send "$upload_only"; exit 0; fi

# The store app must keep the subscription: never ship a self-build (README.md).
if [[ -n "${EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD:-}" ]] || grep -qs EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD "$here"/.env*; then
  echo "EXPO_PUBLIC_BETHSTUDIO_SELF_BUILD is set: this script makes the store app" >&2; exit 1
fi
mkdir -p "$out"
build="${BUILD_NUMBER:-$(( $(date +%s) / 60 ))}"
echo "==> build number $build"

cd "$here"
echo "==> npm ci"
npm ci --no-audit --no-fund >"$out/npm.log" 2>&1 || { tail -30 "$out/npm.log"; exit 1; }
echo "==> expo prebuild (ios)"
npx expo prebuild -p ios --clean --no-install >"$out/prebuild.log" 2>&1 || { tail -30 "$out/prebuild.log"; exit 1; }
echo "==> pod install"
(cd ios && pod install) >"$out/pods.log" 2>&1 || { tail -30 "$out/pods.log"; exit 1; }

ws=$(ls -d ios/*.xcworkspace | head -1)
scheme=$(basename "$ws" .xcworkspace)
plist="ios/$scheme/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion $build" "$plist"

kcflags=()
if [[ -f "$sign_kc" ]]; then
  security unlock-keychain -p "" "$sign_kc" 2>/dev/null || true
  kcflags=(OTHER_CODE_SIGN_FLAGS="--keychain $sign_kc")
fi
ddflags=()
[[ -z "${DERIVED_DATA:-}" ]] || ddflags=(-derivedDataPath "$DERIVED_DATA")
arch="$out/BethStudio.xcarchive"
rm -rf "$arch"
echo "==> archive (Release, generic iOS)"
xcodebuild -workspace "$ws" -scheme "$scheme" -configuration Release -destination 'generic/platform=iOS' \
  -archivePath "$arch" ${ddflags[@]+"${ddflags[@]}"} -allowProvisioningUpdates "${auth[@]}" \
  CODE_SIGN_STYLE=Automatic DEVELOPMENT_TEAM="$APPLE_TEAM_ID" \
  "${kcflags[@]}" archive 2>&1 | mask >"$out/archive.log"
[[ "${PIPESTATUS[0]}" -eq 0 && -d "$arch" ]] || { grep -E "error:|BUILD FAILED" "$out/archive.log" | head -30; echo "archive failed: $out/archive.log" >&2; exit 1; }

opts="$out/ExportOptions.plist"
cat >"$opts" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>method</key><string>app-store-connect</string>
  <key>teamID</key><string>${APPLE_TEAM_ID}</string>
  <key>signingStyle</key><string>automatic</string>
  <key>uploadSymbols</key><true/>
  <key>destination</key><string>export</string>
</dict></plist>
PLIST

# Over ssh the login keychain is locked and holds a local Apple Distribution
# certificate that xcodebuild would try (errSecInternalComponent). Take it off
# the search list only during the export, so Xcode uses cloud-managed signing.
restore() { security list-keychains -d user -s "$sign_kc" "$login_kc"; }
if [[ -f "$sign_kc" ]]; then security list-keychains -d user -s "$sign_kc"; trap restore EXIT INT TERM; fi
echo "==> export (.ipa, cloud-managed distribution)"
rm -rf "$out/export"
PATH="/usr/bin:/bin:/usr/sbin:/sbin" xcodebuild -exportArchive -archivePath "$arch" -exportOptionsPlist "$opts" \
  -exportPath "$out/export" -allowProvisioningUpdates "${auth[@]}" 2>&1 | mask >"$out/export.log"
st=${PIPESTATUS[0]}
if [[ -f "$sign_kc" ]]; then restore; trap - EXIT INT TERM; fi
[[ "$st" -eq 0 ]] || { grep -E "error|failed" "$out/export.log" | head -20; echo "export failed: $out/export.log" >&2; exit 1; }
ipa=$(ls "$out"/export/*.ipa | head -1)
cp "$ipa" "$out/BethStudio-$build.ipa"
echo "OK: $out/BethStudio-$build.ipa"

if [[ "$upload" -eq 1 ]]; then send "$out/BethStudio-$build.ipa"; fi
