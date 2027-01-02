#!/bin/sh
# Build inks into build/inks.app (macOS) and sign it (scripts/sign.sh).
set -e
cd "$(dirname "$0")/.."
VERSION=$(cat VERSION)
# Match LSMinimumSystemVersion (Go 1.27 needs macOS 13); cgo otherwise
# targets the build Mac's own macOS. Flags, not MACOSX_DEPLOYMENT_TARGET,
# because Go's build cache keys on them.
export CGO_CFLAGS="-O2 -g -mmacosx-version-min=13.0" CGO_LDFLAGS=-mmacosx-version-min=13.0
APP=build/inks.app
go build -trimpath -ldflags "-s -w -X main.version=$VERSION -extldflags=-Wl,-no_warn_duplicate_libraries" -o build/inks ./cmd/inks
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp build/inks "$APP/Contents/MacOS/inks"
cp build-resources/icon.icns "$APP/Contents/Resources/inks.icns"
cp build-resources/Credits.rtf "$APP/Contents/Resources/Credits.rtf"
mkdir -p "$APP/Contents/Resources/bin"
cp bin/inks "$APP/Contents/Resources/bin/inks"
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>inks</string>
  <key>CFBundleDisplayName</key><string>inks</string>
  <key>CFBundleIdentifier</key><string>com.inks.editor</string>
  <key>CFBundleVersion</key><string>$VERSION</string>
  <key>CFBundleShortVersionString</key><string>$VERSION</string>
  <key>CFBundleExecutable</key><string>inks</string>
  <key>CFBundleIconFile</key><string>inks.icns</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSAppleEventsUsageDescription</key><string>inks opens folders in iTerm or Terminal and moves files to the Trash with Finder.</string>
  <key>LSApplicationCategoryType</key><string>public.app-category.developer-tools</string>
  <key>NSHumanReadableCopyright</key><string>© 2026 Thomas Inks. Apache License 2.0.</string>
  <key>CFBundleDocumentTypes</key>
  <array>
    <dict>
      <key>CFBundleTypeName</key><string>Text Document</string>
      <key>CFBundleTypeRole</key><string>Editor</string>
      <key>LSHandlerRank</key><string>Alternate</string>
      <key>LSItemContentTypes</key><array><string>public.plain-text</string><string>public.source-code</string><string>public.data</string></array>
    </dict>
  </array>
</dict>
</plist>
PLIST
sh scripts/sign.sh "$APP"
echo "Built $APP ($(du -sh "$APP" | cut -f1))"
if pgrep -qf "$(pwd)/$APP/Contents/MacOS/inks"; then
  echo "inks is already running: quit it (⌘Q) before opening, or the old build stays open"
fi
