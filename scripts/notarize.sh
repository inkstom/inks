#!/bin/sh
# Notarize and staple dist/inks_<version>_<arch>.dmg, then check that
# Gatekeeper accepts it. Run after make dmg with a Developer ID signature.
#
#   INKS_NOTARY_PROFILE=<name>     notarytool credentials saved with
#                                  xcrun notarytool store-credentials
#   INKS_NOTARY_KEYCHAIN=<path>    keychain holding them (default: login)
#
# One submission covers the image and the app inside it: the ticket lists
# both, so the app is accepted once copied to Applications. The ticket is
# stapled to the image, the only file users download.
set -eu
cd "$(dirname "$0")/.."
: "${INKS_NOTARY_PROFILE:?set INKS_NOTARY_PROFILE to a notarytool keychain profile}"
APP=build/inks.app
DMG=dist/inks_$(cat VERSION)_$(uname -m).dmg
[ -f "$DMG" ] || { echo "No $DMG — run make dmg first" >&2; exit 1; }
codesign -dv --verbose=2 "$APP" 2>&1 | grep -q '^Authority=Developer ID Application' ||
  { echo "$APP isn't signed with a Developer ID Application identity: set INKS_SIGN_IDENTITY and run make dmg" >&2; exit 1; }

set -- --keychain-profile "$INKS_NOTARY_PROFILE"
[ -n "${INKS_NOTARY_KEYCHAIN:-}" ] && set -- "$@" --keychain "$INKS_NOTARY_KEYCHAIN"
echo "Submitting $DMG for notarization (usually a few minutes)…"
res=$(xcrun notarytool submit "$DMG" "$@" --wait --output-format json) || true
echo "$res"
id=$(printf '%s' "$res" | plutil -extract id raw -o - - 2>/dev/null || true)
status=$(printf '%s' "$res" | plutil -extract status raw -o - - 2>/dev/null || true)
if [ "$status" != Accepted ]; then
  echo "Notarization failed: ${status:-no status}" >&2
  [ -n "$id" ] && xcrun notarytool log "$id" "$@" >&2
  exit 1
fi

xcrun stapler staple "$DMG"
xcrun stapler validate "$DMG"
spctl -a -vvv -t install "$DMG"
spctl -a -vvv -t exec "$APP"
echo "Notarized: $DMG"
