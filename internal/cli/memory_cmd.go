package cli

// memory implements `jai_faust memory put|get|list` (E2 of
// odd/tasks/faust-execution-halves.md, S1+S3): the first EXECUTION half of
// the declared memory surface, under the machine-grant trust model.
//
// The contract (SPEC §10.15):
//
//   - the declared `memory` surface ({backend, endpoint?, scope?,
//     ttl_seconds?}) is read from the validated manifest. No surface → exit 2
//     (config: no memory backend declared).
//   - backend `none` → documented no-op: exit 0, no I/O of any kind, for all
//     three verbs. No grant is consulted: a no-op needs no permission.
//   - backend `file` → the shipped storage backend (S3). ANY other backend
//     string → exit 2: an unimplemented backend is a config error, never a
//     silent success.
//   - grant gate: the capability `memory/<backend>` is checked through the
//     existing grant machinery (the launch precedent: the same fingerprint
//     function and the same store) BEFORE any storage I/O. No matching grant
//     → exit 5 and no file created. --dry-run needs no grant (the launch/up
//     precedent).
//   - the file backend stores one record per key as a small JSON document,
//     written through internal/atomicfs (temp + fsync + validate + rename,
//     advisory lock — invariant 3). The store root is the declared endpoint
//     when present, else <state dir>/memory/.
//   - put <key> <value> is idempotent (invariant 5): an identical put writes
//     nothing and exits 0 (changed:false). --dry-run performs no write.
//   - get <key> reads a record; a missing key is exit 3. list serves keys +
//     count; an empty store is exit 0 with an empty array, never null.
//   - get/list --dry-run follow the put pattern exactly: they print a
//     would_read faust/v1 envelope (the key, or "list"), exit 0 and perform
//     NO grant check, NO read and NO audit append (SPEC §8.7: --dry-run
//     performs no write of any kind — the audit event included).
//   - ttl_seconds is advisory data stored with the record, NEVER a reaper
//     (invariant 11: no daemon, no watcher, no background expiry).
//
// Exit codes (SPEC §4.4): 0 ok (including the none no-op and the idempotent
// put), 1 usage, 2 config_invalid (no surface, unimplemented backend, invalid
// manifest, unusable grants file), 3 not_found (missing key, missing
// manifest), 4 external_failure (storage read/write failure),
// 5 capability_not_granted / grant_expired.

import (
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/index"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/memory"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// ── data shapes ───────────────────────────────────────────────────────────

// memoryPutData is the envelope data of a put. Action is written (a fresh
// record), unchanged (the idempotent no-op: the record already holds exactly
// these bytes) or would_write (dry-run). Path is the record file the put
// wrote or would write.
type memoryPutData struct {
	Key     string `json:"key"`
	Backend string `json:"backend"`
	Action  string `json:"action"`
	Changed bool   `json:"changed"`
	DryRun  bool   `json:"dry_run,omitempty"`
	Path    string `json:"path"`
}

// memoryGetData is the envelope data of a get: the record as stored, with
// the advisory ttl_seconds when the surface declares one.
type memoryGetData struct {
	Key        string `json:"key"`
	Value      string `json:"value"`
	Backend    string `json:"backend"`
	TTLSeconds *int   `json:"ttl_seconds,omitempty"`
}

// memoryReadData is the envelope data of a dry-run read (get/list): action
// would_read, the target the read would serve (the key for get, "list" for
// list), the backend and the dry_run marker. A dry-run read performs no grant
// check, no read and no audit append (SPEC §8.7).
type memoryReadData struct {
	Key     string `json:"key"`
	Backend string `json:"backend"`
	Action  string `json:"action"`
	DryRun  bool   `json:"dry_run,omitempty"`
}

// memoryListData is the envelope data of a list: the store keys sorted, the
// count, and the backend. Keys is never null (an empty store is an empty
// array).
type memoryListData struct {
	Backend string   `json:"backend"`
	Keys    []string `json:"keys"`
	Count   int      `json:"count"`
}

// ── memory plan: manifest, surface, backend resolution ────────────────────

// memoryPlan is what the memory command resolved before any verb runs: the
// mutation context, the declared surface, and — for the file backend — the
// store root and the memory/<backend> capability. noop is true for backend
// `none`: the documented no-op exits 0 with no I/O of any kind.
type memoryPlan struct {
	ctx  *mutationCtx
	mem  *manifest.Memory
	noop bool
	root string
	cap  suite.Capability
	// policy is the audit policy resolved from the manifest (audit priority
	// 3): fail_open (the default) or fail_closed.
	policy string
}

// resolveMemoryPlan loads and validates the manifest, then resolves the
// declared memory surface and backend. It returns the exit code when the
// command must stop: 2 when the manifest declares no memory surface (a
// config error), 2 when the backend is not implemented (also a config error,
// never a silent success), 3/2 from the manifest load itself. Backend `none`
// resolves to the no-op plan (exit 0, no I/O); backend `file` resolves the
// store root and the capability.
func resolveMemoryPlan(f flags, verb string, stdout io.Writer) (*memoryPlan, int) {
	ctx, m, code := loadMutation(f, "memory "+verb, stdout)
	if code != 0 {
		return nil, code
	}
	if m.Memory == nil {
		return nil, memoryConfigInvalid(f, "memory "+verb,
			"no memory backend declared: the manifest declares no memory surface; add a `memory` section with a backend (v1 ships `file` and the `none` no-op)", stdout)
	}
	mem := m.Memory
	if mem.Backend == memory.BackendNone {
		// Documented no-op: exit 0, no I/O of any kind, no grant consulted.
		return &memoryPlan{ctx: ctx, mem: mem, noop: true, policy: auditPolicyOf(m)}, 0
	}
	if mem.Backend != memory.BackendFile {
		return nil, memoryConfigInvalid(f, "memory "+verb,
			fmt.Sprintf("unimplemented memory backend %q: jai_faust v1 ships the file backend only; an unimplemented backend is a config error, never a silent success", mem.Backend), stdout)
	}
	stateDir := f.State
	if stateDir == "" {
		stateDir = index.StateDir()
	}
	return &memoryPlan{
		ctx:    ctx,
		mem:    mem,
		root:   memory.RootDir(mem, stateDir),
		cap:    memory.Capability(mem),
		policy: auditPolicyOf(m),
	}, 0
}

// resolveMemoryCapability resolves the memory/<backend> capability for the
// manifest's declared memory surface, or nil when the surface is absent or
// the backend is the documented no-op ("none", which needs no grant). Both
// the memory command's grant gate and the grant command paths
// (--allow/--all/--add/--propose) resolve the capability through the one
// memory.Capability function, so the gate and the grant path can never
// disagree on the fingerprint.
func resolveMemoryCapability(m *manifest.Manifest) *suite.Capability {
	if m == nil || m.Memory == nil {
		return nil
	}
	if m.Memory.Backend == "" || m.Memory.Backend == memory.BackendNone {
		return nil
	}
	c := memory.Capability(m.Memory)
	return &c
}

// withMemoryCapability appends the manifest's memory/<backend> capability
// (when declared and not the "none" no-op) to a resolved capability set,
// keeping the id-sorted order suite.Resolve guarantees. The grant command
// paths use it so `jai_faust grant --allow memory/<backend>` grants exactly
// the capability the memory command's gate checks. It is idempotent:
// suite.Resolve already emits the execution capabilities, so the wrapper never
// duplicates one — it exists so the grant paths resolve the execution
// capabilities through the same one function the gate uses, whatever Resolve
// emits.
func withMemoryCapability(caps []suite.Capability, m *manifest.Manifest) []suite.Capability {
	c := resolveMemoryCapability(m)
	if c == nil {
		return caps
	}
	for _, existing := range caps {
		if existing.ID == c.ID {
			return caps
		}
	}
	caps = append(caps, *c)
	sort.Slice(caps, func(i, j int) bool { return caps[i].ID < caps[j].ID })
	return caps
}

// ── runMemory ─────────────────────────────────────────────────────────────

func runMemory(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "memory requires a verb: jai_faust memory put|get|list", "memory", stdout, stderr)
	}
	switch positional[1] {
	case "put":
		return memoryPut(f, prog, stdout, stderr, positional)
	case "get":
		return memoryGet(f, prog, stdout, stderr, positional)
	case "list":
		return memoryList(f, prog, stdout, stderr, positional)
	default:
		return usageError(prog, f, fmt.Sprintf("unknown memory verb %q: jai_faust memory put|get|list", positional[1]), "memory", stdout, stderr)
	}
}

func memoryPut(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	const cmd = "memory put"
	if len(positional) != 4 {
		return usageError(prog, f, "memory put requires a key and a value: jai_faust memory put <key> <value>", cmd, stdout, stderr)
	}
	key, value := positional[2], positional[3]
	plan, code := resolveMemoryPlan(f, "put", stdout)
	if code != 0 {
		return code
	}
	if plan.noop {
		return memoryNoop(f, cmd, plan.mem, stdout)
	}
	// Grant gate BEFORE any storage I/O (invariant 7, the launch precedent):
	// an absent, stale or expired grant exits 5 with no file created.
	// --dry-run needs no grant (the launch/up precedent).
	if !f.DryRun {
		code, gs := checkMemoryGrant(f, cmd, plan.cap, stdout)
		if code != 0 {
			// The exit-5 refusal is a decision too: one execution audit event
			// (U6, SPEC §8.7) with the real verdict. Under fail_closed a
			// failed audit write aborts with exit 4.
			if err := appendExecutionAudit(f, stderr, cmd, plan.cap, code, gs, plan.policy); err != nil {
				return auditAbortExit
			}
			return code
		}
	}
	rec := memory.Record{Key: key, Value: value, TTLSeconds: plan.mem.TTLSeconds}
	path := memory.RecordPath(plan.root, key)
	if f.DryRun {
		writeMemoryPut(f, cmd, memoryPutData{
			Key: key, Backend: plan.mem.Backend,
			Action: "would_write", Path: path, DryRun: true,
		}, stdout)
		return 0
	}
	var putCode int
	changed, err := memory.Put(plan.root, rec)
	if err != nil {
		putCode = runtimeExternal(f, cmd, fmt.Sprintf("cannot write memory record %q: %v", key, err), false, stdout)
	} else {
		action := "written"
		if !changed {
			action = "unchanged"
		}
		writeMemoryPut(f, cmd, memoryPutData{
			Key: key, Backend: plan.mem.Backend,
			Action: action, Changed: changed, Path: path,
		}, stdout)
	}
	// One execution audit event per invocation, appended AFTER the verdict is
	// decided so the recorded verdict is the real one (U6, SPEC §8.7). The
	// value itself is never logged — fingerprint and ids only. Under
	// fail_closed a failed audit write aborts with exit 4.
	if err := appendExecutionAudit(f, stderr, cmd, plan.cap, putCode, gateStateGranted, plan.policy); err != nil {
		return auditAbortExit
	}
	return putCode
}

func memoryGet(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	const cmd = "memory get"
	if len(positional) != 3 {
		return usageError(prog, f, "memory get requires a key: jai_faust memory get <key>", cmd, stdout, stderr)
	}
	key := positional[2]
	plan, code := resolveMemoryPlan(f, "get", stdout)
	if code != 0 {
		return code
	}
	if plan.noop {
		return memoryNoop(f, cmd, plan.mem, stdout)
	}
	// --dry-run: the would_read report, exactly like the put would_write — no
	// grant check, no read and no audit append (SPEC §8.7: --dry-run performs
	// no write of any kind, the audit event included).
	if f.DryRun {
		writeMemoryRead(f, cmd, memoryReadData{
			Key: key, Backend: plan.mem.Backend,
			Action: "would_read", DryRun: true,
		}, stdout)
		return 0
	}
	code, gs := checkMemoryGrant(f, cmd, plan.cap, stdout)
	if code != 0 {
		if err := appendExecutionAudit(f, stderr, cmd, plan.cap, code, gs, plan.policy); err != nil {
			return auditAbortExit
		}
		return code
	}
	rec, found, err := memory.Get(plan.root, key)
	if err != nil {
		code = runtimeExternal(f, cmd, fmt.Sprintf("cannot read memory record %q: %v", key, err), false, stdout)
		if err := appendExecutionAudit(f, stderr, cmd, plan.cap, code, gateStateGranted, plan.policy); err != nil {
			return auditAbortExit
		}
		return code
	}
	if !found {
		code = notFoundErrorExit(f, cmd, fmt.Sprintf("memory key %q not found", key), stdout)
		if err := appendExecutionAudit(f, stderr, cmd, plan.cap, code, gateStateGranted, plan.policy); err != nil {
			return auditAbortExit
		}
		return code
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: true,
			Data: memoryGetData{
				Key: rec.Key, Value: rec.Value,
				Backend: plan.mem.Backend, TTLSeconds: rec.TTLSeconds,
			},
			Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
	} else {
		fmt.Fprintln(stdout, rec.Value)
	}
	if err := appendExecutionAudit(f, stderr, cmd, plan.cap, 0, gateStateGranted, plan.policy); err != nil {
		return auditAbortExit
	}
	return 0
}

func memoryList(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	const cmd = "memory list"
	if len(positional) != 2 {
		return usageError(prog, f, "memory list takes no arguments", cmd, stdout, stderr)
	}
	plan, code := resolveMemoryPlan(f, "list", stdout)
	if code != 0 {
		return code
	}
	if plan.noop {
		return memoryNoop(f, cmd, plan.mem, stdout)
	}
	// --dry-run: the would_read report, exactly like the put would_write — no
	// grant check, no read and no audit append (SPEC §8.7: --dry-run performs
	// no write of any kind, the audit event included).
	if f.DryRun {
		writeMemoryRead(f, cmd, memoryReadData{
			Key: "list", Backend: plan.mem.Backend,
			Action: "would_read", DryRun: true,
		}, stdout)
		return 0
	}
	code, gs := checkMemoryGrant(f, cmd, plan.cap, stdout)
	if code != 0 {
		if err := appendExecutionAudit(f, stderr, cmd, plan.cap, code, gs, plan.policy); err != nil {
			return auditAbortExit
		}
		return code
	}
	recs, err := memory.List(plan.root)
	if err != nil {
		code = runtimeExternal(f, cmd, fmt.Sprintf("cannot read the memory store: %v", err), false, stdout)
		if err := appendExecutionAudit(f, stderr, cmd, plan.cap, code, gateStateGranted, plan.policy); err != nil {
			return auditAbortExit
		}
		return code
	}
	keys := make([]string, 0, len(recs))
	for _, rec := range recs {
		keys = append(keys, rec.Key)
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmd, OK: true,
			Data:     memoryListData{Backend: plan.mem.Backend, Keys: keys, Count: len(keys)},
			Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
	} else {
		for _, k := range keys {
			fmt.Fprintln(stdout, k)
		}
	}
	if err := appendExecutionAudit(f, stderr, cmd, plan.cap, 0, gateStateGranted, plan.policy); err != nil {
		return auditAbortExit
	}
	return 0
}

// ── grant gate ────────────────────────────────────────────────────────────

// checkMemoryGrant verifies the memory/<backend> capability is granted before
// any storage I/O (invariant 7, the launch precedent): the capability
// fingerprint is computed by the one memory.Capability function and compared
// against the grant store exactly the way the agents/<name> grant is. Exit 0
// when the grant is active; exit 5 (capability_not_granted, or grant_expired)
// otherwise, with no file created. The refusal names the capability and asks
// a human — never a runnable grant command in next (S28.1). It also returns
// the grant state the gate decided, so the caller can append the execution
// audit event (U6) with the real verdict; gateStateUnknown covers the
// grants-mode refusal, where no state was decided.
func checkMemoryGrant(f flags, cmdName string, cap suite.Capability, stdout io.Writer) (int, executionGrantState) {
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		var modeErr *grant.ErrGrantsMode
		if errors.As(err, &modeErr) {
			return grantsModeError(f, cmdName, modeErr, nil, stdout), gateStateUnknown
		}
		// A missing grants file is OK: no grants → exit 5 below.
	}
	switch store.State(cap.Fingerprint) {
	case grant.GrantActive:
		return 0, gateStateGranted
	case grant.GrantExpired:
		return grantExpiredExit(f, cmdName, []expiredGrantItem{
			{id: cap.ID, fingerprint: cap.Fingerprint, expiresAt: store.Expiry(cap.Fingerprint)},
		}, stdout), gateStateExpired
	default: // GrantMissing
		return memoryNotGrantedExit(f, cmdName, cap, stdout), gateStateNone
	}
}

// memoryNotGrantedExit is the exit-5 refusal for an ungranted memory
// capability (invariant 7, S28.1): the JSON refusal asks a human with the
// capability named and no runnable command; the human text carries the narrow
// grant command. The full fingerprint travels in error.details.fingerprint
// (S27.3).
func memoryNotGrantedExit(f flags, cmdName string, cap suite.Capability, stdout io.Writer) int {
	msg := fmt.Sprintf("ungranted capability: %s; nothing was read or written", cap.ID)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			// The envelope shape never varies (cli.go): a refusal carries an
			// empty warnings array, never null.
			Warnings: []string{},
			Error: &EnvelopeError{
				Code: "capability_not_granted", Message: msg, Retryable: false,
				Details: map[string]any{"fingerprint": cap.Fingerprint},
			},
			Meta: Meta{ExitCode: 5},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "a human has to grant " + cap.ID + " on this machine before `jai_faust memory` can use it",
			}},
		})
	} else {
		fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
		fmt.Fprintf(stdout, "run 'jai_faust grant --allow %s' to grant it\n", cap.ID)
	}
	return 5
}

// ── reporting ─────────────────────────────────────────────────────────────

// memoryConfigInvalid is exit 2 for a memory configuration refusal: no memory
// surface declared, or a backend jai_faust does not implement. It is never a
// silent success.
func memoryConfigInvalid(f flags, cmdName, msg string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: []string{},
			Error:    &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Meta:     Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "fix the memory declaration in jai_faust.yml, then re-run jai_faust memory",
			}},
		})
	} else {
		fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
	}
	return 2
}

// memoryNoop is the documented no-op of backend `none`: exit 0, no I/O of
// any kind, for every verb. No grant is consulted — a no-op needs no
// permission.
func memoryNoop(f flags, cmdName string, mem *manifest.Memory, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: true,
			Data:     map[string]any{"backend": mem.Backend, "action": "noop", "changed": false},
			Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	fmt.Fprintf(stdout, "%s: backend %s: documented no-op, nothing was read or written\n", cmdName, mem.Backend)
	return 0
}

func writeMemoryPut(f flags, cmdName string, data memoryPutData, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: true,
			Data: data, Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return
	}
	switch data.Action {
	case "written":
		fmt.Fprintf(stdout, "memory put: written %s -> %s\n", data.Key, data.Path)
	case "unchanged":
		fmt.Fprintf(stdout, "memory put: unchanged %s\n", data.Key)
	case "would_write":
		fmt.Fprintf(stdout, "memory put: would write %s -> %s\n", data.Key, data.Path)
	}
}

func writeMemoryRead(f flags, cmdName string, data memoryReadData, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: true,
			Data: data, Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return
	}
	switch data.Action {
	case "would_read":
		fmt.Fprintf(stdout, "%s: would read %s\n", cmdName, data.Key)
	}
}
