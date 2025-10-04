package auth

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestFileTokenStoreRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewFileTokenStore(filepath.Join(dir, "credentials.json"))

	original := &oauth2.Token{
		AccessToken:  "access",
		TokenType:    "Bearer",
		RefreshToken: "refresh",
		Expiry:       time.Now().Add(2 * time.Hour).Round(time.Second),
	}

	if err := store.Save(original); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	stat, err := os.Stat(store.Path())
	if err != nil {
		t.Fatalf("Stat returned error: %v", err)
	}
	if stat.Mode().Perm() != 0o600 {
		t.Fatalf("unexpected file permissions: %v", stat.Mode().Perm())
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if loaded.AccessToken != original.AccessToken {
		t.Fatalf("unexpected access token: %s", loaded.AccessToken)
	}
	if loaded.RefreshToken != original.RefreshToken {
		t.Fatalf("unexpected refresh token: %s", loaded.RefreshToken)
	}
	if !loaded.Expiry.Equal(original.Expiry) {
		t.Fatalf("unexpected expiry: %v", loaded.Expiry)
	}
}

func TestFileTokenStoreClear(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store := NewFileTokenStore(filepath.Join(dir, "credentials.json"))

	if err := store.Clear(); err != nil {
		t.Fatalf("Clear on missing file returned error: %v", err)
	}

	token := &oauth2.Token{AccessToken: "token"}
	if err := store.Save(token); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	if err := store.Clear(); err != nil {
		t.Fatalf("Clear returned error: %v", err)
	}

	if _, err := store.Load(); err == nil {
		t.Fatal("expected error when loading after clear")
	}
}
