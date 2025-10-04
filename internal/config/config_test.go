package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfigPath(t *testing.T) {
	t.Setenv("HOME", filepath.Join(string(os.PathSeparator), "tmp", "mailhako"))

	path, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("DefaultConfigPath returned error: %v", err)
	}

	expected := filepath.Join(string(os.PathSeparator), "tmp", "mailhako", ".config", "mailhako-desk", "config.yaml")
	if path != expected {
		t.Fatalf("unexpected path. got %q want %q", path, expected)
	}
}

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	configPath := filepath.Join(dir, "config.yaml")
	content := []byte("log:\n  level: debug\n  format: json\n  path: \"" + filepath.Join(dir, "app.log") + "\"\n" +
		"gmail:\n  clientId: test-client\n  clientSecret: test-secret\n  redirectUri: http://127.0.0.1:9999/\n" +
		"  scopes:\n    - https://mail.google.com/\n    - https://www.googleapis.com/auth/gmail.readonly\n")

	if err := os.WriteFile(configPath, content, 0o600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if cfg.Logging.Level != "debug" {
		t.Fatalf("unexpected log level: %s", cfg.Logging.Level)
	}
	if cfg.Logging.Format != "json" {
		t.Fatalf("unexpected log format: %s", cfg.Logging.Format)
	}
	if cfg.Logging.Path == "" {
		t.Fatalf("expected log path to be set")
	}
	if cfg.Gmail.ClientID != "test-client" {
		t.Fatalf("unexpected gmail client id: %s", cfg.Gmail.ClientID)
	}
	if len(cfg.Gmail.Scopes) != 2 {
		t.Fatalf("unexpected gmail scopes length: %d", len(cfg.Gmail.Scopes))
	}
}

func TestLoadConfigValidationError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("log:\n  level: verbose\n"), 0o600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	if _, err := Load(path); err == nil {
		t.Fatal("expected validation error but got none")
	}
}
