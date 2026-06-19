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

# Copy binary
cp autobasix-bridge build/$PKG_NAME/usr/bin/
chmod 755 build/$PKG_NAME/usr/bin/autobasix-bridge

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
    
    # Intento 1: Graceful shutdown via HTTP (Funciona universalmente sin depender de 'killall')
    curl -X POST http://127.0.0.1:8182/shutdown 2>/dev/null || true
    
    # Pausa breve para permitir la liberación del puerto
    sleep 1
    
    # Intento 2: Force kill fallbacks (por si acaso el puerto cambió o el bridge está colgado)
    killall autobasix-bridge 2>/dev/null || true
    pkill -f autobasix-bridge 2>/dev/null || true
    
    echo "¡Actualización completada! Puedes iniciarlo desde el menú de aplicaciones."
fi
exit 0
EOT
chmod 755 build/$PKG_NAME/DEBIAN/postinst

# Create system-wide autostart desktop file
cat <<EOT > build/$PKG_NAME/etc/xdg/autostart/autobasix-bridge.desktop
[Desktop Entry]
Type=Application
Exec=/usr/bin/autobasix-bridge
Hidden=false
NoDisplay=false
X-GNOME-Autostart-enabled=true
Name=Autobasix Bridge
Comment=Bridge local para impresion de Autobasix
EOT

chmod 644 build/$PKG_NAME/etc/xdg/autostart/autobasix-bridge.desktop

# Build the .deb
dpkg-deb --build build/$PKG_NAME

# Move the result to current directory
mv build/$PKG_NAME.deb .

echo "Done! Generated $PKG_NAME.deb"
