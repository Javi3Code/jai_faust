//go:build unix

package acp

// Descendant containment for the stdio transport reap (SPEC §10.16,
// SECURITY.md "ACP stdio connector risk model"): the reap point contains the
// connector child's DESCENDANTS, not only its process group.
//
// The sequence at the reap point (reapStdioChild in acp.go):
//
//  1. ONE process-tree snapshot — a single `ps -axo pid=,ppid=` invocation
//     (no daemon, nothing resident: invariant 11);
//  2. BFS the descendant set of the connector child over the ppid tree — the
//     walk follows the ppid chain, NOT the process group, so a descendant
//     that escaped the group with setsid() is still found, and a descendant
//     that is not a direct child (child → intermediate → grandchild) is
//     found too;
//  3. SIGTERM every descendant (the direct child itself is terminated by the
//     existing process-group kill, preserved behavior);
//  4. the existing group kill + bounded reap of the direct child;
//  5. SIGKILL the descendants that survived the SIGTERM;
//  6. re-snapshot (bounded poll) and verify that no descendant of the
//     original child survives; the outcome reports the result.
//
// The residual race is documented honestly in SECURITY.md and SPEC §10.16: a
// descendant that double-forks and reparents to init BETWEEN the snapshot and
// the kill leaves the ppid chain and is NOT found here. Full containment
// would need an OS sandbox (seatbelt/sandbox-exec/cgroup) — a separate human
// decision. This containment narrows, but does not close, the setsid escape.

import (
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// containVerifyDeadline bounds the verification re-snapshot: after the
	// terminate sequence the survivor set is re-checked until it is clean or
	// the deadline passes. Bounded: nothing resident, no daemon (invariant 11).
	containVerifyDeadline = 1 * time.Second
	// containVerifyPoll is the re-snapshot poll interval inside the bounded
	// verification window (it absorbs the zombie-reaping latency of the
	// SIGKILLed descendants, whose parents are init or other killed
	// descendants).
	containVerifyPoll = 25 * time.Millisecond
)

// processSnapshot is ONE process-tree snapshot: the ppid→children map plus
// the set of every pid present in it.
type processSnapshot struct {
	children map[int][]int
	pids     map[int]bool
}

// snapshotProcessTree takes ONE process-tree snapshot: a single
// `ps -axo pid=,ppid=` invocation. No daemon, nothing resident (invariant 11).
func snapshotProcessTree() (processSnapshot, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=").Output()
	if err != nil {
		return processSnapshot{}, fmt.Errorf("process snapshot failed: %w", err)
	}
	snap := processSnapshot{children: map[int][]int{}, pids: map[int]bool{}}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		if err1 != nil || err2 != nil {
			continue
		}
		snap.pids[pid] = true
		snap.children[ppid] = append(snap.children[ppid], pid)
	}
	return snap, nil
}

// descendantsOf walks the ppid tree breadth-first from root and returns every
// descendant pid (the root itself excluded, sorted for determinism). The walk
// follows the ppid chain over the WHOLE tree: a descendant that is not a
// direct child is contained too, and a descendant that escaped the process
// group with setsid() is still found — the snapshot sees the ppid chain
// regardless of process group.
func descendantsOf(root int, snap processSnapshot) []int {
	var out []int
	seen := map[int]bool{root: true}
	queue := []int{root}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range snap.children[cur] {
			if seen[child] {
				continue
			}
			seen[child] = true
			out = append(out, child)
			queue = append(queue, child)
		}
	}
	sort.Ints(out)
	return out
}

// containStdioDescendants is phase 1 of the reap containment: ONE snapshot,
// the BFS descendant set of the connector child, then SIGTERM to every
// descendant. The direct child itself is NOT signalled here — the existing
// process-group kill in reapStdioChild terminates it (preserved behavior).
// On a snapshot failure containment cannot run: the outcome reports the
// failure in Note and Verified stays false — never a silent no-op claim.
func containStdioDescendants(childPid int) ContainmentOutcome {
	snap, err := snapshotProcessTree()
	if err != nil {
		return ContainmentOutcome{Supported: true, Note: err.Error()}
	}
	desc := descendantsOf(childPid, snap)
	for _, d := range desc {
		_ = syscall.Kill(d, syscall.SIGTERM) // ESRCH is harmless
	}
	return ContainmentOutcome{Supported: true, Descendants: desc}
}

// finishContainment is phase 2 of the reap containment, run after the direct
// child's group kill and bounded reap: SIGKILL the descendants that survived
// the SIGTERM, then re-snapshot (bounded poll, containVerifyDeadline) and
// verify that no descendant of the original child survives. The verification
// checks the ORIGINAL descendant pid set against the fresh snapshot: after
// the child dies its descendants reparent to init, so a second BFS from the
// child pid would find nothing — the pid-set membership check is the honest
// one. The residual race (a descendant that double-forks and reparents to
// init between the snapshot and the kill) is documented in SECURITY.md and
// SPEC §10.16.
func finishContainment(childPid int, outcome ContainmentOutcome) ContainmentOutcome {
	if !outcome.Supported {
		return outcome
	}
	if len(outcome.Descendants) == 0 {
		// Nothing to contain or verify: the verification is trivially clean.
		outcome.Verified = true
		return outcome
	}
	for _, d := range outcome.Descendants {
		_ = syscall.Kill(d, syscall.SIGKILL) // ESRCH is harmless
	}
	deadline := time.Now().Add(containVerifyDeadline)
	for {
		snap, err := snapshotProcessTree()
		if err == nil {
			var survivors []int
			for _, d := range outcome.Descendants {
				if snap.pids[d] {
					survivors = append(survivors, d)
				}
			}
			if len(survivors) == 0 {
				outcome.Survivors = nil
				outcome.Verified = true
				return outcome
			}
			outcome.Survivors = survivors
		} else {
			outcome.Note = err.Error()
		}
		if time.Now().After(deadline) {
			return outcome
		}
		time.Sleep(containVerifyPoll)
	}
}
