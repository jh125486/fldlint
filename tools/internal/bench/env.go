package bench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ExecCommand is the production Exec: it runs the command in Dir with Env added
// to the environment and captures its output.
func ExecCommand(ctx context.Context, c Cmd) Output {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...) //nolint:gosec // G204: the commands are fixed by the runner
	cmd.Dir = c.Dir
	// After the context is cancelled and the child killed, do not wait forever for
	// a grandchild (Maven's JVM, a test binary) that still holds the output pipes.
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), c.Env...)
	var stdout, stderr bytes.Buffer
	if c.PassStderr != nil {
		cmd.Stderr = c.PassStderr
	} else {
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
	}
	err := cmd.Run()
	out := Output{Stdout: stdout.String(), Stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		out.Code = exit.ExitCode()
	default:
		out.Code = -1
	}
	return out
}

// DetectMachine describes this machine: the operating system and release, the
// architecture (named as Node names it), the CPU model, the logical CPU count
// and the memory in whole GiB.
func DetectMachine(ctx context.Context) *Obj {
	return NewObj().
		Set("os", oneLine(ctx, "uname", "-s")+" "+oneLine(ctx, "uname", "-r")).
		Set("arch", nodeArch(runtime.GOARCH)).
		Set("cpu", cpuModel(ctx)).
		Set("logical_cpus", float64(runtime.NumCPU())).
		Set("memory_gb", JSRound(float64(totalMemory(ctx))/(1<<30)))
}

func nodeArch(goarch string) string {
	switch goarch {
	case "amd64":
		return "x64"
	case "386":
		return "ia32"
	}
	return goarch
}

func oneLine(ctx context.Context, name string, args ...string) string {
	out, err := exec.CommandContext(ctx, name, args...).Output() //nolint:gosec // G204: fixed system queries
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func cpuModel(ctx context.Context) string {
	if runtime.GOOS == "darwin" {
		if s := oneLine(ctx, "sysctl", "-n", "machdep.cpu.brand_string"); s != "" {
			return s
		}
	}
	if data, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
				return strings.TrimSpace(v)
			}
		}
	}
	return "unknown"
}

func totalMemory(ctx context.Context) uint64 {
	if runtime.GOOS == "darwin" {
		n, _ := strconv.ParseUint(oneLine(ctx, "sysctl", "-n", "hw.memsize"), 10, 64)
		return n
	}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			if rest, ok := strings.CutPrefix(line, "MemTotal:"); ok {
				fields := strings.Fields(rest)
				if len(fields) > 0 {
					kb, _ := strconv.ParseUint(fields[0], 10, 64)
					return kb << 10
				}
			}
		}
	}
	return 0
}
