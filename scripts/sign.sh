#!/bin/sh
# Sign inks.app or a disk image: sh scripts/sign.sh <path>
#
#   INKS_SIGN_IDENTITY=…              e.g. "Developer ID Application: Name (TEAMID)";
#                                     unset signs ad hoc ("-")
#   INKS_SIGN_KEYCHAIN=<path>         look for the identity only in this keychain
#   INKS_SIGN_KEYCHAIN_PASSWORD=…     unlock that keychain first (signing over SSH)
#
# Apps always get the hardened runtime and build-resources/inks.entitlements,
# so ad hoc builds run under the same rules as notarized releases. The only
# entitlement is automation.apple-events: inks runs osascript to drive iTerm,
# Terminal and Finder (Open Terminal Here, Move to Trash), and the hardened
# runtime denies those Apple Events without it. Gio, cgo and the Python
# plugin host (a separate python3 process) need no other exceptions.
set -eu
cd "$(dirname "$0")/.."
target=$1
id=${INKS_SIGN_IDENTITY:--}
# Apple's timestamp server only countersigns real identities.
ts=--timestamp
[ "$id" = - ] && ts=--timestamp=none

if [ -n "${INKS_SIGN_KEYCHAIN:-}" ] && [ -n "${INKS_SIGN_KEYCHAIN_PASSWORD:-}" ]; then
  security unlock-keychain -p "$INKS_SIGN_KEYCHAIN_PASSWORD" "$INKS_SIGN_KEYCHAIN"
fi
sign() {
  if [ -n "${INKS_SIGN_KEYCHAIN:-}" ]; then
    codesign --force --sign "$id" $ts --keychain "$INKS_SIGN_KEYCHAIN" "$@"
  else
    codesign --force --sign "$id" $ts "$@"
  fi
}

case $target in
  *.app)
    # Inside out: any nested Mach-O first, then the bundle. Scripts such as
    # Resources/bin/inks aren't Mach-O; the bundle signature seals them.
    find "$target/Contents" -type f ! -path "$target/Contents/MacOS/*" | while read -r f; do
      case $(file -b "$f") in Mach-O*) sign --options runtime "$f" ;; esac
    done
    sign --options runtime --entitlements build-resources/inks.entitlements "$target"
    codesign --verify --deep --strict "$target"
    ;;
  *) sign "$target" ;;
esac
