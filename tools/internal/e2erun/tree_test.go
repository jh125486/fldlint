package e2erun_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/e2erun"
)

func file(s string) e2erun.Entry { return e2erun.Entry{Data: []byte(s)} }

func link(s string) e2erun.Entry { return e2erun.Entry{Link: true, Data: []byte(s)} }

func treeOf(m map[string]e2erun.Entry, order ...string) *e2erun.Tree {
	t := e2erun.NewTree()
	for _, k := range order {
		t.Set(k, m[k])
	}
	return t
}

func TestTree(t *testing.T) {
	t.Parallel()
	tr := e2erun.NewTree()
	tr.Set("b", file("1"))
	tr.Set("a", file("2"))
	tr.Set("b", file("3"))
	if tr.Len() != 2 || !reflect.DeepEqual(tr.Paths(), []string{"b", "a"}) {
		t.Fatalf("len %d paths %v, want 2 [b a] (insertion order, replaced in place)", tr.Len(), tr.Paths())
	}
	if e, ok := tr.Get("b"); !ok || string(e.Data) != "3" {
		t.Errorf("Get(b) = %v %v", e, ok)
	}
	if _, ok := tr.Get("zz"); ok {
		t.Error("Get(zz) must be absent")
	}
}

func TestReadTree(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(rel, data string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a/c", "c")
	write("a-b", "ab")
	write("z", "z")
	write("node_modules/x", "skipped")
	write("sub/.git", "skipped")
	if err := os.Symlink("z", filepath.Join(dir, "ln")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a", filepath.Join(dir, "dirlink")); err != nil {
		t.Fatal(err)
	}
	ignore := map[string]bool{"node_modules": true, ".git": true}
	got, err := e2erun.ReadTree(dir, ignore)
	if err != nil {
		t.Fatal(err)
	}
	// Name order within each directory, depth first: a (a/c) before a-b.
	wantPaths := []string{"a/c", "a-b", "dirlink", "ln", "z"}
	if !reflect.DeepEqual(got.Paths(), wantPaths) {
		t.Fatalf("paths %v, want %v", got.Paths(), wantPaths)
	}
	if e, _ := got.Get("ln"); !e.Link || string(e.Data) != "z" {
		t.Errorf("a symlink is read by its target, got %+v", e)
	}
	if e, _ := got.Get("dirlink"); !e.Link || string(e.Data) != "a" {
		t.Errorf("a symlinked directory is not followed, got %+v", e)
	}
	locked := func(rel string) func(t *testing.T) string {
		return func(t *testing.T) string {
			if os.Geteuid() == 0 {
				t.Skip("root can read anything")
			}
			p := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Join(p, "in"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(p, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(p, 0o700) }) //nolint:gosec // G302: a directory, restored so TempDir can remove it
			return p
		}
	}
	for _, tt := range []struct {
		name    string
		dir     func(t *testing.T) string
		sub     string
		wantErr bool
	}{
		{"missing directory is an empty tree", func(*testing.T) string { return filepath.Join(dir, "nope") }, "", false},
		{"unreadable directory is an error", locked("locked"), "", true},
		{"directory under an unsearchable one is an error", locked("locked2"), "in", true},
	} {
		got, err := e2erun.ReadTree(filepath.Join(tt.dir(t), tt.sub), ignore)
		if tt.wantErr != (err != nil) || (err == nil && got.Len() != 0) {
			t.Errorf("%s: got %v, %v", tt.name, got, err)
		}
	}
}

func TestRemovedPaths(t *testing.T) {
	t.Parallel()
	m := map[string]e2erun.Entry{"a": file("1"), "b": file("2"), "c": file("3")}
	tests := []struct {
		name      string
		orig, got *e2erun.Tree
		want      []string
	}{
		{"none", treeOf(m, "a", "b"), treeOf(m, "a", "b", "c"), nil},
		{"sorted", treeOf(m, "c", "a", "b"), treeOf(m, "b"), []string{"a", "c"}},
		{"all", treeOf(m, "a"), e2erun.NewTree(), []string{"a"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := e2erun.RemovedPaths(tt.orig, tt.got); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSameTrees(t *testing.T) {
	t.Parallel()
	one := func(e e2erun.Entry) *e2erun.Tree { return treeOf(map[string]e2erun.Entry{"a": e}, "a") }
	tests := []struct {
		name string
		a, b *e2erun.Tree
		want bool
	}{
		{"same", one(file("x")), one(file("x")), true},
		{"different data", one(file("x")), one(file("y")), false},
		{"file against link with the same bytes", one(file("x")), one(link("x")), false},
		{"different size", one(file("x")), e2erun.NewTree(), false},
		{"different path", one(file("x")), treeOf(map[string]e2erun.Entry{"b": file("x")}, "b"), false},
		{"empty", e2erun.NewTree(), e2erun.NewTree(), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := e2erun.SameTrees(tt.a, tt.b); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
