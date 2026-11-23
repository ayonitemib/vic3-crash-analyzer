//go:build !windows

package paths

import (
	"os"
	"path/filepath"
)

func documentsDir() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Documents"), err
}

func steamRoot() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".steam", "steam")
}
