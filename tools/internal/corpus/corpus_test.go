package corpus_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/corpus"
)

func entry(over map[string]any) map[string]any {
	e := map[string]any{
		"name": "ok-name", "url": "https://github.com/o/r", "sha": strings.Repeat("a", 40),
		"language": "go", "license": "MIT", "note": "n", "timeout": 300, "depth": 1,
	}
	for k, v := range over {
		if v == nil {
			delete(e, k)
		} else {
			e[k] = v
		}
	}
	return e
}

func TestLoadCorpus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		doc     map[string]any
		wantErr string
		want    []string // names in order
	}{
		{name: "order is js, go, java whatever the file order", doc: map[string]any{
			"java": []any{entry(map[string]any{"name": "j", "language": "java"})},
			"go":   []any{entry(map[string]any{"name": "g"})},
			"js":   []any{entry(map[string]any{"name": "s", "language": "js"})},
		}, want: []string{"s", "g", "j"}},
		{name: "the other keys are ignored", doc: map[string]any{"description": "x", "dropped": []any{}, "go": []any{entry(nil)}}, want: []string{"ok-name"}},
		{name: "an empty corpus is valid", doc: map[string]any{}},
		{name: "a missing string field", doc: map[string]any{"go": []any{entry(map[string]any{"note": nil})}}, wantErr: "corpus.json: go/ok-name: note must be a non-empty string"},
		{name: "an empty string field", doc: map[string]any{"go": []any{entry(map[string]any{"license": ""})}}, wantErr: "license must be a non-empty string"},
		{name: "a missing name reads as undefined", doc: map[string]any{"go": []any{entry(map[string]any{"name": nil})}}, wantErr: "corpus.json: go/undefined: name must be a non-empty string"},
		{name: "bad name", doc: map[string]any{"go": []any{entry(map[string]any{"name": "Bad_Name"})}}, wantErr: `corpus.json: bad name "Bad_Name"`},
		{name: "name must not start with a dash", doc: map[string]any{"go": []any{entry(map[string]any{"name": "-x"})}}, wantErr: "bad name"},
		{name: "name too long", doc: map[string]any{"go": []any{entry(map[string]any{"name": strings.Repeat("a", 65)})}}, wantErr: "bad name"},
		{name: "language under the wrong key", doc: map[string]any{"js": []any{entry(nil)}}, wantErr: "ok-name: language go under js"},
		{name: "short sha", doc: map[string]any{"go": []any{entry(map[string]any{"sha": "abc"})}}, wantErr: "sha must be 40 hex chars"},
		{name: "uppercase sha", doc: map[string]any{"go": []any{entry(map[string]any{"sha": strings.Repeat("A", 40)})}}, wantErr: "sha must be 40 hex chars"},
		{name: "http url", doc: map[string]any{"go": []any{entry(map[string]any{"url": "http://github.com/o/r"})}}, wantErr: "url must be https://github.com/<owner>/<repo>"},
		{name: "another host", doc: map[string]any{"go": []any{entry(map[string]any{"url": "https://gitlab.com/o/r"})}}, wantErr: "url must be"},
		{name: "extra path", doc: map[string]any{"go": []any{entry(map[string]any{"url": "https://github.com/o/r/tree"})}}, wantErr: "url must be"},
		{name: "dot dot repo", doc: map[string]any{"go": []any{entry(map[string]any{"url": "https://github.com/o/.."})}}, wantErr: "url must be"},
		{name: "dot repo", doc: map[string]any{"go": []any{entry(map[string]any{"url": "https://github.com/o/."})}}, wantErr: "url must be"},
		{name: "timeout zero", doc: map[string]any{"go": []any{entry(map[string]any{"timeout": 0})}}, wantErr: "timeout must be 1..7200 seconds"},
		{name: "timeout too big", doc: map[string]any{"go": []any{entry(map[string]any{"timeout": 7201})}}, wantErr: "timeout must be 1..7200 seconds"},
		{name: "timeout fractional", doc: map[string]any{"go": []any{entry(map[string]any{"timeout": 1.5})}}, wantErr: "timeout must be"},
		{name: "timeout a string", doc: map[string]any{"go": []any{entry(map[string]any{"timeout": "300"})}}, wantErr: "timeout must be"},
		{name: "depth too big", doc: map[string]any{"go": []any{entry(map[string]any{"depth": 51})}}, wantErr: "depth must be 1..50"},
		{name: "depth missing", doc: map[string]any{"go": []any{entry(map[string]any{"depth": nil})}}, wantErr: "depth must be 1..50"},
		{name: "duplicate name across languages", doc: map[string]any{"js": []any{entry(map[string]any{"language": "js"})}, "go": []any{entry(nil)}}, wantErr: "duplicate name ok-name"},
		{name: "a language entry that is not a list", doc: map[string]any{"go": "x"}, wantErr: "corpus.json: go:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			b, err := json.Marshal(tt.doc)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(root, "spec"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "spec/corpus.json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
			repos, err := corpus.LoadCorpus(root)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, r := range repos {
				names = append(names, r.Name)
			}
			if strings.Join(names, ",") != strings.Join(tt.want, ",") {
				t.Errorf("got %v, want %v", names, tt.want)
			}
		})
	}

	t.Run("the real spec/corpus.json is valid", func(t *testing.T) {
		t.Parallel()
		root, err := corpus.FindRoot(".")
		if err != nil {
			t.Skip("not inside the repository")
		}
		repos, err := corpus.LoadCorpus(root)
		if err != nil || len(repos) == 0 {
			t.Fatalf("%d repos, %v", len(repos), err)
		}
	})
	t.Run("missing and malformed files", func(t *testing.T) {
		t.Parallel()
		if _, err := corpus.LoadCorpus(t.TempDir()); err == nil {
			t.Error("a missing file is an error")
		}
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "spec"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "spec/corpus.json"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := corpus.LoadCorpus(root); err == nil {
			t.Error("malformed JSON is an error")
		}
	})
}
