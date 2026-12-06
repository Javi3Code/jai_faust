//go:build unix

package main

import (
	"os/exec"
	"syscall"
)

// applyProcessGroup starts the child in its own process group, so the
// cleanup below can kill everything the agent spawned (a service the
// agent started with & or nohup stays in the child's group) without
// touching the wrapper itself.
func applyProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killProcessGroup kills the whole process group of pid with SIGKILL.
// A negative pid targets the group. Errors are ignored on purpose: the
// group may already be gone (the normal case), and cleanup must never
// turn a successful run into a failure. The recorded exit code and the
// recorded probe data were taken BEFORE this call, so cleanup can never
// change what the artifacts say.
func killProcessGroup(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}
