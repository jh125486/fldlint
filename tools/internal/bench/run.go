package bench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// RewriteDryRunPlugin is the OpenRewrite Maven plugin `rewrite:dryRun` is timed
// with. Keep it in step with the java:smoke task in Taskfile.yml.
const RewriteDryRunPlugin = "org.openrewrite.maven:rewrite-maven-plugin:6.46.1:dryRun"

// Cmd is one external command.
type Cmd struct {
	Name string
	Args []string
	// Dir is the working directory ("" for the current one).
	Dir string
	// Env is added to the process environment.
	Env []string
	// PassStderr, when set, receives the command's standard error as it is
	// produced and the standard output is discarded.
	PassStderr io.Writer
}

// Output is what a command printed. Code is -1 when it could not be started.
type Output struct {
	Stdout, Stderr string
	Code           int
}

// Exec runs a command to completion.
type Exec func(ctx context.Context, c Cmd) Output

// Options configures a Runner.
type Options struct {
	// Repo is the repository root; the parts and the report live in Repo/tmp/bench.
	Repo string
	// Getenv reads the environment (os.Getenv when nil).
	Getenv func(string) string
	// Stderr receives the progress log (os.Stderr when nil).
	Stderr io.Writer
	// Exec runs external commands (ExecCommand when nil).
	Exec Exec
	// Machine describes this machine (DetectMachine when nil).
	Machine func(ctx context.Context) *Obj
}

// Runner runs the benchmarks of one repository.
type Runner struct {
	o      Options
	outDir string
}

// NewRunner fills in the defaults of o.
func NewRunner(o Options) *Runner {
	if o.Getenv == nil {
		o.Getenv = os.Getenv
	}
	if o.Stderr == nil {
		o.Stderr = os.Stderr
	}
	if o.Exec == nil {
		o.Exec = ExecCommand
	}
	if o.Machine == nil {
		o.Machine = DetectMachine
	}
	// Absolute, because Maven runs in java/ and is handed the harness path.
	if abs, err := filepath.Abs(o.Repo); err == nil {
		o.Repo = abs
	}
	return &Runner{o: o, outDir: filepath.Join(o.Repo, "tmp", "bench")}
}

func (r *Runner) logf(format string, a ...any) {
	_, _ = fmt.Fprintf(r.o.Stderr, "bench: "+format+"\n", a...)
}

func (r *Runner) write(name string, data any) error {
	if err := os.MkdirAll(r.outDir, 0o750); err != nil {
		return err
	}
	p := filepath.Join(r.outDir, name)
	if err := os.WriteFile(p, Render(data), 0o600); err != nil {
		return err
	}
	r.logf("wrote %s", p)
	return nil
}

// env is the environment a language's numbers were measured in, saved next to
// them: the machine, the tool that language ran on, and when. WriteReport
// carries it through unchanged, so numbers measured under an older Go are still
// labelled with that Go after an upgrade.
func (r *Runner) env(ctx context.Context, tool *Obj) *Obj {
	return NewObj().Set("machine", r.o.Machine(ctx)).Set("tool", tool).Set("measured", time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
}

// versionLine is the first line a tool prints for its version flag, from
// stderr when preferStderr is set (java -version), or nil when it fails.
func (r *Runner) versionLine(ctx context.Context, name string, preferStderr bool, args ...string) any {
	out := r.o.Exec(ctx, Cmd{Name: name, Args: args})
	if out.Code != 0 {
		return nil
	}
	var text string
	if preferStderr {
		text = cmp(out.Stderr, out.Stdout)
	} else {
		text = cmp(out.Stdout, out.Stderr)
	}
	first, _, _ := strings.Cut(text, "\n")
	if first = strings.TrimSpace(first); first != "" {
		return first
	}
	return nil
}

// cmp returns a unless it is empty, else b (JavaScript's `a || b`).
func cmp(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// RunGo runs the Go benchmarks and the scaling guards and writes go.json.
func (r *Runner) RunGo(ctx context.Context) error {
	goDir := filepath.Join(r.o.Repo, "go")
	// -p=1: one package at a time, so two timing runs never share the CPUs.
	pkgs := []string{"./conformance", "./internal/sarif"}
	args := []string{"test", "-p=1", "-run=^$", "-bench=.", "-benchmem"}
	if bt := r.o.Getenv("BENCHTIME"); bt != "" {
		args = append(args, "-benchtime="+bt)
	}
	args = append(args, pkgs...)
	r.logf("go: benchmarks (this takes a few minutes)")
	b := r.o.Exec(ctx, Cmd{Name: "go", Args: args, Dir: goDir})
	_, _ = fmt.Fprint(r.o.Stderr, b.Stdout)
	if b.Code != 0 {
		_, _ = fmt.Fprint(r.o.Stderr, b.Stderr)
		return errors.New("go benchmarks failed")
	}
	results := ParseGoBench(b.Stdout)
	if len(results) == 0 {
		return errors.New("no Go benchmark results parsed")
	}

	r.logf("go: scaling guards")
	g := r.o.Exec(ctx, Cmd{
		Name: "go", Dir: goDir, Env: []string{"FLDLINT_BENCH_GUARD=1"},
		Args: append([]string{"test", "-p=1", "-count=1", "-run=Scaling", "-v"}, pkgs...),
	})
	text := g.Stdout + g.Stderr
	guards := ParseGuards(text)
	// A guard over its limit is informational; a guard that never finished (panic, timeout, build
	// failure, a package that did not run) is a real error, and go test's output is shown.
	if problems := GuardRunProblems(guards, text, ExpectedGuards); len(problems) > 0 {
		return fmt.Errorf("%s\n%s", strings.Join(problems, "; "), text)
	}
	for _, x := range guards {
		o := x.(*Obj)
		name, _ := o.Get("name")
		detail, _ := o.Get("detail")
		status := "FAIL"
		if ok, _ := o.Get("ok"); ok == true {
			status = "ok  "
		}
		r.logf("guard %s %s: %s", status, name, detail)
	}
	tool := NewObj().Set("go", r.versionLine(ctx, "go", false, "version"))
	return r.write("go.json", NewObj().Set("env", r.env(ctx, tool)).Set("results", results).Set("guards", guards))
}

// RunJS runs the JS workload (js/bench/js.mjs, which needs the JS packages
// built) and writes js.json.
func (r *Runner) RunJS(ctx context.Context) error {
	out := filepath.Join(r.outDir, "js.json")
	if err := os.MkdirAll(r.outDir, 0o750); err != nil {
		return err
	}
	res := r.o.Exec(ctx, Cmd{Name: "node", Args: []string{filepath.Join(r.o.Repo, "js", "bench", "js.mjs"), out}, PassStderr: r.o.Stderr})
	if res.Code != 0 {
		return errors.New("js benchmarks failed")
	}
	data, err := os.ReadFile(out) //nolint:gosec // G304: a file this process just had the workload write
	if err != nil {
		return err
	}
	results, err := ParseJSON(data)
	if err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", out, err)
	}
	tool := NewObj().Set("node", r.versionLine(ctx, "node", false, "--version"))
	return r.write("js.json", NewObj().Set("env", r.env(ctx, tool)).Set("results", results))
}

func (r *Runner) javaSkipReason(ctx context.Context) string {
	if r.o.Getenv("FLDLINT_SKIP_JAVA") == "1" {
		return "FLDLINT_SKIP_JAVA=1"
	}
	if r.versionLine(ctx, "java", true, "-version") == nil {
		return "no JDK on PATH"
	}
	return ""
}

// RunJava runs the Java harness and times rewrite:dryRun on java/smoke, and
// writes java.json.
func (r *Runner) RunJava(ctx context.Context) error {
	javaEnv := func() *Obj {
		return r.env(ctx, NewObj().Set("jdk", r.versionLine(ctx, "java", true, "-version")))
	}
	if skip := r.javaSkipReason(ctx); skip != "" {
		r.logf("java: skipped (%s)", skip)
		return r.write("java.json", NewObj().Set("env", javaEnv()).Set("skipped", skip).Set("results", []any{}))
	}
	javaDir := filepath.Join(r.o.Repo, "java")
	harness := filepath.Join(r.outDir, "java-harness.json")
	if err := os.MkdirAll(r.outDir, 0o750); err != nil {
		return err
	}
	r.logf("java: harness (FldlintBench)")
	t := r.o.Exec(ctx, Cmd{Name: "./mvnw", Dir: javaDir, Args: []string{"-B", "-q", "test", "-Dtest=FldlintBench", "-Dfldlint.bench.out=" + harness}})
	_, _ = fmt.Fprint(r.o.Stderr, t.Stdout)
	if t.Code != 0 {
		_, _ = fmt.Fprint(r.o.Stderr, t.Stderr)
		return errors.New("java harness failed")
	}
	data, err := os.ReadFile(harness) //nolint:gosec // G304: a file this process just had Maven write
	if err != nil {
		return err
	}
	parsed, err := ParseJSON(data)
	if err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", harness, err)
	}
	results, ok := parsed.([]any)
	if !ok {
		return fmt.Errorf("%s is not a list of results", harness)
	}

	// rewrite:dryRun wall time on java/smoke, the way `task java:smoke` runs it.
	r.logf("java: rewrite:dryRun on java/smoke (needs the Maven plugin in the local repository)")
	note := ""
	inst := r.o.Exec(ctx, Cmd{Name: "./mvnw", Dir: javaDir, Args: []string{"-B", "-q", "-DskipTests", "install"}})
	if inst.Code != 0 {
		note = "install failed"
	} else {
		ver := strings.TrimSpace(r.o.Exec(ctx, Cmd{Name: "./mvnw", Dir: javaDir, Args: []string{"-q", "-B", "org.apache.maven.plugins:maven-help-plugin:3.6.0:evaluate", "-Dexpression=project.version", "-DforceStdout"}}).Stdout)
		args := []string{
			"-B", "-q", "-Dfldlint.version=" + ver, RewriteDryRunPlugin,
			"-Drewrite.recipeArtifactCoordinates=io.github.jh125486:fldlint-rewrite:" + ver,
			"-Drewrite.activeRecipes=io.github.jh125486.fldlint.MigrateLaunchDarklyToOpenFeature,io.github.jh125486.fldlint.FindLaunchDarklyUsage",
		}
		var times []float64 // milliseconds
		for i := 0; i < 3 && note == ""; i++ {
			start := time.Now()
			res := r.o.Exec(ctx, Cmd{Name: "../mvnw", Dir: filepath.Join(javaDir, "smoke"), Args: args})
			times = append(times, float64(time.Since(start).Nanoseconds())/1e6)
			if res.Code != 0 {
				lines := strings.Split(cmp(res.Stderr, res.Stdout), "\n")
				note = "dryRun failed: " + strings.Join(lines[:min(3, len(lines))], " | ")
			}
		}
		if note == "" {
			// The first run pays for a cold plugin classloader and Maven startup, like every real run; it is
			// reported separately from the median of all three.
			sorted := slices.Sorted(slices.Values(times))
			results = append(results, NewObj().
				Set("lang", "java").Set("name", "rewrite-dryrun/smoke").
				Set("ns_per_op", JSRound(sorted[1]*1e6)).
				Set("first_run_ns", JSRound(times[0]*1e6)).
				Set("runs", len(times)).
				Set("input", NewObj().Set("unit", "project").Set("size", 1)))
			r.logf("java: dryRun on java/smoke: median %s s over %d runs", ToFixed(sorted[1]/1000, 1), len(times))
		}
	}
	if note != "" {
		r.logf("java: dryRun not measured (%s)", note)
		results = append(results, NewObj().Set("lang", "java").Set("name", "rewrite-dryrun/smoke").Set("skipped", note))
	}
	return r.write("java.json", NewObj().Set("env", javaEnv()).Set("results", results))
}

// WriteReport merges the per-language files already in tmp/bench into
// report.json (a missing part is recorded as not run) and warns about red
// scaling guards. strict is true when BENCH_STRICT=1 and a guard is red; the
// caller turns that into a failing exit status after the report is written.
func (r *Runner) WriteReport() (strict bool, err error) {
	parts := map[string]*Obj{}
	for _, lang := range Langs {
		p := filepath.Join(r.outDir, lang+".json")
		data, err := os.ReadFile(p) //nolint:gosec // G304: the per-language part under tmp/bench
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		doc, err := ParseJSON(data)
		if err != nil {
			return false, fmt.Errorf("%s is not valid JSON: %w", p, err)
		}
		o, ok := doc.(*Obj)
		if !ok {
			return false, fmt.Errorf("%s is not a benchmark part", p)
		}
		parts[lang] = o
	}
	merged, err := MergeReports(parts)
	if err != nil {
		return false, err
	}
	if err := r.write("report.json", merged); err != nil {
		return false, err
	}
	failed := FailedGuards(merged)
	if len(failed) > 0 {
		r.logf("WARNING: %d scaling guard(s) report super-linear cost (not a failure of the benchmark run):", len(failed))
		for _, g := range failed {
			name, _ := g.Get("name")
			detail, _ := g.Get("detail")
			_, _ = fmt.Fprintf(r.o.Stderr, "bench:   %s: %s\n", jsString(name), jsString(detail))
		}
		strict = r.o.Getenv("BENCH_STRICT") == "1"
	}
	return strict, nil
}
