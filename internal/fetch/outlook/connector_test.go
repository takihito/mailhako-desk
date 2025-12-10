package outlook

import (
	"context"
	"testing"

	"github.com/takeda-akihito/mailhako-desk/internal/auth"
	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"golang.org/x/oauth2"
)

type fakeOAuthClient struct{}

func (fakeOAuthClient) AuthorizationURL(string) string { return "" }
func (fakeOAuthClient) Exchange(context.Context, string) (*oauth2.Token, error) {
	return &oauth2.Token{}, nil
}
func (fakeOAuthClient) RefreshToken(context.Context, string) (*oauth2.Token, error) {
	return &oauth2.Token{}, nil
}

type fakeTokenStore struct{}

func (fakeTokenStore) Load() (*oauth2.Token, error) { return &oauth2.Token{}, nil }
func (fakeTokenStore) Save(*oauth2.Token) error     { return nil }
func (fakeTokenStore) Clear() error                 { return nil }

func newFakeCredentialManager() *auth.CredentialManager {
	return auth.NewCredentialManager(fakeOAuthClient{}, fakeTokenStore{})
}

func TestNewConnectorRequiresEnabled(t *testing.T) {
	manager := newFakeCredentialManager()
	cfg := config.OutlookConfig{
		Enabled: false,
		Account: "user@example.com",
	}
	if _, err := NewConnector(cfg, manager, true); err == nil {
		t.Fatal("expected error when outlook integration disabled")
	}
	if _, err := NewConnector(cfg, nil, true); err == nil {
		t.Fatal("expected error when credential manager is nil")
	}
}

func TestNewConnectorRequiresAccount(t *testing.T) {
	manager := newFakeCredentialManager()
	cfg := config.OutlookConfig{Enabled: true}
	if _, err := NewConnector(cfg, manager, true); err == nil {
		t.Fatal("expected error when account is missing")
	}
}

func TestNewConnectorSuccess(t *testing.T) {
	manager := newFakeCredentialManager()
	cfg := config.OutlookConfig{
		Enabled: true,
		Account: "user@example.com",
	}
	if _, err := NewConnector(cfg, manager, false); err != nil {
		t.Fatalf("NewConnector returned error: %v", err)
	}
}
