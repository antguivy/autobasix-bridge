# Autobasix Print

Agente local hiperligero para la impresión silenciosa y automática en el ecosistema POS de Autobasix.

Este micro-ejecutable rompe las limitaciones de seguridad de los navegadores web modernos (WebUSB / WebBluetooth), permitiendo que la plataforma web (Next.js) envíe tickets directamente a los puertos crudos del sistema operativo en menos de 50 milisegundos.

## 🚀 Características (State of the Art)
* **100% Silencioso**: Cero cuadros de diálogo emergentes.
* **Cero Dependencias (No Java)**: Ejecutable binario nativo. Clic y listo.
* **Interfaz Oculta (Windows)**: Corre en la bandeja del sistema (System Tray) sin estorbar al cajero.
* **Modo Headless (Linux/Mac)**: Corre como proceso de fondo para servidores.
* **Soporte Universal (`raw` y `pdf`)**:
  * `usb` / `default` (`raw`): Cola "Raw" de Win32 API o `lp -o raw` en UNIX. Evita la impresión de caracteres basura.
  * `usb` / `default` (`pdf`): Renderizado in-process con `go-pdfium` (WebAssembly, `CGO_ENABLED=0`) + GDI en Windows, o CUPS `lp` en Linux/macOS con soporte de copias, tamaño de papel (`A4`, `LETTER`, `LEGAL`, `A5`) y orientación.
  * `network` (`raw`): Sockets TCP (Puerto `9100`, timeout de conexión/escritura) para ticketeras Wi-Fi / Ethernet.
* **Concurrencia Segura**: Serialización de trabajos por impresora destino (`lockForTarget`) y límite de payload de `25 MiB`.
* **Seguridad Nivel Enterprise**: Middleware estricto de Anti-CSRF (`application/json` enforced), validación estricta de CORS (`https://*.autobasix.com`, `.localhost`, `.local`, RFC1918 LAN) y soporte de **Private Network Access (PNA)** para Chromium.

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
1. El usuario descarga `autobasix-print_2.0.0_amd64.deb`.
2. Le da doble clic y se abre el Centro de Software (o lo instala con `sudo dpkg -i autobasix-print_2.0.0_amd64.deb`).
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
* Tener instalado [Go (Golang)](https://go.dev/doc/install) (versión 1.26 o superior).
* No requiere CGO (`CGO_ENABLED=0`), incluso para compilar el motor PDF en Windows (usa `go-pdfium` sobre `wazero` WebAssembly).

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
3. Ejecuta las pruebas unitarias:
   ```bash
   go test -race ./...
   ```
4. Compila el binario. Usamos el flag `-dev` al ejecutarlo para que **NO** sobreescriba tu instalación de producción ni configure el autoinicio mientras desarrollas:
   ```bash
   go build -o autobasix-print ./cmd/bridge
   ./autobasix-print -dev
   ```

### Generar Instalador .deb (Linux)
Para empaquetar la aplicación para tus clientes de Ubuntu/Debian:
```bash
./scripts/build_deb.sh 2.0.0
```
Esto creará un archivo `autobasix-print_2.0.0_amd64.deb` listo para distribuir.

*Nota: Para compilar para Windows desde tu Linux, puedes cruzar la compilación:*
```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H windowsgui -X github.com/autobasix/autobasix-bridge/internal/version.Version=2.0.0" -o autobasix-print-windows.exe ./cmd/bridge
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
Devuelve el estado de conexión, versión y capacidades para que el frontend Next.js habilite funciones según la versión del agente.
```json
{
  "status": "ok",
  "version": "2.0.0",
  "app": "Autobasix Print",
  "capabilities": {
    "formats": ["raw", "pdf"],
    "transports": ["usb", "network", "default"],
    "os": "windows",
    "arch": "amd64"
  }
}
```

### `GET /capabilities`
Devuelve únicamente `version` y `capabilities` soportadas por esta instancia.

### `GET /printers`
Devuelve la lista de nombres (`printers`) y el detalle con bandera `is_default` (`details`).
```json
{
  "printers": ["POS-D Basic 200", "Microsoft Print to PDF"],
  "details": [
    {"name": "POS-D Basic 200", "is_default": true},
    {"name": "Microsoft Print to PDF", "is_default": false}
  ]
}
```

### `POST /print`
Ruta maestra para ejecutar impresiones (`raw` o `pdf`, payload máximo `25 MiB`). Soporta `job_id` opcional para idempotencia (*exactly-once* ante reintentos).
```json
{
  "job_id": "comanda:ticket-123",
  "type": "usb",
  "target": "POS-D Basic 200",
  "format": "raw",
  "data": "aG9sYSBtdW5kbw==",
  "options": {
    "copies": 1,
    "paper_size": "A4",
    "orientation": "portrait",
    "job_name": "Autobasix Document"
  }
}
```
*(Para impresoras Ethernet/Wi-Fi en cocina se usa `type: "network"` y `target: "192.168.1.50:9100"` con `format: "raw"`. El formato `"pdf"` requiere `type: "usb"` o `"default"`).*

### `GET /jobs` y `POST /jobs/{id}/retry`
Lista los últimos 200 trabajos persistidos (`printed`, `failed`, `in_flight`) y permite reintentar trabajos fallidos desde el frontend o soporte.

### `POST /printers/probe`
Verifica la conectividad TCP `9100` (con consulta opcional ESC/POS `DLE EOT 1`) o el estado en el spooler del sistema operativo.

### `GET /diagnostics`
Expone versión, OS/arquitectura, uptime, estado de impresoras, resumen de trabajos, estado del Cloud Relay y las últimas 50 líneas de log en memoria (además de logs rotados en `~/.autobasix/logs/`).

### Cloud Relay 24/7 (`/v1/cloud/*` y `-api-url` / `-pair-code`)
Permite vincular el agente directamente a `autobasix-api` mediante un código de emparejamiento de Estación (6 dígitos) para escuchar eventos SSE `print:job` en segundo plano e imprimir comandas sin depender de tener un navegador abierto:
* `GET /v1/cloud/status` — Estado de conexión del relay (nunca expone el JWT).
* `POST /v1/cloud/pair` — Vincula con `{"api_url": "...", "pairing_code": "A7B9K2"}`.
* `POST /v1/cloud/unpair` — Desvincula y limpia credenciales locales.
* En servidores Linux headless puedes vincular por CLI: `./autobasix-print -api-url https://api.autobasix.com -pair-code A7B9K2`.
* Todos los endpoints están versionados bajo `/v1/` (`/v1/print`, `/v1/printers`, `/v1/jobs`, `/v1/diagnostics`, `/v1/cloud/*`, `/v1/devices`, `/v1/update/*`) manteniendo los alias raíz por retrocompatibilidad.

### Dispositivos y Auto-Actualización (`/v1/devices`, `/v1/update/*`)
* `GET /v1/devices`: Inventario unificado de hardware conectado (impresoras del SO + adaptadores extensibles para balanzas/lectores/visores en `internal/devices`).
* `GET /v1/update/check` y `POST /v1/update/apply`: Verifica releases en GitHub (`checksums.txt` SHA256 y firma Ed25519 opcional), espera cola vacía (`in_flight == 0`) y realiza reemplazo atómico con rollback `.bak`.
* Scripts de empaquetado adicionales: [autobasix-print.iss](scripts/autobasix-print.iss) (Inno Setup Windows) y [build_macos.sh](scripts/build_macos.sh) (bundle `.app`/`.pkg`).

### Seguridad LAN opcional (`-local-only` / `-require-token`)
* Por defecto escucha en `0.0.0.0:8182`. Puedes restringir a loopback con `-local-only`.
* Puedes exigir token en peticiones LAN con `-require-token` (o `require_token_on_lan: true` en `~/.autobasix/config.json`). Consulta el token localmente con `./autobasix-print -show-token` o `GET /auth/token` desde `127.0.0.1`.
