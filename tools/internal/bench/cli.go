package bench

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Usage is printed for an unknown or missing subcommand.
const Usage = "usage: bench <go|js|java|report|compare <before.json> <after.json>|budget>"

// BudgetsFile is where the budgets live, relative to the repository root.
const BudgetsFile = "scripts/bench/budgets.json"

// CLI is the command line of the benchmark tool: Run dispatches a subcommand
// and returns the process exit status.
type CLI struct {
	// Dir is the repository root ("." when empty).
	Dir string
	// Getenv reads the environment (os.Getenv when nil).
	Getenv func(string) string
	// Stdout and Stderr default to the process's.
	Stdout, Stderr io.Writer
	// Exec and Machine replace the production versions in tests.
	Exec    Exec
	Machine func(ctx context.Context) *Obj
}

// Run runs one subcommand: go, js, java, report, compare or budget.
func (c CLI) Run(ctx context.Context, args []string) int {
	if c.Dir == "" {
		c.Dir = "."
	}
	if c.Getenv == nil {
		c.Getenv = os.Getenv
	}
	if c.Stdout == nil {
		c.Stdout = os.Stdout
	}
	if c.Stderr == nil {
		c.Stderr = os.Stderr
	}
	if len(args) == 0 {
		_, _ = fmt.Fprintln(c.Stderr, Usage)
		return 2
	}
	runner := NewRunner(Options{Repo: c.Dir, Getenv: c.Getenv, Stderr: c.Stderr, Exec: c.Exec, Machine: c.Machine})
	switch args[0] {
	case "go":
		return c.finish(runner.RunGo(ctx))
	case "js":
		return c.finish(runner.RunJS(ctx))
	case "java":
		return c.finish(runner.RunJava(ctx))
	case "report":
		strict, err := runner.WriteReport()
		if err != nil {
			return c.finish(err)
		}
		if strict {
			return 1
		}
		return 0
	case "compare":
		return c.compare(args[1:])
	case "budget":
		return c.budget()
	}
	_, _ = fmt.Fprintln(c.Stderr, Usage)
	return 2
}

func (c CLI) finish(err error) int {
	if err != nil {
		_, _ = fmt.Fprintf(c.Stderr, "bench: %s\n", err)
		return 1
	}
	return 0
}

func (c CLI) compare(args []string) int {
	if len(args) < 2 || args[0] == "" || args[1] == "" {
		_, _ = fmt.Fprintln(c.Stderr, "usage: task bench:compare -- <before.json> <after.json>")
		return 2
	}
	before, err := LoadReport(args[0])
	var after *Obj
	if err == nil {
		after, err = LoadReport(args[1])
	}
	if err != nil {
		_, _ = fmt.Fprintf(c.Stderr, "compare: %s\n", err)
		return 2
	}
	WriteComparison(c.Stdout, before, after)
	return 0
}

// budget prints the budget summary of REPORT (default tmp/bench/report.json)
// and appends it to $GITHUB_STEP_SUMMARY. It fails only when the report or the
// budgets cannot be read or compared, never for a slow result.
func (c CLI) budget() int {
	report := c.Getenv("REPORT")
	if report == "" {
		report = filepath.Join("tmp", "bench", "report.json")
	}
	if !filepath.IsAbs(report) {
		report = filepath.Join(c.Dir, report)
	}
	fail := func(format string, a ...any) int {
		_, _ = fmt.Fprintf(c.Stderr, "bench:budget: "+format+"\n", a...)
		return 1
	}
	if st, err := os.Stat(report); err != nil || st.IsDir() {
		return fail("%s not found (run task bench first)", report)
	}
	rep, err := LoadReport(report)
	if err != nil {
		return fail("%s", err)
	}
	cfg, err := LoadBudgets(filepath.Join(c.Dir, BudgetsFile))
	if err != nil {
		return fail("%s", err)
	}
	summary, err := BudgetSummary(rep, cfg, c.Getenv("BENCH_TOLERANCE"))
	if err != nil {
		return fail("%s: %s", report, err)
	}
	out := filepath.Join(c.Dir, "tmp", "bench", "budget-summary.md")
	if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
		return fail("%s", err)
	}
	if err := os.WriteFile(out, []byte(summary), 0o600); err != nil {
		return fail("%s", err)
	}
	_, _ = fmt.Fprint(c.Stdout, summary)
	if path := c.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: the path is the runner's step summary file
		if err != nil {
			return fail("%s", err)
		}
		_, werr := f.WriteString(summary)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return fail("%s", werr)
		}
	}
	return 0
}
