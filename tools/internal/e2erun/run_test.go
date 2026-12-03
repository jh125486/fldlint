package e2erun_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jh125486/fldlint/tools/internal/e2erun"
)

type invocation struct {
	args       []string
	wantExit   int
	wantOut    []string // substrings of standard output
	wantErr    []string // substrings of standard error
	notWantErr []string
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, data := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRun(t *testing.T) {
	t.Parallel()
	const base = "e2e/js/s/"
	project := map[string]string{base + "project/a.txt": "hello\n", base + "project/b.txt": "world\n"}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range project {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	say := `{"steps":[{"name":"say","run":["echo","hi"]}]}`
	tests := []struct {
		name    string
		files   map[string]string
		timeout time.Duration
		after   func(t *testing.T, root string) // between invocations is not needed; runs after all of them
		runs    []invocation
	}{
		{
			name: "no arguments is a usage error",
			runs: []invocation{{wantExit: 2, wantErr: []string{e2erun.Usage}}},
		},
		{
			name: "no scenarios",
			runs: []invocation{{args: []string{"js"}, wantExit: 2, wantErr: []string{"no js scenarios"}}},
			files: map[string]string{
				"e2e/js/readme.txt": "not a scenario",
			},
		},
		{
			name:  "--only that matches nothing",
			files: with(map[string]string{base + "scenario.json": say}),
			runs:  []invocation{{args: []string{"js", "--only", "other"}, wantExit: 2, wantErr: []string{"no js scenarios"}}},
		},
		{
			name:  "record, then compare",
			files: with(map[string]string{base + "scenario.json": say}),
			runs: []invocation{
				{args: []string{"js", "--update"}, wantExit: 0, wantOut: []string{"e2e js s: ok"}},
				{args: []string{"js"}, wantExit: 0, wantOut: []string{"e2e js s: ok"}},
				{args: []string{"js", "--only", "s"}, wantExit: 0, wantOut: []string{"e2e js s: ok"}},
			},
		},
		{
			name:  "missing expected file",
			files: with(map[string]string{base + "scenario.json": say}),
			runs:  []invocation{{args: []string{"js"}, wantExit: 1, wantOut: []string{"e2e js s: FAIL"}, wantErr: []string{"1 problem(s)", "s: say.txt: missing (run with --update to create it)"}}},
		},
		{
			name:  "expected file differs",
			files: with(map[string]string{base + "scenario.json": say, base + "expected/say.txt": "$ echo hi\nexit: 0\n--- stdout\nbye\n"}),
			runs:  []invocation{{args: []string{"js"}, wantExit: 1, wantErr: []string{"say.txt: differs from the expected file", "--- got\n$ echo hi\nexit: 0\n--- stdout\nhi\n", "--- want\n$ echo hi"}}},
		},
		{
			name:  "orphaned expected file fails, update deletes it",
			files: with(map[string]string{base + "scenario.json": say, base + "expected/say.txt": "$ echo hi\nexit: 0\n--- stdout\nhi\n", base + "expected/stale.txt": "x"}),
			runs: []invocation{
				{args: []string{"js"}, wantExit: 1, wantErr: []string{"expected/stale.txt belongs to no step (run with --update to delete it)"}},
				{args: []string{"js", "--update"}, wantExit: 0},
				{args: []string{"js"}, wantExit: 0},
			},
		},
		{
			name: "exit code and contains are asserted, never rewritten",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"bad","run":["sh","-c","echo out; exit 3"],"noRecord":true,"contains":["out","absent \"x\""]},
{"name":"any","run":["sh","-c","exit 7"],"noRecord":true,"anyExit":[1,7]},
{"name":"none","run":["sh","-c","exit 2"],"noRecord":true,"anyExit":[1,7]}]}`}),
			runs: []invocation{{args: []string{"js", "--update"}, wantExit: 1,
				wantErr:    []string{"step bad: exit 3, want 0\nout\n", `step bad: output does not contain "absent \"x\""`, "step none: exit 2, want [1,7]"},
				notWantErr: []string{"step any"}}},
		},
		{
			name: "tree: changed files are recorded, then compared; a removal fails",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"edit","run":["sh","-c","echo more >> a.txt; echo new > c.txt"],"noRecord":true,"tree":"t"}]}`}),
			runs: []invocation{
				{args: []string{"js", "--update"}, wantExit: 0},
				{args: []string{"js"}, wantExit: 0},
			},
		},
		{
			name: "tree: an unexpected new file and a removed file",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"x","run":["sh","-c","rm a.txt; echo new > c.txt"],"noRecord":true,"tree":"unchanged"}]}`}),
			runs: []invocation{{args: []string{"js"}, wantExit: 1, wantErr: []string{"step x: unexpected new file c.txt", "step x: file a.txt was removed"}}},
		},
		{
			name: "tree: a removal cannot be recorded",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"x","run":["rm","a.txt"],"noRecord":true,"tree":"gone"}]}`}),
			runs: []invocation{{args: []string{"js", "--update"}, wantExit: 1, wantErr: []string{"step x: the step removed a.txt; expected trees record only added or changed files, so a deletion cannot be recorded"}}},
		},
		{
			name: "tree: the same name must record the same files",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"one","run":["sh","-c","echo 1 > n.txt"],"noRecord":true,"tree":"t"},
{"name":"two","run":["sh","-c","echo 2 > n.txt"],"noRecord":true,"tree":"t"}]}`}),
			runs: []invocation{{args: []string{"js", "--update"}, wantExit: 1, wantErr: []string{"step two: tree t differs from the one recorded by an earlier step; use a different tree name"}}},
		},
		{
			name: "tree: symlinks are compared by target and cannot be recorded",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"x","run":["sh","-c","rm link; ln -s b.txt link"],"noRecord":true,"tree":"t"}]}`}),
			runs: []invocation{{args: []string{"js", "--update"}, wantExit: 1, wantErr: []string{"step x: symlink link differs from the original"}}},
		},
		{
			name: "patch and capture are sorted, scrubs and sortLines applied",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"gen","run":["sh","-c","mkdir -p dt/y dt/x; printf '# n\\nh,f\\nz,1\\na,2\\n' > dt/y/x.csv; printf '# n\\nh,f\\nq,9\\n' > dt/x/x.csv; printf 'diff --git a/b b/b\\nindex 1..2\\n+x\\n\\ndiff --git a/a b/a\\nindex 3..4\\n+y\\n' > out.patch; printf 'Workflow still running 3s\\nb\\na\\nid 12\\n'"],
 "scrub":[["Workflow still running[^\\n]*\\n",""],["id (\\d+)","<$1>"]],"sortLines":true,
 "patch":"out.patch","capture":"dt/*/x.csv"},
{"name":"none","run":["true"],"patch":"nope.patch","capture":"nodir/*/x.csv"}]}`}),
			runs: []invocation{
				{args: []string{"js", "--update"}, wantExit: 0},
				{args: []string{"js"}, wantExit: 0},
			},
			after: func(t *testing.T, root string) {
				t.Helper()
				want := map[string]string{
					"gen.patch":  "diff --git a/a b/a\n+y\n\ndiff --git a/b b/b\n+x\n",
					"gen.csv":    "# n\nh,f\nq,9\n# n\nh,f\na,2\nz,1\n",
					"gen.txt":    "",
					"none.patch": "(no patch)\n",
					"none.csv":   "(none)\n",
				}
				for f, w := range want {
					b, err := os.ReadFile(filepath.Join(root, "e2e/js/s/expected", f))
					if err != nil {
						t.Errorf("%s: %v", f, err)
						continue
					}
					if f == "gen.txt" {
						if !strings.Contains(string(b), "--- stdout\n<12>\na\nb\n") {
							t.Errorf("gen.txt: scrub and sortLines not applied:\n%s", b)
						}
						continue
					}
					if string(b) != w {
						t.Errorf("%s = %q, want %q", f, b, w)
					}
				}
			},
		},
		{
			name: "stdinFrom, sameOutputAs, edit and the temp dir",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"first","run":["sh","-c","pwd"]},
{"name":"second","run":["cat"],"stdinFrom":"first","sameOutputAs":"first","exit":0},
{"name":"edit","edit":[{"file":"a.txt","prepend":"top\n"}],"run":["cat","a.txt"]}]}`}),
			runs: []invocation{
				{args: []string{"js", "--update"}, wantExit: 0},
				{args: []string{"js"}, wantExit: 0},
			},
			after: func(t *testing.T, root string) {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(root, "e2e/js/s/expected/first.txt"))
				if err != nil || string(b) != "$ sh -c pwd\nexit: 0\n--- stdout\n<tmp>/project\n" {
					t.Errorf("first.txt = %q, %v", b, err)
				}
				b, _ = os.ReadFile(filepath.Join(root, "e2e/js/s/expected/edit.txt"))
				if !strings.HasSuffix(string(b), "--- stdout\ntop\nhello\n") {
					t.Errorf("edit.txt = %q", b)
				}
			},
		},
		{
			name: "a failing sameOutputAs",
			files: with(map[string]string{base + "scenario.json": `{"steps":[
{"name":"first","run":["echo","a"]},{"name":"second","run":["echo","b"],"sameOutputAs":"first"}]}`}),
			runs: []invocation{{args: []string{"js", "--update"}, wantExit: 1, wantErr: []string{"step second: output differs from step first"}}},
		},
		{
			name:    "a step that runs too long",
			timeout: 100 * time.Millisecond,
			files:   with(map[string]string{base + "scenario.json": `{"steps":[{"name":"slow","run":["sleep","30"]}]}`}),
			runs:    []invocation{{args: []string{"js"}, wantExit: 1, wantErr: []string{"step slow: timed out after 100ms"}}},
		},
		{
			name:  "a command that does not exist",
			files: with(map[string]string{base + "scenario.json": `{"steps":[{"name":"x","run":["no-such-program-e2erun"]}]}`}),
			runs:  []invocation{{args: []string{"js"}, wantExit: 1, wantErr: []string{"step x:"}}},
		},
		{
			name:  "an earlier step that does not exist",
			files: with(map[string]string{base + "scenario.json": `{"steps":[{"name":"x","run":["cat"],"stdinFrom":"nope"}]}`}),
			runs:  []invocation{{args: []string{"js"}, wantExit: 1, wantErr: []string{`step x: stdinFrom: no earlier step "nope"`}}},
		},
		{
			name: "projectFrom reuses another project, git makes a repository",
			files: map[string]string{
				"e2e/js/other/project/f.txt": "from other\n",
				base + "scenario.json":       `{"projectFrom":"other","git":true,"steps":[{"name":"log","run":["git","log","--format=%an %s"]},{"name":"cat","run":["cat","f.txt"],"tree":"unchanged"}]}`,
			},
			runs: []invocation{
				{args: []string{"js", "--update", "--only", "s"}, wantExit: 0},
				{args: []string{"js", "--only", "s"}, wantExit: 0},
			},
			after: func(t *testing.T, root string) {
				t.Helper()
				b, _ := os.ReadFile(filepath.Join(root, "e2e/js/s/expected/log.txt"))
				if !strings.Contains(string(b), "--- stdout\ne2e baseline\n") {
					t.Errorf("log.txt = %q", b)
				}
			},
		},
		{
			name:  "java reads the fldlint version from java/pom.xml",
			files: map[string]string{"java/pom.xml": "<artifactId>fldlint-rewrite</artifactId>\n <version>1.2.3</version>", "e2e/java/s/project/p.txt": "x", "e2e/java/s/scenario.json": `{"steps":[{"name":"x","run":["echo"]}]}`},
			runs:  []invocation{{args: []string{"java", "--update"}, wantExit: 0, wantOut: []string{"e2e java s: ok"}}},
		},
		{
			name:  "java without a pom",
			files: map[string]string{"e2e/java/s/scenario.json": `{"steps":[]}`},
			runs:  []invocation{{args: []string{"java"}, wantExit: 1, wantErr: []string{"e2e:"}}},
		},
		{
			name:  "an invalid scenario file",
			files: with(map[string]string{base + "scenario.json": `{`}),
			runs:  []invocation{{args: []string{"js"}, wantExit: 1, wantErr: []string{"s: "}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeFiles(t, root, tt.files)
			for i, inv := range tt.runs {
				var stdout, stderr bytes.Buffer
				got := e2erun.Run(t.Context(), e2erun.Options{Root: root, Args: inv.args, Stdout: &stdout, Stderr: &stderr, StepTimeout: tt.timeout, Env: os.Environ()})
				if got != inv.wantExit {
					t.Fatalf("run %d %v: exit %d, want %d\nstdout:\n%s\nstderr:\n%s", i, inv.args, got, inv.wantExit, stdout.String(), stderr.String())
				}
				for _, w := range inv.wantOut {
					if !strings.Contains(stdout.String(), w) {
						t.Errorf("run %d: stdout lacks %q:\n%s", i, w, stdout.String())
					}
				}
				for _, w := range inv.wantErr {
					if !strings.Contains(stderr.String(), w) {
						t.Errorf("run %d: stderr lacks %q:\n%s", i, w, stderr.String())
					}
				}
				for _, w := range inv.notWantErr {
					if strings.Contains(stderr.String(), w) {
						t.Errorf("run %d: stderr has %q:\n%s", i, w, stderr.String())
					}
				}
			}
			if tt.after != nil {
				tt.after(t, root)
			}
		})
	}
}
