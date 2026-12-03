package bench_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

func runCLI(t *testing.T, dir string, env map[string]string, exec bench.Exec, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	c := bench.CLI{
		Dir: dir, Stdout: &out, Stderr: &errOut, Exec: exec, Machine: machine,
		Getenv: func(k string) string { return env[k] },
	}
	return c.Run(t.Context(), args), out.String(), errOut.String()
}

func TestCLI_Run(t *testing.T) {
	t.Parallel()

	t.Run("usage", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{nil, {"nope"}} {
			code, _, stderr := runCLI(t, t.TempDir(), nil, nil, args...)
			if code != 2 || stderr != bench.Usage+"\n" {
				t.Errorf("Run(%v) = %d, %q; want 2 and the usage", args, code, stderr)
			}
		}
	})

	t.Run("a failing language run exits 1", func(t *testing.T) {
		t.Parallel()
		failing := func(context.Context, bench.Cmd) bench.Output { return bench.Output{Code: 1} }
		for sub, want := range map[string]string{"go": "bench: go benchmarks failed\n", "js": "bench: js benchmarks failed\n"} {
			code, _, stderr := runCLI(t, t.TempDir(), nil, failing, sub)
			if code != 1 || !strings.Contains(stderr, want) {
				t.Errorf("Run(%s) = %d, %q; want 1 and %q", sub, code, stderr, want)
			}
		}
		// With no JDK (the version probe fails too) java is skipped, not failed.
		code, _, stderr := runCLI(t, t.TempDir(), nil, failing, "java")
		if code != 0 || !strings.Contains(stderr, "java: skipped (no JDK on PATH)") {
			t.Errorf("Run(java) = %d, %q", code, stderr)
		}
	})

	t.Run("report", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if code, _, stderr := runCLI(t, dir, nil, nil, "report"); code != 0 || !strings.Contains(stderr, "wrote "+filepath.Join(dir, "tmp", "bench", "report.json")) {
			t.Errorf("Run(report) = %d, %q", code, stderr)
		}
		if got, want := readOut(t, dir, "report.json"), readFile(t, "golden/merge-none.json"); got != want {
			t.Errorf("report.json = %s, want %s", got, want)
		}
	})
}

func readOut(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "tmp", "bench", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCLI_Run_compare(t *testing.T) {
	t.Parallel()
	// Each pair is what compare.mjs printed (golden .txt), the exit status (.code)
	// and its message (.err). Only the path in the message differs: it is the
	// path given on the command line.
	pairs := [][2]string{
		{"full", "slower"}, {"sort-a", "sort-b"}, {"red-guards", "full"}, {"empty-results", "empty-results"},
		{"full", "no-results"}, {"full", "missing"}, {"array", "full"}, {"not-json", "full"},
	}
	for _, p := range pairs {
		t.Run(p[0]+" vs "+p[1], func(t *testing.T) {
			t.Parallel()
			golden := "golden/compare-" + p[0] + "__" + p[1]
			code, stdout, stderr := runCLI(t, ".", nil, nil, "compare", "testdata/reports/"+p[0]+".json", "testdata/reports/"+p[1]+".json")
			if want := strings.TrimSpace(readFile(t, golden+".code")); want != strconv.Itoa(code) {
				t.Errorf("exit status = %d, want %s", code, want)
			}
			if want := readFile(t, golden+".txt"); stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}
			want := strings.ReplaceAll(readFile(t, golden+".err"), "reports/", "testdata/reports/")
			if strings.Contains(want, "is not valid JSON") {
				// The reason after the colon is the JSON parser's own wording.
				want, _, _ = strings.Cut(want, "JSON: ")
				if !strings.HasPrefix(stderr, want+"JSON: ") {
					t.Errorf("stderr = %q, want prefix %q", stderr, want)
				}
				return
			}
			if stderr != want {
				t.Errorf("stderr = %q, want %q", stderr, want)
			}
		})
	}

	t.Run("arguments", func(t *testing.T) {
		t.Parallel()
		want := strings.TrimSpace(readFile(t, "golden/compare-noargs.code"))
		for _, args := range [][]string{{"compare"}, {"compare", "testdata/reports/full.json"}, {"compare", "", "x"}} {
			code, _, stderr := runCLI(t, ".", nil, nil, args...)
			if strconv.Itoa(code) != want || !strings.HasPrefix(stderr, "usage: ") {
				t.Errorf("Run(%v) = %d, %q; want %s and a usage line", args, code, stderr, want)
			}
		}
	})
}

func TestCLI_Run_budget(t *testing.T) {
	t.Parallel()
	// repo builds a repository root with the real budgets file and one report.
	repo := func(t *testing.T, report string) string {
		t.Helper()
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "scripts", "bench"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, bench.BudgetsFile), []byte(readFile(t, "budgets.json")), 0o600); err != nil {
			t.Fatal(err)
		}
		if report != "" {
			if err := os.MkdirAll(filepath.Join(dir, "tmp", "bench"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "tmp", "bench", "report.json"), []byte(readFile(t, "reports/"+report+".json")), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	tests := []struct {
		name       string
		report     string // testdata report copied to tmp/bench/report.json
		env        map[string]string
		noBudgets  bool
		golden     string // golden Markdown expected on stdout
		wantCode   int
		wantStderr string
	}{
		{name: "default report", report: "full", golden: "budget-full"},
		{name: "red guards", report: "red-guards", golden: "budget-red-guards"},
		{name: "an empty report is fine", report: "empty-results", golden: "budget-empty-results"},
		{name: "tolerance override", report: "full", env: map[string]string{"BENCH_TOLERANCE": "2"}, golden: "budgettol-2"},
		{name: "empty tolerance falls back to the file", report: "full", env: map[string]string{"BENCH_TOLERANCE": ""}, golden: "budget-full"},
		{name: "malformed tolerance", report: "full", env: map[string]string{"BENCH_TOLERANCE": "abc"}, wantCode: 1, wantStderr: "bench:budget: "},
		{name: "missing report", wantCode: 1, wantStderr: "tmp/bench/report.json not found (run task bench first)"},
		{name: "invalid JSON", report: "not-json", wantCode: 1, wantStderr: "report.json is not valid JSON"},
		{name: "no results", report: "no-results", wantCode: 1, wantStderr: `not a benchmark report (no "results" array)`},
		{name: "missing budgets file", report: "full", noBudgets: true, wantCode: 1, wantStderr: "budgets.json: ENOENT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := repo(t, tt.report)
			if tt.noBudgets {
				if err := os.Remove(filepath.Join(dir, bench.BudgetsFile)); err != nil {
					t.Fatal(err)
				}
			}
			code, stdout, stderr := runCLI(t, dir, tt.env, nil, "budget")
			if code != tt.wantCode {
				t.Fatalf("exit status = %d, want %d (stderr %q)", code, tt.wantCode, stderr)
			}
			if tt.wantStderr != "" {
				if !strings.Contains(stderr, tt.wantStderr) {
					t.Errorf("stderr = %q, want it to contain %q", stderr, tt.wantStderr)
				}
				if stdout != "" {
					t.Errorf("stdout = %q on failure", stdout)
				}
				return
			}
			want := readFile(t, "golden/"+tt.golden+".md")
			if stdout != want {
				t.Errorf("stdout differs from the jq output:\n%s\nwant:\n%s", stdout, want)
			}
			if got := readOut(t, dir, "budget-summary.md"); got != want {
				t.Errorf("budget-summary.md = %q", got)
			}
		})
	}

	t.Run("REPORT and the step summary", func(t *testing.T) {
		t.Parallel()
		dir := repo(t, "")
		report := filepath.Join(t.TempDir(), "elsewhere.json")
		if err := os.WriteFile(report, []byte(readFile(t, "reports/full.json")), 0o600); err != nil {
			t.Fatal(err)
		}
		summary := filepath.Join(t.TempDir(), "summary.md")
		if err := os.WriteFile(summary, []byte("earlier\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := runCLI(t, dir, map[string]string{"REPORT": report, "GITHUB_STEP_SUMMARY": summary}, nil, "budget")
		if code != 0 || stderr != "" {
			t.Fatalf("exit status = %d, stderr %q", code, stderr)
		}
		got, err := os.ReadFile(summary)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "earlier\n"+stdout {
			t.Errorf("step summary = %q", got)
		}
	})

	t.Run("unwritable step summary", func(t *testing.T) {
		t.Parallel()
		dir := repo(t, "full")
		code, _, stderr := runCLI(t, dir, map[string]string{"GITHUB_STEP_SUMMARY": filepath.Join(dir, "no", "such", "dir", "s.md")}, nil, "budget")
		if code != 1 || !strings.Contains(stderr, "bench:budget: ") {
			t.Errorf("exit status = %d, stderr %q", code, stderr)
		}
	})
}
