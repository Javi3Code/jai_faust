//go:build !unix

package main

import "os/exec"

// applyProcessGroup and killProcessGroup are no-ops off unix: the bench
// measures on unix machines, and a platform without process groups keeps
// the wrapper runnable (the post-run probe still records, the group
// cleanup simply does not exist there).
func applyProcessGroup(cmd *exec.Cmd) {}

func killProcessGroup(pid int) {}
