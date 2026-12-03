package corpus_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/corpus"
)

const (
	sha1 = "1111111111111111111111111111111111111111"
	sha2 = "2222222222222222222222222222222222222222"
)

func corpusJSON(names ...string) string {
	var es []string
	for _, n := range names {
		es = append(es, `{"name":"`+n+`","url":"https://github.com/o/`+n+`","sha":"`+sha1+`","language":"go","license":"MIT","note":"n","timeout":60,"depth":1}`)
	}
	return `{"go":[` + strings.Join(es, ",") + `]}`
}

func resultJSON(repos string) string { return `{"schema":1,"generatedAt":"t","repos":{` + repos + `}}` }

const okRepo = `"status":"ok","sha":"` + sha1 + `","language":"go","counts":{"total":2,"rewrites":{},"skips":{"dynamic-key":2},"noFix":{}},"build":{"pre":{"cmd":"c","ok":true,"exit":0},"post":{"skipped":"nothing changed"}}`

// A failing step must still print its "corpus: ..." line and exit 2 (the weekly
// workflow's only explanation of the failure). Not parallel: it sets PATH.
func TestRunnerMainReportsAFailedStep(t *testing.T) {
	shim := t.TempDir()
	if err := os.WriteFile(filepath.Join(shim, "go"), []byte("#!/bin/sh\necho boom >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("RUNNER_TEMP", t.TempDir())
	root := t.TempDir()
	for _, d := range []string{"spec", "go"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "spec/corpus.json"), []byte(corpusJSON("x")), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := corpus.NewRunner(root, &stdout, &stderr).Main([]string{"run", "--out", filepath.Join(t.TempDir(), "r.json")})
	if code != 2 || !strings.Contains(stderr.String(), "corpus: building fldlint failed: boom") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestRunnerMain(t *testing.T) {
	t.Parallel()
	snapshot := resultJSON(`"a":{` + okRepo + `}`)
	tests := []struct {
		name       string
		args       func(dir string) []string
		files      map[string]string
		wantCode   int
		wantStdout string
		wantStderr string
		check      func(t *testing.T, dir string)
	}{
		{name: "no command", args: func(string) []string { return nil }, wantCode: 2, wantStderr: "usage: corpus run|compare|snapshot|selftest|summary ...\n"},
		{name: "unknown command", args: func(string) []string { return []string{"bogus"} }, wantCode: 2, wantStderr: "usage: corpus run|compare|snapshot|selftest|summary ...\n"},
		{
			name: "compare ok", files: map[string]string{"r.json": resultJSON(`"a":{` + okRepo + `}`), "s.json": snapshot},
			args: func(d string) []string {
				return []string{"compare", filepath.Join(d, "r.json"), filepath.Join(d, "s.json")}
			}, wantStdout: "corpus: ok\n",
		},
		{
			name: "compare fails with exit 1 and prints in order: warnings, notes, failures",
			files: map[string]string{
				"r.json": resultJSON(`"a":{"status":"ok","sha":"` + sha2 + `","counts":{"total":9,"rewrites":{"r":1},"skips":{},"noFix":{}},"build":{"pre":{"cmd":"c","ok":true,"exit":0},"post":{"cmd":"c","ok":false,"exit":1}}},"b":{"status":"timeout","error":"slow"}`),
				"s.json": snapshot,
			},
			args: func(d string) []string {
				return []string{"compare", filepath.Join(d, "r.json"), filepath.Join(d, "s.json")}
			},
			wantCode: 1,
			wantStdout: "warning: b: timeout (infra): slow\n" +
				"note: a: pinned SHA changed (111111111111 -> 222222222222)\n" +
				"note: a: findings 2 -> 9\n" +
				"note: a: skips dynamic-key 2 -> 0\n" +
				"FAIL: a: SAFETY BUG: c fails after the fixes were applied (it passed before)\n" +
				"FAIL: a: rewrite count for r rose 0 -> 1 (add a fixture, then `task corpus:update`)\n" +
				"corpus: FAILED (2)\n",
		},
		{
			name: "compare without a snapshot file treats repos as new", files: map[string]string{"r.json": resultJSON(`"a":{` + okRepo + `}`)},
			args: func(d string) []string {
				return []string{"compare", filepath.Join(d, "r.json"), filepath.Join(d, "none.json")}
			},
			wantStdout: "note: a: not in the snapshot; run `task corpus:update` after review\ncorpus: ok\n",
		},
		{name: "compare without a result is an error", args: func(d string) []string { return []string{"compare", filepath.Join(d, "none.json")} }, wantCode: 2, wantStderr: "corpus: no result.json to compare\n"},
		{
			name: "compare with malformed JSON is an error", files: map[string]string{"r.json": "{"},
			args: func(d string) []string { return []string{"compare", filepath.Join(d, "r.json")} }, wantCode: 2,
		},
		{
			name: "summary table, sections and the rounding of seconds (half up)",
			files: map[string]string{
				"r.json": resultJSON(`"a":{` + okRepo + `,"durationMs":2500},"b":{"status":"error","errorKind":"tool","error":"boom","language":"js","counts":{"total":1,"rewrites":{"x":1,"a":2},"skips":{},"noFix":{"k:c":1}},"build":{"pre":{"skipped":"s"},"post":{"cmd":"c","ok":false}}}`),
				"s.json": snapshot,
			},
			args: func(d string) []string {
				return []string{"summary", filepath.Join(d, "r.json"), filepath.Join(d, "s.json")}
			},
			wantCode: 0,
			wantStdout: "## fldlint corpus\n\nVerdict: **FAILED**\n\n" +
				"| Repo | Lang | Status | Rewrites | Skips | No-fix | Build pre/post | Time |\n|---|---|---|---|---|---|---|---|\n" +
				"| a | go | ok | - | dynamic-key: 2 | - | ok/skip | 3s |\n" +
				"| b | js | error | a: 2, x: 1 | - | k:c: 1 | skip/FAIL | 0s |\n" +
				"\n### Failures\n\n- b: error (tool): boom\n",
		},
		{
			name: "summary without a result", args: func(d string) []string { return []string{"summary", filepath.Join(d, "none.json")} },
			wantStdout: "## fldlint corpus\n\nNo result.json was written.\n",
		},
		{name: "run with nothing selected", files: map[string]string{"spec/corpus.json": corpusJSON("x")}, args: func(string) []string { return []string{"run", "--only", "missing"} }, wantCode: 2, wantStderr: "corpus: no repositories selected\n"},
		{name: "run with an invalid corpus", files: map[string]string{"spec/corpus.json": `{"go":[{"name":"X"}]}`}, args: func(string) []string { return []string{"run"} }, wantCode: 2},
		{name: "selftest with an unknown language", args: func(string) []string { return []string{"selftest", "--lang", "cobol"} }, wantCode: 2, wantStderr: "corpus: unknown --lang cobol\n"},
		{
			name: "snapshot drops volatile fields, sorts keys and refuses a partial run",
			files: map[string]string{
				"spec/corpus.json": corpusJSON("a", "b"),
				"r.json":           resultJSON(`"b":{"status":"ok","sha":"` + sha1 + `","durationMs":5,"deps":{"ok":true},"counts":{"total":0,"rewrites":{},"skips":{},"noFix":{}},"build":{"pre":{"cmd":"c","ok":true,"exit":0,"log":"noise"},"post":{"skipped":"x"}}},"a":{"status":"error","error":"x"}`),
			},
			args: func(d string) []string {
				return []string{"snapshot", filepath.Join(d, "r.json"), filepath.Join(d, "out.json")}
			},
			wantCode: 2, wantStderr: "corpus: cannot snapshot: not every repo ran ok (a)\n",
		},
		{
			name: "snapshot of a complete run",
			files: map[string]string{
				"spec/corpus.json": corpusJSON("a", "b"),
				"r.json": resultJSON(`"b":{"status":"ok","sha":"` + sha1 + `","durationMs":5,"deps":{"ok":true},"counts":{"total":0,"rewrites":{},"skips":{},"noFix":{}},"build":{"pre":{"cmd":"c","ok":true,"exit":0,"log":"noise"},"post":{"skipped":"x"}}},` +
					`"a":{"status":"ok","sha":"` + sha1 + `","tidied":true,"error":"e","errorKind":"infra","build":{"pre":null}}`),
			},
			args: func(d string) []string {
				return []string{"snapshot", filepath.Join(d, "r.json"), filepath.Join(d, "out.json")}
			},
			wantStdout: "corpus: wrote ../out.json\n",
			check: func(t *testing.T, dir string) {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(dir, "out.json"))
				if err != nil {
					t.Fatal(err)
				}
				want := "{\n  \"repos\": {\n    \"a\": {\n      \"build\": {\n        \"pre\": null\n      },\n      \"sha\": \"" + sha1 + "\",\n      \"status\": \"ok\",\n      \"tidied\": true\n    },\n" +
					"    \"b\": {\n      \"build\": {\n        \"post\": {\n          \"skipped\": \"x\"\n        },\n        \"pre\": {\n          \"cmd\": \"c\",\n          \"exit\": 0,\n          \"ok\": true\n        }\n      },\n" +
					"      \"counts\": {\n        \"noFix\": {},\n        \"rewrites\": {},\n        \"skips\": {},\n        \"total\": 0\n      },\n      \"sha\": \"" + sha1 + "\",\n      \"status\": \"ok\"\n    }\n  },\n  \"schema\": 1\n}\n"
				if string(b) != want {
					t.Errorf("got\n%s\nwant\n%s", b, want)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			root := filepath.Join(dir, "root")
			for name, content := range tt.files {
				p := filepath.Join(dir, name)
				if strings.HasPrefix(name, "spec/") {
					p = filepath.Join(root, name)
				}
				if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(root, 0o750); err != nil {
				t.Fatal(err)
			}
			if _, ok := tt.files["spec/corpus.json"]; !ok {
				if err := os.MkdirAll(filepath.Join(root, "spec"), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "spec/corpus.json"), []byte(corpusJSON("x")), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr bytes.Buffer
			r := corpus.NewRunner(root, &stdout, &stderr)
			code := r.Main(tt.args(dir))
			if code != tt.wantCode {
				t.Errorf("exit %d, want %d (stdout %q stderr %q)", code, tt.wantCode, stdout.String(), stderr.String())
			}
			if tt.wantStdout != "" && stdout.String() != tt.wantStdout {
				t.Errorf("stdout:\n%s\nwant:\n%s", stdout.String(), tt.wantStdout)
			}
			if tt.wantStderr != "" && stderr.String() != tt.wantStderr {
				t.Errorf("stderr %q, want %q", stderr.String(), tt.wantStderr)
			}
			if tt.check != nil {
				tt.check(t, dir)
			}
		})
	}
}
