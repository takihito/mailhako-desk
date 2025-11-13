package database

import (
	"context"
	"errors"
	"fmt"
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
		Provider:     "gmail",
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
	if stored.Provider != email.Provider {
		t.Fatalf("unexpected provider: got %q want %q", stored.Provider, email.Provider)
	}

	byID, err := repo.GetEmailByID(ctx, stored.ID)
	if err != nil {
		t.Fatalf("GetEmailByID returned error: %v", err)
	}
	if byID.MessageID != stored.MessageID {
		t.Fatalf("GetEmailByID mismatch: got %q want %q", byID.MessageID, stored.MessageID)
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
	if afterUpdate.Provider != updated.Provider {
		t.Fatalf("provider was not preserved: got %q want %q", afterUpdate.Provider, updated.Provider)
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

	if _, err := repo.GetEmailByID(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for GetEmailByID on missing record, got %v", err)
	}
}

func TestListEmailsSince(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()

	repo, err := Open(ctx, filepath.Join(dir, "emails.sqlite"))
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	t.Cleanup(func() {
		repo.Close()
	})

	baseTime := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		email := Email{
			Provider:     "gmail",
			MessageID:    fmt.Sprintf("<%d@example.com>", i),
			FromAddress:  "alice@example.com",
			Subject:      fmt.Sprintf("Subject %d", i),
			ToAddresses:  "bob@example.com",
			ReceivedAt:   baseTime.Add(time.Duration(i) * time.Hour),
			BodyFilePath: fmt.Sprintf("/tmp/messages/%d", i),
		}
		if _, err := repo.CreateEmail(ctx, email); err != nil {
			t.Fatalf("CreateEmail failed: %v", err)
		}
	}

	special := Email{
		Provider:     "gmail",
		MessageID:    "<special@example.com>",
		FromAddress:  "alice@example.com",
		Subject:      "Budget_2025 100%",
		ToAddresses:  "bob@example.com",
		ReceivedAt:   baseTime.Add(4 * time.Hour),
		BodyFilePath: "/tmp/messages/special",
	}
	if _, err := repo.CreateEmail(ctx, special); err != nil {
		t.Fatalf("CreateEmail for special subject failed: %v", err)
	}

	emails, err := repo.ListEmailsSince(ctx, baseTime.Add(30*time.Minute), "subject", 10)
	if err != nil {
		t.Fatalf("ListEmailsSince returned error: %v", err)
	}
	if len(emails) != 2 {
		t.Fatalf("expected 2 emails, got %d", len(emails))
	}
	if emails[0].MessageID != "<2@example.com>" {
		t.Fatalf("expected most recent email first, got %s", emails[0].MessageID)
	}
	if emails[0].Provider != "gmail" {
		t.Fatalf("unexpected provider for most recent email: %s", emails[0].Provider)
	}

	emails, err = repo.ListEmailsSince(ctx, baseTime.Add(-time.Hour), "Subject 1", 5)
	if err != nil {
		t.Fatalf("ListEmailsSince with filter returned error: %v", err)
	}
	if len(emails) != 1 || emails[0].MessageID != "<1@example.com>" {
		t.Fatalf("subject filter mismatch: %v", emails)
	}

	emails, err = repo.ListEmailsSince(ctx, baseTime.Add(-time.Hour), "Budget_2025 100%", 5)
	if err != nil {
		t.Fatalf("ListEmailsSince with escaped filter returned error: %v", err)
	}
	if len(emails) != 1 || emails[0].MessageID != special.MessageID {
		t.Fatalf("escaped subject filter mismatch: %v", emails)
	}
}
