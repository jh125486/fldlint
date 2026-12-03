package bench_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

// fakeExec answers commands from a handler and records them.
type fakeExec struct {
	mu      sync.Mutex
	calls   []bench.Cmd
	handler func(c bench.Cmd) bench.Output
}

func (f *fakeExec) Exec(_ context.Context, c bench.Cmd) bench.Output {
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	return f.handler(c)
}

func (f *fakeExec) joined() []string {
	var out []string
	for _, c := range f.calls {
		out = append(out, c.Name+" "+strings.Join(c.Args, " "))
	}
	return out
}

func machine(context.Context) *bench.Obj {
	return bench.NewObj().Set("os", "Test 1").Set("arch", "arm64").Set("cpu", "Test CPU").Set("logical_cpus", 4.0).Set("memory_gb", 16.0)
}

// wantEnv is the environment a run records: the fake machine, one tool and the
// start of the synctest bubble (2000-01-01) as the measurement time.
func wantEnv(tool string, value any) string {
	t := bench.NewObj().Set(tool, value)
	return string(bench.Render(bench.NewObj().Set("machine", machine(context.TODO())).Set("tool", t).Set("measured", "2000-01-01T00:00:00.000Z")))
}

func newRunner(t *testing.T, f *fakeExec, env map[string]string) (*bench.Runner, string, *bytes.Buffer) {
	t.Helper()
	repo := t.TempDir()
	var log bytes.Buffer
	r := bench.NewRunner(bench.Options{
		Repo: repo, Stderr: &log, Exec: f.Exec, Machine: machine,
		Getenv: func(k string) string { return env[k] },
	})
	return r, filepath.Join(repo, "tmp", "bench"), &log
}

func readObj(t *testing.T, path string) *bench.Obj {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return mustObj(t, string(data))
}

func field(t *testing.T, o *bench.Obj, key string) string {
	t.Helper()
	v, ok := o.Get(key)
	if !ok {
		t.Fatalf("no %q in %v", key, o.Keys())
	}
	return string(bench.Render(v))
}

func TestRunner_RunGo(t *testing.T) {
	t.Parallel()
	bench1 := readFile(t, "go-bench.txt")
	guardsOK := readFile(t, "guards-pass.txt")
	tests := []struct {
		name       string
		env        map[string]string
		benchOut   bench.Output
		guardOut   bench.Output
		wantErr    string
		wantLog    []string
		wantBench  string // an argument the benchmark run must have had
		wantNoFile bool
	}{
		{name: "ok", benchOut: bench.Output{Stdout: bench1}, guardOut: bench.Output{Stdout: guardsOK}, wantLog: []string{"bench: guard ok   TestAnalyzerScaling/one_function: factor=1.01", "bench: wrote "}},
		{name: "BENCHTIME is passed through", env: map[string]string{"BENCHTIME": "200x"}, benchOut: bench.Output{Stdout: bench1}, guardOut: bench.Output{Stdout: guardsOK}, wantBench: "-benchtime=200x"},
		{name: "red guard is informational", benchOut: bench.Output{Stdout: bench1}, guardOut: bench.Output{Stdout: strings.ReplaceAll(guardsOK, "--- PASS: TestConvertScaling/files", "--- FAIL: TestConvertScaling/files")}, wantLog: []string{"bench: guard FAIL TestConvertScaling/files: factor=1.00"}},
		{name: "benchmarks fail", benchOut: bench.Output{Stdout: "partial\n", Stderr: "boom\n", Code: 1}, wantErr: "go benchmarks failed", wantLog: []string{"partial", "boom"}, wantNoFile: true},
		{name: "go cannot start", benchOut: bench.Output{Code: -1}, wantErr: "go benchmarks failed", wantNoFile: true},
		{name: "no results", benchOut: bench.Output{Stdout: "PASS\n"}, wantErr: "no Go benchmark results parsed", wantNoFile: true},
		{name: "a guard did not finish", benchOut: bench.Output{Stdout: bench1}, guardOut: bench.Output{Stdout: "--- PASS: TestAnalyzerScaling/one_function (0s)\n"}, wantErr: "guard did not finish: TestAnalyzerScaling/function_per_call; guard did not finish: TestConvertScaling/files; guard did not finish: TestConvertScaling/onefile\n--- PASS", wantNoFile: true},
		{name: "build failure shows go test's output", benchOut: bench.Output{Stdout: bench1}, guardOut: bench.Output{Stdout: guardsOK, Stderr: "FAIL pkg [build failed]\n"}, wantErr: "go test reported a panic, timeout or build failure\n", wantNoFile: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := &fakeExec{}
				f.handler = func(c bench.Cmd) bench.Output {
					switch {
					case slices.Contains(c.Args, "-bench=."):
						return tt.benchOut
					case slices.Contains(c.Args, "-run=Scaling"):
						return tt.guardOut
					case slices.Equal(c.Args, []string{"version"}):
						return bench.Output{Stdout: "go version go1.27.4 darwin/arm64\n"}
					}
					t.Errorf("unexpected command %s %v", c.Name, c.Args)
					return bench.Output{Code: 1}
				}
				r, out, log := newRunner(t, f, tt.env)
				err := r.RunGo(t.Context())
				if tt.wantErr != "" {
					if err == nil || !strings.HasPrefix(err.Error(), tt.wantErr) {
						t.Fatalf("RunGo() error = %v, want prefix %q", err, tt.wantErr)
					}
				} else if err != nil {
					t.Fatalf("RunGo() error = %v", err)
				}
				for _, want := range tt.wantLog {
					if !strings.Contains(log.String(), want) {
						t.Errorf("log lacks %q:\n%s", want, log.String())
					}
				}
				if tt.wantBench != "" && !slices.Contains(f.calls[0].Args, tt.wantBench) {
					t.Errorf("benchmark run args = %v, want %s", f.calls[0].Args, tt.wantBench)
				}
				_, statErr := os.Stat(filepath.Join(out, "go.json"))
				if tt.wantNoFile {
					if statErr == nil {
						t.Error("go.json was written")
					}
					return
				}
				if tt.wantErr != "" {
					return
				}
				// The commands: benchmarks, then the guards with FLDLINT_BENCH_GUARD=1, both in go/.
				if len(f.calls) < 2 || f.calls[0].Dir != filepath.Join(filepath.Dir(filepath.Dir(out)), "go") || !slices.Equal(f.calls[1].Env, []string{"FLDLINT_BENCH_GUARD=1"}) {
					t.Errorf("commands = %v", f.joined())
				}
				if !slices.Equal(f.calls[0].Args[:5], []string{"test", "-p=1", "-run=^$", "-bench=.", "-benchmem"}) {
					t.Errorf("benchmark args = %v", f.calls[0].Args)
				}
				rep := readObj(t, filepath.Join(out, "go.json"))
				if !slices.Equal(rep.Keys(), []string{"env", "results", "guards"}) {
					t.Errorf("go.json keys = %v", rep.Keys())
				}
				if got, want := field(t, rep, "env"), wantEnv("go", "go version go1.27.4 darwin/arm64"); got != want {
					t.Errorf("env = %s, want %s", got, want)
				}
				if got, want := field(t, rep, "results"), field(t, readObj(t, "testdata/parts/full/go.json"), "results"); got != want {
					t.Error("results differ from the JS parser's")
				}
			})
		})
	}
}

func TestRunner_RunJS(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		jsOut   string // what the workload writes to its output file, "" for nothing
		code    int
		wantErr string
	}{
		{name: "ok", jsOut: `[{"lang": "js", "name": "core/analyze/calls=1", "ns_per_op": 5}]`},
		{name: "workload fails", jsOut: `[]`, code: 1, wantErr: "js benchmarks failed"},
		{name: "no output file", wantErr: "no such file"},
		{name: "invalid output", jsOut: "{", wantErr: "is not valid JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := &fakeExec{}
				var repo string
				f.handler = func(c bench.Cmd) bench.Output {
					if slices.Equal(c.Args, []string{"--version"}) {
						return bench.Output{Stdout: "v26.14.0\n"}
					}
					if c.Name != "node" || len(c.Args) != 2 || c.Args[0] != filepath.Join(repo, "js", "bench", "js.mjs") || c.PassStderr == nil {
						t.Errorf("unexpected command %+v", c)
					}
					if tt.jsOut != "" {
						if err := os.WriteFile(c.Args[1], []byte(tt.jsOut), 0o600); err != nil {
							t.Error(err)
						}
					}
					return bench.Output{Code: tt.code}
				}
				r, out, _ := newRunner(t, f, nil)
				repo = filepath.Dir(filepath.Dir(out))
				err := r.RunJS(t.Context())
				if tt.wantErr != "" {
					if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
						t.Fatalf("RunJS() error = %v, want %q", err, tt.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				rep := readObj(t, filepath.Join(out, "js.json"))
				if !slices.Equal(rep.Keys(), []string{"env", "results"}) {
					t.Errorf("js.json keys = %v", rep.Keys())
				}
				if got, want := field(t, rep, "env"), wantEnv("node", "v26.14.0"); got != want {
					t.Errorf("env = %s, want %s", got, want)
				}
				if got := field(t, rep, "results"); !strings.Contains(got, `"ns_per_op": 5`) {
					t.Errorf("results = %s", got)
				}
			})
		})
	}
}

func TestRunner_RunJava(t *testing.T) {
	t.Parallel()
	const harness = `[{"lang": "java", "name": "recipe/migrate/calls=1", "ns_per_op": 7}]`
	tests := []struct {
		name       string
		env        map[string]string
		noJava     bool
		harnessErr bool
		installErr bool
		dryRunErr  string // stderr of a failing dryRun
		wantErr    string
		want       string // substring of java.json
		notWant    string
		wantLog    string
		wantFail   int // the dryRun call that fails (1-based), with dryRunErr
	}{
		{name: "skipped by the environment", env: map[string]string{"FLDLINT_SKIP_JAVA": "1"}, want: `"skipped": "FLDLINT_SKIP_JAVA=1"`, wantLog: "java: skipped (FLDLINT_SKIP_JAVA=1)"},
		{name: "skipped without a JDK", noJava: true, want: `"skipped": "no JDK on PATH"`, wantLog: "java: skipped (no JDK on PATH)"},
		{name: "measured", want: `"ns_per_op": 2000000000,
      "first_run_ns": 1000000000,
      "runs": 3,
      "input": {
        "unit": "project",
        "size": 1
      }`, wantLog: "java: dryRun on java/smoke: median 2.0 s over 3 runs"},
		{name: "harness fails", harnessErr: true, wantErr: "java harness failed"},
		{name: "install fails", installErr: true, want: `"skipped": "install failed"`, wantLog: "java: dryRun not measured (install failed)"},
		{name: "dryRun fails on the second run", dryRunErr: "l1\nl2\nl3\nl4", wantFail: 2, want: `"skipped": "dryRun failed: l1 | l2 | l3"`, notWant: "first_run_ns"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				f := &fakeExec{}
				var out string
				dryRuns := 0
				f.handler = func(c bench.Cmd) bench.Output {
					switch {
					case c.Name == "java":
						if tt.noJava {
							return bench.Output{Code: -1}
						}
						return bench.Output{Stderr: "openjdk version \"21.0.13\" 2026-01-20\nOpenJDK Runtime\n"}
					case slices.Contains(c.Args, "-Dtest=FldlintBench"):
						if tt.harnessErr {
							return bench.Output{Code: 1, Stderr: "compile error"}
						}
						dest := strings.TrimPrefix(c.Args[len(c.Args)-1], "-Dfldlint.bench.out=")
						if err := os.WriteFile(dest, []byte(harness), 0o600); err != nil {
							t.Error(err)
						}
					case slices.Contains(c.Args, "install"):
						if tt.installErr {
							return bench.Output{Code: 1}
						}
					case slices.Contains(c.Args, "-Dexpression=project.version"):
						return bench.Output{Stdout: "1.2.3\n"}
					case c.Name == "../mvnw":
						dryRuns++
						time.Sleep(time.Duration(dryRuns) * time.Second)
						if dryRuns == tt.wantFail {
							return bench.Output{Code: 1, Stderr: tt.dryRunErr}
						}
						if !slices.Contains(c.Args, "-Dfldlint.version=1.2.3") || !slices.Contains(c.Args, bench.RewriteDryRunPlugin) || !strings.HasSuffix(c.Dir, filepath.Join("java", "smoke")) {
							t.Errorf("dryRun command = %+v", c)
						}
					default:
						t.Errorf("unexpected command %s %v", c.Name, c.Args)
					}
					return bench.Output{}
				}
				r, outDir, log := newRunner(t, f, tt.env)
				out = outDir
				err := r.RunJava(t.Context())
				if tt.wantErr != "" {
					if err == nil || err.Error() != tt.wantErr {
						t.Fatalf("RunJava() error = %v, want %q", err, tt.wantErr)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(filepath.Join(out, "java.json"))
				if err != nil {
					t.Fatal(err)
				}
				got := string(data)
				if !strings.HasPrefix(got, "{\n  \"env\": {") {
					t.Errorf("java.json = %s", got)
				}
				if tt.want != "" && !strings.Contains(got, tt.want) {
					t.Errorf("java.json lacks %q:\n%s", tt.want, got)
				}
				if tt.notWant != "" && strings.Contains(got, tt.notWant) {
					t.Errorf("java.json has %q:\n%s", tt.notWant, got)
				}
				if tt.wantLog != "" && !strings.Contains(log.String(), tt.wantLog) {
					t.Errorf("log lacks %q:\n%s", tt.wantLog, log.String())
				}
				if tt.env == nil && !tt.noJava && !strings.Contains(got, `"jdk": "openjdk version \"21.0.13\" 2026-01-20"`) {
					t.Errorf("the JDK version is missing from the environment:\n%s", got)
				}
			})
		})
	}
}

func TestRunner_WriteReport(t *testing.T) {
	t.Parallel()
	copyParts := func(t *testing.T, out, set string, langs ...string) {
		t.Helper()
		if err := os.MkdirAll(out, 0o750); err != nil {
			t.Fatal(err)
		}
		for _, l := range langs {
			if err := os.WriteFile(filepath.Join(out, l+".json"), []byte(readFile(t, "parts/"+set+"/"+l+".json")), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	tests := []struct {
		name       string
		set        string
		langs      []string
		env        map[string]string
		corrupt    bool
		want       string // golden merge
		wantStrict bool
		wantLog    string
		wantErr    string
	}{
		{name: "all three", set: "full", langs: []string{"go", "js", "java"}, want: "golden/merge-full.json"},
		{name: "a missing part is not run", set: "only-js", langs: []string{"js"}, want: "golden/merge-only-js.json"},
		{name: "nothing at all", set: "none", want: "golden/merge-none.json"},
		{name: "red guards warn", set: "red-guards", langs: []string{"go", "js", "java"}, want: "golden/merge-red-guards.json", wantLog: "bench: WARNING: 2 scaling guard(s) report super-linear cost"},
		{name: "red guards fail with BENCH_STRICT=1", set: "red-guards", langs: []string{"go"}, env: map[string]string{"BENCH_STRICT": "1"}, wantStrict: true, wantLog: "bench:   TestConvertScaling/files: "},
		{name: "invalid part", set: "full", langs: []string{"go"}, corrupt: true, wantErr: "go.json is not valid JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &fakeExec{handler: func(c bench.Cmd) bench.Output {
				t.Errorf("unexpected command %v", c)
				return bench.Output{}
			}}
			r, out, log := newRunner(t, f, tt.env)
			copyParts(t, out, tt.set, tt.langs...)
			if tt.corrupt {
				if err := os.WriteFile(filepath.Join(out, "go.json"), []byte("{"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			strict, err := r.WriteReport()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("WriteReport() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if strict != tt.wantStrict {
				t.Errorf("strict = %v, want %v", strict, tt.wantStrict)
			}
			if tt.wantLog != "" && !strings.Contains(log.String(), tt.wantLog) {
				t.Errorf("log lacks %q:\n%s", tt.wantLog, log.String())
			}
			if tt.want != "" {
				got, err := os.ReadFile(filepath.Join(out, "report.json"))
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != readFile(t, tt.want) {
					t.Errorf("report.json differs from the JS merge:\n%.600s", got)
				}
			}
		})
	}
}

func TestNewRunner(t *testing.T) {
	t.Parallel()
	// A repository root given as a relative path still produces absolute paths in
	// the commands: Maven runs in java/ and is handed the harness path.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	abs := t.TempDir()
	rel, err := filepath.Rel(cwd, abs)
	if err != nil {
		t.Skip("no relative path to the temp dir")
	}
	f := &fakeExec{handler: func(bench.Cmd) bench.Output { return bench.Output{Code: 1} }}
	r := bench.NewRunner(bench.Options{Repo: rel, Stderr: &bytes.Buffer{}, Exec: f.Exec, Machine: machine})
	if err := r.RunJS(t.Context()); err == nil {
		t.Fatal("RunJS() succeeded with a failing workload")
	}
	args := f.calls[0].Args
	if len(args) != 2 || args[0] != filepath.Join(abs, "js", "bench", "js.mjs") || args[1] != filepath.Join(abs, "tmp", "bench", "js.json") {
		t.Errorf("workload arguments = %v, want absolute paths under %s", args, abs)
	}
}
