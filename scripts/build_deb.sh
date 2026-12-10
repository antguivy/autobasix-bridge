#!/bin/bash
set -e

VERSION=${1:-"2.0.0"}
ARCH="amd64"
PKG_NAME="autobasix-print_${VERSION}_${ARCH}"

echo "Building .deb package: $PKG_NAME"

# Build the binary first
echo "Compiling Go binary..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-s -w -X github.com/autobasix/autobasix-bridge/internal/version.Version=${VERSION}" -o autobasix-print ./cmd/bridge

# Create clean package structure
rm -rf "build/$PKG_NAME"
mkdir -p build/$PKG_NAME/DEBIAN
mkdir -p build/$PKG_NAME/usr/bin
mkdir -p build/$PKG_NAME/etc/xdg/autostart
mkdir -p build/$PKG_NAME/usr/share/applications
mkdir -p build/$PKG_NAME/usr/share/icons/hicolor/512x512/apps

# Copy binary
cp autobasix-print build/$PKG_NAME/usr/bin/
chmod 755 build/$PKG_NAME/usr/bin/autobasix-print

# Copy Icon
ICON_SRC="./internal/assets/icon.png"
if [ -f "$ICON_SRC" ]; then
    cp "$ICON_SRC" build/$PKG_NAME/usr/share/icons/hicolor/512x512/apps/autobasix-print.png
    chmod 644 build/$PKG_NAME/usr/share/icons/hicolor/512x512/apps/autobasix-print.png
else
    echo "Warning: Icon file not found at $ICON_SRC"
fi

# Create control file
cat <<EOT > build/$PKG_NAME/DEBIAN/control
Package: autobasix-print
Version: $VERSION
Section: utils
Priority: optional
Architecture: $ARCH
Maintainer: Autobasix <soporte@autobasix.com>
Conflicts: autobasix-bridge
Replaces: autobasix-bridge
Description: Autobasix Print
 Agente local hiperligero para la impresion silenciosa y automatica en el ecosistema POS de Autobasix.
EOT

# Create postinst script to kill old process on update
cat <<EOT > build/$PKG_NAME/DEBIAN/postinst
#!/bin/sh
set -e
if [ "\$1" = "configure" ]; then
    echo "Deteniendo versiones anteriores de Autobasix Print en memoria..."
    
    # Intento 1: Graceful shutdown via HTTP
    curl -X POST http://127.0.0.1:8182/shutdown 2>/dev/null || true
    sleep 1
    
    # Intento 2: Force kill fallbacks (solo exact match para no matarse a si mismo)
    killall autobasix-print autobasix-bridge 2>/dev/null || true
    
    echo "¡Actualización completada! Autobasix Print ya está instalado en tu menú de aplicaciones."
fi
exit 0
EOT
chmod 755 build/$PKG_NAME/DEBIAN/postinst

# Create prerm script to kill process on uninstallation
cat <<EOT > build/$PKG_NAME/DEBIAN/prerm
#!/bin/sh
set -e
if [ "\$1" = "remove" ] || [ "\$1" = "deconfigure" ]; then
    echo "Deteniendo Autobasix Print antes de desinstalar..."
    
    # Graceful shutdown
    curl -X POST http://127.0.0.1:8182/shutdown 2>/dev/null || true
    sleep 1
    
    # Force kill fallbacks
    killall autobasix-print autobasix-bridge 2>/dev/null || true
fi
exit 0
EOT
chmod 755 build/$PKG_NAME/DEBIAN/prerm

# Create Application Menu entry (.desktop)
cat <<EOT > build/$PKG_NAME/usr/share/applications/autobasix-print.desktop
[Desktop Entry]
Type=Application
Name=Autobasix Print
Comment=Bridge local para impresion de Autobasix POS
Exec=/usr/bin/autobasix-print
Icon=autobasix-print
Terminal=false
Categories=Utility;System;
EOT
chmod 644 build/$PKG_NAME/usr/share/applications/autobasix-print.desktop

# Create system-wide autostart desktop file (so it runs on boot automatically)
cat <<EOT > build/$PKG_NAME/etc/xdg/autostart/autobasix-print.desktop
[Desktop Entry]
Type=Application
Exec=/usr/bin/autobasix-print
Hidden=false
NoDisplay=false
X-GNOME-Autostart-enabled=true
Name=Autobasix Print
Comment=Bridge local para impresion de Autobasix
Icon=autobasix-print
EOT
chmod 644 build/$PKG_NAME/etc/xdg/autostart/autobasix-print.desktop

# Build the .deb
dpkg-deb --build build/$PKG_NAME

# Move the result to current directory
mv build/$PKG_NAME.deb .

echo "Done! Generated $PKG_NAME.deb"
