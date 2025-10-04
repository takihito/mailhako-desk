package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// PromptFunc prompts the user to complete OAuth authentication and returns
// the authorisation code obtained from the provider.
type PromptFunc func(authURL string) (code string, err error)

// OAuthClient defines the minimal OAuth 2.0 operations required by the manager.
type OAuthClient interface {
	AuthorizationURL(state string) string
	Exchange(ctx context.Context, code string) (*oauth2.Token, error)
	RefreshToken(ctx context.Context, refreshToken string) (*oauth2.Token, error)
}

// TokenStore persists OAuth tokens between executions.
type TokenStore interface {
	Load() (*oauth2.Token, error)
	Save(token *oauth2.Token) error
	Clear() error
}

var (
	// ErrInteractiveLoginRequired indicates that no valid credentials are
	// available and an interactive OAuth flow must be performed.
	ErrInteractiveLoginRequired = errors.New("interactive login required")

	// ErrInvalidGrant is returned when the OAuth provider rejects a refresh
	// token, typically because it has been revoked by the user.
	ErrInvalidGrant = errors.New("invalid_grant")
)

// CredentialManager retrieves and refreshes OAuth credentials as necessary.
type CredentialManager struct {
	oauth  OAuthClient
	store  TokenStore
	now    func() time.Time
	leeway time.Duration
	state  func() (string, error)
}

// NewCredentialManager constructs a CredentialManager.
func NewCredentialManager(oauth OAuthClient, store TokenStore) *CredentialManager {
	return &CredentialManager{
		oauth:  oauth,
		store:  store,
		now:    time.Now,
		leeway: time.Minute,
		state:  generateState,
	}
}

// GetToken returns a valid OAuth token, refreshing or performing the
// authorisation flow when necessary.
func (m *CredentialManager) GetToken(ctx context.Context, prompt PromptFunc) (*oauth2.Token, error) {
	if m == nil {
		return nil, errors.New("credential manager is nil")
	}

	token, err := m.store.Load()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			token = nil
		} else {
			return nil, fmt.Errorf("load stored token: %w", err)
		}
	}

	if m.tokenUsable(token) {
		return token, nil
	}

	if token != nil && token.RefreshToken != "" {
		refreshed, refreshErr := m.oauth.RefreshToken(ctx, token.RefreshToken)
		if refreshErr != nil {
			if errors.Is(refreshErr, ErrInvalidGrant) {
				if clearErr := m.store.Clear(); clearErr != nil && !errors.Is(clearErr, fs.ErrNotExist) {
					return nil, fmt.Errorf("clear credentials after invalid grant: %w", clearErr)
				}
				token = nil
			} else {
				return nil, fmt.Errorf("refresh access token: %w", refreshErr)
			}
		} else {
			if refreshed.RefreshToken == "" {
				refreshed.RefreshToken = token.RefreshToken
			}
			if err := m.store.Save(refreshed); err != nil {
				return nil, fmt.Errorf("save refreshed token: %w", err)
			}
			return refreshed, nil
		}
	}

	if prompt == nil {
		return nil, ErrInteractiveLoginRequired
	}

	state, err := m.state()
	if err != nil {
		return nil, fmt.Errorf("generate oauth state: %w", err)
	}

	authURL := m.oauth.AuthorizationURL(state)
	code, err := prompt(authURL)
	if err != nil {
		return nil, fmt.Errorf("authorization prompt: %w", err)
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, errors.New("authorization code must not be empty")
	}

	freshToken, err := m.oauth.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("exchange authorization code: %w", err)
	}
	if freshToken.RefreshToken == "" && token != nil {
		freshToken.RefreshToken = token.RefreshToken
	}

	if err := m.store.Save(freshToken); err != nil {
		return nil, fmt.Errorf("save new token: %w", err)
	}

	return freshToken, nil
}

func (m *CredentialManager) tokenUsable(token *oauth2.Token) bool {
	if token == nil {
		return false
	}
	if token.AccessToken == "" {
		return false
	}
	if token.Expiry.IsZero() {
		return true
	}
	return token.Expiry.After(m.now().Add(m.leeway))
}

func generateState() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
