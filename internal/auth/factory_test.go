package auth

import (
	"path/filepath"
	"testing"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
)

func TestNewGoogleCredentialManagerExpandsCredentialsPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	cfg := config.GmailConfig{
		ClientID:        "id",
		ClientSecret:    "secret",
		RedirectURI:     "http://127.0.0.1:9999/",
		Scopes:          []string{"scope"},
		CredentialsPath: "~/.config/credentials.json",
	}

	manager, err := NewGoogleCredentialManager(cfg)
	if err != nil {
		t.Fatalf("NewGoogleCredentialManager returned error: %v", err)
	}

	store, ok := manager.store.(*FileTokenStore)
	if !ok {
		t.Fatalf("expected FileTokenStore, got %T", manager.store)
	}

	expected := filepath.Join(dir, ".config", "credentials.json")
	if store.Path() != expected {
		t.Fatalf("unexpected credentials path: got %q want %q", store.Path(), expected)
	}
}

func TestNewGoogleCredentialManagerUsesDefaultPathWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	cfg := config.GmailConfig{
		ClientID:     "id",
		ClientSecret: "secret",
		RedirectURI:  "http://127.0.0.1:9999/",
		Scopes:       []string{"scope"},
	}

	manager, err := NewGoogleCredentialManager(cfg)
	if err != nil {
		t.Fatalf("NewGoogleCredentialManager returned error: %v", err)
	}

	store, ok := manager.store.(*FileTokenStore)
	if !ok {
		t.Fatalf("expected FileTokenStore, got %T", manager.store)
	}

	expected, err := DefaultCredentialsPath()
	if err != nil {
		t.Fatalf("DefaultCredentialsPath returned error: %v", err)
	}

	if store.Path() != expected {
		t.Fatalf("unexpected credentials path: got %q want %q", store.Path(), expected)
	}
}

func TestNewGoogleCredentialManagerRejectsUnsupportedUserExpansion(t *testing.T) {
	cfg := config.GmailConfig{
		ClientID:        "id",
		ClientSecret:    "secret",
		RedirectURI:     "http://127.0.0.1:9999/",
		Scopes:          []string{"scope"},
		CredentialsPath: "~other/credentials.json",
	}

	if _, err := NewGoogleCredentialManager(cfg); err == nil {
		t.Fatal("expected error for unsupported user expansion but got nil")
	}
}

func TestNewOutlookCredentialManagerExpandsCredentialsPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	cfg := config.OutlookConfig{
		Enabled:         true,
		ClientID:        "id",
		ClientSecret:    "secret",
		TenantID:        "tenant",
		RedirectURI:     "http://localhost:3017/",
		Scopes:          []string{"scope"},
		CredentialsPath: "~/.config/outlook.json",
		Account:         "outlook",
	}

	manager, err := NewOutlookCredentialManager(cfg)
	if err != nil {
		t.Fatalf("NewOutlookCredentialManager returned error: %v", err)
	}

	store, ok := manager.store.(*FileTokenStore)
	if !ok {
		t.Fatalf("expected FileTokenStore, got %T", manager.store)
	}

	expected := filepath.Join(dir, ".config", "outlook.json")
	if store.Path() != expected {
		t.Fatalf("unexpected credentials path: got %q want %q", store.Path(), expected)
	}
}

func TestResolveOutlookCredentialsPathUsesDefault(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	cfg := config.OutlookConfig{
		Enabled:      true,
		ClientID:     "id",
		ClientSecret: "secret",
		TenantID:     "tenant",
		RedirectURI:  "http://localhost:3017/",
		Scopes:       []string{"scope"},
		Account:      "outlook",
	}

	path, err := ResolveOutlookCredentialsPath(cfg)
	if err != nil {
		t.Fatalf("ResolveOutlookCredentialsPath returned error: %v", err)
	}

	expected := filepath.Join(dir, ".config", "mailhako-desk", "outlook_credentials.json")
	if path != expected {
		t.Fatalf("unexpected default credentials path: got %q want %q", path, expected)
	}
}
