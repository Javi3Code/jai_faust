package runtime

// job implements `jai_faust job <id>` (v5 provisioning W4b of
// odd/tasks/faust-v5-provisioning.md, S1-S5): the grant-gated on-demand run
// of one declared job. It is the runtime that turns the declarative jobs[]
// entries into a process:
//
//   - resolve jobs[].id == <id>; an id the manifest does not declare, or an
//     invalid manifest, is exit 2 (invalid configuration), never a silent
//     no-op (SPEC §4.3).
//   - run the declared cmd verbatim via sh -c (invariant 11) in the declared
//     cwd with the whitelisted env. The job's depends_on closure runs first,
//     in dependency order, on demand: no scheduler and no resident process —
//     `jai_faust job` is the only trigger (SPEC §3.3, §9).
//   - gate on the jobs/<id> capability grants BEFORE any side effect: an
//     absent, stale or expired grant — for the requested job or for any job
//     in its dependency closure — exits 5 with no spawn, no pidfile, no
//     state-dir write and no runnable grant text in next (S28.1). --dry-run
//     needs no grant (the up/launch precedent).
//   - track each run by pidfile plus command fingerprint, following up and
//     launch (invariant 5): a second run whose recorded fingerprint matches
//     the declaration is a no-op with exit 0 that spawns nothing; a changed
//     declaration changes the jobs/<id> fingerprint, so the next run is
//     refused (exit 5) until the human grants the new set (fail-closed drift).
//
// Exit codes (SPEC §4.4): 0 ok (including the idempotent no-op), 1 usage,
// 2 config_invalid (invalid manifest, unknown job id), 4 external_failure
// (spawn failure), 5 capability_not_granted / grant_expired.

import (
	"fmt"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/runtime/service"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// ── data shapes ───────────────────────────────────────────────────────────

// jobRunData is one job run within the invocation: the requested job or one
// of its dependencies, in run order. Action is started (a fresh spawn),
// already_running (the idempotent no-op), would_start / would_be_left_alone
// (dry-run). Cmd is the declared cmd string (rendered under --dry-run).
// Dependency is true when the job ran because the requested job depends on
// it; the requested job itself is always last in the closure order.
type jobRunData struct {
	ID          string `json:"id"`
	Action      string `json:"action"`
	PID         int    `json:"pid,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Cmd         string `json:"cmd"`
	Dependency  bool   `json:"dependency,omitempty"`
}

// jobData is the envelope data of a job run. Job is the requested id;
// Action/PID/Fingerprint mirror the requested job's own run entry (the last
// of Ran); Changed is true when any job in the closure was spawned; Ran
// carries every job run in this invocation, in dependency order.
type jobData struct {
	Path        string       `json:"path"`
	Job         string       `json:"job"`
	Action      string       `json:"action"`
	PID         int          `json:"pid,omitempty"`
	Fingerprint string       `json:"fingerprint,omitempty"`
	Changed     bool         `json:"changed"`
	DryRun      bool         `json:"dry_run,omitempty"`
	Ran         []jobRunData `json:"ran"`
}

// ── job ───────────────────────────────────────────────────────────────────

// Job runs one `jai_faust job <id>` invocation against the Host.
func Job(h Host, positional []string) int {
	f := h.Flags()
	if len(positional) < 2 {
		return h.Usage("job requires a job id: jai_faust job <id>", "job")
	}
	if len(positional) > 2 {
		return h.Usage("too many arguments: "+strings.Join(positional[2:], " "), "job")
	}
	id := positional[1]

	ld, code := h.LoadManifest("job")
	if code != 0 {
		return code
	}
	m := ld.Manifest

	// Resolve the declared job. An unknown id is an invalid configuration
	// (exit 2), never a silent no-op.
	if _, ok := findJob(m, id); !ok {
		return jobConfigInvalid(h, fmt.Sprintf("job %q is not declared in jobs of %s", id, ld.ManifestPath))
	}

	opts, err := runtimeOpts(f, ld.RepoRoot)
	if err != nil {
		return runtimeConfigInvalid(h, "job", err)
	}

	// The dependency closure in run order: every transitive dependency before
	// the requested job, deterministic (declaration order). The manifest
	// decoder already guarantees declared ids and an acyclic graph, so the
	// closure always resolves; the fail-safe exit 2 keeps it closed if it ever
	// does not.
	order, okOrder := jobRunOrder(m, id)
	if !okOrder {
		return jobConfigInvalid(h, fmt.Sprintf("job %q dependency closure cannot be resolved", id))
	}

	// Resolve the jobs/<id> capabilities for the whole closure: the grant gate
	// and the pidfile fingerprints both key on them.
	caps, code := resolveJobCapabilities(h, ld, order)
	if code != 0 {
		return code
	}

	// Grant gate BEFORE any side effect (invariant 7): every job in the
	// closure must be granted. An absent, stale or expired grant exits 5 with
	// no spawn, no pidfile and no state-dir write. --dry-run needs no grant
	// (the up/launch precedent).
	if !f.DryRun {
		if code := checkJobGrants(h, caps); code != 0 {
			return code
		}
	}

	data := jobData{Path: ld.ManifestPath, Job: id, Ran: []jobRunData{}, DryRun: f.DryRun}
	var warnings []string

	for i, job := range order {
		cap := caps[i]
		// Resolve the job's cwd and env up front (the up precedent): an
		// unresolved ${VAR} is a configuration refusal (exit 2), not a spawn
		// failure. The pidfile fingerprint is the capability fingerprint, so the
		// resolved form is only validated here; StartJob resolves it again for
		// the spawn.
		if _, rerr := service.ResolveJob(job, opts); rerr != nil {
			return runtimeConfigInvalid(h, "job", rerr)
		}
		key := service.JobKey(opts.RepoRoot, job.ID)

		// Idempotency (the up/launch precedent, invariant 5): read the
		// pidfile. A matching live process is a no-op; a dead pidfile is a
		// stale handle.
		pf, perr := service.JobReadPidFile(opts.StateDir, key)
		if perr != nil {
			return runtimeExternal(h, "job", fmt.Sprintf("job %s: %v", job.ID, perr), false)
		}
		matching := pf != nil && service.Alive(pf.PID) && pf.Fingerprint == cap.Fingerprint

		dependency := i < len(order)-1

		if f.DryRun {
			action := "would_start"
			if matching {
				action = "would_be_left_alone"
			}
			data.Ran = append(data.Ran, jobRunData{
				ID: job.ID, Action: action, Cmd: job.Cmd, Dependency: dependency,
			})
			continue
		}

		if matching {
			// Invariant 5: a matching running job is left alone, not restarted,
			// not duplicated.
			data.Ran = append(data.Ran, jobRunData{
				ID: job.ID, Action: "already_running", PID: pf.PID,
				Fingerprint: cap.Fingerprint, Cmd: job.Cmd, Dependency: dependency,
			})
			continue
		}

		if pf != nil {
			if !service.Alive(pf.PID) {
				// Stale handle: the process is gone, drop the pidfile and proceed.
				service.JobRemovePidFile(opts.StateDir, key)
			} else {
				// A live old child whose fingerprint differs from the declaration.
				// The grant gate above refused this run unless the human
				// re-granted the new fingerprint; being here means the new
				// fingerprint IS granted, so the new declaration takes effect. The
				// old child is left running — jai_faust never signals a pid whose
				// fingerprint does not match (pid reuse protection) — and reported.
				warnings = append(warnings, fmt.Sprintf(
					"job %s: running process pid %d has a different command fingerprint and was not signalled (pid reuse protection); terminate it manually if it is still wanted",
					job.ID, pf.PID))
			}
		}

		hnd, serr := service.StartJob(job, opts, cap.Fingerprint)
		if serr != nil {
			// No orphan and no leftover state: drop any pidfile before reporting
			// the failure (the launch precedent).
			service.JobRemovePidFile(opts.StateDir, key)
			return runtimeExternal(h, "job", fmt.Sprintf("job %s: %v", job.ID, serr), false)
		}
		data.Changed = true
		data.Ran = append(data.Ran, jobRunData{
			ID: job.ID, Action: "started", PID: hnd.PID,
			Fingerprint: cap.Fingerprint, Cmd: job.Cmd, Dependency: dependency,
		})
	}

	// The top-level fields mirror the requested job's own run entry: the
	// requested job is always last in the closure order.
	last := data.Ran[len(data.Ran)-1]
	data.Action = last.Action
	data.PID = last.PID
	data.Fingerprint = last.Fingerprint

	writeJobSuccess(h, data, warnings)
	return 0
}

// findJob resolves jobs[].id == id.
func findJob(m *manifest.Manifest, id string) (manifest.Job, bool) {
	for _, j := range m.Jobs {
		if j.ID == id {
			return j, true
		}
	}
	return manifest.Job{}, false
}

// jobRunOrder returns the dependency closure of id in run order: every
// transitive dependency before the job itself, deterministic (dependencies
// explored in declaration order, the requested job last). The manifest
// decoder guarantees unique ids, declared dependencies and an acyclic graph,
// so the closure always resolves for a valid manifest; the false return is
// the fail-safe (an unknown dependency or a cycle), which the caller reports
// as exit 2.
func jobRunOrder(m *manifest.Manifest, id string) ([]manifest.Job, bool) {
	index := map[string]int{}
	for i, j := range m.Jobs {
		index[j.ID] = i
	}
	start, ok := index[id]
	if !ok {
		return nil, false
	}
	const (
		unvisited = 0
		visiting  = 1
		done      = 2
	)
	state := make([]int, len(m.Jobs))
	var order []manifest.Job
	var visit func(i int) bool
	visit = func(i int) bool {
		switch state[i] {
		case visiting:
			return false // a cycle: impossible after the decoder, fail closed
		case done:
			return true
		}
		state[i] = visiting
		for _, dep := range m.Jobs[i].DependsOn {
			j, ok := index[dep]
			if !ok {
				return false // an unknown dependency: impossible after the decoder
			}
			if !visit(j) {
				return false
			}
		}
		state[i] = done
		order = append(order, m.Jobs[i])
		return true
	}
	if !visit(start) {
		return nil, false
	}
	return order, true
}

// resolveJobCapabilities resolves the jobs/<id> capability for every job in
// the run order. suite.Resolve emits one capability per declared job, so the
// lookup always succeeds for a declared job; the fail-safe exit 5 keeps the
// gate closed if it ever does not.
func resolveJobCapabilities(h Host, ld *Loaded, order []manifest.Job) ([]suite.Capability, int) {
	caps := suite.Resolve(ld.Manifest, ld.RepoRoot)
	byID := make(map[string]suite.Capability, len(caps))
	for _, c := range caps {
		byID[c.ID] = c
	}
	out := make([]suite.Capability, 0, len(order))
	for _, j := range order {
		c, ok := byID["jobs/"+j.ID]
		if !ok {
			return nil, capabilityNotGrantedExit(h, "jobs/"+j.ID, "")
		}
		out = append(out, c)
	}
	return out, 0
}

// checkJobGrants verifies every job capability in the closure is granted
// before any side effect (invariant 7). Exit 0 when all grants are active;
// exit 5 (capability_not_granted, or grant_expired) otherwise, with no spawn,
// no pidfile and no state-dir write. The refusal names the capabilities and
// asks a human — never a runnable grant command in next (S28.1).
func checkJobGrants(h Host, caps []suite.Capability) int {
	f := h.Flags()
	stdout := h.Stdout()
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		// A grants file the machine cannot load is a config error (exit 2),
		// never a silent "no grants" (exit 5): the same config-invalid path
		// plan serves (finding 2.4). A missing file loads clean and keeps the
		// exit-5 path below.
		return grantsLoadRefusal(h, "job", err)
	}
	var ungranted []string
	var expired []ExpiredGrantItem
	for _, cap := range caps {
		switch store.State(cap.Fingerprint) {
		case grant.GrantActive:
			// granted: nothing to refuse.
		case grant.GrantExpired:
			expired = append(expired, ExpiredGrantItem{
				ID: cap.ID, Fingerprint: cap.Fingerprint, ExpiresAt: store.Expiry(cap.Fingerprint),
			})
		default: // GrantMissing
			ungranted = append(ungranted, cap.ID)
		}
	}
	if len(expired) > 0 {
		return h.GrantExpiredExit("job", expired)
	}
	if len(ungranted) > 0 {
		msg := fmt.Sprintf("ungranted capability: %s; nothing was run", strings.Join(ungranted, ", "))
		// S28.1: the JSON refusal asks the human with the capabilities named
		// and no runnable command — a refusal must not hand the agent the door
		// it was just refused, and never names `jai_faust grant --all`. The narrow
		// `jai_faust grant --allow <id>` line lives in the human text below only.
		next := make([]NextEntry, 0, len(ungranted))
		for _, id := range ungranted {
			next = append(next, NextEntry{By: "user", Command: nil,
				Description: "a human has to grant " + id + " on this machine before `jai_faust job` can run it"})
		}
		if f.JSON {
			WriteJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "job", OK: false,
				// The envelope shape never varies (cli.go): a refusal carries an
				// empty warnings array, never null.
				Warnings: []string{},
				Error:    &EnvelopeError{Code: "capability_not_granted", Message: msg, Retryable: false},
				Meta:     Meta{ExitCode: 5},
				Next:     next,
			})
		} else {
			fmt.Fprintf(stdout, "job: %s\n", msg)
			for _, id := range ungranted {
				fmt.Fprintf(stdout, "run 'jai_faust grant --allow %s' to grant it\n", id)
			}
		}
		return 5
	}
	return 0
}

// jobConfigInvalid is exit 2 for a job configuration refusal: the manifest is
// valid but the run cannot proceed (an unknown job id, or a closure that does
// not resolve). It is never a silent no-op.
func jobConfigInvalid(h Host, msg string) int {
	f := h.Flags()
	stdout := h.Stdout()
	if f.JSON {
		WriteJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "job", OK: false,
			Warnings: []string{},
			Error:    &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Meta:     Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "fix the job declaration in jai_faust.yml, then re-run jai_faust job",
			}},
		})
	} else {
		fmt.Fprintf(stdout, "job: %s\n", msg)
	}
	return 2
}

// ── reporting ─────────────────────────────────────────────────────────────

func writeJobSuccess(h Host, data jobData, warnings []string) {
	f := h.Flags()
	stdout := h.Stdout()
	if f.JSON {
		WriteJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "job", OK: true,
			Data: data, Warnings: NonNil(warnings), Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return
	}
	for _, r := range data.Ran {
		line := fmt.Sprintf("job %s: %s", r.ID, r.Action)
		if r.PID != 0 {
			line += fmt.Sprintf(" (pid %d)", r.PID)
		}
		fmt.Fprintln(stdout, line)
		if data.DryRun {
			// --dry-run renders the job command with no spawn (J1).
			fmt.Fprintf(stdout, "  cmd: %s\n", r.Cmd)
		}
	}
	for _, w := range warnings {
		fmt.Fprintf(stdout, "warning: %s\n", w)
	}
}
