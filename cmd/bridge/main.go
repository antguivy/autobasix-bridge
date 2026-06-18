package main

import (
	"flag"
	"log"

	"github.com/autobasix/autobasix-bridge/internal/sys"
)

func main() {
	port := flag.String("port", "8182", "Port to run the Autobasix Bridge on")
	flag.Parse()

	log.Printf("Initializing Autobasix Print Bridge...")
	
	// Start the System Tray app (which also spawns the HTTP server)
	sys.RunTray(*port)
}
