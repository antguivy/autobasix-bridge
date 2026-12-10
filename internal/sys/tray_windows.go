//go:build windows
// +build windows

package sys

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"os/exec"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/assets"
	"github.com/autobasix/autobasix-bridge/internal/cloud"
	"github.com/autobasix/autobasix-bridge/internal/config"
	"github.com/autobasix/autobasix-bridge/internal/devices"
	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/logger"
	"github.com/autobasix/autobasix-bridge/internal/printer"
	"github.com/autobasix/autobasix-bridge/internal/server"
	"github.com/autobasix/autobasix-bridge/internal/updater"
	"github.com/autobasix/autobasix-bridge/internal/version"
	"github.com/getlantern/systray"
)

// RunTray starts the tray and the server in the background
func RunTray(port string, cfg config.Config, jobStore *jobs.Store, relay *cloud.Relay, registry *devices.Registry) {
	up := updater.New(
		jobStore,
		updater.WithChannel(cfg.UpdateChannel),
		updater.WithFeedURL(cfg.UpdateURL),
		updater.WithEd25519PublicKeyHex(version.UpdatePublicKeyHex),
		updater.WithRestartHooks(nil, func() {
			time.Sleep(100 * time.Millisecond)
			systray.Quit()
		}),
	)
	srv := server.NewServerWithOptions(port, cfg, jobStore, relay, registry, up)

	// Start HTTP server in a goroutine
	go func() {
		if err := srv.Start(); err != nil {
			log.Fatalf("Server failed: %v", err)
		}
	}()

	systray.Run(func() { onReady(port, up) }, func() {
		if relay != nil {
			relay.Stop()
		}
		onExit()
	})
}

func onReady(port string, up *updater.Updater) {
	systray.SetTitle("Autobasix Print")
	systray.SetTooltip(fmt.Sprintf("Autobasix Print v%s - :%s", version.Version, port))

	systray.SetIcon(assets.Icon)

	mStatus := systray.AddMenuItem(
		fmt.Sprintf("En línea (v%s · :%s)", version.Version, port),
		"El agente de impresión está activo",
	)
	mStatus.Disable()

	systray.AddSeparator()

	mTestPrint := systray.AddMenuItem("Imprimir ticket de prueba", "Envía un ticket de prueba a la impresora predeterminada")
	mDiagnostics := systray.AddMenuItem("Abrir diagnóstico", "Abre el resumen de estado y trabajos en el navegador")
	mLogs := systray.AddMenuItem("Abrir carpeta de logs", "Abre la carpeta donde se guardan los logs del agente")
	mUpdate := systray.AddMenuItem("Buscar actualización", "Verifica e instala actualizaciones verificadas")

	systray.AddSeparator()

	mQuit := systray.AddMenuItem("Cerrar", "Cierra el puente de impresión")

	go func() {
		for {
			select {
			case <-mTestPrint.ClickedCh:
				payload := "\x1b@\x1b!\x10AUTOBASIX PRINT\n\x1b!\x00Prueba de impresion OK\nPuerto :" + port + "\n\n\n\x1dV\x42\x00"
				err := printer.Print(printer.PrintRequest{
					Type:   "default",
					Target: "default",
					Format: "raw",
					Data:   base64.StdEncoding.EncodeToString([]byte(payload)),
				})
				if err != nil {
					log.Printf("Tray test print error: %v", err)
				}
			case <-mDiagnostics.ClickedCh:
				_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", fmt.Sprintf("http://127.0.0.1:%s/diagnostics", port)).Start()
			case <-mLogs.ClickedCh:
				_ = exec.Command("explorer", logger.Default().LogDir()).Start()
			case <-mUpdate.ClickedCh:
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
					defer cancel()
					chk, err := up.Check(ctx)
					if err != nil {
						log.Printf("Update check failed: %v", err)
						return
					}
					if !chk.UpdateAvailable {
						log.Printf("Already up to date (v%s)", chk.CurrentVersion)
						return
					}
					if _, err := up.Apply(ctx); err != nil {
						log.Printf("Update apply failed: %v", err)
					}
				}()
			case <-mQuit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()
}

func onExit() {
	_ = logger.Default().Close()
	os.Exit(0)
}
