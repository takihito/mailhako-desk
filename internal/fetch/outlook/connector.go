package outlook

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	imap "github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-sasl"

	"github.com/takeda-akihito/mailhako-desk/internal/auth"
	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"github.com/takeda-akihito/mailhako-desk/internal/fetch"
)

const (
	outlookServer  = "outlook.office365.com"
	outlookPort    = 993
	defaultMailbox = "INBOX"
)

// Connector implements fetch.Connector for Outlook IMAP access using OAuth 2.0.
type Connector struct {
	cfg          config.OutlookConfig
	credentials  *auth.CredentialManager
	markAsRead   bool
	mu           sync.Mutex
	uidByMessage map[string]uint32
}

// NewConnector creates a new Outlook connector backed by the provided credential manager.
func NewConnector(cfg config.OutlookConfig, credentials *auth.CredentialManager, markAsRead bool) (*Connector, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("outlook integration is disabled")
	}
	if credentials == nil {
		return nil, fmt.Errorf("credential manager must not be nil")
	}
	if strings.TrimSpace(cfg.Account) == "" {
		return nil, fmt.Errorf("outlook account must not be empty")
	}

	return &Connector{
		cfg:          cfg,
		credentials:  credentials,
		markAsRead:   markAsRead,
		uidByMessage: make(map[string]uint32),
	}, nil
}

// ListMessageIDs retrieves message IDs updated since the given time.
func (c *Connector) ListMessageIDs(ctx context.Context, since time.Time) ([]string, error) {
	cl, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer cl.Logout()

	if err := c.selectMailbox(cl); err != nil {
		return nil, err
	}

	criteria := imap.NewSearchCriteria()
	criteria.Since = since

	uids, err := cl.UidSearch(criteria)
	if err != nil {
		return nil, fmt.Errorf("imap search: %w", err)
	}
	if len(uids) == 0 {
		return nil, nil
	}

	seqSet := new(imap.SeqSet)
	seqSet.AddNum(uids...)

	messages := make(chan *imap.Message, len(uids))
	done := make(chan error, 1)
	go func() {
		done <- cl.UidFetch(seqSet, []imap.FetchItem{imap.FetchEnvelope}, messages)
	}()

	uidMap := make(map[string]uint32)
	var messageIDs []string
	for msg := range messages {
		if msg == nil || msg.Envelope == nil {
			continue
		}
		messageID := strings.TrimSpace(msg.Envelope.MessageId)
		if messageID == "" {
			continue
		}
		uidMap[messageID] = msg.Uid
		messageIDs = append(messageIDs, messageID)
	}

	if err := <-done; err != nil {
		return nil, fmt.Errorf("imap fetch envelope: %w", err)
	}

	c.mu.Lock()
	c.uidByMessage = uidMap
	c.mu.Unlock()

	return messageIDs, nil
}

// FetchMessage downloads the full message for the provided Message-ID.
func (c *Connector) FetchMessage(ctx context.Context, id string) (*fetch.Message, error) {
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("message id must not be empty")
	}

	uid := c.uidForMessageID(id)

	cl, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer cl.Logout()

	if err := c.selectMailbox(cl); err != nil {
		return nil, err
	}

	if uid == 0 {
		criteria := imap.NewSearchCriteria()
		criteria.Header.Add("Message-ID", id)
		uids, err := cl.UidSearch(criteria)
		if err != nil {
			return nil, fmt.Errorf("imap search by message-id: %w", err)
		}
		if len(uids) == 0 {
			return nil, fmt.Errorf("message %s not found", id)
		}
		uid = uids[0]
		c.storeUID(id, uid)
	}

	seqSet := new(imap.SeqSet)
	seqSet.AddNum(uid)

	section := &imap.BodySectionName{}
	if !c.markAsRead {
		section.Peek = true
	}
	items := []imap.FetchItem{section.FetchItem(), imap.FetchEnvelope}
	messages := make(chan *imap.Message, 1)
	done := make(chan error, 1)
	go func() {
		done <- cl.UidFetch(seqSet, items, messages)
	}()

	msg := <-messages
	if msg == nil {
		if err := <-done; err != nil {
			return nil, fmt.Errorf("imap fetch: %w", err)
		}
		return nil, fmt.Errorf("imap fetch returned no message")
	}

	if err := <-done; err != nil {
		return nil, fmt.Errorf("imap fetch: %w", err)
	}

	body := msg.GetBody(section)
	if body == nil {
		return nil, fmt.Errorf("imap fetch returned empty body")
	}

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, body); err != nil {
		return nil, fmt.Errorf("read message body: %w", err)
	}

	messageID := id
	if msg.Envelope != nil && strings.TrimSpace(msg.Envelope.MessageId) != "" {
		messageID = strings.TrimSpace(msg.Envelope.MessageId)
	}

	return &fetch.Message{ID: messageID, Raw: buf.Bytes()}, nil
}

func (c *Connector) dial(ctx context.Context) (*client.Client, error) {
	address := fmt.Sprintf("%s:%d", outlookServer, outlookPort)
	dialer := &net.Dialer{}
	if deadline, ok := ctx.Deadline(); ok {
		dialer.Deadline = deadline
	}

	tlsConfig := &tls.Config{
		ServerName: outlookServer,
	}

	cl, err := client.DialWithDialerTLS(dialer, address, tlsConfig)
	if err != nil {
		return nil, fmt.Errorf("dial outlook imap: %w", err)
	}

	if err := c.authenticate(ctx, cl); err != nil {
		cl.Logout()
		return nil, err
	}

	return cl, nil
}

func (c *Connector) authenticate(ctx context.Context, cl *client.Client) error {
	logger := slog.Default().With("component", "outlook_imap_auth")

	token, err := c.credentials.GetToken(ctx, nil)
	if err != nil {
		logger.Error("failed to obtain outlook oauth token", "error", err)
		return fmt.Errorf("obtain oauth token: %w", err)
	}

	accessToken := strings.TrimSpace(token.AccessToken)
	if accessToken == "" {
		return fmt.Errorf("oauth token missing access token")
	}

	authenticator := newXOAUTH2Client(c.cfg.Account, accessToken)
	if err := cl.Authenticate(authenticator); err != nil {
		logger.Error("outlook imap authentication failed", "error", err)
		return fmt.Errorf("imap xoauth2 auth: %w", err)
	}

	logger.Info("outlook imap authentication succeeded")
	return nil
}

func (c *Connector) selectMailbox(cl *client.Client) error {
	if _, err := cl.Select(defaultMailbox, false); err != nil {
		return fmt.Errorf("select mailbox %s: %w", defaultMailbox, err)
	}
	return nil
}

func (c *Connector) uidForMessageID(id string) uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.uidByMessage[id]
}

func (c *Connector) storeUID(id string, uid uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uidByMessage[id] = uid
}

type xoauth2Client struct {
	username string
	token    string
}

func newXOAUTH2Client(username, token string) sasl.Client {
	return &xoauth2Client{username: username, token: token}
}

func (c *xoauth2Client) Start() (string, []byte, error) {
	msg := fmt.Sprintf("user=%s\x01auth=Bearer %s\x01\x01", c.username, c.token)
	return "XOAUTH2", []byte(msg), nil
}

func (c *xoauth2Client) Next(challenge []byte) ([]byte, error) {
	// XOAUTH2 は 1 ステップで完結する認証方式であり、サーバーからの追加チャレンジは想定されない。
	// RFC 7628 に基づき、チャレンジが届いた場合は異常として扱う。
	if len(challenge) > 0 {
		return nil, sasl.ErrUnexpectedServerChallenge
	}
	return nil, nil
}
