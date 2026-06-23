package autostart

import (
	"fmt"
	"golang.org/x/sys/windows/registry"
)

func isWindows() bool { return true }

func setupOS(execPath string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.ALL_ACCESS)
	if err != nil {
		return fmt.Errorf("could not open/create registry key: %v", err)
	}
	defer key.Close()

	err = key.SetStringValue("AutobasixPrint", fmt.Sprintf("\"%s\"", execPath))
	if err != nil {
		return fmt.Errorf("could not set registry value: %v", err)
	}

	return nil
}

func removeOS() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer key.Close()

	return key.DeleteValue("AutobasixPrint")
}

func cleanupLegacyOS() {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.ALL_ACCESS)
	if err == nil {
		defer key.Close()
		key.DeleteValue("AutobasixBridge")
		key.DeleteValue("Autobasix-Bridge") // En caso de que se haya usado este formato antes
	}
}
