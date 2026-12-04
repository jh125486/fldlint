package corpus

import (
	"fmt"
	"os"
	"path/filepath"
)

// FindRoot returns the nearest directory at or above start that holds spec/corpus.json.
func FindRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "spec", "corpus.json")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("spec/corpus.json not found at or above %s (run from the repository)", start)
		}
		dir = parent
	}
}
