# Autobasix Print

Agente local hiperligero para la impresión silenciosa y automática en el ecosistema POS de Autobasix.

Este micro-ejecutable rompe las limitaciones de seguridad de los navegadores web modernos (WebUSB / WebBluetooth), permitiendo que la plataforma web (Next.js) envíe tickets directamente a los puertos crudos del sistema operativo en menos de 50 milisegundos.

## 🚀 Características (State of the Art)
* **100% Silencioso**: Cero cuadros de diálogo emergentes.
* **Cero Dependencias (No Java)**: Ejecutable binario nativo. Clic y listo.
* **Interfaz Oculta (Windows)**: Corre en la bandeja del sistema (System Tray) sin estorbar al cajero.
* **Modo Headless (Linux/Mac)**: Corre como proceso de fondo para servidores.
* **Soporte Universal**:
  * `usb`: Cola "Raw" de Win32 API o `lp` crudo en UNIX. Evita la impresión de caracteres basura.
  * `network`: Sockets TCP (Puerto `9100`) para ticketeras Wi-Fi / Ethernet.
* **Seguridad Nivel Enterprise**: Middleware estricto de Anti-CSRF (`application/json` enforced) y validación de CORS.

---

## 📦 Arquitecturas Soportadas (Cross-Compilation)
Gracias a Go, generamos binarios nativos para cualquier entorno de hardware comercial:

| Sistema Operativo | Arquitectura | Uso principal |
| :--- | :--- | :--- |
| **Windows** | `amd64` (x64) | Laptops y PCs modernas. El 90% de tus clientes. |
| **Windows** | `386` (x86) | Cajas registradoras All-In-One antiguas (Puntos de Venta legacy). |
| **Windows** | `arm64` | Nuevas tablets o equipos con procesador Snapdragon. |
| **Linux** | `amd64` | Servidores Linux estándar. |
| **Linux** | `arm64` | Raspberry Pi 4/5 (64-bit), NUCs ARM. |
| **Linux** | `arm` | Raspberry Pi 3 o TV Boxes modificadas (32-bit). |
| **macOS** | `amd64` / `arm64` | Macs Intel y Apple Silicon (M1/M2/M3). |

---

## 📦 Instalación y Autoinicio (Para Producción)

El agente está diseñado para instalarse **con un solo doble clic** (Zero-Config), ideal para clientes finales:
1. El usuario descarga el ejecutable (`.exe` en Windows o binario en Linux/Mac).
2. Al ejecutarlo por primera vez (doble clic), el agente hace dos cosas automáticamente:
   * **Se copia a sí mismo** a una carpeta segura del usuario (`~/.autobasix/`).
   * **Configura el Autoinicio** (Registry en Windows, `.desktop` en Linux, LaunchAgent en macOS) para que se levante en segundo plano cada vez que el equipo se encienda o reinicie.
3. El servidor HTTP queda corriendo instantáneamente. El usuario no tiene que hacer nada más.

### ¿Cómo instalar en Linux (Ubuntu/Debian)?
Para Linux, la experiencia State of the Art (SOTA) es usar un paquete `.deb`. Entregamos un instalador nativo:
1. El usuario descarga `autobasix-print_1.0.0_amd64.deb`.
2. Le da doble clic y se abre el Centro de Software (o lo instala con `sudo dpkg -i autobasix-print_1.0.0_amd64.deb`).
3. El agente se instala en el sistema y configura su propio autoinicio nativo para todos los usuarios.

### ¿Cómo actualizar o desinstalar?
* **Actualizar (Windows/Mac):** Simplemente descarga la nueva versión y dale doble clic. Se sobreescribirá la instalación antigua automáticamente. En **Linux**, simplemente instala el nuevo `.deb`.
* **Desinstalar:** 
  * En **Windows/Mac**, corre el ejecutable desde tu terminal pasándole el argumento: `./autobasix-print -uninstall`.
  * En **Linux**, desinstálalo como cualquier otra app: `sudo apt remove autobasix-print`.

---

## 💻 Compilación y Pruebas en Local (Para Desarrolladores)

Si necesitas hacer cambios en el código y probarlos en tu máquina local (por ejemplo, en Linux), no es necesario subirlo a GitHub para compilarlo. Puedes compilar y correr localmente así:

### Requisitos
* Tener instalado [Go (Golang)](https://go.dev/doc/install) (versión 1.20 o superior).
* Dependencias de compilación para Linux (si compilas con interfaz gráfica en el futuro): `sudo apt install gcc libgtk-3-dev libappindicator3-dev`

### Pasos para compilar en Linux/Mac

1. Clona el repositorio e ingresa a la carpeta:
   ```bash
   git clone <url-de-tu-repo>
   cd autobasix-print
   ```
2. Descarga las dependencias:
   ```bash
   go mod tidy
   ```
3. Compila el binario. Usamos el flag `-dev` al ejecutarlo para que **NO** sobreescriba tu instalación de producción ni configure el autoinicio mientras desarrollas:
   ```bash
   go build -o autobasix-print ./cmd/bridge
   ./autobasix-print -dev
   ```

### Generar Instalador .deb (Linux)
Para empaquetar la aplicación para tus clientes de Ubuntu/Debian:
```bash
./scripts/build_deb.sh
```
Esto creará un archivo `autobasix-print_1.0.0_amd64.deb` listo para distribuir.

*Nota: Para compilar para Windows desde tu Linux, puedes cruzar la compilación:*
```bash
GOOS=windows GOARCH=amd64 go build -ldflags="-H windowsgui" -o autobasix-print-windows.exe ./cmd/bridge
```

---

## 🛠️ Cómo crear una Nueva Versión (Releases)

La compilación está automatizada mediante **GitHub Actions**. No necesitas compilar los binarios manualmente. Para generar instaladores actualizados, solo debes crear un *Tag* en Git:

1. Realiza tus cambios en el código y súbelos:
   ```bash
   git add .
   git commit -m "fix: mejora de conexión en impresoras tcp"
   git push origin main
   ```
2. Crea el Tag de versión (Asegúrate de que empiece con `v`):
   ```bash
   git tag v1.0.1
   ```
3. Empuja el Tag al repositorio:
   ```bash
   git push origin v1.0.1
   ```

Magia pura: Al empujar el tag, GitHub Actions arrancará servidores, cruzará la compilación para los 8 sistemas descritos arriba en menos de 30 segundos, y los adjuntará automáticamente en la pestaña **Releases** de este repositorio.

---

## 🔒 Repositorio Privado y Descargas para Clientes

**Respondiendo a la duda de infraestructura:** 
Sí, este repositorio en GitHub **debe y puede mantenerse PRIVADO** sin problemas.

**Sin embargo**, si el repositorio es privado, tus clientes *no podrán* descargar los `.exe` directamente desde la URL de GitHub Releases (les pedirá iniciar sesión). 

Para solucionar esto de manera profesional ("Marca Blanca"), tienes 2 opciones SOTA:

### Opción 1: El enfoque manual y limpio (Recomendado para V1)
1. Cuando GitHub Actions genere la Release, entras a tu GitHub, descargas el archivo `autobasix-print-windows-amd64.exe`.
2. Le cambias el nombre a algo amigable: `Instalador_Impresion_Autobasix.exe`.
3. Lo subes al Storage de tu Supabase (Buckets) y lo pones público.
4. En tu PWA (Next.js), el botón de descarga apunta a tu URL de Supabase. 
*(El código apenas cambiará, así que harás esto 1 o 2 veces al año).*

### Opción 2: Proxy Automático en FastAPI
Si no quieres descargar y subir archivos manualmente, puedes crear un endpoint en tu Backend de Python (`GET /api/v1/hardware/download-agent`). FastAPI usará un Token Personal de GitHub (PAT) guardado en tus variables de entorno para descargar el binario privado en vivo desde la API de GitHub y entregárselo al cliente.

---

## 🔌 Documentación de la API Local

Al ejecutar el agente, este levanta un servidor HTTP ultraligero en el puerto `8182`.

### `GET /status`
Devuelve el estado de conexión para que tu frontend Next.js encienda el botón en color verde.
```json
{"status": "ok", "version": "1.0.0"}
```

### `GET /printers`
Devuelve un array de strings con el nombre exacto de las impresoras registradas en el Panel de Control de Windows.
```json
{"printers": ["POS-D Basic 200", "Microsoft Print to PDF"]}
```

### `POST /print`
Ruta maestra para ejecutar impresiones.
```json
{
  "type": "usb",
  "target": "POS-D Basic 200",
  "data": "aG9sYSBtdW5kbw==" // Bytes ESC/POS codificados en Base64
}
```
*(Para mandar a imprimir desde la caja a la cocina, la web mandaría `type: "network"` y `target: "192.168.1.50:9100"` y el agente de la caja se encargará del ruteo local).*
