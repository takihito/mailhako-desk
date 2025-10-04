package auth

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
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
		credentialsPath, err = expandUser(credentialsPath)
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

func expandUser(path string) (string, error) {
	if path == "" || path[0] != '~' {
		return path, nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine user home directory: %w", err)
	}

	if len(path) == 1 {
		return home, nil
	}

	switch path[1] {
	case '/', '\\':
		return filepath.Join(home, path[2:]), nil
	default:
		return "", fmt.Errorf("unsupported user expansion: %s", path)
	}
}
