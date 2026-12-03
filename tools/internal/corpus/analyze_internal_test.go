//go:build unix

// Whitebox: the analyzers and their helpers are unexported. The Go analyzer runs
// against a throwaway module with a fake fldlint, offline.
package corpus

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBuildResult(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		in      result
		wantOK  bool
		wantLog string
		timeout bool
		exitNil bool
	}{
		{name: "pass", in: result{Stdout: "ignored"}, wantOK: true},
		{name: "fail logs stderr", in: result{Code: 1, Stderr: "err", Stdout: "out"}, wantLog: "err"},
		{name: "fail falls back to stdout", in: result{Code: 1, Stdout: "out"}, wantLog: "out"},
		{name: "timeout has a null exit", in: result{TimedOut: true, Signaled: true, Stderr: "t"}, wantLog: "t", timeout: true, exitNil: true},
		{name: "log keeps the last 2000 units", in: result{Code: 1, Stderr: strings.Repeat("x", 3000)}, wantLog: "..." + strings.Repeat("x", 2000)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := buildResult(tt.in, "cmd")
			if *b.OK != tt.wantOK || b.Log != tt.wantLog || b.TimedOut != tt.timeout || (b.Exit == nil) != tt.exitNil || b.Cmd != "cmd" {
				t.Errorf("%+v", b)
			}
		})
	}
}

func TestJsFalsy(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]bool{"": true, "null": true, "false": true, "0": true, `""`: true, "[]": false, "{}": false, "true": false, `"x"`: false, "1": false} {
		if got := jsFalsy([]byte(in)); got != want {
			t.Errorf("%q: got %v, want %v", in, got, want)
		}
	}
}

func TestRemoveNpmrc(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(rel string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("registry=http://evil/\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, rel := range []string{".npmrc", "a/.npmrc", "a/b/.npmrc", "a/keep.txt", "node_modules/p/.npmrc", ".git/.npmrc", "target/real/.npmrc"} {
		write(rel)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, ".npmrc"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil { // a symlinked directory is not followed
		t.Fatal(err)
	}
	// A committed .npmrc that is a symlink is removed too; its target is not touched.
	if err := os.MkdirAll(filepath.Join(root, "sym"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, ".npmrc"), filepath.Join(root, "sym", ".npmrc")); err != nil {
		t.Fatal(err)
	}
	// A directory named .npmrc, with contents, is removed whole.
	write("dir/.npmrc/inner/.npmrc")
	if err := removeNpmrc(root); err != nil {
		t.Fatal(err)
	}
	gone := []string{"dir/.npmrc", ".npmrc", "a/.npmrc", "a/b/.npmrc", "target/real/.npmrc", "sym/.npmrc"}
	kept := []string{"a/keep.txt", "node_modules/p/.npmrc", ".git/.npmrc"}
	for _, rel := range gone {
		if _, err := os.Lstat(filepath.Join(root, rel)); err == nil {
			t.Errorf("%s was not removed", rel)
		}
	}
	for _, rel := range kept {
		if _, err := os.Lstat(filepath.Join(root, rel)); err != nil {
			t.Errorf("%s must stay: %v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, ".npmrc")); err != nil {
		t.Error("removeNpmrc followed a symlink out of the clone")
	}
	if err := removeNpmrc(filepath.Join(root, "missing")); err == nil {
		t.Error("a missing directory is an error")
	}
}

func TestEslintConfigText(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"/a/b/index.js": "file:///a/b/index.js", "/with space/x#y.js": "file:///with%20space/x%23y.js"} {
		if got := fileURL(in); got != want {
			t.Errorf("fileURL(%q) = %q, want %q", in, got, want)
		}
	}
	if got := jsString("a<b>&\"\u00e9"); got != "\"a<b>&\\\"\u00e9\"" {
		t.Errorf("jsString %q", got)
	}
}

const fakeFldlint = `#!/bin/sh
case "$1" in
  -json) printf '%s' "$FAKE_JSON"; exit "${FAKE_EXIT:-0}" ;;
  -fix) exit "${FAKE_FIX_EXIT:-0}" ;;
esac
`

func TestRunnerAnalyzeGo(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	shared := t.TempDir()
	caches, err := InitCaches(shared)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(shared, "fldlint")
	if err := os.WriteFile(bin, []byte(fakeFldlint), 0o700); err != nil {
		t.Fatal(err)
	}
	parent := EnvMap(os.Environ())
	rewrite := `{"category":"bool-variation","message":"rewrite"}`
	skip := `{"category":"bool-variation","message":"x [skip: dynamic-key] y"}`
	noFix := `{"category":"bool-variation","message":"[no-fix: comment]"}`

	tests := []struct {
		name     string
		files    map[string]string // module files; go.mod is added
		json     string
		exit     string
		fixExit  string
		wantErr  string
		wantKind string
		counts   *Counts
		tidied   bool
	}{
		{
			name: "findings are counted by kind", json: `{"p":{"fldlint":[` + rewrite + `,` + skip + `,` + noFix + `]}}`,
			counts: &Counts{Total: 3, Rewrites: map[string]int{"bool-variation": 1}, Skips: map[string]int{"dynamic-key": 1}, NoFix: map[string]int{"bool-variation:comment": 1}},
			tidied: true,
		},
		{
			name: "a committed go.sum means go mod download, not tidy", files: map[string]string{"go.sum": ""}, json: `{}`,
			counts: NewCounts(),
		},
		{name: "no output is no findings", json: ``, counts: NewCounts(), tidied: true},
		{name: "null and empty entries are ignored", json: `{"a":null,"b":{},"c":{"fldlint":null},"d":3}`, counts: NewCounts(), tidied: true},
		{
			name: "exit 1 with a package error is counted and allowed", json: `{"p":{"fldlint":{"error":"typecheck"}}}`, exit: "1", fixExit: "1",
			counts: &Counts{Rewrites: map[string]int{}, Skips: map[string]int{}, NoFix: map[string]int{}, AnalysisErrors: map[string]int{"p": 1}}, tidied: true,
		},
		{name: "exit 1 without a package error is a tool error", json: `{}`, exit: "1", wantErr: "fldlint -json exit 1 without a reported package error", wantKind: "tool"},
		{name: "exit 2 is a tool error", json: `{}`, exit: "2", wantErr: "fldlint -json exit 2", wantKind: "tool"},
		{name: "no JSON is a tool error", json: `not json`, wantErr: "fldlint -json exit 0 and no JSON", wantKind: "tool"},
		{name: "a failing fix is a tool error", json: `{}`, fixExit: "2", wantErr: "fldlint -fix failed (exit 2)", wantKind: "tool"},
		{
			name: "exit 1 from the fix is a failure unless packages were skipped", json: `{}`, fixExit: "1", wantErr: "fldlint -fix failed (exit 1)", wantKind: "tool",
		},
		{
			name: "a repo that does not build blames the repo (infra), not the tool", files: map[string]string{"main.go": "package main\nfunc main() { broken }\n"},
			json: `x`, wantErr: "no JSON", wantKind: "infra",
		},
		{name: "no go.mod", files: map[string]string{"go.mod": ""}, wantErr: "no go.mod at the repository root", wantKind: "infra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newTestRunner(t, parent)
			r.caches = caches
			r.fldlintBin = bin
			dir := filepath.Join(t.TempDir(), "repo")
			files := map[string]string{"go.mod": "module example.test/m\n\ngo 1.21\n", "main.go": "package main\nfunc main() {}\n"}
			for k, v := range tt.files {
				files[k] = v
			}
			if _, ok := tt.files["go.mod"]; ok && tt.files["go.mod"] == "" {
				delete(files, "go.mod")
			}
			for name, content := range files {
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if x := r.git([]string{"init", "-q", dir}, shOpts{}); !x.exitIs(0) {
				t.Fatalf("git init: %+v", x)
			}
			env := map[string]string{"GOPROXY": "off", "FAKE_JSON": tt.json}
			if tt.exit != "" {
				env["FAKE_EXIT"] = tt.exit
			}
			if tt.fixExit != "" {
				env["FAKE_FIX_EXIT"] = tt.fixExit
			}
			out := &RepoResult{}
			err := r.analyzeGo(Repo{Env: env}, dir, time.Now().Add(3*time.Minute), out)
			if tt.wantErr != "" {
				kind, timeout := classify(err)
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || kind != tt.wantKind || timeout {
					t.Fatalf("err %v kind %q, want %q kind %q", err, kind, tt.wantErr, tt.wantKind)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(out.Counts, tt.counts) {
				t.Errorf("counts %+v, want %+v", out.Counts, tt.counts)
			}
			if out.Tidied != tt.tidied {
				t.Errorf("tidied %v, want %v", out.Tidied, tt.tidied)
			}
			if out.Build.Pre == nil || !*out.Build.Pre.OK || out.Build.Post == nil || out.Build.Post.Skipped != "nothing changed" || *out.FixedFiles != 0 {
				t.Errorf("builds %+v %+v fixed %v", out.Build.Pre, out.Build.Post, out.FixedFiles)
			}
		})
	}
}
