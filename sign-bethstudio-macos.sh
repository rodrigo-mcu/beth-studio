#!/bin/bash
# Signs, notarizes and staples Beth Studio for macOS with MCU's Developer ID.
# Runs ONLY on MCU's Mac, in a logged-in desktop session (the Developer ID
# key lives in the login keychain, which stays locked over ssh).
#
# No key, certificate, password or ID is stored in this repository or on
# GitHub (see "Secrets and signing" in AGENTS.md). This script reads:
#   - the "Developer ID Application" identity from the login keychain;
#   - the App Store Connect API key from ~/credenciais-apple/apple-api.env
#     (APPLE_API_KEY_ID, APPLE_API_ISSUER_ID, APPLE_API_KEY_PATH), outside git.
#
# Usage:
#   ./sign-bethstudio-macos.sh                 # build (pack script) + sign + notarize
#   ./sign-bethstudio-macos.sh --skip-build    # sign the dist/macos/Beth Studio.app already built
#   ./sign-bethstudio-macos.sh --upload v0.5.0 # also attach the .dmg to that GitHub release (needs gh)
#
# Variables: BETHSTUDIO_VERSION (stamped by the pack script),
#            APPLE_ENV (default ~/credenciais-apple/apple-api.env),
#            SIGN_IDENTITY (default: the first "Developer ID Application" found).
set -euo pipefail

root="$(cd "$(dirname "$0")" && pwd)"
out_dir="$root/dist/macos"
bundle="$out_dir/Beth Studio.app"
ent="$root/bethstudio-web/macos/BethStudio.entitlements"
env_file="${APPLE_ENV:-$HOME/credenciais-apple/apple-api.env}"
skip_build=0
upload_tag=""

while [[ $# -gt 0 ]]; do
  case "$1" in
    --skip-build) skip_build=1 ;;
    --upload) upload_tag="${2:?--upload needs a tag, e.g. v0.5.0}"; shift ;;
    -h|--help) sed -n '2,20p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
  shift
done

[[ "$(uname -s)" == "Darwin" ]] || { echo "this script only runs on macOS" >&2; exit 1; }
[[ -f "$ent" ]] || { echo "missing $ent" >&2; exit 1; }

# --- identity (login keychain) ---------------------------------------------
identity="${SIGN_IDENTITY:-}"
if [[ -z "$identity" ]]; then
  identity=$(security find-identity -v -p codesigning | sed -n 's/.*"\(Developer ID Application: [^"]*\)".*/\1/p' | head -1)
fi
if [[ -z "$identity" ]]; then
  cat >&2 <<'MSG'
No "Developer ID Application" certificate in the keychain.
The account holder creates it once: Xcode > Settings > Accounts > (MCU team) >
Manage Certificates > + > Developer ID Application. It stays in the login
keychain of this Mac. Never export it into the repository or GitHub.
MSG
  exit 1
fi
echo "==> identity: $identity"

# --- notarization key (outside git) ----------------------------------------
[[ -f "$env_file" ]] || { echo "missing $env_file (App Store Connect API key; see MCU_MAQUINA_DEV_SETUP.md)" >&2; exit 1; }
perm=$(stat -f '%Lp' "$env_file")
[[ "$perm" == "600" || "$perm" == "400" ]] || { echo "$env_file must be mode 600 (it is $perm)" >&2; exit 1; }
# shellcheck disable=SC1090
set -a; source "$env_file"; set +a
: "${APPLE_API_KEY_ID:?missing in $env_file}" "${APPLE_API_ISSUER_ID:?missing in $env_file}" "${APPLE_API_KEY_PATH:?missing in $env_file}"
[[ -f "$APPLE_API_KEY_PATH" ]] || { echo "API key file not found (APPLE_API_KEY_PATH)" >&2; exit 1; }
case "$APPLE_API_KEY_PATH" in "$root"/*) echo "the API key must not live inside the repository" >&2; exit 1 ;; esac

# --- build ------------------------------------------------------------------
if [[ "$skip_build" -eq 0 ]]; then
  "$root/pack-bethstudio-macos.sh"
fi
[[ -d "$bundle" ]] || { echo "missing $bundle (run without --skip-build)" >&2; exit 1; }
version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$bundle/Contents/Info.plist")
dmg="$out_dir/BethStudio-$version-macos-arm64.dmg"

# --- sign, inside out (no --deep) ------------------------------------------
echo "==> signing (hardened runtime + timestamp)"
xattr -cr "$bundle"
find "$bundle" -name '*.cstemp' -delete
for bin in bethstudio-host bethstudio bethstudio-tool; do
  codesign --force --options runtime --timestamp --sign "$identity" "$bundle/Contents/MacOS/$bin"
done
codesign --force --options runtime --timestamp --entitlements "$ent" --sign "$identity" "$bundle"
codesign --verify --strict --deep --verbose=2 "$bundle"

# --- dmg ---------------------------------------------------------------------
echo "==> dmg"
stage="$out_dir/dmg-root"
rm -rf "$stage" "$dmg"
mkdir -p "$stage"
cp -R "$bundle" "$stage/"
ln -s /Applications "$stage/Applications"
hdiutil create -volname "Beth Studio" -srcfolder "$stage" -ov -format UDZO "$dmg" >/dev/null
rm -rf "$stage"
codesign --force --timestamp --sign "$identity" "$dmg"

# --- notarize + staple -------------------------------------------------------
echo "==> notarizing (Apple checks the app; usually a few minutes)"
xcrun notarytool submit "$dmg" --key "$APPLE_API_KEY_PATH" --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER_ID" --wait
xcrun stapler staple "$dmg"
xcrun stapler validate "$dmg"
spctl --assess --type open --context context:primary-signature --verbose=2 "$dmg"

shasum -a 256 "$dmg"
echo "OK: $dmg"

# --- optional upload -----------------------------------------------------------
if [[ -n "$upload_tag" ]]; then
  command -v gh >/dev/null || { echo "gh not installed: upload $dmg by hand to release $upload_tag" >&2; exit 1; }
  gh release upload "$upload_tag" "$dmg" --clobber
  echo "Uploaded to $upload_tag. Update SHA256SUMS.txt in the release with the line above."
fi
