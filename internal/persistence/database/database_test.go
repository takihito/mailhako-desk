package database

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenAppliesMigrations(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()

	repo, err := Open(ctx, filepath.Join(dir, "emails.sqlite"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Fatalf("Close returned error: %v", err)
		}
	})

	var version int
	if err := repo.db.QueryRowContext(ctx, `SELECT version FROM schema_version LIMIT 1;`).Scan(&version); err != nil {
		t.Fatalf("failed to query schema version: %v", err)
	}
	if version != targetSchemaVersion {
		t.Fatalf("unexpected schema version: got %d want %d", version, targetSchemaVersion)
	}
}

func TestEmailCRUD(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()

	repo, err := Open(ctx, filepath.Join(dir, "emails.sqlite"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Fatalf("Close returned error: %v", err)
		}
	})

	receivedAt := time.Date(2024, 12, 25, 10, 30, 0, 0, time.UTC)

	email := Email{
		MessageID:    "<123@example.com>",
		FromAddress:  "alice@example.com",
		ToAddresses:  "bob@example.com",
		CCAddresses:  "carol@example.com",
		BCCAddresses: "",
		Subject:      "Hello",
		ReceivedAt:   receivedAt,
		BodyFilePath: "/tmp/messages/123",
	}

	id, err := repo.CreateEmail(ctx, email)
	if err != nil {
		t.Fatalf("CreateEmail returned error: %v", err)
	}
	if id == 0 {
		t.Fatal("expected CreateEmail to return a non-zero id")
	}

	stored, err := repo.GetEmailByMessageID(ctx, email.MessageID)
	if err != nil {
		t.Fatalf("GetEmailByMessageID returned error: %v", err)
	}

	if stored.MessageID != email.MessageID {
		t.Fatalf("unexpected message id: got %q want %q", stored.MessageID, email.MessageID)
	}
	if !stored.ReceivedAt.Equal(email.ReceivedAt) {
		t.Fatalf("unexpected received_at: got %v want %v", stored.ReceivedAt, email.ReceivedAt)
	}

	updated := email
	updated.Subject = "Updated subject"
	updated.BodyFilePath = "/tmp/messages/updated"
	updated.ReceivedAt = receivedAt.Add(2 * time.Hour)

	if err := repo.UpdateEmail(ctx, updated); err != nil {
		t.Fatalf("UpdateEmail returned error: %v", err)
	}

	afterUpdate, err := repo.GetEmailByMessageID(ctx, email.MessageID)
	if err != nil {
		t.Fatalf("GetEmailByMessageID after update returned error: %v", err)
	}
	if afterUpdate.Subject != updated.Subject {
		t.Fatalf("subject was not updated: got %q want %q", afterUpdate.Subject, updated.Subject)
	}
	if afterUpdate.BodyFilePath != updated.BodyFilePath {
		t.Fatalf("body file path was not updated: got %q want %q", afterUpdate.BodyFilePath, updated.BodyFilePath)
	}
	if !afterUpdate.ReceivedAt.Equal(updated.ReceivedAt) {
		t.Fatalf("received_at was not updated: got %v want %v", afterUpdate.ReceivedAt, updated.ReceivedAt)
	}

	if err := repo.DeleteEmailByMessageID(ctx, email.MessageID); err != nil {
		t.Fatalf("DeleteEmailByMessageID returned error: %v", err)
	}

	if _, err := repo.GetEmailByMessageID(ctx, email.MessageID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}

	if err := repo.DeleteEmailByMessageID(ctx, email.MessageID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound when deleting non-existent record, got %v", err)
	}
}
