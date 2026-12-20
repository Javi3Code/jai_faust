//go:build unix

package bench

import (
	"os/exec"
	"syscall"
)

// configureJudgeProcGroup starts the judge child in its own process group
// and replaces exec.CommandContext's default kill with a group kill, so a
// deadline expiry takes down the launcher's grandchildren too: the `sh -c`
// wrapper alone is not the whole tree, and a child it spawned with & would
// otherwise outlive the judge call (R4-judge-timeout-orphaned-
// grandchildren). Mirrors bench/wrapper's pgid handling. The Cancel func is
// only invoked after the process started and the context is done, so the
// timeout branch in the caller always sees the group dead.
func configureJudgeProcGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
