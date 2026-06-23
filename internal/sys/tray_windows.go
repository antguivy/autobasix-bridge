//go:build windows
// +build windows

package sys

import (
	"log"
	"os"

	"github.com/autobasix/autobasix-bridge/internal/assets"
	"github.com/autobasix/autobasix-bridge/internal/server"
	"github.com/getlantern/systray"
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
	systray.SetTitle("Autobasix Print")
	systray.SetTooltip("Autobasix Print - :8182")

	systray.SetIcon(assets.Icon)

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
