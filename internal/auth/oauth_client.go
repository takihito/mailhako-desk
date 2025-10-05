package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

// GoogleOAuthClient implements OAuthClient for Google's OAuth 2.0 endpoints.
type GoogleOAuthClient struct {
	config *oauth2.Config
}

// NewGoogleOAuthClient constructs an OAuth client from Gmail configuration.
func NewGoogleOAuthClient(cfg config.GmailConfig) (*GoogleOAuthClient, error) {
	oauthConfig, err := GmailOAuthConfig(cfg)
	if err != nil {
		return nil, err
	}

	return &GoogleOAuthClient{config: oauthConfig}, nil
}

// GmailOAuthConfig builds an oauth2.Config for Gmail based on the provided
// settings.
func GmailOAuthConfig(cfg config.GmailConfig) (*oauth2.Config, error) {
	if len(cfg.Scopes) == 0 {
		return nil, errors.New("at least one gmail scope must be configured")
	}

	return &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     google.Endpoint,
		RedirectURL:  cfg.RedirectURI,
		Scopes:       cfg.Scopes,
	}, nil
}

func (c *GoogleOAuthClient) AuthorizationURL(state string) string {
	return c.config.AuthCodeURL(state, oauth2.AccessTypeOffline)
}

func (c *GoogleOAuthClient) Exchange(ctx context.Context, code string) (*oauth2.Token, error) {
	token, err := c.config.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("exchange authorization code: %w", err)
	}
	return token, nil
}

func (c *GoogleOAuthClient) RefreshToken(ctx context.Context, refreshToken string) (*oauth2.Token, error) {
	source := c.config.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken})
	token, err := source.Token()
	if err != nil {
		if isInvalidGrantError(err) {
			return nil, ErrInvalidGrant
		}
		return nil, fmt.Errorf("refresh access token: %w", err)
	}
	if token.RefreshToken == "" {
		token.RefreshToken = refreshToken
	}
	return token, nil
}

func isInvalidGrantError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrInvalidGrant) {
		return true
	}

	var retrieveErr *oauth2.RetrieveError
	if errors.As(err, &retrieveErr) {
		if strings.Contains(strings.ToLower(string(retrieveErr.Body)), "invalid_grant") {
			return true
		}
	}

	return strings.Contains(strings.ToLower(err.Error()), "invalid_grant")
}
