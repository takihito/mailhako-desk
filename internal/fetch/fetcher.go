package fetch

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/takeda-akihito/mailhako-desk/internal/persistence/database"
)

// Fetcher orchestrates listing messages from a connector and storing them using
// the processor.
type Fetcher struct {
	connector Connector
	processor *Processor
	provider  string
}

// Result summarises the outcome of a fetch operation.
type Result struct {
	TotalIDs        int
	SkippedExisting int
	Processed       int
}

// NewFetcher constructs a Fetcher instance.
func NewFetcher(connector Connector, processor *Processor, provider string) *Fetcher {
	return &Fetcher{connector: connector, processor: processor, provider: provider}
}

// FetchSince retrieves messages updated since the specified time for the given
// account.
func (f *Fetcher) FetchSince(ctx context.Context, account string, since time.Time) (Result, error) {
	if f == nil {
		return Result{}, fmt.Errorf("fetcher is nil")
	}
	ids, err := f.connector.ListMessageIDs(ctx, since)
	if err != nil {
		return Result{}, fmt.Errorf("list message ids: %w", err)
	}

	res := Result{TotalIDs: len(ids)}

	for _, id := range ids {
		exists, err := f.exists(ctx, id)
		if err != nil {
			return res, err
		}
		if exists {
			res.SkippedExisting++
			continue
		}

		message, err := f.connector.FetchMessage(ctx, id)
		if err != nil {
			return res, fmt.Errorf("fetch message %s: %w", id, err)
		}
		if message == nil {
			return res, fmt.Errorf("fetch message %s: connector returned nil", id)
		}
		if message.ID == "" {
			message.ID = id
		}

		_, err = f.processor.Process(ctx, f.provider, account, *message)
		if err != nil {
			if errors.Is(err, ErrAlreadyExists) {
				res.SkippedExisting++
				continue
			}
			return res, fmt.Errorf("process message %s: %w", id, err)
		}

		res.Processed++
	}

	return res, nil
}

func (f *Fetcher) exists(ctx context.Context, id string) (bool, error) {
	_, err := f.processor.repo.GetEmailByMessageID(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, database.ErrNotFound) {
		return false, nil
	}
	return false, fmt.Errorf("check existing message: %w", err)
}
