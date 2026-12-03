package bench_test

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jh125486/fldlint/tools/internal/bench"
)

func TestExecCommand(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tests := []struct {
		name       string
		cmd        bench.Cmd
		want       bench.Output
		wantStderr string // what PassStderr received
	}{
		{name: "captures both streams", cmd: bench.Cmd{Name: "sh", Args: []string{"-c", "echo out; echo err >&2"}}, want: bench.Output{Stdout: "out\n", Stderr: "err\n"}},
		{name: "exit status", cmd: bench.Cmd{Name: "sh", Args: []string{"-c", "echo x; exit 3"}}, want: bench.Output{Stdout: "x\n", Code: 3}},
		{name: "env is added", cmd: bench.Cmd{Name: "sh", Args: []string{"-c", "echo $BENCH_TEST_VAR"}, Env: []string{"BENCH_TEST_VAR=hello"}}, want: bench.Output{Stdout: "hello\n"}},
		{name: "directory", cmd: bench.Cmd{Name: "sh", Args: []string{"-c", "pwd -P"}, Dir: dir}, want: bench.Output{Stdout: "", Code: 0}},
		{name: "stderr passed through, stdout dropped", cmd: bench.Cmd{Name: "sh", Args: []string{"-c", "echo out; echo err >&2"}}, want: bench.Output{}, wantStderr: "err\n"},
		{name: "cannot start", cmd: bench.Cmd{Name: "no-such-program-for-bench-test"}, want: bench.Output{Code: -1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var passed bytes.Buffer
			if tt.wantStderr != "" {
				tt.cmd.PassStderr = &passed
			}
			got := bench.ExecCommand(t.Context(), tt.cmd)
			if tt.name == "directory" {
				if got.Code != 0 || len(got.Stdout) < 2 {
					t.Errorf("ExecCommand() = %+v", got)
				}
				return
			}
			if got != tt.want {
				t.Errorf("ExecCommand() = %+v, want %+v", got, tt.want)
			}
			if passed.String() != tt.wantStderr {
				t.Errorf("PassStderr got %q, want %q", passed.String(), tt.wantStderr)
			}
		})
	}
}

func TestExecCommand_cancel(t *testing.T) {
	t.Parallel()
	// A grandchild that outlives the killed child and holds the output pipes must
	// not keep ExecCommand blocked past WaitDelay.
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	bench.ExecCommand(ctx, bench.Cmd{Name: "sh", Args: []string{"-c", "sleep 60 & wait"}})
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("ExecCommand took %v after cancellation", d)
	}
}

func TestDetectMachine(t *testing.T) {
	t.Parallel()
	m := bench.DetectMachine(t.Context())
	if want := []string{"os", "arch", "cpu", "logical_cpus", "memory_gb"}; !slices.Equal(m.Keys(), want) {
		t.Fatalf("keys = %v, want %v", m.Keys(), want)
	}
	for _, k := range []string{"os", "arch", "cpu"} {
		if v, _ := m.Get(k); v == "" {
			t.Errorf("%s is empty", k)
		}
	}
	if v, _ := m.Get("logical_cpus"); v.(float64) < 1 {
		t.Errorf("logical_cpus = %v", v)
	}
	if v, _ := m.Get("memory_gb"); v.(float64) < 1 {
		t.Errorf("memory_gb = %v", v)
	}
}
