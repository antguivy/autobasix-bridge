//go:build windows
// +build windows

package sys

import (
	"log"
	"os"

	"github.com/autobasix/autobasix-bridge/internal/server"
	"github.com/getlantern/systray"
	// "github.com/getlantern/systray/example/icon" // We can use a simple byte slice for the icon
)

// RunTray starts the tray and the server in the background
func RunTray(port string) {
	srv := server.NewServer(port)
	
	// Start HTTP server in a goroutine
	go func() {
		if err := srv.Start(); err != nil {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	systray.Run(onReady, onExit)
}

func onReady() {
	systray.SetTitle("Autobasix Bridge")
	systray.SetTooltip("Autobasix Print Bridge - :8182")
	
	// Set a generic 1x1 pixel icon (for now, in production replace with Autobasix logo bytes)
	systray.SetIcon([]byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
		0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
		0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
		0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
	})

	mStatus := systray.AddMenuItem("Estado: Conectado", "El puente de impresión está funcionando")
	mStatus.Disable()

	systray.AddSeparator()

	mQuit := systray.AddMenuItem("Cerrar", "Cierra el puente de impresión")

	go func() {
		<-mQuit.ClickedCh
		systray.Quit()
	}()
}

func onExit() {
	// Cleanup here
	os.Exit(0)
}
