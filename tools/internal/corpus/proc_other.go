//go:build !unix

package corpus

import "os/exec"

func ownProcessGroup(*exec.Cmd) {}

func killGroup(c *exec.Cmd) {
	if c.Process != nil {
		_ = c.Process.Kill()
	}
}

func signaled(c *exec.Cmd) bool { return c.ProcessState.ExitCode() < 0 }
