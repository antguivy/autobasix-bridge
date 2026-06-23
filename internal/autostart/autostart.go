package autostart

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CleanupLegacy removes remnants of the old "autobasix-bridge" installations.
func CleanupLegacy() {
	homeDir, err := os.UserHomeDir()
	if err == nil {
		legacyPath := filepath.Join(homeDir, ".autobasix", "autobasix-bridge")
		if isWindows() {
			legacyPath += ".exe"
		}
		os.Remove(legacyPath)
	}

	// Limpieza específica del OS (ej. Registro de Windows o .desktop de Linux)
	cleanupLegacyOS()
}

// Setup creates the installation directory, copies the executable there if it's not already there,
// and sets up the OS-specific autostart mechanism.
func Setup() error {
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("could not get executable path: %v", err)
	}

	// Si el binario ya está instalado en un directorio del sistema (ej. vía .deb en Linux),
	// no intentamos hacer una instalación por usuario.
	if strings.HasPrefix(exePath, "/usr/bin/") || strings.HasPrefix(exePath, "/opt/") {
		return nil
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("could not get home dir: %v", err)
	}

	installDir := filepath.Join(homeDir, ".autobasix")
	if err := os.MkdirAll(installDir, 0755); err != nil {
		return fmt.Errorf("could not create install dir: %v", err)
	}

	installPath := filepath.Join(installDir, "autobasix-print")
	if isWindows() {
		installPath += ".exe"
	}

	// If we are not already running from the installPath, copy it
	if exePath != installPath {
		if err := copyFile(exePath, installPath); err != nil {
			return fmt.Errorf("could not copy executable to install dir: %v", err)
		}
		// Make it executable on Unix
		if !isWindows() {
			os.Chmod(installPath, 0755)
		}
	}

	return setupOS(installPath)
}

func copyFile(src, dst string) error {
	sourceFileStat, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !sourceFileStat.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", src)
	}

	source, err := os.Open(src)
	if err != nil {
		return err
	}
	defer source.Close()

	destination, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer destination.Close()

	_, err = io.Copy(destination, source)
	return err
}

// Uninstall removes the autostart entry and the installed executable.
func Uninstall() error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("could not get home dir: %v", err)
	}

	installDir := filepath.Join(homeDir, ".autobasix")
	installPath := filepath.Join(installDir, "autobasix-print")
	if isWindows() {
		installPath += ".exe"
	}

	// Remove autostart OS registration
	if err := removeOS(); err != nil {
		fmt.Printf("Aviso al quitar autoinicio (puede que ya no exista): %v\n", err)
	}

	// Remove executable
	if err := os.Remove(installPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("could not remove executable %s: %v", installPath, err)
	}

	// Try to remove directory if empty
	os.Remove(installDir)

	return nil
}
