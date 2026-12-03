//go:build unix

// Whitebox: sh, KillAll, tail and must are unexported. These tests pin the
// places where Go's os/exec differs from Node's child_process (environment,
// process groups, timeouts, signals, stdin, output buffering).
package corpus

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func newTestRunner(t *testing.T, env map[string]string) *Runner {
	t.Helper()
	return &Runner{Root: t.TempDir(), Env: env, Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}
}

func TestRunnerSh(t *testing.T) {
	t.Parallel()
	parent := map[string]string{ //nolint:gosec // G101: made-up secrets that must NOT reach the child
		"PATH": os.Getenv("PATH"), "HOME": "/real/home",
		"GITHUB_TOKEN": "ghs_secret", "GH_TOKEN": "gh_secret", "NPM_TOKEN": "npm_secret", "AWS_SECRET_ACCESS_KEY": "aws_secret", "SSH_AUTH_SOCK": "/sock",
		"PWD": "/parent/pwd", "SHLVL": "3",
	}
	tests := []struct {
		name    string
		script  string
		trusted bool
		opts    func(dir string) shOpts
		check   func(t *testing.T, x result)
	}{
		{
			name: "the child gets the allowlisted environment only, for both profiles, with nothing inherited",
			// `env` prints exactly what the child received.
			script: "env",
			check: func(t *testing.T, x result) {
				t.Helper()
				for _, secret := range []string{"ghs_secret", "gh_secret", "npm_secret", "aws_secret", "/sock", "/parent/pwd", "SHLVL"} {
					if strings.Contains(x.Stdout, secret) {
						t.Errorf("%q leaked into the child:\n%s", secret, x.Stdout)
					}
				}
				for _, want := range []string{"PATH=", "CI=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"} {
					if !strings.Contains(x.Stdout, want) {
						t.Errorf("missing %s:\n%s", want, x.Stdout)
					}
				}
			},
		},
		{
			name: "trusted builds do not get the secrets either, and keep the real HOME", script: "env", trusted: true,
			check: func(t *testing.T, x result) {
				t.Helper()
				if strings.Contains(x.Stdout, "secret") || !strings.Contains(x.Stdout, "HOME=/real/home") {
					t.Errorf("%s", x.Stdout)
				}
			},
		},
		{
			name: "Go does not add PWD when Dir is set (Node did not either)", script: "env",
			opts: func(dir string) shOpts { return shOpts{cwd: dir} },
			check: func(t *testing.T, x result) {
				t.Helper()
				if strings.Contains(x.Stdout, "PWD=") {
					t.Errorf("PWD was added:\n%s", x.Stdout)
				}
			},
		},
		{
			name: "extra variables apply last", script: "echo $GIT_CONFIG_GLOBAL $FOO",
			opts: func(string) shOpts { return shOpts{env: map[string]string{"FOO": "bar", "GIT_CONFIG_GLOBAL": "/x"}} },
			check: func(t *testing.T, x result) {
				t.Helper()
				if strings.TrimSpace(x.Stdout) != "/x bar" {
					t.Errorf("%q", x.Stdout)
				}
			},
		},
		{
			name: "exit code and stderr", script: "echo out; echo err >&2; exit 3",
			check: func(t *testing.T, x result) {
				t.Helper()
				if !x.exitIs(3) || x.Signaled || x.exitText() != "3" || *x.exitPtr() != 3 || x.Stdout != "out\n" || x.Stderr != "err\n" {
					t.Errorf("%+v", x)
				}
			},
		},
		{
			name: "a child killed by a signal has no exit code (null)", script: "kill -9 $$",
			check: func(t *testing.T, x result) {
				t.Helper()
				if !x.Signaled || x.exitIs(0) || x.exitIs(-1) || x.exitPtr() != nil || x.exitText() != "null" {
					t.Errorf("%+v", x)
				}
			},
		},
		{
			name: "stdin is closed: a reader sees EOF immediately", script: "cat; echo done",
			check: func(t *testing.T, x result) {
				t.Helper()
				if x.Stdout != "done\n" {
					t.Errorf("%q", x.Stdout)
				}
			},
		},
		{
			name: "a large output does not deadlock and is kept whole", script: "i=0; while [ $i -lt 20000 ]; do echo 0123456789012345678901234567890123456789012345678901234567890123456789; i=$((i+1)); done; echo err >&2",
			check: func(t *testing.T, x result) {
				t.Helper()
				if got := len(x.Stdout); got != 20000*71 || x.Stderr != "err\n" {
					t.Errorf("stdout %d bytes, stderr %q", got, x.Stderr)
				}
			},
		},
		{
			name: "the deadline kills the whole process group, grandchildren included", script: "sleep 60 & echo $!; wait",
			opts: func(string) shOpts { return shOpts{deadline: time.Now().Add(300 * time.Millisecond)} },
			check: func(t *testing.T, x result) {
				t.Helper()
				if !x.TimedOut || !x.Signaled {
					t.Fatalf("%+v", x)
				}
				pid, err := strconv.Atoi(strings.TrimSpace(x.Stdout))
				if err != nil {
					t.Fatalf("grandchild pid %q: %v", x.Stdout, err)
				}
				gone := false
				for i := 0; i < 100 && !gone; i++ {
					// Signal 0 only probes; ESRCH means the grandchild is gone.
					gone = errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
					if !gone {
						time.Sleep(20 * time.Millisecond)
					}
				}
				if !gone {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Errorf("grandchild %d survived the deadline", pid)
				}
			},
		},
		{
			name: "a deadline in the past does not run the command", script: "touch ran",
			opts: func(string) shOpts { return shOpts{deadline: time.Now().Add(-time.Second)} },
			check: func(t *testing.T, x result) {
				t.Helper()
				if !x.TimedOut || !x.Signaled {
					t.Errorf("%+v", x)
				}
			},
		},
		{
			name: "a finished command is not killed by a later deadline", script: "echo fine",
			opts: func(string) shOpts { return shOpts{deadline: time.Now().Add(time.Minute)} },
			check: func(t *testing.T, x result) {
				t.Helper()
				if x.TimedOut || !x.exitIs(0) || x.Stdout != "fine\n" {
					t.Errorf("%+v", x)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newTestRunner(t, parent)
			dir := t.TempDir()
			o := shOpts{cwd: dir}
			if tt.opts != nil {
				o = tt.opts(dir)
			}
			o.trusted = tt.trusted
			name, args := "sh", []string{"-c", tt.script}
			if tt.script == "env" {
				name, args = "env", nil // print exactly what the child received, without a shell adding variables
			}
			x := r.sh(name, args, o)
			if tt.name == "a deadline in the past does not run the command" {
				if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
					t.Error("the command ran")
				}
			}
			tt.check(t, x)
		})
	}

	t.Run("a command that cannot start is exit 127 with the error in stderr", func(t *testing.T) {
		t.Parallel()
		r := newTestRunner(t, parent)
		for _, o := range []shOpts{{}, {cwd: filepath.Join(t.TempDir(), "missing")}} {
			cmd := "definitely-not-a-command-fldlint"
			if o.cwd != "" {
				cmd = "sh"
			}
			x := r.sh(cmd, nil, o)
			if x.Code != 127 || x.Signaled || x.Stderr == "" {
				t.Errorf("%+v", x)
			}
		}
	})
}

func TestRunnerKillAll(t *testing.T) {
	t.Parallel()
	r := newTestRunner(t, map[string]string{"PATH": os.Getenv("PATH")})
	tmp, err := r.makeTmp("killall-")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan result)
	ready := filepath.Join(t.TempDir(), "ready")
	go func() { done <- r.sh("sh", []string{"-c", "sleep 60 & touch " + ready + "; wait"}, shOpts{}) }()
	// Wait until the shell has started its grandchild (a fork racing with the group kill can escape it).
	for i := 0; i < 1000; i++ {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.KillAll()
	select {
	case x := <-done:
		if !x.Signaled {
			t.Errorf("%+v", x)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("KillAll did not stop the child")
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Errorf("KillAll left the temp dir: %v", err)
	}
}

// TestRunnerStopping: once KillAll ran (a signal arrived), a step that follows the killed one must
// not start a process or make a temp dir; otherwise the main goroutine would start the next repo's
// git and builds before the handler exits.
func TestRunnerStopping(t *testing.T) {
	t.Parallel()
	r := newTestRunner(t, map[string]string{"PATH": os.Getenv("PATH"), "RUNNER_TEMP": t.TempDir()})
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	done := make(chan result)
	go func() { done <- r.sh("sh", []string{"-c", "touch " + ready + "; sleep 60"}, shOpts{}) }()
	for i := 0; i < 1000; i++ {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.KillAll()
	if x := <-done; !x.Signaled {
		t.Fatalf("%+v", x)
	}
	marker := filepath.Join(dir, "second")
	x := r.sh("touch", []string{marker}, shOpts{})
	if x.Code != 127 {
		t.Errorf("a step after KillAll must be refused: %+v", x)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a process started after KillAll")
	}
	if d, err := r.makeTmp("late-"); err == nil {
		t.Errorf("a temp dir was made after KillAll: %s", d)
	}
	if entries, _ := os.ReadDir(r.Env["RUNNER_TEMP"]); len(entries) != 0 {
		t.Errorf("temp dirs left behind: %v", entries)
	}
	if r.tmpDirs != nil {
		t.Error("tmpDirs was re-created")
	}
}

func TestHandleSignals(t *testing.T) {
	// Not parallel: it raises a process-wide signal that the test installs a handler for.
	tests := []struct {
		name string
		sig  syscall.Signal
		code int
	}{
		{"SIGINT exits 130", syscall.SIGINT, 130},
		{"SIGTERM exits 143", syscall.SIGTERM, 143},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTestRunner(t, map[string]string{"PATH": os.Getenv("PATH")})
			tmp, err := r.makeTmp("sig-")
			if err != nil {
				t.Fatal(err)
			}
			code := make(chan int, 1)
			stop := r.handleSignals(func(c int) { code <- c })
			defer stop()
			if err := syscall.Kill(os.Getpid(), tt.sig); err != nil {
				t.Fatal(err)
			}
			select {
			case c := <-code:
				if c != tt.code {
					t.Errorf("exit %d, want %d", c, tt.code)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the handler did not run")
			}
			if _, err := os.Stat(tmp); !os.IsNotExist(err) {
				t.Errorf("the temp dir was not removed: %v", err)
			}
		})
	}
}

// TestMainExitsThroughTheSignalHandler: after SIGTERM during the first repo's git step, Main must
// not return (and so not exit 2) before the handler finished cleaning up and exited 143; the second
// repo must never start git.
func TestMainExitsThroughTheSignalHandler(t *testing.T) { // not parallel: PATH and a process-wide signal
	root, err := FindRoot(".")
	if err != nil {
		t.Skip("not inside the repository")
	}
	shim, runnerTemp := t.TempDir(), t.TempDir()
	calls := filepath.Join(shim, "calls")
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	// Only the corpus' `git init` hangs; `go build` stamps VCS info through git and must keep working.
	script := "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = init ]; then echo x >> " + calls + "; sleep 30; exit 1; fi\ndone\nexec " + realGit + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("RUNNER_TEMP", runnerTemp)
	r := NewRunner(root, &strings.Builder{}, &strings.Builder{})
	exited := make(chan int, 1)
	var leftover []os.DirEntry
	r.exitFn = func(c int) {
		leftover, _ = os.ReadDir(runnerTemp)
		exited <- c
	}
	returned := make(chan int, 1)
	go func() {
		returned <- r.Main([]string{"run", "--only", "hello-go,ld-sample-app-go", "--out", filepath.Join(t.TempDir(), "r.json")})
	}()
	for i := 0; i < 3000; i++ { // until the first git call is running
		if _, err := os.Stat(calls); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-exited:
		if c != 143 {
			t.Errorf("exit %d, want 143", c)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the handler did not exit")
	}
	time.Sleep(300 * time.Millisecond) // a Main that returns does so within this time
	select {
	case c := <-returned:
		t.Errorf("Main returned %d instead of leaving the exit to the handler", c)
	default:
	}
	if len(leftover) != 0 {
		t.Errorf("temp dirs left when the handler exited: %v", leftover)
	}
	if b, _ := os.ReadFile(calls); strings.Count(string(b), "x") != 1 {
		t.Errorf("git was started %d times, want 1", strings.Count(string(b), "x"))
	}
}

func TestTail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"short", "abc", 5, "abc"},
		{"exact", "abcde", 5, "abcde"},
		{"long", "abcdefgh", 5, "...defgh"},
		{"counts UTF-16 units, like JavaScript", "😀😀😀", 4, "...😀😀"},
		{"empty", "", 3, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tail(tt.in, tt.n); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMust(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		in       result
		wantKind string
		wantMsg  string
		timeout  bool
	}{
		{name: "ok", in: result{}},
		{name: "timeout", in: result{TimedOut: true, Signaled: true}, wantKind: "tool", wantMsg: "what", timeout: true},
		{name: "exit code", in: result{Code: 2, Stderr: "bad"}, wantKind: "tool", wantMsg: "what failed (exit 2): bad"},
		{name: "signal reads as exit null and falls back to stdout", in: result{Signaled: true, Stdout: "out"}, wantKind: "tool", wantMsg: "what failed (exit null): out"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := must(tt.in, "what", "tool")
			if tt.wantMsg == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			kind, timeout := classify(err)
			if err.Error() != tt.wantMsg || kind != tt.wantKind || timeout != tt.timeout {
				t.Errorf("%q kind %q timeout %v", err, kind, timeout)
			}
		})
	}
	if kind, timeout := classify(errors.New("plain")); kind != "tool" || timeout {
		t.Errorf("an unclassified error is a tool error, got %q %v", kind, timeout)
	}
}

// TestRunnerGitIsolation proves git runs without hooks, user config or prompts
// on a hostile repository: the corpus commits into repos it cloned.
func TestRunnerGitIsolation(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	home := t.TempDir()
	// A hostile global config that the child must not read.
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[core]\n\thooksPath = "+filepath.Join(home, "hooks")+"\n[commit]\n\tgpgsign = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := newTestRunner(t, map[string]string{"PATH": os.Getenv("PATH"), "HOME": home, "GITHUB_TOKEN": "secret"})
	dir := filepath.Join(t.TempDir(), "repo")
	if x := r.git([]string{"init", "-q", dir}, shOpts{}); !x.exitIs(0) {
		t.Fatalf("init: %+v", x)
	}
	marker := filepath.Join(t.TempDir(), "hook-ran")
	for _, hook := range []string{"pre-commit", "commit-msg", "post-commit"} {
		p := filepath.Join(dir, ".git", "hooks", hook)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.commitBaseline(dir, time.Time{}); err != nil {
		t.Fatalf("the baseline commit failed (a hostile global config or hook leaked in?): %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a repository hook ran")
	}
	if x := r.git([]string{"config", "--show-origin", "--list"}, shOpts{cwd: dir}); strings.Contains(x.Stdout, home+"/.gitconfig") {
		t.Errorf("the user's global git config is visible:\n%s", x.Stdout)
	}
}
