package gmail

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/api/gmail/v1"
	"google.golang.org/api/googleapi"

	"github.com/takeda-akihito/mailhako-desk/internal/fetch"
)

// Client encapsulates the Gmail API operations used by the connector.
type Client interface {
	ListMessages(ctx context.Context, query, pageToken string) (ids []string, nextPageToken string, err error)
	GetMessageRaw(ctx context.Context, id string) ([]byte, error)
	ModifyMessage(ctx context.Context, id string, addLabelIDs, removeLabelIDs []string) error
}

// Connector implements fetch.Connector using Gmail API.
type Connector struct {
	client     Client
	markAsRead bool
}

// NewConnector creates a Gmail connector backed by the provided client.
func NewConnector(client Client, markAsRead bool) *Connector {
	return &Connector{client: client, markAsRead: markAsRead}
}

// ListMessageIDs retrieves all message IDs matching the query derived from the
// provided timestamp.
func (c *Connector) ListMessageIDs(ctx context.Context, since time.Time) ([]string, error) {
	if c == nil {
		return nil, fmt.Errorf("connector is nil")
	}
	query := fmt.Sprintf("after:%s", since.UTC().Format("2006/01/02"))
	var (
		ids       []string
		pageToken string
	)
	for {
		pageIDs, next, err := c.client.ListMessages(ctx, query, pageToken)
		if err != nil {
			return nil, fmt.Errorf("list gmail messages: %w", err)
		}
		ids = append(ids, pageIDs...)
		if next == "" {
			break
		}
		pageToken = next
	}
	return ids, nil
}

// FetchMessage returns the raw message for the given ID.
func (c *Connector) FetchMessage(ctx context.Context, id string) (*fetch.Message, error) {
	if c == nil {
		return nil, fmt.Errorf("connector is nil")
	}
	if id == "" {
		return nil, fmt.Errorf("message id must not be empty")
	}
	raw, err := c.client.GetMessageRaw(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get gmail message: %w", err)
	}
	if c.markAsRead {
		if err := c.client.ModifyMessage(ctx, id, nil, []string{"UNREAD"}); err != nil {
			return nil, fmt.Errorf("mark gmail message as read: %w", err)
		}
	}
	return &fetch.Message{ID: id, Raw: raw}, nil
}

// APIClient adapts the Gmail service to the Connector client interface.
type APIClient struct {
	service *gmail.Service
	userID  string
}

// NewAPIClient creates a client using the Gmail service and user identifier
// (typically "me").
func NewAPIClient(service *gmail.Service, userID string) *APIClient {
	return &APIClient{service: service, userID: userID}
}

// ListMessages implements the Client interface.
func (c *APIClient) ListMessages(ctx context.Context, query, pageToken string) ([]string, string, error) {
	call := c.service.Users.Messages.List(c.userID).Q(query).IncludeSpamTrash(false)
	if pageToken != "" {
		call = call.PageToken(pageToken)
	}
	call = call.Context(ctx)
	res, err := call.Do()
	if err != nil {
		return nil, "", err
	}
	ids := make([]string, 0, len(res.Messages))
	for _, message := range res.Messages {
		ids = append(ids, message.Id)
	}
	return ids, res.NextPageToken, nil
}

// GetMessageRaw implements the Client interface.
func (c *APIClient) GetMessageRaw(ctx context.Context, id string) ([]byte, error) {
	call := c.service.Users.Messages.Get(c.userID, id).Format("raw").Context(ctx)
	msg, err := call.Do()
	if err != nil {
		return nil, err
	}
	return decodeMessage(msg.Raw)
}

// ModifyMessage implements the Client interface to add/remove labels.
func (c *APIClient) ModifyMessage(ctx context.Context, id string, addLabelIDs, removeLabelIDs []string) error {
	req := &gmail.ModifyMessageRequest{
		AddLabelIds:    addLabelIDs,
		RemoveLabelIds: removeLabelIDs,
	}
	_, err := c.service.Users.Messages.Modify(c.userID, id, req).Context(ctx).Do()
	return err
}

// Ensure APIClient satisfies the Client interface.
var _ Client = (*APIClient)(nil)

// IsRateLimitError reports whether the provided error originates from Gmail
// indicating rate limiting.
func IsRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	var gerr *googleapi.Error
	if errors.As(err, &gerr) {
		return gerr.Code == 429
	}
	return false
}

func decodeMessage(raw string) ([]byte, error) {
	if raw == "" {
		return nil, fmt.Errorf("empty message")
	}

	// Gmail should return base64url without padding, but try a few strategies to be lenient.
	strategies := []struct {
		name string
		fn   func(string) ([]byte, error)
	}{
		{
			name: "base64url",
			fn: func(s string) ([]byte, error) {
				return base64.URLEncoding.WithPadding(base64.NoPadding).DecodeString(s)
			},
		},
		{
			name: "std",
			fn: func(s string) ([]byte, error) {
				return base64.StdEncoding.DecodeString(s)
			},
		},
		{
			name: "url+padding",
			fn: func(s string) ([]byte, error) {
				padding := len(s) % 4
				if padding > 0 {
					s += strings.Repeat("=", 4-padding)
				}
				return base64.URLEncoding.DecodeString(s)
			},
		},
	}

	var lastErr error
	for _, strategy := range strategies {
		data, err := strategy.fn(raw)
		if err == nil {
			return data, nil
		}
		lastErr = err
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("unable to decode message")
}
