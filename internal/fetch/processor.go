package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/mail"
	"strings"
	"time"

	"github.com/takeda-akihito/mailhako-desk/internal/persistence/database"
	"golang.org/x/net/html/charset"
)

// EmailRepository defines the subset of repository operations needed for
// processing fetched messages.
type EmailRepository interface {
	GetEmailByMessageID(ctx context.Context, messageID string) (database.Email, error)
	CreateEmail(ctx context.Context, email database.Email) (int64, error)
}

// ContentStore abstracts the storage backend for raw message bodies.
type ContentStore interface {
	Save(account, messageID string, r io.Reader) (string, error)
}

// Processor parses incoming messages, persists the body and stores metadata in
// the repository.
type Processor struct {
	repo  EmailRepository
	store ContentStore
	now   func() time.Time
}

// NewProcessor builds a Processor with the provided dependencies.
func NewProcessor(repo EmailRepository, store ContentStore) *Processor {
	return &Processor{
		repo:  repo,
		store: store,
		now:   time.Now,
	}
}

// Process persists the message for the specified provider/account and returns
// the stored email metadata.
func (p *Processor) Process(ctx context.Context, provider, account string, msg Message) (database.Email, error) {
	if p == nil {
		return database.Email{}, fmt.Errorf("processor is nil")
	}
	if msg.ID == "" {
		return database.Email{}, fmt.Errorf("message id must not be empty")
	}
	if len(msg.Raw) == 0 {
		return database.Email{}, fmt.Errorf("message raw content must not be empty")
	}

	if _, err := p.repo.GetEmailByMessageID(ctx, msg.ID); err == nil {
		return database.Email{}, ErrAlreadyExists
	} else if err != nil && !errors.Is(err, database.ErrNotFound) {
		return database.Email{}, fmt.Errorf("check existing message: %w", err)
	}

	parsed, err := mail.ReadMessage(bytes.NewReader(msg.Raw))
	if err != nil {
		return database.Email{}, fmt.Errorf("parse mail message: %w", err)
	}

	headers := parsed.Header
	messageID := headers.Get("Message-Id")
	if messageID == "" {
		messageID = headers.Get("Message-ID")
	}
	if messageID == "" {
		messageID = msg.ID
	}
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return database.Email{}, fmt.Errorf("message-id header is missing")
	}

	fromAddress, err := parseSingleAddress(headers, "From")
	if err != nil {
		return database.Email{}, fmt.Errorf("parse From header: %w", err)
	}

	receivedAt := parseReceivedAt(headers, p.now)

	toAddresses := parseAddressList(headers, "To")
	ccAddresses := parseAddressList(headers, "Cc")
	bccAddresses := parseAddressList(headers, "Bcc")

	bodyPath, err := p.store.Save(account, messageID, bytes.NewReader(msg.Raw))
	if err != nil {
		return database.Email{}, fmt.Errorf("store message body: %w", err)
	}

	email := database.Email{
		Provider:     strings.TrimSpace(provider),
		MessageID:    messageID,
		FromAddress:  fromAddress,
		ToAddresses:  toAddresses,
		CCAddresses:  ccAddresses,
		BCCAddresses: bccAddresses,
		Subject:      decodeHeader(headers.Get("Subject")),
		ReceivedAt:   receivedAt,
		BodyFilePath: bodyPath,
	}

	if _, err := p.repo.CreateEmail(ctx, email); err != nil {
		if isUniqueConstraintError(err) {
			return database.Email{}, ErrAlreadyExists
		}
		return database.Email{}, fmt.Errorf("create email record: %w", err)
	}

	return email, nil
}

func parseSingleAddress(h mail.Header, key string) (string, error) {
	value := decodeHeader(h.Get(key))
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("header %s is empty", key)
	}
	addr, err := mail.ParseAddress(value)
	if err != nil {
		return "", err
	}
	return addr.Address, nil
}

func parseAddressList(h mail.Header, key string) string {
	value := decodeHeader(h.Get(key))
	if strings.TrimSpace(value) == "" {
		return ""
	}
	addresses, err := mail.ParseAddressList(value)
	if err != nil {
		return value
	}
	result := make([]string, 0, len(addresses))
	for _, addr := range addresses {
		result = append(result, addr.Address)
	}
	return strings.Join(result, ",")
}

func parseReceivedAt(h mail.Header, now func() time.Time) time.Time {
	value := h.Get("Date")
	if strings.TrimSpace(value) == "" {
		return now().UTC()
	}
	parsed, err := mail.ParseDate(value)
	if err != nil {
		return now().UTC()
	}
	return parsed.UTC()
}

func isUniqueConstraintError(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "unique")
}

var wordDecoder = &mime.WordDecoder{CharsetReader: charset.NewReaderLabel}

func decodeHeader(value string) string {
	if strings.TrimSpace(value) == "" {
		return value
	}
	decoded, err := wordDecoder.DecodeHeader(value)
	if err != nil {
		return value
	}
	return decoded
}
