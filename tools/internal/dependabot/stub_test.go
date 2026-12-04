package dependabot_test

import (
	"os"
	"path/filepath"
	"testing"
)

// writeStub installs script as an executable named gh in dir.
func writeStub(t *testing.T, dir, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}
