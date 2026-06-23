package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/autostart"
	"github.com/autobasix/autobasix-bridge/internal/sys"
)

func main() {
	port := flag.String("port", "8182", "Port to run the Autobasix Print on")
	devMode := flag.Bool("dev", false, "Run in development mode (do not install or configure autostart)")
	uninstallMode := flag.Bool("uninstall", false, "Uninstall the application and remove autostart")
	flag.Parse()

	if *uninstallMode {
		fmt.Println("Desinstalando Autobasix Print...")
		if err := autostart.Uninstall(); err != nil {
			log.Fatalf("Error durante la desinstalación: %v", err)
		}
		fmt.Println("¡Autobasix Print ha sido desinstalado correctamente!")
		os.Exit(0)
	}

	log.Printf("Initializing Autobasix Print...")

	// Limpiar archivos y configuraciones de autoinicio de la versión antigua "autobasix-bridge"
	autostart.CleanupLegacy()

	// Intento proactivo de apagar cualquier instancia zombie o previa en el mismo puerto
	// Esto garantiza la filosofía "Single Instance" en Windows/Mac/Linux
	// sin importar cómo el usuario haya dado doble click o instalado la app.
	shutdownOldInstance(*port)

	if !*devMode {
		if err := autostart.Setup(); err != nil {
			log.Printf("Aviso: No se pudo configurar el autoinicio o instalar: %v", err)
		}
	} else {
		log.Println("Running in DEV mode: skipping autostart installation.")
	}

	// Start the System Tray app (which also spawns the HTTP server)
	sys.RunTray(*port)
}

func shutdownOldInstance(port string) {
	client := http.Client{Timeout: 2 * time.Second}
	req, _ := http.NewRequest("POST", "http://127.0.0.1:"+port+"/shutdown", nil)
	resp, err := client.Do(req)
	if err == nil {
		resp.Body.Close()
		log.Println("Se encontró una instancia previa corriendo. Se ha enviado la señal de apagado.")
		// Dar tiempo a que el SO libere el socket TCP (evita el "bind: address already in use")
		time.Sleep(1 * time.Second)
	}
}
