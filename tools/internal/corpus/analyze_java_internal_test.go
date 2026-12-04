// Whitebox: parseCsv, findFiles and the CSV helpers are unexported.
package corpus

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestParseCsv(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want [][]string
	}{
		{"empty", "", nil},
		{"simple", "a,b\n1,2\n", [][]string{{"a", "b"}, {"1", "2"}}},
		{"no trailing newline", "a,b\n1,2", [][]string{{"a", "b"}, {"1", "2"}}},
		{"CRLF", "a,b\r\n1,2\r\n", [][]string{{"a", "b"}, {"1", "2"}}},
		{"quoted comma, doubled quote and newline", "\"a,1\",\"say \"\"hi\"\"\",\"l1\nl2\"\n", [][]string{{"a,1", `say "hi"`, "l1\nl2"}}},
		{"empty fields and trailing comma", "a,,c,\n", [][]string{{"a", "", "c", ""}}},
		{"blank lines are skipped", "a\n\n\nb\n", [][]string{{"a"}, {"b"}}},
		{"a final empty field after a comma without newline", "a,", [][]string{{"a", ""}}},
		{"comment lines survive parsing", "# @name X\na,b\n", [][]string{{"# @name X"}, {"a", "b"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := parseCsv(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNotComment(t *testing.T) {
	t.Parallel()
	got := notComment(parseCsv("# @name X\n# @instanceName Y\nh1,h2\nv1,v2\n"))
	if want := [][]string{{"h1", "h2"}, {"v1", "v2"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestField(t *testing.T) {
	t.Parallel()
	row := []string{"a", ""}
	if field(row, 0) != "a" || field(row, 1) != "" || field(row, 2) != "undefined" {
		t.Error("a missing cell must read as JavaScript's undefined")
	}
}

func TestFindFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mk := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mk("a/LaunchDarklyUsage.csv", "x")
	mk("a/b/c/LaunchDarklyUsage.csv", "x")
	mk("a/PrefixedLaunchDarklyUsage.csv", "x") // endsWith, as in JavaScript
	mk("a/Other.csv", "x")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "LaunchDarklyUsage.csv"), []byte("planted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "LaunchDarklyUsage.csv"), filepath.Join(root, "link.LaunchDarklyUsage.csv")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "dirlink")); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(root, "big", "LaunchDarklyUsage.csv")
	if err := os.MkdirAll(filepath.Dir(big), 0o750); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(32 * 1024 * 1024); err != nil { // sparse: not below the 32 MiB limit
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := findFiles(root, "LaunchDarklyUsage.csv")
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		got[i], _ = filepath.Rel(root, got[i])
	}
	sort.Strings(got)
	want := []string{"a/LaunchDarklyUsage.csv", "a/PrefixedLaunchDarklyUsage.csv", "a/b/c/LaunchDarklyUsage.csv"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v (symlinks and oversized files are skipped)", got, want)
	}
	if _, err := findFiles(filepath.Join(root, "missing"), "x"); err == nil {
		t.Error("a missing directory is an error")
	}
}
