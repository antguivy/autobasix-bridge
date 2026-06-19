package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/sys"
)

func main() {
	port := flag.String("port", "8182", "Port to run the Autobasix Bridge on")
	flag.Parse()

	log.Printf("Initializing Autobasix Print Bridge...")

	// Intento proactivo de apagar cualquier instancia zombie o previa en el mismo puerto
	// Esto garantiza la filosofía "Single Instance" en Windows/Mac/Linux
	// sin importar cómo el usuario haya dado doble click o instalado la app.
	shutdownOldInstance(*port)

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
