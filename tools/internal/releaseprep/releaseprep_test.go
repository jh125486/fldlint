package releaseprep_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/releaseprep"
)

type files [][2]string

func candidateJSON(found bool, f files) string {
	if f == nil {
		f = files{}
	}
	b, _ := json.Marshal(map[string]any{
		"found": found, "files": f,
		"title": "chore: release go 0.2.0", "body": "body text", "labels": []string{"autorelease: pending", "x"},
	})
	return string(b)
}

func TestRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		args      func(root, meta string) []string
		status    string
		mains     []string // successive answers of the main-branch lookup
		node      string
		nodeErr   error
		dirOffset string // run from a subdirectory of the worktree
		wantErr   string
		want      map[string]string // path (relative to the worktree) -> content
		wantMeta  map[string]string
	}{
		{
			name:    "no arguments",
			args:    func(_, _ string) []string { return nil },
			wantErr: "Expected the release-please executable and a metadata directory",
		},
		{
			name:    "empty metadata argument",
			args:    func(_, _ string) []string { return []string{"rp", ""} },
			wantErr: "Expected the release-please executable and a metadata directory",
		},
		{
			name:      "not at the worktree root",
			dirOffset: "sub",
			mains:     []string{"abc"},
			wantErr:   "Run from the release worktree root",
		},
		{
			name:    "dirty worktree",
			status:  " M file\n",
			wantErr: "The release worktree must be clean",
		},
		{
			name:    "metadata inside the worktree",
			args:    func(root, _ string) []string { return []string{"rp", root} },
			wantErr: "Use a metadata directory outside the worktree",
		},
		{
			name:    "metadata missing",
			args:    func(_, meta string) []string { return []string{"rp", filepath.Join(meta, "nope")} },
			wantErr: "ENOENT: no such file or directory, lstat",
		},
		{
			name:    "not from origin/main",
			mains:   []string{"other"},
			wantErr: "Start the release branch from the current origin/main",
		},
		{
			name:    "release-please fails",
			mains:   []string{"abc"},
			nodeErr: releaseprep.ErrReported,
			wantErr: "release candidate lookup failed",
		},
		{
			name:    "no candidate for the branch",
			mains:   []string{"abc"},
			node:    candidateJSON(false, nil),
			wantErr: "No release candidate for release-x. Run release-pr --dry-run for candidate branch names.",
		},
		{
			name:    "candidate without changes",
			mains:   []string{"abc"},
			node:    candidateJSON(true, nil),
			wantErr: "The release candidate has no file changes",
		},
		{
			name:    "main moved",
			mains:   []string{"abc", "def"},
			node:    candidateJSON(true, files{{"go/CHANGELOG.md", "x"}}),
			wantErr: "origin/main moved while preparing the candidate",
		},
		{
			name:    "path escapes the worktree",
			mains:   []string{"abc", "abc"},
			node:    candidateJSON(true, files{{"ok.txt", "1"}, {"../evil.txt", "2"}}),
			wantErr: "Invalid release path: ../evil.txt",
			want:    map[string]string{"ok.txt": "1"},
		},
		{
			name:    "absolute path is invalid",
			mains:   []string{"abc", "abc"},
			node:    candidateJSON(true, files{{"/etc/passwd", "x"}}),
			wantErr: "Invalid release path: /etc/passwd",
		},
		{
			name:  "writes files and metadata",
			mains: []string{"abc", "abc"},
			node:  candidateJSON(true, files{{"go/CHANGELOG.md", "# log\n"}, {"js/package-lock.json", "{}"}}),
			want:  map[string]string{"go/CHANGELOG.md": "# log\n", "js/package-lock.json": "{}"},
			wantMeta: map[string]string{
				"title":   "chore: release go 0.2.0\n",
				"body.md": "body text\n",
				"labels":  "autorelease: pending,x\n",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, meta := t.TempDir(), t.TempDir()
			if tt.dirOffset != "" {
				if err := os.Mkdir(filepath.Join(root, tt.dirOffset), 0o750); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"rp", meta}
			if tt.args != nil {
				args = tt.args(root, meta)
			}
			mains := tt.mains
			exec := func(_ context.Context, name string, a ...string) (string, error) {
				switch name + " " + strings.Join(a[:min(len(a), 2)], " ") {
				case "git rev-parse --show-toplevel":
					return root + "\n", nil
				case "git status --porcelain":
					return tt.status, nil
				case "git branch --show-current":
					return "release-x\n", nil
				case "git rev-parse HEAD":
					return "abc\n", nil
				case "gh api repos/" + releaseprep.Repository + "/git/ref/heads/main":
					next := mains[0]
					mains = mains[1:]
					return next + "\n", nil
				}
				t.Fatalf("unexpected command %s %v", name, a)
				return "", nil
			}
			node := func(_ context.Context, a ...string) error {
				if len(a) != 6 || a[0] != "-e" || a[2] != "rp" || a[3] != "release-x" || a[4] != releaseprep.Repository {
					t.Errorf("node args = %q", a)
					return nil
				}
				if tt.nodeErr != nil {
					return tt.nodeErr
				}
				return os.WriteFile(a[5], []byte(tt.node), 0o600)
			}
			dir := root
			if tt.dirOffset != "" {
				dir = filepath.Join(root, tt.dirOffset)
			}
			err := releaseprep.Run(t.Context(), releaseprep.Options{Args: args, Dir: dir, Exec: exec, Node: node})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for path, content := range tt.want {
				got, err := os.ReadFile(filepath.Join(root, path))
				if err != nil || string(got) != content {
					t.Errorf("%s = %q, %v; want %q", path, got, err, content)
				}
			}
			for name, content := range tt.wantMeta {
				got, err := os.ReadFile(filepath.Join(meta, name))
				if err != nil || string(got) != content {
					t.Errorf("metadata %s = %q, %v; want %q", name, got, err, content)
				}
			}
			if tt.wantMeta == nil {
				if _, err := os.Stat(filepath.Join(meta, "title")); err == nil {
					t.Error("metadata written despite the failure")
				}
			}
		})
	}
}

func TestRunNode(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want error
	}{
		{"success", []string{"-e", "process.exitCode = 0"}, nil},
		{"non-zero exit is already reported", []string{"-e", "process.exitCode = 3"}, releaseprep.ErrReported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := releaseprep.RunNode(t.Context(), tt.args...)
			if tt.want == nil && err != nil || tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestExecCommand(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		cmd     string
		args    []string
		want    string
		wantErr string
	}{
		{"stdout", "go", []string{"env", "GOOS"}, "", ""},
		{"failure carries the command and stderr", "go", []string{"tool", "no-such-tool"}, "", "Command failed: go tool no-such-tool\n"},
		{"missing program", "fldlint-no-such-program", nil, "", "Command failed: fldlint-no-such-program"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out, err := releaseprep.ExecCommand(t.Context(), tt.cmd, tt.args...)
			if tt.wantErr == "" {
				if err != nil || strings.TrimSpace(out) == "" {
					t.Fatalf("out = %q, err = %v", out, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}
