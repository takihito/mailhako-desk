package gmail

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestConnectorListMessageIDsPaginates(t *testing.T) {
	client := &stubClient{
		pages: []stubListPage{
			{ids: []string{"a", "b"}, next: "token"},
			{ids: []string{"c"}},
		},
	}

	connector := NewConnector(client)
	ids, err := connector.ListMessageIDs(context.Background(), time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ListMessageIDs returned error: %v", err)
	}
	if len(ids) != 3 || ids[0] != "a" || ids[2] != "c" {
		t.Fatalf("unexpected ids: %v", ids)
	}
	if client.listCalls != 2 {
		t.Fatalf("expected 2 list calls, got %d", client.listCalls)
	}
}

func TestConnectorFetchMessage(t *testing.T) {
	client := &stubClient{
		messages: map[string][]byte{"id": []byte("raw-data")},
	}
	connector := NewConnector(client)

	msg, err := connector.FetchMessage(context.Background(), "id")
	if err != nil {
		t.Fatalf("FetchMessage returned error: %v", err)
	}
	if msg.ID != "id" {
		t.Fatalf("unexpected message id: %s", msg.ID)
	}
	if string(msg.Raw) != "raw-data" {
		t.Fatalf("unexpected raw data: %q", string(msg.Raw))
	}
}

func TestConnectorFetchMessageError(t *testing.T) {
	client := &stubClient{fetchErr: errors.New("boom")}
	connector := NewConnector(client)

	if _, err := connector.FetchMessage(context.Background(), "id"); err == nil {
		t.Fatal("expected error but got nil")
	}
}

type stubListPage struct {
	ids  []string
	next string
}

type stubClient struct {
	pages     []stubListPage
	listCalls int
	messages  map[string][]byte
	fetchErr  error
}

func (s *stubClient) ListMessages(ctx context.Context, query, pageToken string) ([]string, string, error) {
	if s.listCalls >= len(s.pages) {
		return nil, "", nil
	}
	page := s.pages[s.listCalls]
	s.listCalls++
	return page.ids, page.next, nil
}

func (s *stubClient) GetMessageRaw(ctx context.Context, id string) ([]byte, error) {
	if s.fetchErr != nil {
		return nil, s.fetchErr
	}
	if data, ok := s.messages[id]; ok {
		return data, nil
	}
	return nil, errors.New("not found")
}

var _ Client = (*stubClient)(nil)
