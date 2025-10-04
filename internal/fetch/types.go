package fetch

import (
	"context"
	"errors"
	"time"
)

// Message represents a raw email fetched from a remote provider.
type Message struct {
	ID  string
	Raw []byte
}

// ErrAlreadyExists indicates that the message has already been processed.
var ErrAlreadyExists = errors.New("message already exists")

// Connector abstracts a mail provider specific client capable of listing and
// retrieving messages.
type Connector interface {
	ListMessageIDs(ctx context.Context, since time.Time) ([]string, error)
	FetchMessage(ctx context.Context, id string) (*Message, error)
}
