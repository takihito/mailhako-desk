package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/takeda-akihito/mailhako-desk/internal/persistence/storage"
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
		"  account: personal\n" +
		"  scopes:\n    - https://mail.google.com/\n    - https://www.googleapis.com/auth/gmail.readonly\n" +
		"outlook:\n  enabled: true\n  clientId: outlook-client\n  clientSecret: outlook-secret\n" +
		"  tenantId: 11111111-2222-3333-4444-555555555555\n  redirectUri: http://localhost:3017/callback\n" +
		"  account: work\n  credentialsPath: \"" + filepath.Join(dir, "outlook.json") + "\"\n" +
		"  scopes:\n    - openid\n    - offline_access\n    - https://outlook.office.com/IMAP.AccessAsUser.All\n" +
		"database:\n  path: \"" + filepath.Join(dir, "emails.sqlite") + "\"\n" +
		"storage:\n  baseDir: \"" + filepath.Join(dir, "messages") + "\"\n" +
		"fetch:\n  markAsRead: false\n" +
		"imap:\n  server: imap.example.com\n  port: 993\n  useTLS: true\n  username: user\n  password: secret\n  mailbox: INBOX\n  tlsInsecureSkipVerify: true\n  oauth2:\n    clientId: imap-client\n    clientSecret: imap-secret\n    refreshToken: refresh-token\n")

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
	if cfg.Gmail.Account != "personal" {
		t.Fatalf("unexpected gmail account: %s", cfg.Gmail.Account)
	}
	if !cfg.Outlook.Enabled {
		t.Fatalf("expected outlook to be enabled")
	}
	if cfg.Outlook.ClientID != "outlook-client" {
		t.Fatalf("unexpected outlook client id: %s", cfg.Outlook.ClientID)
	}
	if cfg.Outlook.TenantID != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("unexpected outlook tenant id: %s", cfg.Outlook.TenantID)
	}
	if cfg.Outlook.Account != "work" {
		t.Fatalf("unexpected outlook account: %s", cfg.Outlook.Account)
	}
	if cfg.Outlook.CredentialsPath != filepath.Join(dir, "outlook.json") {
		t.Fatalf("unexpected outlook credentials path: %s", cfg.Outlook.CredentialsPath)
	}
	if len(cfg.Outlook.Scopes) != 3 {
		t.Fatalf("unexpected outlook scopes length: %d", len(cfg.Outlook.Scopes))
	}
	if cfg.Database.Path != filepath.Join(dir, "emails.sqlite") {
		t.Fatalf("unexpected database path: %s", cfg.Database.Path)
	}
	if cfg.Storage.BaseDir != filepath.Join(dir, "messages") {
		t.Fatalf("unexpected storage baseDir: %s", cfg.Storage.BaseDir)
	}
	if cfg.Fetch.MarkAsRead {
		t.Fatalf("expected fetch.markAsRead to be false")
	}
	if !cfg.IMAP.Enabled() {
		t.Fatalf("imap configuration should be enabled")
	}
	if cfg.IMAP.Port != 993 {
		t.Fatalf("unexpected imap port: %d", cfg.IMAP.Port)
	}
	if !cfg.IMAP.TLSInsecureSkipVerify {
		t.Fatalf("expected tlsInsecureSkipVerify to be true")
	}
	if !cfg.IMAP.OAuth2.Enabled() {
		t.Fatalf("expected oauth2 to be enabled")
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

func TestLoadConfigAppliesDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	path := filepath.Join(dir, "config.yaml")
	content := []byte("gmail:\n  clientId: a\n  clientSecret: b\n  redirectUri: http://127.0.0.1:9999/\n")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	defaultDB, err := defaultDatabasePath()
	if err != nil {
		t.Fatalf("defaultDatabasePath returned error: %v", err)
	}
	if cfg.Database.Path != defaultDB {
		t.Fatalf("expected database path %q, got %q", defaultDB, cfg.Database.Path)
	}

	defaultStore, err := storage.DefaultBaseDir()
	if err != nil {
		t.Fatalf("DefaultBaseDir returned error: %v", err)
	}
	if cfg.Storage.BaseDir != defaultStore {
		t.Fatalf("expected storage base %q, got %q", defaultStore, cfg.Storage.BaseDir)
	}
	if cfg.Gmail.Account != "gmail" {
		t.Fatalf("expected default account 'gmail', got %q", cfg.Gmail.Account)
	}
	if cfg.IMAP.Enabled() {
		t.Fatalf("imap should be disabled when server is empty")
	}
	if !cfg.Fetch.MarkAsRead {
		t.Fatalf("expected default fetch.markAsRead to be true")
	}
}

func TestOutlookConfigApplyDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	cfg := OutlookConfig{Enabled: true}
	if err := cfg.applyDefaults(); err != nil {
		t.Fatalf("applyDefaults returned error: %v", err)
	}
	if cfg.Account != "outlook" {
		t.Fatalf("expected default account 'outlook', got %q", cfg.Account)
	}
	if len(cfg.Scopes) != 3 {
		t.Fatalf("expected default scopes to be populated")
	}
	expectedPath := filepath.Join(dir, ".config", "mailhako-desk", "outlook_credentials.json")
	if cfg.CredentialsPath != expectedPath {
		t.Fatalf("unexpected default credentials path: got %q want %q", cfg.CredentialsPath, expectedPath)
	}
}

func TestOutlookConfigValidate(t *testing.T) {
	cfg := OutlookConfig{
		Enabled:         true,
		ClientID:        "client",
		ClientSecret:    "secret",
		TenantID:        "tenant",
		RedirectURI:     "http://localhost:3017/callback",
		Scopes:          []string{"openid"},
		CredentialsPath: "/tmp/outlook.json",
		Account:         "outlook",
	}
	if err := cfg.validate(); err != nil {
		t.Fatalf("validate returned error: %v", err)
	}

	invalid := OutlookConfig{Enabled: true}
	if err := invalid.validate(); err == nil {
		t.Fatalf("expected validation error for missing fields")
	}
}

func TestIMAPConfigApplyDefaults(t *testing.T) {
	cfg := IMAPConfig{Server: "imap.example.com", Username: "user", Password: "pass", UseTLS: true}
	if err := cfg.applyDefaults(); err != nil {
		t.Fatalf("applyDefaults returned error: %v", err)
	}
	if cfg.Port != 993 {
		t.Fatalf("expected default TLS port 993, got %d", cfg.Port)
	}
	if cfg.Mailbox != "INBOX" {
		t.Fatalf("expected default mailbox INBOX, got %s", cfg.Mailbox)
	}
}

func TestIMAPConfigValidate(t *testing.T) {
	cfg := IMAPConfig{Server: "imap.example.com", Username: "user", Password: "pass", Port: 993}
	if err := cfg.validate(); err != nil {
		t.Fatalf("validate returned error: %v", err)
	}

	oauth := IMAPConfig{Server: "imap.example.com", Username: "user", Port: 993, OAuth2: IMAPOAuthConfig{
		ClientID:     "id",
		ClientSecret: "secret",
		RefreshToken: "refresh",
		TokenURL:     "https://oauth2.googleapis.com/token",
	}}
	if err := oauth.validate(); err != nil {
		t.Fatalf("validate oauth config returned error: %v", err)
	}

	oauthMissing := IMAPConfig{Server: "imap.example.com", Username: "user", Port: 993, OAuth2: IMAPOAuthConfig{RefreshToken: "refresh"}}
	if err := oauthMissing.validate(); err == nil {
		t.Fatalf("expected error when oauth clientId is missing")
	}

	invalid := IMAPConfig{Server: "imap.example.com", Username: "", Password: "pass", Port: 993}
	if err := invalid.validate(); err == nil {
		t.Fatalf("expected validation error for missing username")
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
