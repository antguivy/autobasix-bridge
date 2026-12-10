package config

import (
	"path/filepath"
	"testing"
)

func TestLoadFromCreatesAndPersistsToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	cfg1 := LoadFrom(path)
	if cfg1.ListenAddr != "0.0.0.0" {
		t.Fatalf("expected default ListenAddr 0.0.0.0, got %q", cfg1.ListenAddr)
	}
	if len(cfg1.AuthToken) != 32 {
		t.Fatalf("expected 32-char hex auth token, got %q", cfg1.AuthToken)
	}

	cfg1.RequireTokenOnLAN = true
	cfg1.Cloud = CloudConfig{
		Enabled:      true,
		APIURL:       "https://api.autobasix.com",
		WorkspaceID:  "ws-123",
		PrinterWidth: 48,
	}
	if err := SaveTo(path, cfg1); err != nil {
		t.Fatalf("SaveTo failed: %v", err)
	}

	cfg2 := LoadFrom(path)
	if !cfg2.RequireTokenOnLAN || cfg2.AuthToken != cfg1.AuthToken {
		t.Fatalf("reloaded config mismatch: %+v", cfg2)
	}
	if !cfg2.Cloud.Enabled || cfg2.Cloud.APIURL != "https://api.autobasix.com" || cfg2.Cloud.WorkspaceID != "ws-123" {
		t.Fatalf("reloaded cloud config mismatch: %+v", cfg2.Cloud)
	}
}
