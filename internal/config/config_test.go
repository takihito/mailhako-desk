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

func TestGmailConfigValidateRequiredFields(t *testing.T) {
	tests := []struct {
		name    string
		cfg     GmailConfig
		wantErr string
	}{
		{
			name: "missing client id",
			cfg: GmailConfig{
				ClientSecret: "secret",
				RedirectURI:  "http://127.0.0.1:9999/",
				Scopes:       []string{"scope"},
			},
			wantErr: "gmail.clientId must not be empty",
		},
		{
			name: "missing client secret",
			cfg: GmailConfig{
				ClientID:    "id",
				RedirectURI: "http://127.0.0.1:9999/",
				Scopes:      []string{"scope"},
			},
			wantErr: "gmail.clientSecret must not be empty",
		},
		{
			name: "missing redirect uri",
			cfg: GmailConfig{
				ClientID:     "id",
				ClientSecret: "secret",
				Scopes:       []string{"scope"},
			},
			wantErr: "gmail.redirectUri must not be empty",
		},
		{
			name: "empty scope entry",
			cfg: GmailConfig{
				ClientID:     "id",
				ClientSecret: "secret",
				RedirectURI:  "http://127.0.0.1:9999/",
				Scopes:       []string{""},
			},
			wantErr: "gmail.scopes[0] must not be empty",
		},
		{
			name: "valid config",
			cfg: GmailConfig{
				ClientID:     "id",
				ClientSecret: "secret",
				RedirectURI:  "http://127.0.0.1:9999/",
				Scopes:       []string{"scope"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error %q but got nil", tt.wantErr)
			}
			if err.Error() != tt.wantErr {
				t.Fatalf("unexpected error: got %q want %q", err.Error(), tt.wantErr)
			}
		})
	}
}
