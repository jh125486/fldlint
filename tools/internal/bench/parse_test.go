package bench_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

// readFile reads a file under testdata. The golden files in testdata/golden
// were produced by the JavaScript tooling this package replaced, over the same
// inputs, so comparing against them is the equivalence proof.
func readFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseGoBench(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string // testdata file
		want string // golden file
	}{
		{"real go test output", "go-bench.txt", "golden/parse-go-bench.json"},
		{"edge cases", "go-bench-edge.txt", "golden/parse-go-bench-edge.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := string(bench.Render(bench.ParseGoBench(readFile(t, tt.in))))
			if want := readFile(t, tt.want); got != want {
				t.Errorf("ParseGoBench(%s) differs from the JS parser's output\n got: %.600s\nwant: %.600s", tt.in, got, want)
			}
		})
	}

	t.Run("no benchmark lines", func(t *testing.T) {
		t.Parallel()
		if got := bench.ParseGoBench("PASS\nok  \tpkg\t1s\n"); len(got) != 0 {
			t.Errorf("ParseGoBench() = %v, want none", got)
		}
	})
}

func TestParseGuards(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"real go test -v output", "guards-pass.txt", "golden/parse-guards-pass.json"},
		{"results pair with log lines by name", "guards-fail.txt", "golden/parse-guards-fail.json"},
		{"panic output", "guards-panic.txt", "golden/parse-guards-panic.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := string(bench.Render(bench.ParseGuards(readFile(t, tt.in))))
			if want := readFile(t, tt.want); got != want {
				t.Errorf("ParseGuards(%s) = %s, want %s", tt.in, got, want)
			}
		})
	}
}

func TestGuardRunProblems(t *testing.T) {
	t.Parallel()
	goldens := []struct {
		name string
		file string // testdata file parsed for guards and used as the go test text, "" for none
		want string // golden file
	}{
		{"all finished", "guards-pass.txt", "golden/problems-guards-pass.json"},
		{"red guards plus missing ones", "guards-fail.txt", "golden/problems-guards-fail.json"},
		{"panic and build failure", "guards-panic.txt", "golden/problems-guards-panic.json"},
		{"nothing ran", "", "golden/problems-empty.json"},
	}
	for _, tt := range goldens {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			text, guards := "", []any{}
			if tt.file != "" {
				text = readFile(t, tt.file)
				guards = bench.ParseGuards(text)
			}
			problems := []any{}
			for _, p := range bench.GuardRunProblems(guards, text, bench.ExpectedGuards) {
				problems = append(problems, p)
			}
			if got, want := string(bench.Render(problems)), readFile(t, tt.want); got != want {
				t.Errorf("GuardRunProblems() = %s, want %s", got, want)
			}
		})
	}

	ok := func(name string) any { return bench.NewObj().Set("name", name).Set("ok", true).Set("detail", "") }
	red := bench.NewObj().Set("name", "a/y").Set("ok", false).Set("detail", "")
	all := []string{"a/x", "a/y", "b/x"}
	tests := []struct {
		name   string
		guards []any
		text   string
		want   []string
	}{
		{"red guards are fine", []any{ok("a/x"), red, ok("b/x")}, "", []string{}},
		{"a missing guard", []any{ok("a/x"), ok("a/y")}, "", []string{"guard did not finish: b/x"}},
		{"panic", []any{ok("a/x"), ok("a/y"), ok("b/x")}, "panic: boom\ngoroutine 1", []string{"go test reported a panic, timeout or build failure"}},
		{"build failure", []any{ok("a/x"), ok("a/y"), ok("b/x")}, "FAIL\tpkg [build failed]", []string{"go test reported a panic, timeout or build failure"}},
		{"timeout", []any{ok("a/x"), ok("a/y"), ok("b/x")}, "panic: test timed out after 10m0s", []string{"go test reported a panic, timeout or build failure"}},
		{"a panic quoted mid-line is not a crash", []any{ok("a/x"), ok("a/y"), ok("b/x")}, "    log: panic: handled", []string{}},
		{"unnamed entries are ignored", []any{"x", bench.NewObj(), nil}, "", []string{"guard did not finish: a/x", "guard did not finish: a/y", "guard did not finish: b/x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := bench.GuardRunProblems(tt.guards, tt.text, all); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("GuardRunProblems() = %q, want %q", got, tt.want)
			}
		})
	}
}
