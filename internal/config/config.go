package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// CloudConfig stores optional Cloud-to-Edge SSE print relay credentials.
type CloudConfig struct {
	Enabled        bool   `json:"enabled"`
	APIURL         string `json:"api_url,omitempty"`
	AccessToken    string `json:"access_token,omitempty"`
	WorkspaceID    string `json:"workspace_id,omitempty"`
	BranchID       string `json:"branch_id,omitempty"`
	PrinterWidth   int    `json:"printer_width,omitempty"`
	DefaultPrinter string `json:"default_printer,omitempty"`
	WorkspaceName  string `json:"workspace_name,omitempty"`
}

// Config stores persistent local agent settings in ~/.autobasix/config.json.
type Config struct {
	ListenAddr        string      `json:"listen_addr"`
	RequireTokenOnLAN bool        `json:"require_token_on_lan"`
	AuthToken         string      `json:"auth_token"`
	UpdateChannel     string      `json:"update_channel,omitempty"` // "stable" (default) | "canary"
	UpdateURL         string      `json:"update_url,omitempty"`
	Cloud             CloudConfig `json:"cloud,omitempty"`
}

func DefaultDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), ".autobasix")
	}
	return filepath.Join(homeDir, ".autobasix")
}

func DefaultPath() string {
	return filepath.Join(DefaultDir(), "config.json")
}

func generateToken() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "autobasix-local-token"
	}
	return hex.EncodeToString(buf)
}

// Load reads config from ~/.autobasix/config.json, creating defaults and a random
// pairing token if the file does not exist yet.
func Load() Config {
	return LoadFrom(DefaultPath())
}

// LoadFrom reads config from a specific path, creating it if missing.
func LoadFrom(path string) Config {
	cfg := Config{
		ListenAddr:        "0.0.0.0",
		RequireTokenOnLAN: false,
	}

	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}

	dirty := false
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "0.0.0.0"
		dirty = true
	}
	if cfg.AuthToken == "" {
		cfg.AuthToken = generateToken()
		dirty = true
	}

	if _, err := os.Stat(path); os.IsNotExist(err) || dirty {
		_ = SaveTo(path, cfg)
	}

	return cfg
}

// SaveTo writes config atomically with restrictive permissions (0600).
func SaveTo(path string, cfg Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
