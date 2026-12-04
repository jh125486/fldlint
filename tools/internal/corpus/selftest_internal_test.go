// Whitebox: copyTree and selftestProblem are unexported.
package corpus

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCopyTree(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	write := func(rel, content string, mode os.FileMode) {
		p := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "a", 0o600)
	write("bin/run.sh", "#!/bin/sh\n", 0o700)
	write("sub/go.sum", "sum", 0o600)
	write("sub/keep.go", "k", 0o600)
	write("node_modules/p/x.js", "x", 0o600)
	write("deep/target/classes/C.class", "c", 0o600)
	write("target.txt", "t", 0o600) // not a directory named target
	if err := os.Symlink("a.txt", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "out")
	skip := func(p string) bool { return copySkipLocal.MatchString(p) }
	if err := copyTree(src, dst, skip); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a.txt", "bin/run.sh", "sub/keep.go", "target.txt", "link"} {
		if _, err := os.Lstat(filepath.Join(dst, rel)); err != nil {
			t.Errorf("%s was not copied: %v", rel, err)
		}
	}
	for _, rel := range []string{"sub/go.sum", "node_modules", "deep/target"} {
		if _, err := os.Lstat(filepath.Join(dst, rel)); err == nil {
			t.Errorf("%s must be skipped", rel)
		}
	}
	if st, err := os.Stat(filepath.Join(dst, "bin/run.sh")); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("the executable bit was lost: %v %v", st, err)
	}
	if target, err := os.Readlink(filepath.Join(dst, "link")); err != nil || target != "a.txt" {
		t.Errorf("a symlink is copied as a symlink: %q %v", target, err)
	}
	// A single file is copied to the destination path.
	one := filepath.Join(t.TempDir(), "x", "y.txt")
	if err := copyTree(filepath.Join(src, "a.txt"), one, skip); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(one); err != nil || string(b) != "a" {
		t.Errorf("%q %v", b, err)
	}
	if err := copyTree(filepath.Join(src, "missing"), dst, skip); err == nil {
		t.Error("a missing source is an error")
	}
}

func TestSelftestProblem(t *testing.T) {
	t.Parallel()
	yes, no := true, false
	one, zero := 1, 0
	good := func() *RepoResult {
		c := NewCounts()
		c.Rewrites["bool-variation"] = 1
		return &RepoResult{Counts: c, FixedFiles: &one, Build: BuildPair{Pre: &Build{OK: &yes}, Post: &Build{OK: &yes}}}
	}
	tests := []struct {
		name   string
		mutate func(*RepoResult)
		want   string // substring; empty means a pass
	}{
		{"pass", func(*RepoResult) {}, ""},
		{"no counts", func(r *RepoResult) { r.Counts = nil }, "expected rewrites > 0, got 0: undefined"},
		{"no rewrites", func(r *RepoResult) { r.Counts.Rewrites = map[string]int{} }, `expected rewrites > 0, got 0: {"total":0,`},
		{"nothing fixed", func(r *RepoResult) { r.FixedFiles = &zero }, "the fix changed no files"},
		{"fixed files unknown", func(r *RepoResult) { r.FixedFiles = nil }, "the fix changed no files"},
		{"pre build failed", func(r *RepoResult) { r.Build.Pre = &Build{OK: &no, Cmd: "c"} }, `build before the fix: {"cmd":"c","ok":false,"exit":null}`},
		{"pre build missing", func(r *RepoResult) { r.Build.Pre = nil }, "build before the fix: undefined"},
		{"pre build skipped is not a pass", func(r *RepoResult) { r.Build.Pre = &Build{Skipped: "no tsconfig.json"} }, `build before the fix: {"skipped":"no tsconfig.json"}`},
		{"post build failed", func(r *RepoResult) { r.Build.Post = &Build{OK: &no} }, "post-fix build:"},
		{"post build skipped is not a pass", func(r *RepoResult) { r.Build.Post = &Build{Skipped: "nothing changed"} }, "post-fix build:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := good()
			tt.mutate(r)
			got := selftestProblem(r)
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
