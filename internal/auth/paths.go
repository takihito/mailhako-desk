package auth

import (
	"fmt"
	"os"
	"path/filepath"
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
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine user home directory: %w", err)
	}
	return filepath.Join(homeDir, ".config", "mailhako-desk", "outlook_credentials.json"), nil
}
