#!/bin/bash
set -e

VERSION=${1:-"1.0.0"}
ARCH="amd64"
PKG_NAME="autobasix-bridge_${VERSION}_${ARCH}"

echo "Building .deb package: $PKG_NAME"

# Build the binary first
echo "Compiling Go binary..."
GOOS=linux GOARCH=amd64 go build -o autobasix-bridge ./cmd/bridge

# Create package structure
mkdir -p build/$PKG_NAME/DEBIAN
mkdir -p build/$PKG_NAME/usr/bin
mkdir -p build/$PKG_NAME/etc/xdg/autostart
mkdir -p build/$PKG_NAME/usr/share/applications
mkdir -p build/$PKG_NAME/usr/share/icons/hicolor/512x512/apps

# Copy binary
cp autobasix-bridge build/$PKG_NAME/usr/bin/
chmod 755 build/$PKG_NAME/usr/bin/autobasix-bridge

# Copy Icon
ICON_SRC="/home/anthony/projects/autobasix/frontend/public/icon-512x512.png"
if [ -f "$ICON_SRC" ]; then
    cp "$ICON_SRC" build/$PKG_NAME/usr/share/icons/hicolor/512x512/apps/autobasix-bridge.png
    chmod 644 build/$PKG_NAME/usr/share/icons/hicolor/512x512/apps/autobasix-bridge.png
else
    echo "Warning: Icon file not found at $ICON_SRC"
fi

# Create control file
cat <<EOT > build/$PKG_NAME/DEBIAN/control
Package: autobasix-bridge
Version: $VERSION
Section: utils
Priority: optional
Architecture: $ARCH
Maintainer: Autobasix <soporte@autobasix.com>
Description: Autobasix Print Bridge
 Agente local hiperligero para la impresion silenciosa y automatica en el ecosistema POS de Autobasix.
EOT

# Create postinst script to kill old process on update
cat <<EOT > build/$PKG_NAME/DEBIAN/postinst
#!/bin/sh
set -e
if [ "\$1" = "configure" ]; then
    echo "Deteniendo versiones anteriores de Autobasix Bridge en memoria..."
    
    # Intento 1: Graceful shutdown via HTTP
    curl -X POST http://127.0.0.1:8182/shutdown 2>/dev/null || true
    sleep 1
    
    # Intento 2: Force kill fallbacks
    killall autobasix-bridge 2>/dev/null || true
    pkill -f autobasix-bridge 2>/dev/null || true
    
    echo "¡Actualización completada! Autobasix Bridge ya está instalado en tu menú de aplicaciones."
fi
exit 0
EOT
chmod 755 build/$PKG_NAME/DEBIAN/postinst

# Create prerm script to kill process on uninstallation
cat <<EOT > build/$PKG_NAME/DEBIAN/prerm
#!/bin/sh
set -e
if [ "\$1" = "remove" ] || [ "\$1" = "deconfigure" ]; then
    echo "Deteniendo Autobasix Bridge antes de desinstalar..."
    
    # Graceful shutdown
    curl -X POST http://127.0.0.1:8182/shutdown 2>/dev/null || true
    sleep 1
    
    # Force kill fallbacks para liberar el puerto 8182 garantizado
    killall autobasix-bridge 2>/dev/null || true
    pkill -f autobasix-bridge 2>/dev/null || true
fi
exit 0
EOT
chmod 755 build/$PKG_NAME/DEBIAN/prerm

# Create Application Menu entry (.desktop)
cat <<EOT > build/$PKG_NAME/usr/share/applications/autobasix-bridge.desktop
[Desktop Entry]
Type=Application
Name=Autobasix Bridge
Comment=Bridge local para impresion de Autobasix POS
Exec=/usr/bin/autobasix-bridge
Icon=autobasix-bridge
Terminal=false
Categories=Utility;System;
EOT
chmod 644 build/$PKG_NAME/usr/share/applications/autobasix-bridge.desktop

# Create system-wide autostart desktop file (so it runs on boot automatically)
cat <<EOT > build/$PKG_NAME/etc/xdg/autostart/autobasix-bridge.desktop
[Desktop Entry]
Type=Application
Exec=/usr/bin/autobasix-bridge
Hidden=false
NoDisplay=false
X-GNOME-Autostart-enabled=true
Name=Autobasix Bridge
Comment=Bridge local para impresion de Autobasix
Icon=autobasix-bridge
EOT
chmod 644 build/$PKG_NAME/etc/xdg/autostart/autobasix-bridge.desktop

# Build the .deb
dpkg-deb --build build/$PKG_NAME

# Move the result to current directory
mv build/$PKG_NAME.deb .

echo "Done! Generated $PKG_NAME.deb"
