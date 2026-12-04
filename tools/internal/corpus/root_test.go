package corpus_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/corpus"
)

func TestFindRoot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "spec"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "spec", "corpus.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o750); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		start   string
		want    string
		wantErr bool
	}{
		{"at the root", root, root, false},
		{"below the root", nested, root, false},
		{"outside any repository", t.TempDir(), "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := corpus.FindRoot(tt.start)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
}
