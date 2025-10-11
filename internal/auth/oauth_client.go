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

type configuredOAuthClient struct {
	config *oauth2.Config
}

func newConfiguredOAuthClient(cfg *oauth2.Config) (*configuredOAuthClient, error) {
	if cfg == nil {
		return nil, errors.New("oauth2 config must not be nil")
	}
	return &configuredOAuthClient{config: cfg}, nil
}

// NewGoogleOAuthClient constructs an OAuth client from Gmail configuration.
func NewGoogleOAuthClient(cfg config.GmailConfig) (OAuthClient, error) {
	oauthConfig, err := GmailOAuthConfig(cfg)
	if err != nil {
		return nil, err
	}

	return newConfiguredOAuthClient(oauthConfig)
}

// NewOutlookOAuthClient constructs an OAuth client from Outlook configuration.
func NewOutlookOAuthClient(cfg config.OutlookConfig) (OAuthClient, error) {
	oauthConfig, err := OutlookOAuthConfig(cfg)
	if err != nil {
		return nil, err
	}
	return newConfiguredOAuthClient(oauthConfig)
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

// OutlookOAuthConfig builds an oauth2.Config for Outlook based on the provided settings.
func OutlookOAuthConfig(cfg config.OutlookConfig) (*oauth2.Config, error) {
	if !cfg.Enabled {
		return nil, errors.New("outlook integration is disabled")
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, errors.New("outlook client id must not be empty")
	}
	if strings.TrimSpace(cfg.ClientSecret) == "" {
		return nil, errors.New("outlook client secret must not be empty")
	}
	tenant := strings.TrimSpace(cfg.TenantID)
	if tenant == "" {
		return nil, errors.New("outlook tenant id must not be empty")
	}
	if strings.TrimSpace(cfg.RedirectURI) == "" {
		return nil, errors.New("outlook redirect uri must not be empty")
	}
	if len(cfg.Scopes) == 0 {
		return nil, errors.New("at least one outlook scope must be configured")
	}

	endpoint := oauth2.Endpoint{
		AuthURL:  fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/authorize", tenant),
		TokenURL: fmt.Sprintf("https://login.microsoftonline.com/%s/oauth2/v2.0/token", tenant),
	}

	return &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint:     endpoint,
		RedirectURL:  cfg.RedirectURI,
		Scopes:       cfg.Scopes,
	}, nil
}

func (c *configuredOAuthClient) AuthorizationURL(state string) string {
	return c.config.AuthCodeURL(state, oauth2.AccessTypeOffline)
}

func (c *configuredOAuthClient) Exchange(ctx context.Context, code string) (*oauth2.Token, error) {
	token, err := c.config.Exchange(ctx, code)
	if err != nil {
		return nil, fmt.Errorf("exchange authorization code: %w", err)
	}
	return token, nil
}

func (c *configuredOAuthClient) RefreshToken(ctx context.Context, refreshToken string) (*oauth2.Token, error) {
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
