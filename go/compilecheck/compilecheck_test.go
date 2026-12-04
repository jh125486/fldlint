package compilecheck_test

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	fixturesRoot = "../../spec/fixtures"
	localRoot    = "../conformance/testdata/local"
)

// knownFailures lists the (case, kind) pairs that do not compile against the
// real SDKs, with the reason. They are findings, not failures to hide: the
// test fails when a listed pair starts compiling (remove it) and when an
// unlisted pair stops compiling.
var knownFailures = map[string]string{
	"bool-variation/default-type-unproven/input":             untyped,
	"bool-variation/skip-order-default-before-unbound/input": untyped,
}

// untyped is the reason for inputs whose default is a variable of type any:
// the analyzer must report them as unproven, and Go itself rejects them (the
// stubs reject them too), so they never compiled with any SDK.
const untyped = "the input passes an `any` variable as the bool default; it fails to type-check with the stubs as well as the real SDK"

// fixture is one Go case: the pre-fix input, the post-fix golden when the case
// has one, and the helper packages of the case (go/extra) when it has any.
type fixture struct {
	name   string
	input  string
	golden string
	extra  string
}

// discover finds every Go case of the shared fixtures and of the Go-only cases
// of the conformance harness.
func discover(t *testing.T) []fixture {
	t.Helper()
	var out []fixture
	add := func(name, dir string) {
		in := filepath.Join(dir, "go", "input.go")
		if _, err := os.Stat(in); err != nil {
			return
		}
		f := fixture{name: name, input: in}
		if g := filepath.Join(dir, "go", "output.go.golden"); fileExists(g) {
			f.golden = g
		}
		if e := filepath.Join(dir, "go", "extra"); dirExists(e) {
			f.extra = e
		}
		out = append(out, f)
	}
	for _, depth := range []struct{ root, prefix string }{{fixturesRoot, ""}, {localRoot, "local/"}} {
		rules, err := os.ReadDir(depth.root)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rules {
			if !r.IsDir() {
				continue
			}
			if depth.prefix != "" { // local cases sit directly under the root
				add(depth.prefix+r.Name(), filepath.Join(depth.root, r.Name()))
				continue
			}
			cases, err := os.ReadDir(filepath.Join(depth.root, r.Name()))
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range cases {
				if c.IsDir() {
					add(path.Join(r.Name(), c.Name()), filepath.Join(depth.root, r.Name(), c.Name()))
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no Go fixtures found")
	}
	return out
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// copyTree copies the regular files under src to dst.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		return copyFile(p, filepath.Join(dst, rel))
	})
	if err != nil {
		t.Fatal(err)
	}
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

// sem bounds the number of concurrent go builds on a shared machine.
var sem = make(chan struct{}, 4)

// compile builds src as package "flags" in a throwaway module that uses this
// module's go.mod (so the SDK versions) and go.sum, next to the helper
// packages of the case. It returns the compiler output on failure.
func compile(t *testing.T, src, extra string) (string, bool) {
	t.Helper()
	dir := t.TempDir()
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	// A case with helper packages brings them under go/extra/<module path>/...,
	// so that directory becomes the root of the throwaway module.
	modPath := "example.com"
	if extra != "" {
		entries, err := os.ReadDir(extra)
		if err != nil || len(entries) != 1 || !entries[0].IsDir() {
			t.Fatalf("%s must hold exactly one directory named after the module path: %v", extra, err)
		}
		modPath = entries[0].Name()
		extra = filepath.Join(extra, modPath)
	}
	mod = bytes.Replace(mod, []byte("module github.com/jh125486/fldlint/go/compilecheck"), []byte("module "+modPath), 1)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), mod, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyFile("go.sum", filepath.Join(dir, "go.sum")); err != nil {
		t.Fatal(err)
	}
	if extra != "" {
		copyTree(t, extra, dir)
	}
	if err := copyFile(src, filepath.Join(dir, "flags", "flags.go")); err != nil {
		t.Fatal(err)
	}

	sem <- struct{}{}
	defer func() { <-sem }()
	cmd := exec.CommandContext(t.Context(), "go", "build", "./...")
	cmd.Dir = dir
	// GOCACHE and GOMODCACHE are inherited, so a caller can make them private.
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly -modcacherw")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(strings.ReplaceAll(string(out), dir, "<case>")), err == nil
}

// TestCompileCheck builds the pre-fix input and the post-fix golden of every
// Go case against the real LaunchDarkly and OpenFeature SDKs.
func TestCompileCheck(t *testing.T) {
	t.Parallel()
	for _, f := range discover(t) {
		kinds := []struct{ kind, src string }{{"input", f.input}, {"golden", f.golden}}
		for _, k := range kinds {
			if k.src == "" {
				continue
			}
			t.Run(f.name+"/"+k.kind, func(t *testing.T) {
				t.Parallel()
				msg, ok := compile(t, k.src, f.extra)
				reason, known := knownFailures[f.name+"/"+k.kind]
				switch {
				case ok && known:
					t.Errorf("compiles now; remove it from knownFailures (was: %s)", reason)
				case !ok && !known:
					t.Errorf("does not compile against the real SDKs:\n%s", msg)
				case !ok:
					t.Logf("known: %s\n%s", reason, msg)
				}
			})
		}
	}
}

// TestDiscover pins the discovery itself, so a moved fixture tree cannot turn
// the check into a silent no-op.
func TestDiscover(t *testing.T) {
	t.Parallel()
	got := discover(t)
	names := make([]string, 0, len(got))
	goldens := 0
	for _, f := range got {
		names = append(names, f.name)
		if f.golden != "" {
			goldens++
		}
	}
	tests := []struct {
		name string
		ok   bool
	}{
		{"bool-variation/aliased-import", slices.Contains(names, "bool-variation/aliased-import")},
		{"local/pkg-receiver", slices.Contains(names, "local/pkg-receiver")},
		{"has goldens", goldens > 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if !tt.ok {
				t.Fatalf("discover = %v", names)
			}
		})
	}
}
