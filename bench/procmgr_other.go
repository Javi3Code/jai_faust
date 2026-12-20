//go:build !unix

package bench

import "os/exec"

// configureJudgeProcGroup is a no-op off unix: process groups do not exist
// on this platform, so exec.CommandContext keeps its default kill of the
// direct child. The bench measures on unix machines; this only keeps the
// package compiling and runnable elsewhere.
func configureJudgeProcGroup(cmd *exec.Cmd) {}
