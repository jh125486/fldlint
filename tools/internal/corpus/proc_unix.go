//go:build unix

package corpus

import (
	"os/exec"
	"syscall"
)

// ownProcessGroup starts the child as the leader of a new process group, as
// Node's `detached: true` did, so a deadline or a signal can kill its whole tree.
func ownProcessGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killGroup SIGKILLs the child's process group, falling back to the child alone.
func killGroup(c *exec.Cmd) {
	if c.Process == nil {
		return
	}
	if err := syscall.Kill(-c.Process.Pid, syscall.SIGKILL); err != nil {
		_ = c.Process.Kill()
	}
}

// signaled reports whether the child was terminated by a signal (Node's exit code null).
func signaled(c *exec.Cmd) bool {
	ws, ok := c.ProcessState.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled()
}
