package fetch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/takeda-akihito/mailhako-desk/internal/persistence/database"
	"github.com/takeda-akihito/mailhako-desk/internal/persistence/storage"
)

func TestProcessorProcessStoresEmail(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	repo, err := database.Open(ctx, filepath.Join(dir, "emails.sqlite"))
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}
	t.Cleanup(func() {
		if cerr := repo.Close(); cerr != nil {
			t.Fatalf("failed to close database: %v", cerr)
		}
	})

	storeDir := filepath.Join(dir, "messages")
	store, err := storage.New(storeDir)
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}

	processor := NewProcessor(repo, store)

	raw := "Message-ID: <123@example.com>\r\n" +
		"Date: Mon, 06 Jan 2025 20:00:00 +0000\r\n" +
		"From: Alice <alice@example.com>\r\n" +
		"To: Bob <bob@example.com>, Carol <carol@example.com>\r\n" +
		"Subject: Hello\r\n" +
		"\r\n" +
		"Hello world"

	msg := Message{ID: "<123@example.com>", Raw: []byte(raw)}

	email, err := processor.Process(ctx, "gmail", "work", msg)
	if err != nil {
		t.Fatalf("Process returned error: %v", err)
	}

	if email.MessageID != "<123@example.com>" {
		t.Fatalf("unexpected MessageID: %s", email.MessageID)
	}
	if email.FromAddress != "alice@example.com" {
		t.Fatalf("unexpected FromAddress: %s", email.FromAddress)
	}
	if email.Subject != "Hello" {
		t.Fatalf("unexpected Subject: %s", email.Subject)
	}
	if !strings.Contains(email.ToAddresses, "bob@example.com") || !strings.Contains(email.ToAddresses, "carol@example.com") {
		t.Fatalf("unexpected ToAddresses: %s", email.ToAddresses)
	}
	if email.Provider != "gmail" {
		t.Fatalf("unexpected Provider: %s", email.Provider)
	}

	if _, err := os.Stat(email.BodyFilePath); err != nil {
		t.Fatalf("expected body file to exist: %v", err)
	}
	body, err := os.ReadFile(email.BodyFilePath)
	if err != nil {
		t.Fatalf("failed to read stored body: %v", err)
	}
	if string(body) != raw {
		t.Fatalf("stored body mismatch: got %q want %q", string(body), raw)
	}

	stored, err := repo.GetEmailByMessageID(ctx, "<123@example.com>")
	if err != nil {
		t.Fatalf("GetEmailByMessageID failed: %v", err)
	}
	if stored.BodyFilePath != email.BodyFilePath {
		t.Fatalf("BodyFilePath mismatch: %s", stored.BodyFilePath)
	}
	if !stored.ReceivedAt.Equal(time.Date(2025, 1, 6, 20, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected ReceivedAt: %v", stored.ReceivedAt)
	}
	if stored.Provider != "gmail" {
		t.Fatalf("unexpected stored Provider: %s", stored.Provider)
	}

	if _, err := processor.Process(ctx, "gmail", "work", msg); err == nil || !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}
}

func TestProcessorProcessMissingMessageID(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	repo, err := database.Open(ctx, filepath.Join(dir, "emails.sqlite"))
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}
	t.Cleanup(func() {
		repo.Close()
	})

	store, err := storage.New(filepath.Join(dir, "messages"))
	if err != nil {
		t.Fatalf("failed to create storage: %v", err)
	}

	processor := NewProcessor(repo, store)

	msg := Message{ID: "", Raw: []byte("From: test@example.com\r\n\r\nbody")}

	if _, err := processor.Process(ctx, "gmail", "work", msg); err == nil {
		t.Fatal("expected error for missing message id")
	}
}
