package auth

import (
	"fmt"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
	"github.com/takeda-akihito/mailhako-desk/internal/pathutil"
)

// NewGoogleCredentialManager wires Google OAuth client and file token store
// based on Gmail configuration.
func NewGoogleCredentialManager(cfg config.GmailConfig) (*CredentialManager, error) {
	oauthClient, err := NewGoogleOAuthClient(cfg)
	if err != nil {
		return nil, err
	}

	credentialsPath, err := ResolveCredentialsPath(cfg)
	if err != nil {
		return nil, err
	}

	store := NewFileTokenStore(credentialsPath)

	return NewCredentialManager(oauthClient, store), nil
}

// NewOutlookCredentialManager wires Outlook OAuth client and file token store.
func NewOutlookCredentialManager(cfg config.OutlookConfig) (*CredentialManager, error) {
	oauthClient, err := NewOutlookOAuthClient(cfg)
	if err != nil {
		return nil, err
	}

	credentialsPath, err := ResolveOutlookCredentialsPath(cfg)
	if err != nil {
		return nil, err
	}

	store := NewFileTokenStore(credentialsPath)

	return NewCredentialManager(oauthClient, store), nil
}

func ResolveCredentialsPath(cfg config.GmailConfig) (string, error) {
	credentialsPath := cfg.CredentialsPath
	if credentialsPath != "" {
		expanded, err := pathutil.ExpandUser(credentialsPath)
		if err != nil {
			return "", fmt.Errorf("expand credentials path: %w", err)
		}
		return expanded, nil
	}

	defaultPath, err := DefaultCredentialsPath()
	if err != nil {
		return "", fmt.Errorf("resolve default credentials path: %w", err)
	}
	return defaultPath, nil
}

func ResolveOutlookCredentialsPath(cfg config.OutlookConfig) (string, error) {
	credentialsPath := cfg.CredentialsPath
	if credentialsPath != "" {
		expanded, err := pathutil.ExpandUser(credentialsPath)
		if err != nil {
			return "", fmt.Errorf("expand credentials path: %w", err)
		}
		return expanded, nil
	}

	defaultPath, err := DefaultOutlookCredentialsPath()
	if err != nil {
		return "", fmt.Errorf("resolve default credentials path: %w", err)
	}
	return defaultPath, nil
}
