package imap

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

	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"github.com/takeda-akihito/mailhako-desk/internal/fetch"
)

// Connector implements fetch.Connector for IMAP mailboxes.
type Connector struct {
	cfg            config.IMAPConfig
	mu             sync.Mutex
	uidByMessageID map[string]uint32
}

// NewConnector creates a new IMAP connector using the provided configuration.
func NewConnector(cfg config.IMAPConfig) *Connector {
	return &Connector{
		cfg:            cfg,
		uidByMessageID: make(map[string]uint32),
	}
}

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
		close(messages)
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
	// Replace contents in-place so existing readers keep seeing the same map instance.
	// This keeps us safe even if future fetcher logic calls into the connector concurrently.
	for k := range c.uidByMessageID {
		delete(c.uidByMessageID, k)
	}
	for k, v := range uidMap {
		c.uidByMessageID[k] = v
	}
	c.mu.Unlock()

	return messageIDs, nil
}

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
	items := []imap.FetchItem{section.FetchItem(), imap.FetchEnvelope}
	messages := make(chan *imap.Message, 1)
	done := make(chan error, 1)
	go func() {
		done <- cl.UidFetch(seqSet, items, messages)
		close(messages)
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
	address := fmt.Sprintf("%s:%d", c.cfg.Server, c.cfg.Port)
	dialer := &net.Dialer{}
	if deadline, ok := ctx.Deadline(); ok {
		dialer.Deadline = deadline
	}
	var (
		cl  *client.Client
		err error
	)
	if c.cfg.UseTLS {
		if c.cfg.TLSInsecureSkipVerify {
			// Disable certificate verification only when explicitly requested.
			// This should be limited to testing environments because it opens
			// the connection to man-in-the-middle attacks.
			slog.Default().Warn("imap tlsInsecureSkipVerify is enabled; certificate verification is skipped", "server", c.cfg.Server)
		}
		tlsConfig := &tls.Config{ // note: InsecureSkipVerify disables certificate checks
			ServerName:         c.cfg.Server,
			InsecureSkipVerify: c.cfg.TLSInsecureSkipVerify,
		}
		cl, err = client.DialWithDialerTLS(dialer, address, tlsConfig)
	} else {
		cl, err = client.DialWithDialer(dialer, address)
	}
	if err != nil {
		return nil, fmt.Errorf("dial imap server: %w", err)
	}

	if err := cl.Login(c.cfg.Username, c.cfg.Password); err != nil {
		cl.Logout()
		return nil, fmt.Errorf("imap login: %w", err)
	}

	return cl, nil
}

func (c *Connector) selectMailbox(cl *client.Client) error {
	mailbox := c.cfg.Mailbox
	if mailbox == "" {
		mailbox = "INBOX"
	}
	if _, err := cl.Select(mailbox, false); err != nil {
		return fmt.Errorf("select mailbox %s: %w", mailbox, err)
	}
	return nil
}

func (c *Connector) uidForMessageID(id string) uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.uidByMessageID[id]
}

func (c *Connector) storeUID(id string, uid uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uidByMessageID[id] = uid
}
