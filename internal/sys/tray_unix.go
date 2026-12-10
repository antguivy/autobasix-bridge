//go:build !windows
// +build !windows

package sys

import (
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/autobasix/autobasix-bridge/internal/cloud"
	"github.com/autobasix/autobasix-bridge/internal/config"
	"github.com/autobasix/autobasix-bridge/internal/devices"
	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/server"
)

// RunTray starts the server. On Unix (without CGO), we just run a blocking server without a GUI tray.
func RunTray(port string, cfg config.Config, jobStore *jobs.Store, relay *cloud.Relay, registry *devices.Registry) {
	srv := server.NewServerWithOptions(port, cfg, jobStore, relay, registry, nil)

	log.Printf("Running in headless mode (no system tray on Unix by default)")

	go func() {
		if err := srv.Start(); err != nil {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	// Wait for interrupt signal to gracefully shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down Autobasix Print...")
	if relay != nil {
		relay.Stop()
	}
	os.Exit(0)
}
