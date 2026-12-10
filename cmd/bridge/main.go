package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/autostart"
	"github.com/autobasix/autobasix-bridge/internal/cloud"
	"github.com/autobasix/autobasix-bridge/internal/config"
	"github.com/autobasix/autobasix-bridge/internal/devices"
	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/logger"
	"github.com/autobasix/autobasix-bridge/internal/sys"
	"github.com/autobasix/autobasix-bridge/internal/updater"
	"github.com/autobasix/autobasix-bridge/internal/version"
)

func main() {
	port := flag.String("port", "8182", "Port to run the Autobasix Print on")
	devMode := flag.Bool("dev", false, "Run in development mode (do not install or configure autostart)")
	uninstallMode := flag.Bool("uninstall", false, "Uninstall the application and remove autostart")
	localOnly := flag.Bool("local-only", false, "Bind HTTP server only to 127.0.0.1 (disable LAN access)")
	requireToken := flag.Bool("require-token", false, "Require X-Autobasix-Token on non-loopback LAN requests")
	showToken := flag.Bool("show-token", false, "Print the local LAN pairing token and exit")
	apiURL := flag.String("api-url", "", "Autobasix API base URL for headless Cloud Relay pairing")
	pairCode := flag.String("pair-code", "", "6-character workstation pairing code for Cloud Relay")
	flag.Parse()

	if *uninstallMode {
		fmt.Println("Desinstalando Autobasix Print...")
		if err := autostart.Uninstall(); err != nil {
			log.Fatalf("Error durante la desinstalación: %v", err)
		}
		fmt.Println("¡Autobasix Print ha sido desinstalado correctamente!")
		os.Exit(0)
	}

	cfg := config.Load()
	if *showToken {
		fmt.Println(cfg.AuthToken)
		os.Exit(0)
	}

	if *localOnly {
		cfg.ListenAddr = "127.0.0.1"
	}
	if *requireToken {
		cfg.RequireTokenOnLAN = true
	}

	logger.Init()
	updater.CleanupOldArtifacts()
	log.Printf("Initializing Autobasix Print v%s...", version.Version)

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

	jobStore := jobs.NewStore(jobs.DefaultPath())
	registry := devices.NewRegistry()
	relay := cloud.NewRelay(config.DefaultPath(), cfg, jobStore)
	if *pairCode != "" {
		if *apiURL == "" {
			*apiURL = "https://api.autobasix.com"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if _, err := relay.Pair(ctx, cloud.PairRequest{
			APIURL:      *apiURL,
			PairingCode: *pairCode,
		}); err != nil {
			log.Printf("Aviso: fallo al emparejar Cloud Relay: %v", err)
		}
		cancel()
	} else {
		relay.Start()
	}

	// Start the System Tray app (which also spawns the HTTP server)
	sys.RunTray(*port, cfg, jobStore, relay, registry)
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
