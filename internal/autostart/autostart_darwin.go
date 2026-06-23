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

	launchAgentsDir := filepath.Join(homeDir, "Library", "LaunchAgents")
	if err := os.MkdirAll(launchAgentsDir, 0755); err != nil {
		return err
	}

	plistFile := filepath.Join(launchAgentsDir, "com.autobasix.print.plist")

	content := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.autobasix.print</string>
    <key>ProgramArguments</key>
    <array>
        <string>%s</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
</dict>
</plist>
`, execPath)

	return os.WriteFile(plistFile, []byte(content), 0644)
}

func removeOS() error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}

	plistFile := filepath.Join(homeDir, "Library", "LaunchAgents", "com.autobasix.print.plist")
	if err := os.Remove(plistFile); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func cleanupLegacyOS() {
	homeDir, err := os.UserHomeDir()
	if err == nil {
		legacyPlistFile := filepath.Join(homeDir, "Library", "LaunchAgents", "com.autobasix.bridge.plist")
		os.Remove(legacyPlistFile)
	}
}
