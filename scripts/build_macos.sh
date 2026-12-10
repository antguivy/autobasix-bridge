#!/bin/bash
set -euo pipefail

VERSION=${1:-"2.0.0"}
ARCH=${2:-"arm64"}
APP_NAME="Autobasix Print.app"
OUT_DIR="build/macos-${ARCH}"

echo "Building macOS .app bundle (${ARCH}) v${VERSION}..."
rm -rf "${OUT_DIR}"
mkdir -p "${OUT_DIR}/${APP_NAME}/Contents/MacOS"
mkdir -p "${OUT_DIR}/${APP_NAME}/Contents/Resources"

CGO_ENABLED=0 GOOS=darwin GOARCH="${ARCH}" go build \
  -ldflags "-s -w -X github.com/autobasix/autobasix-bridge/internal/version.Version=${VERSION}" \
  -o "${OUT_DIR}/${APP_NAME}/Contents/MacOS/autobasix-print" ./cmd/bridge

cat <<EOF > "${OUT_DIR}/${APP_NAME}/Contents/Info.plist"
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleExecutable</key>
  <string>autobasix-print</string>
  <key>CFBundleIdentifier</key>
  <string>com.autobasix.print</string>
  <key>CFBundleName</key>
  <string>Autobasix Print</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>LSUIElement</key>
  <true/>
</dict>
</plist>
EOF

if [ -f "./internal/assets/icon.png" ]; then
  cp ./internal/assets/icon.png "${OUT_DIR}/${APP_NAME}/Contents/Resources/icon.png"
fi

echo "Done! Bundle created at ${OUT_DIR}/${APP_NAME}"
if [[ "$(uname)" == "Darwin" ]]; then
  echo "To sign and notarize on macOS:"
  echo "  codesign --deep --force --options runtime --sign 'Developer ID Application: ...' '${OUT_DIR}/${APP_NAME}'"
  echo "  pkgbuild --component '${OUT_DIR}/${APP_NAME}' --install-location /Applications 'AutobasixPrint-${VERSION}-${ARCH}.pkg'"
fi
