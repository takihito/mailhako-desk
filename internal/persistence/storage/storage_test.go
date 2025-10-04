package storage

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultBaseDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)

	base, err := DefaultBaseDir()
	if err != nil {
		t.Fatalf("DefaultBaseDir returned error: %v", err)
	}

	expected := filepath.Join(dir, ".local", "share", "mailhako-desk", "messages")
	if base != expected {
		t.Fatalf("unexpected base dir: got %q want %q", base, expected)
	}
}

func TestSaveLoadDelete(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store, err := New(dir)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	messageID := "<message@example.com>"
	account := "work"
	content := []byte("MIME-Version: 1.0\n\nHello")

	path, err := store.Save(account, messageID, bytes.NewReader(content))
	if err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	if !strings.HasPrefix(path, store.BaseDir()) {
		t.Fatalf("expected path to reside under base dir: %q", path)
	}

	hash := hashMessageID(messageID)
	expectedDir := filepath.Join(store.BaseDir(), account, hash[:2], hash[2:4])
	if filepath.Dir(path) != expectedDir {
		t.Fatalf("unexpected directory: got %q want %q", filepath.Dir(path), expectedDir)
	}

	loaded, err := store.Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if !bytes.Equal(loaded, content) {
		t.Fatalf("loaded content mismatch: got %q want %q", loaded, content)
	}

	if err := store.Delete(path); err != nil {
		t.Fatalf("Delete returned error: %v", err)
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected file to be removed, stat err: %v", err)
	}
}

func TestSaveValidation(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	store, err := New(dir)
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	if _, err := store.Save("", "id", bytes.NewReader([]byte{})); err == nil {
		t.Fatal("expected error when account is empty")
	}
	if _, err := store.Save("account", "", bytes.NewReader([]byte{})); err == nil {
		t.Fatal("expected error when messageID is empty")
	}
}
