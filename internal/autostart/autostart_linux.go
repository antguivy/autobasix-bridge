package autostart

import (
	"fmt"
	"os"
	"path/filepath"
)

func isWindows() bool { return false }

func setupOS(execPath string) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	autostartDir := filepath.Join(homeDir, ".config", "autostart")
	if err := os.MkdirAll(autostartDir, 0755); err != nil {
		return err
	}

	desktopFile := filepath.Join(autostartDir, "autobasix-print.desktop")

	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Exec=%s
Hidden=false
NoDisplay=false
X-GNOME-Autostart-enabled=true
Name=Autobasix Print
Comment=Bridge local para impresion de Autobasix
`, execPath)

	return os.WriteFile(desktopFile, []byte(content), 0644)
}

func removeOS() error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	desktopFile := filepath.Join(homeDir, ".config", "autostart", "autobasix-print.desktop")
	if err := os.Remove(desktopFile); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func cleanupLegacyOS() {
	homeDir, err := os.UserHomeDir()
	if err == nil {
		legacyDesktopFile := filepath.Join(homeDir, ".config", "autostart", "autobasix-bridge.desktop")
		os.Remove(legacyDesktopFile)
	}
}
