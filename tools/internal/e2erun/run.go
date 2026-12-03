// Package e2erun runs the JS and Java end-to-end scenarios under e2e/ (the Go
// ones run in go/e2e/e2e_test.go). See docs/e2e.md.
//
// Each scenario is e2e/<lang>/<name>/{scenario.json,project/,expected/}. The
// runner copies project/ to a temp dir, runs the steps of scenario.json with
// the real tools, and compares the observed output with expected/. With
// --update it rewrites expected/ from the observed output (review the diff).
// Exit codes are asserted from scenario.json and never rewritten by --update.
package e2erun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// DefaultStepTimeout bounds every command a step runs.
const DefaultStepTimeout = 600 * time.Second

// codemodVersion is the pinned codemod CLI that `codemod` steps run through npx.
const codemodVersion = "codemod@1.18.7"

// Options configures Run.
type Options struct {
	// Root is the repository root ("." when empty).
	Root string
	// Args are the command-line arguments: js|java [--update] [--only a,b].
	Args []string
	// Stdout and Stderr receive the progress lines and the problems (os.Stdout
	// and os.Stderr when nil).
	Stdout, Stderr io.Writer
	// Env is the environment of the commands before the sandbox overrides
	// (os.Environ when nil).
	Env []string
	// StepTimeout bounds each command (DefaultStepTimeout when zero).
	StepTimeout time.Duration
	// MaxOutput caps each output stream of a command (DefaultMaxOutput when zero).
	MaxOutput int
	// WaitDelay is how long to wait for a finished command's pipes to close
	// (5s when zero).
	WaitDelay time.Duration
	// Node is the node executable ("node" when empty).
	Node string
}

type runner struct {
	root, lang, node string
	update           bool
	timeout          time.Duration
	maxOutput        int
	waitDelay        time.Duration
	env              []string
	ignore           map[string]bool
	fldlintVersion   string
	failures         []string

	// Per scenario: the files written or compared under expected/ (to find
	// orphans) and the first tree recorded per name in update mode.
	used map[string]bool
	seen map[string]*Tree
}

// scenarioState is what the steps of one scenario share.
type scenarioState struct {
	name, tmp, work, original, expectedDir string
	baseline                               string
	results                                map[string]*result
}

type result struct {
	stdout, stderr string
	exit           int
	captured       string
	hasCaptured    bool
}

// Run runs the scenarios and returns the process exit code: 0 when every
// scenario matches, 1 on a mismatch or error, 2 on a usage error or when no
// scenario was selected.
func Run(ctx context.Context, o Options) int {
	stdout, stderr := o.Stdout, o.Stderr
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	args, err := ParseArgs(o.Args)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, Usage)
		return 2
	}
	r := &runner{root: o.Root, lang: args.Lang, node: o.Node, update: args.Update, timeout: o.StepTimeout, env: o.Env}
	if r.root == "" {
		r.root = "."
	}
	abs, err := filepath.Abs(r.root)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "e2e:", err)
		return 1
	}
	r.root = abs
	if r.node == "" {
		r.node = "node"
	}
	r.maxOutput, r.waitDelay = o.MaxOutput, o.WaitDelay
	if r.maxOutput == 0 {
		r.maxOutput = DefaultMaxOutput
	}
	if r.waitDelay == 0 {
		r.waitDelay = 5 * time.Second
	}
	if r.timeout == 0 {
		r.timeout = DefaultStepTimeout
	}
	if r.env == nil {
		r.env = os.Environ()
	}
	// Files the runner itself creates in a project copy are never part of a tree comparison.
	r.ignore = map[string]bool{".git": true, "target": true}
	if r.lang == "js" {
		r.ignore = map[string]bool{".git": true, "node_modules": true, "eslint.config.mjs": true}
	}
	if r.lang == "java" {
		pom, err := os.ReadFile(filepath.Join(r.root, "java/pom.xml"))
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "e2e:", err)
			return 1
		}
		m := regexp.MustCompile(`<artifactId>fldlint-rewrite</artifactId>\s*<version>([^<]+)</version>`).FindSubmatch(pom)
		if m != nil {
			r.fldlintVersion = string(m[1])
		}
	}
	names, err := r.scenarioNames(args.Only)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "e2e:", err)
		return 1
	}
	if len(names) == 0 {
		_, _ = fmt.Fprintf(stderr, "no %s scenarios\n", r.lang)
		return 2
	}
	for _, name := range names {
		before := len(r.failures)
		t0 := time.Now()
		if err := r.scenario(ctx, name); err != nil {
			r.fail(name, err.Error())
		}
		status := "ok"
		if len(r.failures) != before {
			status = "FAIL"
		}
		_, _ = fmt.Fprintf(stdout, "e2e %s %s: %s (%.1fs)\n", r.lang, name, status, time.Since(t0).Seconds())
	}
	if len(r.failures) > 0 {
		_, _ = fmt.Fprintf(stderr, "\n%d problem(s):\n%s\n", len(r.failures), strings.Join(r.failures, "\n"))
		return 1
	}
	return 0
}

func (r *runner) fail(scn, msg string) { r.failures = append(r.failures, scn+": "+msg) }

func (r *runner) scenarioNames(only []string) ([]string, error) {
	des, err := os.ReadDir(filepath.Join(r.root, "e2e", r.lang))
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range des {
		if !e.IsDir() || !exists(filepath.Join(r.root, "e2e", r.lang, e.Name(), "scenario.json")) {
			continue
		}
		if only != nil && !contains(only, e.Name()) {
			continue
		}
		names = append(names, e.Name())
	}
	return names, nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (r *runner) scenario(ctx context.Context, name string) (err error) {
	dir := filepath.Join(r.root, "e2e", r.lang, name)
	sc, err := LoadScenario(filepath.Join(dir, "scenario.json"))
	if err != nil {
		return err
	}
	projectName := name
	if sc.ProjectFrom != "" {
		projectName = sc.ProjectFrom
	}
	r.used = map[string]bool{}
	r.seen = map[string]*Tree{}
	tmp, err := os.MkdirTemp("", fmt.Sprintf("fldlint-e2e-%s-", r.lang))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	st := &scenarioState{
		name: name, tmp: tmp, work: filepath.Join(tmp, "project"),
		original:    filepath.Join(r.root, "e2e", r.lang, projectName, "project"),
		expectedDir: filepath.Join(dir, "expected"),
		results:     map[string]*result{},
	}
	if err := copyTree(st.original, st.work); err != nil {
		return err
	}
	if r.lang == "js" {
		t := filepath.Join(st.work, "eslint.config.template.mjs")
		if exists(t) {
			b, err := os.ReadFile(t) //nolint:gosec // G304: a file of the project copy
			if err != nil {
				return err
			}
			text := strings.NewReplacer(
				"__PLUGIN_URL__", fileURL(filepath.Join(r.root, "js/packages/eslint-plugin/dist/index.js")),
				"__PARSER_URL__", fileURL(filepath.Join(r.root, "js/node_modules/@typescript-eslint/parser/dist/index.js")),
			).Replace(decodeLossy(b))
			if err := os.WriteFile(filepath.Join(st.work, "eslint.config.mjs"), []byte(text), 0o644); err != nil { //nolint:gosec // G306: a project file, not a secret
				return err
			}
		}
	}
	if sc.Git {
		for _, g := range [][]string{{"init", "-q", "."}, {"add", "-A"}, {"commit", "-q", "-m", "baseline"}} {
			res, err := r.exec(ctx, st, "git", append([]string{"git"}, g...), nil)
			if err != nil {
				return err
			}
			if res.exit != 0 {
				return fmt.Errorf("git %s: %s", g[0], res.stderr)
			}
		}
	}
	for i := range sc.Steps {
		if err := r.step(ctx, st, &sc.Steps[i]); err != nil {
			return err
		}
	}
	return r.sweepOrphans(st)
}

func (r *runner) sweepOrphans(st *scenarioState) error {
	if !exists(st.expectedDir) {
		return nil
	}
	des, err := os.ReadDir(st.expectedDir)
	if err != nil {
		return err
	}
	for _, e := range des {
		p := filepath.Join(st.expectedDir, e.Name())
		if r.used[p] {
			continue
		}
		if r.update {
			if err := os.RemoveAll(p); err != nil {
				return err
			}
		} else {
			r.fail(st.name, fmt.Sprintf("expected/%s belongs to no step (run with --update to delete it)", e.Name()))
		}
	}
	return nil
}

func (r *runner) step(ctx context.Context, st *scenarioState, step *Step) error {
	name := st.name
	for _, e := range step.Edit {
		p := filepath.Join(st.work, e.File)
		b, err := os.ReadFile(p) //nolint:gosec // G304: a file of the project copy
		if err != nil {
			return err
		}
		if err := os.WriteFile(p, append([]byte(e.Prepend), b...), 0o644); err != nil { //nolint:gosec // G306: the mode of an existing file is kept
			return err
		}
	}
	if step.WriteBaseline != "" {
		from, ok := st.results[step.WriteBaseline]
		if !ok {
			return fmt.Errorf("step %s: writeBaseline: no earlier step %s", step.Name, jsonString(step.WriteBaseline))
		}
		out, err := r.formatBaseline(ctx, Fingerprints(from.stdout))
		if err != nil {
			return fmt.Errorf("step %s: %w", step.Name, err)
		}
		st.baseline = filepath.Join(st.tmp, "fldlint-baseline.json")
		if err := os.WriteFile(st.baseline, []byte(out), 0o644); err != nil { //nolint:gosec // G306: a temp file
			return err
		}
		if err := r.record(name, st.expectedDir, step.Name+".txt", out); err != nil {
			return err
		}
	}
	if len(step.Run) > 0 {
		if err := r.runStep(ctx, st, step); err != nil {
			return err
		}
	}
	if step.Tree != "" {
		return r.checkTree(name, step.Name, step.Tree, st)
	}
	return nil
}

func (r *runner) runStep(ctx context.Context, st *scenarioState, step *Step) error {
	name := st.name
	var input []byte
	if step.StdinFrom != "" {
		from, ok := st.results[step.StdinFrom]
		if !ok {
			return fmt.Errorf("step %s: stdinFrom: no earlier step %s", step.Name, jsonString(step.StdinFrom))
		}
		input = []byte(from.stdout)
	}
	var res *result
	if step.Run[0] == "fingerprints" {
		args := make([]string, 0, len(step.Run))
		for _, a := range step.Run[1:] {
			args = append(args, strings.ReplaceAll(a, "{baseline}", st.baseline))
		}
		out, err := r.fingerprintTool(ctx, st.work, args)
		if err != nil {
			return fmt.Errorf("step %s: %w", step.Name, err)
		}
		res = &result{stdout: out}
	} else {
		if r.lang == "java" {
			if err := os.RemoveAll(filepath.Join(st.work, "target/rewrite")); err != nil {
				return err
			}
		}
		var err error
		if res, err = r.exec(ctx, st, step.Name, step.Run, input); err != nil {
			return err
		}
	}
	st.results[step.Name] = res
	want := 0
	if step.Exit != nil {
		want = *step.Exit
	}
	okExit := res.exit == want
	wantText := fmt.Sprint(want)
	if step.AnyExit != nil {
		okExit = false
		for _, c := range step.AnyExit {
			okExit = okExit || c == res.exit
		}
		wantText = anyExitJSON(step.AnyExit)
	}
	combined := res.stdout + res.stderr
	if !okExit {
		r.fail(name, fmt.Sprintf("step %s: exit %d, want %s\n%s", step.Name, res.exit, wantText, combined))
	}
	for _, c := range step.Contains {
		if !strings.Contains(combined, c) {
			r.fail(name, fmt.Sprintf("step %s: output does not contain %s\n%s", step.Name, jsonString(c), combined))
		}
	}
	if !step.NoRecord {
		if err := r.recordStep(name, st, step, res); err != nil {
			return err
		}
	}
	if step.Patch != "" {
		text := "(no patch)\n"
		p := filepath.Join(st.work, step.Patch)
		if exists(p) {
			b, err := os.ReadFile(p) //nolint:gosec // G304: a file of the project copy
			if err != nil {
				return err
			}
			var kept []string
			for _, l := range strings.Split(decodeLossy(b), "\n") {
				if !strings.HasPrefix(l, "index ") {
					kept = append(kept, l)
				}
			}
			text = SortPatch(strings.Join(kept, "\n"))
		}
		if err := r.record(name, st.expectedDir, step.Name+".patch", text); err != nil {
			return err
		}
	}
	if step.Capture != "" {
		found, err := globFiles(st.work, step.Capture)
		if err != nil {
			return err
		}
		res.captured, res.hasCaptured = "(none)\n", true
		if len(found) > 0 {
			var sb strings.Builder
			for _, f := range found {
				b, err := os.ReadFile(f) //nolint:gosec // G304: a file of the project copy
				if err != nil {
					return err
				}
				sb.WriteString(SortCSV(decodeLossy(b)))
			}
			res.captured = sb.String()
		}
		if err := r.record(name, st.expectedDir, step.Name+".csv", res.captured); err != nil {
			return err
		}
	}
	if step.SameFingerprintAs != "" {
		o, ok := st.results[step.SameFingerprintAs]
		if !ok {
			return fmt.Errorf("step %s: sameFingerprintsAs: no earlier step %s", step.Name, jsonString(step.SameFingerprintAs))
		}
		if strings.Join(Fingerprints(res.text()), ",") != strings.Join(Fingerprints(o.text()), ",") {
			r.fail(name, fmt.Sprintf("step %s: fingerprints differ from step %s", step.Name, step.SameFingerprintAs))
		}
	}
	return nil
}

// text is the captured datatable when there is one, else standard output.
func (res *result) text() string {
	if res.hasCaptured {
		return res.captured
	}
	return res.stdout
}

func anyExitJSON(codes []int) string {
	parts := make([]string, len(codes))
	for i, c := range codes {
		parts[i] = fmt.Sprint(c)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func (r *runner) recordStep(name string, st *scenarioState, step *Step, res *result) error {
	text := fmt.Sprintf("$ %s\nexit: %d\n", strings.Join(step.Run, " "), res.exit)
	for _, s := range []struct{ title, body string }{{"stdout", res.stdout}, {"stderr", res.stderr}} {
		if s.body == "" {
			continue
		}
		n, err := Normalize(s.body, st.tmp, step.Scrub, step.SortLines)
		if err != nil {
			return err
		}
		text += "--- " + s.title + "\n" + withFinalNewline(n)
	}
	if err := r.record(name, st.expectedDir, step.Name+".txt", text); err != nil {
		return err
	}
	if step.SameOutputAs != "" {
		o, ok := st.results[step.SameOutputAs]
		if !ok {
			return fmt.Errorf("step %s: sameOutputAs: no earlier step %s", step.Name, jsonString(step.SameOutputAs))
		}
		a, err := Normalize(o.stdout+"\x00"+o.stderr, st.tmp, step.Scrub, step.SortLines)
		if err != nil {
			return err
		}
		b, err := Normalize(res.stdout+"\x00"+res.stderr, st.tmp, step.Scrub, step.SortLines)
		if err != nil {
			return err
		}
		if a != b {
			r.fail(name, fmt.Sprintf("step %s: output differs from step %s", step.Name, step.SameOutputAs))
		}
	}
	return nil
}

func withFinalNewline(s string) string {
	if strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

// record compares text with expected/<file>, or writes it with --update.
func (r *runner) record(scn, expectedDir, file, text string) error {
	p := filepath.Join(expectedDir, file)
	r.used[p] = true
	if r.update {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // G301: repository files
			return err
		}
		return os.WriteFile(p, []byte(text), 0o644) //nolint:gosec // G306: repository files
	}
	if !exists(p) {
		r.fail(scn, file+": missing (run with --update to create it)")
		return nil
	}
	b, err := os.ReadFile(p) //nolint:gosec // G304: expected files under the repository
	if err != nil {
		return err
	}
	if want := decodeLossy(b); want != text {
		r.fail(scn, fmt.Sprintf("%s: differs from the expected file (run with --update and review the diff)\n--- got\n%s\n--- want\n%s", file, text, want))
	}
	return nil
}

// checkTree compares the project copy with the original plus expected/<tree>.tree,
// or records the changed files with --update.
func (r *runner) checkTree(scn, stepName, tree string, st *scenarioState) error {
	got, err := ReadTree(st.work, r.ignore)
	if err != nil {
		return err
	}
	orig, err := ReadTree(st.original, r.ignore)
	if err != nil {
		return err
	}
	treeScenario, treeName := scn, tree
	if strings.Contains(tree, ":") {
		parts := strings.Split(tree, ":")
		treeScenario, treeName = parts[0], parts[1]
	}
	foreign := treeScenario != scn
	dir := ""
	if treeName != "unchanged" || foreign {
		dir = filepath.Join(r.root, "e2e", r.lang, treeScenario, "expected", treeName+".tree")
	}
	if dir != "" && !foreign {
		r.used[dir] = true
	}
	if r.update && foreign {
		return nil
	}
	if r.update && dir != "" {
		return r.recordTree(scn, stepName, treeName, dir, orig, got)
	}
	expected := NewTree()
	if dir != "" {
		if expected, err = ReadTree(dir, r.ignore); err != nil {
			return err
		}
	}
	for _, rel := range got.Paths() {
		e, _ := got.Get(rel)
		want, ok := expected.Get(rel)
		if !ok {
			want, ok = orig.Get(rel)
		}
		switch {
		case !ok:
			r.fail(scn, fmt.Sprintf("step %s: unexpected new file %s", stepName, rel))
		case !want.same(e):
			r.fail(scn, fmt.Sprintf("step %s: %s differs from the expected content\n--- got\n%s\n--- want\n%s", stepName, rel, decodeLossy(e.Data), decodeLossy(want.Data)))
		}
	}
	for _, rel := range orig.Paths() {
		if _, ok := got.Get(rel); !ok {
			r.fail(scn, fmt.Sprintf("step %s: file %s was removed", stepName, rel))
		}
	}
	for _, rel := range expected.Paths() {
		if _, ok := got.Get(rel); !ok {
			r.fail(scn, fmt.Sprintf("step %s: expected file %s is missing", stepName, rel))
		}
	}
	return nil
}

func (r *runner) recordTree(scn, stepName, treeName, dir string, orig, got *Tree) error {
	if removed := RemovedPaths(orig, got); len(removed) > 0 {
		r.fail(scn, fmt.Sprintf("step %s: the step removed %s; expected trees record only added or changed files, so a deletion cannot be recorded", stepName, strings.Join(removed, ", ")))
		return nil
	}
	changed := NewTree()
	for _, rel := range got.Paths() {
		e, _ := got.Get(rel)
		if o, ok := orig.Get(rel); ok && o.same(e) {
			continue
		}
		if e.Link {
			r.fail(scn, fmt.Sprintf("step %s: symlink %s differs from the original", stepName, rel))
			continue
		}
		changed.Set(rel, e)
	}
	// A tree name used by several steps (after a fixer run and again after running it
	// on its own output) must be the same each time.
	if first, ok := r.seen[dir]; ok {
		if !SameTrees(first, changed) {
			r.fail(scn, fmt.Sprintf("step %s: tree %s differs from the one recorded by an earlier step; use a different tree name", stepName, treeName))
		}
		return nil
	}
	r.seen[dir] = changed
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	for _, rel := range changed.Paths() {
		e, _ := changed.Get(rel)
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // G301: repository files
			return err
		}
		if err := os.WriteFile(p, e.Data, 0o644); err != nil { //nolint:gosec // G306: repository files
			return err
		}
	}
	return nil
}

// globFiles lists the files under dir matching a pattern whose path segments
// may be `*` (any one directory name).
func globFiles(dir, pattern string) ([]string, error) {
	paths := []string{dir}
	for seg := range strings.SplitSeq(pattern, "/") {
		var next []string
		for _, p := range paths {
			if !exists(p) {
				continue
			}
			if seg != "*" {
				next = append(next, filepath.Join(p, seg))
				continue
			}
			des, err := os.ReadDir(p)
			if err != nil {
				return nil, err
			}
			names := make([]string, len(des))
			for i, e := range des {
				names[i] = e.Name()
			}
			sortUTF16(names)
			for _, n := range names {
				next = append(next, filepath.Join(p, n))
			}
		}
		paths = next
	}
	var out []string
	for _, p := range paths {
		if exists(p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// exec runs one command of a step in the project copy, in the sandboxed
// environment.
func (r *runner) exec(ctx context.Context, st *scenarioState, stepName string, argv []string, input []byte) (*result, error) {
	prog, args := r.commandFor(argv, st)
	cctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, prog, args...) //nolint:gosec // G204: the commands are the scenario's own
	cmd.Dir = st.work
	cmd.Env = append(append([]string(nil), r.env...), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "FORCE_COLOR=0", "NO_COLOR=1")
	cmd.WaitDelay = r.waitDelay
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	stdout, stderr := &limitWriter{max: r.maxOutput, cancel: cancel}, &limitWriter{max: r.maxOutput, cancel: cancel}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	if stdout.over || stderr.over {
		return nil, fmt.Errorf("step %s: output exceeds %d bytes", stepName, r.maxOutput)
	}
	// A command that exited 0 but left a background process holding its pipes
	// open is a success: the output it wrote before WaitDelay is what we record.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if cctx.Err() != nil && ctx.Err() == nil {
		return nil, fmt.Errorf("step %s: timed out after %s", stepName, r.timeout)
	}
	exit := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			return nil, fmt.Errorf("step %s: %w", stepName, err)
		}
		exit = ee.ExitCode()
	}
	return &result{stdout: decodeLossy(stdout.buf.Bytes()), stderr: decodeLossy(stderr.buf.Bytes()), exit: exit}, nil
}

// DefaultMaxOutput caps each of a command's output streams (the limit of the
// JavaScript runner this replaces).
const DefaultMaxOutput = 256 * 1024 * 1024

// limitWriter buffers up to max bytes; past that it cancels the command and fails.
type limitWriter struct {
	buf    bytes.Buffer
	max    int
	over   bool
	cancel context.CancelFunc
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.max {
		w.over = true
		w.cancel()
		return 0, errors.New("output limit exceeded")
	}
	return w.buf.Write(p)
}

// commandFor maps a step's command to the program and arguments that run it.
func (r *runner) commandFor(argv []string, st *scenarioState) (string, []string) {
	exp := make([]string, len(argv))
	for i, a := range argv {
		exp[i] = strings.ReplaceAll(strings.ReplaceAll(a, "{baseline}", st.baseline), "{project}", st.work)
	}
	tool, rest := exp[0], exp[1:]
	switch tool {
	case "eslint":
		return r.node, append([]string{filepath.Join(r.root, "js/node_modules/eslint/bin/eslint.js")}, rest...)
	case "codemod":
		return "npx", append([]string{"--yes", codemodVersion, "workflow", "run", "-w", filepath.Join(r.root, "js/packages/codemod"), "-t", st.work, "--no-interactive"}, rest...)
	case "mvn":
		return filepath.Join(r.root, "java/mvnw"), append([]string{"-B", "-Dfldlint.version=" + r.fldlintVersion}, rest...)
	case "git":
		return "git", append([]string{"-c", "user.name=e2e", "-c", "user.email=e2e@example.invalid", "-c", "commit.gpgsign=false"}, rest...)
	default:
		return tool, rest
	}
}

// copyTree copies src to dst keeping modes and symbolic links as they are.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch typ := info.Mode().Type(); {
		case typ&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target) //nolint:gosec // G122: copies the scenario's own project tree into a fresh temp dir
		case typ.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case typ.IsRegular():
			b, err := os.ReadFile(p) //nolint:gosec // G304: the scenario's project files
			if err != nil {
				return err
			}
			if err := os.WriteFile(target, b, info.Mode().Perm()); err != nil { //nolint:gosec // G306: keeps the source mode
				return err
			}
			return os.Chmod(target, info.Mode().Perm())
		}
		return nil
	})
}
