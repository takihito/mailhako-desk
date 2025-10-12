package auth

import (
	"testing"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
)

func TestOutlookOAuthConfig(t *testing.T) {
	cfg := config.OutlookConfig{
		Enabled:      true,
		ClientID:     "client",
		ClientSecret: "secret",
		TenantID:     "common",
		RedirectURI:  "http://localhost:3017/callback",
		Scopes:       []string{"openid", "offline_access"},
		Account:      "outlook",
	}

	oauthCfg, err := OutlookOAuthConfig(cfg)
	if err != nil {
		t.Fatalf("OutlookOAuthConfig returned error: %v", err)
	}

	wantAuthURL := "https://login.microsoftonline.com/common/oauth2/v2.0/authorize"
	if oauthCfg.Endpoint.AuthURL != wantAuthURL {
		t.Fatalf("unexpected auth URL: got %q want %q", oauthCfg.Endpoint.AuthURL, wantAuthURL)
	}

	wantTokenURL := "https://login.microsoftonline.com/common/oauth2/v2.0/token"
	if oauthCfg.Endpoint.TokenURL != wantTokenURL {
		t.Fatalf("unexpected token URL: got %q want %q", oauthCfg.Endpoint.TokenURL, wantTokenURL)
	}
}

func TestOutlookOAuthConfigRequiresEnabled(t *testing.T) {
	cfg := config.OutlookConfig{}
	if _, err := OutlookOAuthConfig(cfg); err == nil {
		t.Fatal("expected error when outlook integration disabled")
	}
}
