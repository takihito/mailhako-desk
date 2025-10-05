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
