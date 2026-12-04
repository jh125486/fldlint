package releaseprep_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	osexec "os/exec"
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
		relMeta   bool   // pass the metadata directory as a path relative to the test's cwd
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
			name:     "relative metadata directory",
			relMeta:  true,
			mains:    []string{"abc", "abc"},
			node:     candidateJSON(true, files{{"a.txt", "1"}}),
			want:     map[string]string{"a.txt": "1"},
			wantMeta: map[string]string{"title": "chore: release go 0.2.0\n"},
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
			if tt.relMeta {
				cwd, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				if args[1], err = filepath.Rel(cwd, meta); err != nil {
					t.Fatal(err)
				}
			}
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
				if len(a) != 7 || a[0] != "-e" || a[2] != "--" || a[3] != "rp" || a[4] != "release-x" || a[5] != releaseprep.Repository {
					t.Errorf("node args = %q", a)
					return nil
				}
				if tt.nodeErr != nil {
					return tt.nodeErr
				}
				return os.WriteFile(a[6], []byte(tt.node), 0o600)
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

// TestRunLogicalCwd is separate from TestRun because t.Chdir cannot be used in
// parallel tests. The process enters the worktree through a symlink, so
// os.Getwd reports the logical path while Node's realpathSync used the
// physical one; both an empty Dir and a relative metadata path must still work.
func TestRunLogicalCwd(t *testing.T) {
	phys := t.TempDir()
	root := filepath.Join(phys, "wt")
	for _, d := range []string{root, filepath.Join(phys, "meta-rel")} {
		if err := os.Mkdir(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(phys, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Join(link, "wt"))
	exec := func(_ context.Context, name string, a ...string) (string, error) {
		switch name + " " + strings.Join(a[:min(len(a), 2)], " ") {
		case "git rev-parse --show-toplevel":
			return root, nil
		case "git status --porcelain", "git branch --show-current":
			return "", nil
		}
		return "abc", nil // HEAD and both main lookups
	}
	node := func(_ context.Context, a ...string) error {
		return os.WriteFile(a[6], []byte(candidateJSON(true, files{{"a.txt", "1"}})), 0o600)
	}
	err := releaseprep.Run(t.Context(), releaseprep.Options{Args: []string{"rp", "../meta-rel"}, Exec: exec, Node: node})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(root, "a.txt"), filepath.Join(phys, "meta-rel", "title")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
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
		wantErr string
	}{
		{"stdout", "go", []string{"env", "GOOS"}, ""},
		{"failure carries the command and stderr", "go", []string{"tool", "no-such-tool"}, "Command failed: go tool no-such-tool\n"},
		{"missing program", "fldlint-no-such-program", nil, "Command failed: fldlint-no-such-program"},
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

func TestCommandError(t *testing.T) {
	t.Parallel()
	cause := errors.New("exit status 1")
	tests := []struct {
		name string
		err  *releaseprep.CommandError
		want string
	}{
		{"with stderr", &releaseprep.CommandError{Command: "git x", Stderr: "boom", Err: cause}, "Command failed: git x\nboom"},
		{"without stderr", &releaseprep.CommandError{Command: "git x", Err: cause}, "Command failed: git x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
			if !errors.Is(tt.err, cause) {
				t.Error("Unwrap does not return the cause")
			}
		})
	}
}

// fakeReleasePlease is a tiny stand-in for the release-please package, driven
// by FAKE_CHANGES (JSON [path, content] pairs), FAKE_CAND (branch) and FAKE_STR
// (return objects with toString instead of strings, like the real library).
const fakeReleasePlease = `
const cand = { headRefName: process.env.FAKE_CAND, updates: [],
  title: { toString: () => 'T' }, body: { toString: () => 'B' }, labels: ['l1', 'l2'] };
exports.GitHub = { create: async (o) => {
  if (o.token !== 'tok' || o.owner !== 'jh125486' || o.repo !== 'fldlint') throw new Error('bad create args');
  return { buildChangeSet: async () => new Map(JSON.parse(process.env.FAKE_CHANGES).map(([p, c]) => [p, { content: c }])) };
} };
exports.Manifest = { fromManifest: async () => ({ buildPullRequests: async () => [{ headRefName: 'other' }, cand] }) };
`

// TestRunWithNode is separate from TestRun because it needs real node and an
// on-disk fake release-please package, which the table's fakes cannot supply.
func TestRunWithNode(t *testing.T) {
	t.Parallel()
	if _, err := osexec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	tests := []struct {
		name    string
		branch  string
		cand    string
		changes string
		wantErr string
		want    map[string]string
	}{
		{"candidate files and metadata", "release-x", "release-x", `[["go/a.txt","one"],["b/c.txt","two"]]`, "", map[string]string{"go/a.txt": "one", "b/c.txt": "two"}},
		{"option-like branch name is not a node option", "--version", "--version", `[["a.txt","1"]]`, "", map[string]string{"a.txt": "1"}},
		{"no candidate", "release-x", "other-branch", `[["a.txt","1"]]`, "No release candidate for release-x", nil},
		{"non-string content is rejected", "release-x", "release-x", `[["a.txt",null]]`, "no string content for a.txt", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pkg := t.TempDir()
			mod := filepath.Join(pkg, "node_modules", "release-please")
			write := func(path, content string, mode os.FileMode) {
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), mode); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(mod, "package.json"), `{"name":"release-please","main":"index.js"}`, 0o600)
			write(filepath.Join(mod, "index.js"), fakeReleasePlease, 0o600)
			write(filepath.Join(mod, "bin.js"), "", 0o600)
			bin := filepath.Join(pkg, "node_modules", ".bin", "release-please")
			if err := os.MkdirAll(filepath.Dir(bin), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("../release-please/bin.js", bin); err != nil {
				t.Fatal(err)
			}
			ghDir := filepath.Join(pkg, "bin")
			write(filepath.Join(ghDir, "gh"), "#!/bin/sh\necho tok\n", 0o755)

			root, meta := t.TempDir(), t.TempDir()
			exec := func(_ context.Context, name string, a ...string) (string, error) {
				switch name + " " + strings.Join(a[:min(len(a), 2)], " ") {
				case "git rev-parse --show-toplevel":
					return root, nil
				case "git status --porcelain":
					return "", nil
				case "git branch --show-current":
					return tt.branch, nil
				case "git rev-parse HEAD", "gh api repos/" + releaseprep.Repository + "/git/ref/heads/main":
					return "abc", nil
				}
				t.Fatalf("unexpected command %s %v", name, a)
				return "", nil
			}
			node := func(ctx context.Context, a ...string) error {
				cmd := exec2(ctx, a)
				cmd.Env = append(os.Environ(), "PATH="+ghDir+string(os.PathListSeparator)+os.Getenv("PATH"),
					"FAKE_CAND="+tt.cand, "FAKE_CHANGES="+tt.changes)
				out, err := cmd.CombinedOutput()
				if err != nil {
					return errors.New(strings.TrimSpace(string(out)))
				}
				return nil
			}
			err := releaseprep.Run(t.Context(), releaseprep.Options{Args: []string{bin, meta}, Dir: root, Exec: exec, Node: node})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for path, content := range tt.want {
				if got, err := os.ReadFile(filepath.Join(root, path)); err != nil || string(got) != content {
					t.Errorf("%s = %q, %v; want %q", path, got, err, content)
				}
			}
			for name, content := range map[string]string{"title": "T\n", "body.md": "B\n", "labels": "l1,l2\n"} {
				if got, err := os.ReadFile(filepath.Join(meta, name)); err != nil || string(got) != content {
					t.Errorf("metadata %s = %q, %v; want %q", name, got, err, content)
				}
			}
		})
	}
}

func exec2(ctx context.Context, args []string) *osexec.Cmd {
	return osexec.CommandContext(ctx, "node", args...) //nolint:gosec // G204: fixed program, arguments built by Run
}
