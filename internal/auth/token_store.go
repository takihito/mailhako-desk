package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/oauth2"
)

// FileTokenStore persists oauth2 tokens on disk.
type FileTokenStore struct {
	path string
}

// NewFileTokenStore creates a store that saves tokens at the specified path.
func NewFileTokenStore(path string) *FileTokenStore {
	return &FileTokenStore{path: path}
}

// Load returns the stored token if present.
func (s *FileTokenStore) Load() (*oauth2.Token, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		return nil, fmt.Errorf("read credentials: %w", err)
	}

	var token oauth2.Token
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, fmt.Errorf("decode credentials: %w", err)
	}

	return &token, nil
}

// Save writes the token to disk with restrictive permissions.
func (s *FileTokenStore) Save(token *oauth2.Token) (err error) {
	if token == nil {
		return errors.New("token must not be nil")
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create credentials directory: %w", err)
	}

	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return fmt.Errorf("encode credentials: %w", err)
	}

	file, err := os.OpenFile(s.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open credentials file: %w", err)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			if err == nil {
				err = fmt.Errorf("close credentials file: %w", cerr)
			}
		}
	}()

	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write credentials: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync credentials: %w", err)
	}

	if err := os.Chmod(s.path, 0o600); err != nil {
		return fmt.Errorf("set credentials permissions: %w", err)
	}

	return nil
}

// Clear removes the stored token from disk.
func (s *FileTokenStore) Clear() error {
	if err := os.Remove(s.path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("remove credentials: %w", err)
	}
	return nil
}

// Path returns the configured file path.
func (s *FileTokenStore) Path() string {
	return s.path
}
