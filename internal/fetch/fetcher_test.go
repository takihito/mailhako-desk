package fetch

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/takeda-akihito/mailhako-desk/internal/persistence/database"
	"github.com/takeda-akihito/mailhako-desk/internal/persistence/storage"
)

func TestFetcherFetchSinceStoresNewMessages(t *testing.T) {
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

	connector := &stubConnector{
		ids: []string{"id-1", "id-2"},
		messages: map[string]*Message{
			"id-1": {ID: "<id-1@ex>", Raw: []byte("Message-ID: <id-1@ex>\r\nDate: Mon, 06 Jan 2025 20:00:00 +0000\r\nFrom: A <a@example.com>\r\nTo: B <b@example.com>\r\n\r\nBody")},
			"id-2": {ID: "<id-2@ex>", Raw: []byte("Message-ID: <id-2@ex>\r\nDate: Mon, 06 Jan 2025 21:00:00 +0000\r\nFrom: A <a@example.com>\r\nTo: C <c@example.com>\r\n\r\nBody")},
		},
		fetchCalls: make(map[string]int),
	}

	fetcher := NewFetcher(connector, processor, "gmail")

	result, err := fetcher.FetchSince(ctx, "work", time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("FetchSince returned error: %v", err)
	}

	if result.TotalIDs != 2 {
		t.Fatalf("unexpected TotalIDs: %d", result.TotalIDs)
	}
	if result.Processed != 2 {
		t.Fatalf("unexpected Processed: %d", result.Processed)
	}
	if result.SkippedExisting != 0 {
		t.Fatalf("unexpected SkippedExisting: %d", result.SkippedExisting)
	}

	if connector.fetchCalls["id-1"] != 1 || connector.fetchCalls["id-2"] != 1 {
		t.Fatalf("expected connector to fetch each message once, got %v", connector.fetchCalls)
	}

	// Second run should skip existing messages without fetching them again.
	result2, err := fetcher.FetchSince(ctx, "work", time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("FetchSince (second run) returned error: %v", err)
	}
	if result2.Processed != 0 {
		t.Fatalf("expected no new messages processed, got %d", result2.Processed)
	}
	if result2.SkippedExisting != 2 {
		t.Fatalf("expected skipped count 2, got %d", result2.SkippedExisting)
	}
	if connector.fetchCalls["id-1"] != 2 || connector.fetchCalls["id-2"] != 2 {
		t.Fatalf("expected second run to fetch records again due to provider ids, got %v", connector.fetchCalls)
	}
}

type stubConnector struct {
	ids        []string
	messages   map[string]*Message
	fetchCalls map[string]int
}

func (s *stubConnector) ListMessageIDs(context.Context, time.Time) ([]string, error) {
	return append([]string(nil), s.ids...), nil
}

func (s *stubConnector) FetchMessage(ctx context.Context, id string) (*Message, error) {
	s.fetchCalls[id]++
	if msg, ok := s.messages[id]; ok {
		return msg, nil
	}
	return nil, fmt.Errorf("message %s not found", id)
}
