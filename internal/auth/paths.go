package auth

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/takeda-akihito/mailhako-desk/internal/config"
)

// DefaultCredentialsPath returns the default location of the OAuth token cache.
func DefaultCredentialsPath() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine user home directory: %w", err)
	}
	return filepath.Join(homeDir, ".config", "mailhako-desk", "credentials.json"), nil
}

// DefaultOutlookCredentialsPath returns the default Outlook OAuth token cache location.
func DefaultOutlookCredentialsPath() (string, error) {
	return config.DefaultOutlookCredentialsPath()
}
