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

	credentialsPath := cfg.CredentialsPath
	if credentialsPath != "" {
		credentialsPath, err = pathutil.ExpandUser(credentialsPath)
		if err != nil {
			return nil, fmt.Errorf("expand credentials path: %w", err)
		}
	} else {
		credentialsPath, err = DefaultCredentialsPath()
		if err != nil {
			return nil, fmt.Errorf("resolve default credentials path: %w", err)
		}
	}

	store := NewFileTokenStore(credentialsPath)

	return NewCredentialManager(oauthClient, store), nil
}
