package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// FileStore handles saving and retrieving raw email bodies on disk.
type FileStore struct {
	baseDir string
}

// New creates a FileStore rooted at the provided base directory.
func New(baseDir string) (*FileStore, error) {
	if baseDir == "" {
		return nil, errors.New("base directory must not be empty")
	}
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolve base directory: %w", err)
	}
	return &FileStore{baseDir: abs}, nil
}

// BaseDir returns the absolute path to the store's base directory.
func (s *FileStore) BaseDir() string {
	if s == nil {
		return ""
	}
	return s.baseDir
}

// DefaultBaseDir returns the default directory for storing email bodies.
func DefaultBaseDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("determine user home directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "mailhako-desk", "messages"), nil
}

// Save stores the provided email content and returns the resulting file path.
func (s *FileStore) Save(account, messageID string, r io.Reader) (path string, err error) {
	if s == nil {
		return "", errors.New("nil FileStore")
	}
	if err := validateAccount(account); err != nil {
		return "", err
	}
	if messageID == "" {
		return "", errors.New("messageID must not be empty")
	}

	hash := hashMessageID(messageID)
	dir := filepath.Join(s.baseDir, account, hash[:2], hash[2:4])
	if err := ensureWithinBase(s.baseDir, dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create content directory: %w", err)
	}

	path = filepath.Join(dir, hash[4:])
	if err := ensureWithinBase(s.baseDir, path); err != nil {
		return "", err
	}

	file, openErr := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if openErr != nil {
		return "", fmt.Errorf("open content file: %w", openErr)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			if err == nil {
				err = fmt.Errorf("close content file: %w", cerr)
				path = ""
			}
		}
	}()

	if _, copyErr := io.Copy(file, r); copyErr != nil {
		return "", fmt.Errorf("write content: %w", copyErr)
	}

	return path, nil
}

// Load reads the email body from the given path.
func (s *FileStore) Load(path string) ([]byte, error) {
	if s == nil {
		return nil, errors.New("nil FileStore")
	}
	if path == "" {
		return nil, errors.New("path must not be empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve path: %w", err)
	}
	if err := ensureWithinBase(s.baseDir, abs); err != nil {
		return nil, err
	}

	data, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read content: %w", err)
	}
	return data, nil
}

// Delete removes the email body file at the given path.
func (s *FileStore) Delete(path string) error {
	if s == nil {
		return errors.New("nil FileStore")
	}
	if path == "" {
		return errors.New("path must not be empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve path: %w", err)
	}
	if err := ensureWithinBase(s.baseDir, abs); err != nil {
		return err
	}

	if err := os.Remove(abs); err != nil {
		return fmt.Errorf("remove content: %w", err)
	}
	return nil
}

func hashMessageID(messageID string) string {
	sum := sha256.Sum256([]byte(messageID))
	return hex.EncodeToString(sum[:])
}

func validateAccount(account string) error {
	if account == "" {
		return errors.New("account must not be empty")
	}
	if filepath.IsAbs(account) {
		return errors.New("account must not be an absolute path")
	}
	clean := filepath.Clean(account)
	if clean != account || account == "." || account == ".." {
		return errors.New("account contains invalid path segments")
	}
	if strings.ContainsAny(account, "/\\") {
		return errors.New("account must not contain path separators")
	}
	return nil
}

func ensureWithinBase(base, target string) error {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return fmt.Errorf("validate base containment: %w", err)
	}
	if rel == ".." {
		return errors.New("path escapes base directory")
	}
	prefix := ".." + string(os.PathSeparator)
	if strings.HasPrefix(rel, prefix) {
		return errors.New("path escapes base directory")
	}
	return nil
}
