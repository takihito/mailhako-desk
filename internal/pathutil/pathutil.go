package pathutil

import (
	"fmt"
	"os"
	"path/filepath"
)

// ExpandUser expands a leading tilde to the current user's home directory.
func ExpandUser(path string) (string, error) {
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
