package corpus

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
)

// Runner runs the corpus commands. Root is the repository root (it holds
// spec/corpus.json, go/, js/ and java/); Env is the parent environment that
// child environments are derived from (never inherited wholesale).
type Runner struct {
	Root   string
	Env    map[string]string
	Stdout io.Writer
	Stderr io.Writer

	jsDir       string
	caches      *Caches
	fldlintBin  string
	javaCoords  string
	javaVersion string

	// stopping (set by KillAll) makes sh and makeTmp refuse new work.
	stopping atomic.Bool
	// signaled is set only when SIGINT or SIGTERM arrived: the killed children make steps fail,
	// which is not reported, and Main must not exit before the handler did.
	signaled atomic.Bool
	exitFn   func(int) // os.Exit unless a test replaces it
	mu       sync.Mutex
	children map[*exec.Cmd]struct{}
	tmpDirs  map[string]struct{}
}

// NewRunner returns a Runner for the checkout at root using the process environment.
func NewRunner(root string, stdout, stderr io.Writer) *Runner {
	return &Runner{Root: root, Env: EnvMap(os.Environ()), Stdout: stdout, Stderr: stderr}
}

func (r *Runner) exit(code int) {
	if r.exitFn != nil {
		r.exitFn(code)
		return
	}
	os.Exit(code)
}

func (r *Runner) js() string {
	if r.jsDir != "" {
		return r.jsDir
	}
	return filepath.Join(r.Root, "js")
}

func (r *Runner) logf(w io.Writer, format string, a ...any) {
	if !r.signaled.Load() {
		_, _ = fmt.Fprintf(w, format, a...)
	}
}

// result is what a finished command left behind.
type result struct {
	Code     int
	Signaled bool // killed by a signal (Node: exit code null)
	Stdout   string
	Stderr   string
	TimedOut bool
}

func (x result) exitIs(n int) bool { return !x.Signaled && x.Code == n }

func (x result) exitPtr() *int {
	if x.Signaled {
		return nil
	}
	c := x.Code
	return &c
}

func (x result) exitText() string {
	if x.Signaled {
		return "null"
	}
	return strconv.Itoa(x.Code)
}

// shOpts are the options of one command.
type shOpts struct {
	cwd      string
	env      map[string]string // extra variables, applied last
	deadline time.Time         // zero: no deadline
	trusted  bool              // a build of this checkout (see ChildEnv)
}

func envList(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+m[k])
	}
	return out
}

// sh runs a command with an allowlisted environment, in its own process group,
// and kills the whole group at the deadline. It never fails: a command that
// cannot start reports exit 127 with the error in Stderr.
//
// Differences from Node's child_process that matter here: the environment is
// always set explicitly (exec.Cmd would inherit when Env is nil, and also adds
// PWD only in that case); stdin is /dev/null (Node closed a pipe, both read EOF);
// output is collected without a size limit like Node's string concatenation
// but is kept as bytes, so invalid UTF-8 is not split into replacement
// characters per chunk; the executable is looked up on the PATH of this
// process, which is the same PATH the child gets (ChildEnv copies it).
func (r *Runner) sh(name string, args []string, o shOpts) result {
	var budget time.Duration
	if !o.deadline.IsZero() {
		budget = time.Until(o.deadline)
		if budget <= 0 {
			return result{Signaled: true, TimedOut: true}
		}
	}
	c := exec.Command(name, args...) //nolint:gosec // G204: running the corpus' tools is this program's job; arguments are never shell-interpreted
	c.Dir = o.cwd
	c.Env = envList(ChildEnv(o.trusted, o.env, r.Env, r.caches))
	ownProcessGroup(c)
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	// Start and register under the lock that KillAll takes, so nothing starts once it ran and
	// KillAll cannot miss a child that starts concurrently.
	r.mu.Lock()
	if r.stopping.Load() {
		r.mu.Unlock()
		return result{Code: 127, Stderr: "corpus: stopping, not starting " + name}
	}
	if err := c.Start(); err != nil {
		r.mu.Unlock()
		return result{Code: 127, Stderr: err.Error()}
	}
	if r.children == nil {
		r.children = map[*exec.Cmd]struct{}{}
	}
	r.children[c] = struct{}{}
	r.mu.Unlock()

	var timedOut atomic.Bool
	var finished bool // guarded by r.mu: no kill once the child was reaped
	var timer *time.Timer
	if !o.deadline.IsZero() {
		timer = time.AfterFunc(budget, func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if !finished {
				timedOut.Store(true)
				killGroup(c)
			}
		})
	}
	_ = c.Wait() // an ExitError is read from ProcessState below
	r.mu.Lock()
	finished = true
	delete(r.children, c)
	r.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	res := result{Stdout: stdout.String(), Stderr: stderr.String(), TimedOut: timedOut.Load()}
	if c.ProcessState != nil {
		if signaled(c) {
			res.Signaled = true
		} else {
			res.Code = c.ProcessState.ExitCode()
		}
	}
	return res
}

// KillAll kills every running child's process group and removes the temp dirs.
// Afterwards the runner refuses to start processes or make temp dirs.
func (r *Runner) KillAll() {
	r.mu.Lock()
	r.stopping.Store(true)
	for c := range r.children {
		killGroup(c)
	}
	dirs := make([]string, 0, len(r.tmpDirs))
	for d := range r.tmpDirs {
		dirs = append(dirs, d)
	}
	r.tmpDirs = nil
	r.mu.Unlock()
	for _, d := range dirs {
		_ = os.RemoveAll(d)
	}
}

// makeTmp makes a temp dir that KillAll (the signal handler) also removes.
func (r *Runner) makeTmp(prefix string) (string, error) {
	base := r.Env["RUNNER_TEMP"]
	if base == "" {
		base = os.TempDir()
	}
	// Make and register the dir under the lock KillAll takes: either KillAll ran first and nothing
	// is made, or it sees the dir and removes it, so none is left behind when the handler exits.
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopping.Load() {
		return "", errors.New("corpus: stopping")
	}
	d, err := os.MkdirTemp(base, prefix)
	if err != nil {
		return "", err
	}
	if r.tmpDirs == nil {
		r.tmpDirs = map[string]struct{}{}
	}
	r.tmpDirs[d] = struct{}{}
	return d, nil
}

func (r *Runner) removeTmp(d string) {
	_ = os.RemoveAll(d)
	r.mu.Lock()
	delete(r.tmpDirs, d)
	r.mu.Unlock()
}

// tail keeps the last n UTF-16 code units of s (as JavaScript's slice did).
func tail(s string, n int) string {
	u := utf16.Encode([]rune(s))
	if len(u) <= n {
		return s
	}
	return "..." + string(utf16.Decode(u[len(u)-n:]))
}

func tail2000(s string) string { return tail(s, 2000) }

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// StepError is a failed step. Kind "infra" is clone, fetch, dependency or
// environment trouble (a warning); "tool" means fldlint itself misbehaved (a failure).
type StepError struct{ Msg, Kind string }

func (e *StepError) Error() string { return e.Msg }

// TimeoutError is a step that hit the repository's deadline.
type TimeoutError struct{ Msg, Kind string }

func (e *TimeoutError) Error() string { return e.Msg }

// must turns a deadline hit or a non-zero exit into an error of the given kind.
func must(x result, what, kind string) (result, error) {
	if x.TimedOut {
		return x, &TimeoutError{what, kind}
	}
	if !x.exitIs(0) {
		return x, &StepError{fmt.Sprintf("%s failed (exit %s): %s", what, x.exitText(), tail(or(x.Stderr, x.Stdout), 600)), kind}
	}
	return x, nil
}

// git runs git with hooks disabled (the clone is untrusted); the environment
// already ignores user and system config.
func (r *Runner) git(args []string, o shOpts) result {
	return r.sh("git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...), o)
}

// isStep reports the error's kind and whether it is a deadline error.
func classify(err error) (kind string, timeout bool) {
	var t *TimeoutError
	if errors.As(err, &t) {
		return t.Kind, true
	}
	var s *StepError
	if errors.As(err, &s) {
		return s.Kind, false
	}
	// Anything that is not a classified step failure is a bug in this runner or fldlint: a tool error.
	return "tool", false
}
