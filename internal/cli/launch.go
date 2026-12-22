package cli

// launch implements `jai_faust launch <name>` (v5 provisioning W4a of
// odd/tasks/faust-v5-provisioning.md, decisions D1/D2, S1-S5): the grant-gated
// spawn of one declared agent. It is the runtime that turns the declarative
// tooling.agents[] entries into a provisioned process:
//
//   - resolve tooling.agents[].name == <name>; an agent that declares no cmd, or
//     a name the manifest does not declare, is exit 2 (invalid configuration),
//     never a silent no-op (SPEC §4.3).
//   - assemble the provisioning document from the declared forms — the sorted
//     tools.allowed names, the declared context.docs paths, the prompts selected
//     at launch time, and the agent's own declaration plus its spawn declaration
//     — and spawn the declared cmd via sh -c (invariant 11) in the declared cwd
//     with the whitelisted env.
//   - gate on the agents/<name> capability grant BEFORE any side effect: an
//     absent, stale or expired grant exits 5 with no spawn, no pidfile, no
//     state-dir document and no runnable grant text in next (S28.1). --dry-run
//     needs no grant (the up precedent).
//   - write the provisioning document into the machine state dir only and hand
//     its path to the child via FAUST_PROVISIONING (L2). Faust never writes
//     another harness's configuration file and performs no ${VAR} expansion,
//     eval or shell metaprogramming of its own.
//   - track the spawned process by pidfile plus command fingerprint, following
//     up (L3, invariant 5): a second launch whose recorded fingerprint matches
//     the declaration is a no-op with exit 0 that spawns nothing; a changed
//     declaration changes the agents/<name> fingerprint, so the next launch is
//     refused (exit 5) until the human grants the new set (fail-closed drift).
//
// Exit codes (SPEC §4.4): 0 ok (including the idempotent no-op), 1 usage,
// 2 config_invalid (invalid manifest, unknown agent, agent without cmd),
// 4 external_failure (spawn failure), 5 capability_not_granted / grant_expired.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/internal/grant"
	"github.com/Javi3Code/jai_faust/internal/manifest"
	"github.com/Javi3Code/jai_faust/internal/service"
	"github.com/Javi3Code/jai_faust/internal/suite"
)

// ── data shapes ───────────────────────────────────────────────────────────

// launchPromptDoc is one prompt selected into the provisioning document. The
// declared id, when, triggers and the optional match mode (harness-major
// T1: substring — the default and the absent value — regex or glob) ride as
// declared metadata (the parent's W4a decision); text is the prompt body the
// launched agent receives.
type launchPromptDoc struct {
	ID       string   `json:"id"`
	When     string   `json:"when"`
	Triggers []string `json:"triggers"`
	Match    string   `json:"match,omitempty"`
	Text     string   `json:"text"`
}

// launchDocument is the provisioning document jai_faust assembles for the agent it
// launches (L2): the declared forms only — the sorted tools allowlist, the
// declared context.docs paths, the launch-time prompt selection, and the
// agent's own declaration plus its spawn declaration (cmd verbatim, cwd and env
// as declared). It is written into the machine state dir only and handed to the
// child via FAUST_PROVISIONING; jai_faust never writes another harness's
// configuration file.
type launchDocument struct {
	Agent   string            `json:"agent"`
	Why     string            `json:"why"`
	When    string            `json:"when"`
	Tools   []string          `json:"tools"`
	Paths   []string          `json:"paths"`
	Prompts []launchPromptDoc `json:"prompts"`
	Cmd     string            `json:"cmd"`
	Cwd     string            `json:"cwd"`
	Env     map[string]string `json:"env"`
}

// launchData is the envelope data of a launch. Action is started (a fresh
// spawn), already_running (the idempotent no-op), would_start /
// would_be_left_alone (dry-run). Document is the assembled provisioning
// document; Provisioning is the state-dir path it was written to (omitted under
// --dry-run, which writes nothing).
type launchData struct {
	Path         string          `json:"path"`
	Agent        string          `json:"agent"`
	Action       string          `json:"action"`
	PID          int             `json:"pid,omitempty"`
	Fingerprint  string          `json:"fingerprint,omitempty"`
	Provisioning string          `json:"provisioning_path,omitempty"`
	DryRun       bool            `json:"dry_run,omitempty"`
	Changed      bool            `json:"changed"`
	Document     *launchDocument `json:"document,omitempty"`
}

// ── launch ────────────────────────────────────────────────────────────────

func runLaunch(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "launch requires an agent name: jai_faust launch <name>", "launch", stdout, stderr)
	}
	if len(positional) > 2 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[2:], " "), "launch", stdout, stderr)
	}
	name := positional[1]

	ctx, m, code := loadMutation(f, "launch", stdout)
	if code != 0 {
		return code
	}

	// Resolve the declared agent (L1). An unknown name or a missing cmd is an
	// invalid configuration (exit 2), never a silent no-op.
	ag, ok := findAgent(m, name)
	if !ok {
		return launchConfigInvalid(f, fmt.Sprintf("agent %q is not declared in tooling.agents of %s", name, ctx.mp), stdout)
	}
	if ag.Cmd == "" {
		return launchConfigInvalid(f, fmt.Sprintf("agent %q declares no cmd; launch spawns the declared cmd via sh -c (invariant 11)", name), stdout)
	}

	opts, err := runtimeOpts(f, ctx.repoRoot)
	if err != nil {
		return runtimeConfigInvalid(f, "launch", err, stdout)
	}

	// Resolve the agents/<name> capability: the grant gate and the pidfile
	// fingerprint both key on it.
	cap, code := resolveAgentCapability(f, ctx, m, name, stdout)
	if code != 0 {
		// Fail-safe exit-5 refusal: audit it too (U6, SPEC §8.7) with the
		// capability id — no capability document resolved, so the event omits
		// the fingerprint (omitempty). Dry-run performs no write of any kind,
		// so it stays silent.
		if !f.DryRun {
			if err := appendExecutionAudit(f, stderr, "launch", suite.Capability{ID: "agents/" + name}, code, gateStateNone, auditPolicyOf(m)); err != nil {
				return auditAbortExit
			}
		}
		return code
	}

	// Grant gate BEFORE any side effect (L1, D1, invariant 7): an absent, stale
	// or expired grant exits 5 with no spawn, no pidfile and no state-dir
	// document. --dry-run needs no grant (the up precedent).
	if !f.DryRun {
		code, gs := checkAgentGrant(f, cap, stdout)
		if code != 0 {
			// The exit-5 refusal is a decision too: one execution audit event
			// with the real verdict (U6, SPEC §8.7). Under fail_closed a
			// failed audit write aborts with exit 4.
			if err := appendExecutionAudit(f, stderr, "launch", cap, code, gs, auditPolicyOf(m)); err != nil {
				return auditAbortExit
			}
			return code
		}
	}

	// Assemble the provisioning document from the declared forms and the
	// launch-time prompt selection.
	doc := assembleProvisioningDocument(m, ag, f.Task, f.HasTask)

	key := service.AgentKey(opts.RepoRoot, name)
	provPath := service.AgentProvisioningPath(opts.StateDir, key)

	// Idempotency (L3, the up precedent, invariant 5): read the pidfile. A
	// matching live process is a no-op; a dead pidfile is a stale handle.
	pf, perr := service.AgentReadPidFile(opts.StateDir, key)
	if perr != nil {
		code := runtimeExternal(f, "launch", fmt.Sprintf("agent %s: %v", name, perr), false, stdout)
		if !f.DryRun {
			if err := appendExecutionAudit(f, stderr, "launch", cap, code, gateStateGranted, auditPolicyOf(m)); err != nil {
				return auditAbortExit
			}
		}
		return code
	}
	matching := pf != nil && service.Alive(pf.PID) && pf.Fingerprint == cap.Fingerprint

	if f.DryRun {
		action := "would_start"
		if matching {
			action = "would_be_left_alone"
		}
		writeLaunchSuccess(f, launchData{
			Path: ctx.mp, Agent: name, Action: action,
			DryRun: true, Changed: false, Document: &doc,
		}, nil, stdout)
		return 0
	}

	if matching {
		// Invariant 5: a matching running agent is left alone, not restarted,
		// not duplicated.
		writeLaunchSuccess(f, launchData{
			Path: ctx.mp, Agent: name, Action: "already_running",
			PID: pf.PID, Fingerprint: cap.Fingerprint, Provisioning: provPath,
			Changed: false, Document: &doc,
		}, nil, stdout)
		if err := appendExecutionAudit(f, stderr, "launch", cap, 0, gateStateGranted, auditPolicyOf(m)); err != nil {
			return auditAbortExit
		}
		return 0
	}

	var warnings []string
	if pf != nil {
		if !service.Alive(pf.PID) {
			// Stale handle: the process is gone, drop the pidfile and proceed.
			service.AgentRemovePidFile(opts.StateDir, key)
		} else {
			// A live old child whose fingerprint differs from the declaration.
			// The grant gate above refused this launch unless the human
			// re-granted the new fingerprint; being here means the new
			// fingerprint IS granted, so the new declaration takes effect. The
			// old child is left running — jai_faust never signals a pid whose
			// fingerprint does not match (pid reuse protection) — and reported.
			warnings = append(warnings, fmt.Sprintf(
				"agent %s: running process pid %d has a different command fingerprint and was not signalled (pid reuse protection); terminate it manually if it is still wanted",
				name, pf.PID))
		}
	}

	// Write the provisioning document into the state dir (L2), then spawn.
	docBytes, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		code := runtimeExternal(f, "launch", fmt.Sprintf("agent %s: cannot encode provisioning document: %v", name, err), false, stdout)
		if err := appendExecutionAudit(f, stderr, "launch", cap, code, gateStateGranted, auditPolicyOf(m)); err != nil {
			return auditAbortExit
		}
		return code
	}
	docBytes = append(docBytes, '\n')
	if err := service.WriteAgentProvisioning(opts.StateDir, key, docBytes); err != nil {
		code := runtimeExternal(f, "launch", fmt.Sprintf("agent %s: cannot write provisioning document: %v", name, err), false, stdout)
		if err := appendExecutionAudit(f, stderr, "launch", cap, code, gateStateGranted, auditPolicyOf(m)); err != nil {
			return auditAbortExit
		}
		return code
	}

	h, serr := service.StartAgent(ag, opts, cap.Fingerprint, provPath)
	if serr != nil {
		// No orphan and no leftover state: drop any pidfile and the
		// provisioning document before reporting the failure.
		service.AgentRemovePidFile(opts.StateDir, key)
		service.RemoveAgentProvisioning(opts.StateDir, key)
		code := runtimeExternal(f, "launch", fmt.Sprintf("agent %s: %v", name, serr), false, stdout)
		if err := appendExecutionAudit(f, stderr, "launch", cap, code, gateStateGranted, auditPolicyOf(m)); err != nil {
			return auditAbortExit
		}
		return code
	}

	writeLaunchSuccess(f, launchData{
		Path: ctx.mp, Agent: name, Action: "started",
		PID: h.PID, Fingerprint: cap.Fingerprint, Provisioning: provPath,
		Changed: true, Document: &doc,
	}, warnings, stdout)
	// One execution audit event per invocation, appended AFTER the verdict is
	// decided so the recorded verdict is the real one (U6, SPEC §8.7). The
	// agent cmd and env are never logged — fingerprint and ids only. Under
	// fail_closed a failed audit write aborts with exit 4.
	if err := appendExecutionAudit(f, stderr, "launch", cap, 0, gateStateGranted, auditPolicyOf(m)); err != nil {
		return auditAbortExit
	}
	return 0
}

// findAgent resolves tooling.agents[].name == name.
func findAgent(m *manifest.Manifest, name string) (manifest.AgentDecl, bool) {
	if m.Tooling != nil {
		for _, ag := range m.Tooling.Agents {
			if ag.Name == name {
				return ag, true
			}
		}
	}
	return manifest.AgentDecl{}, false
}

// resolveAgentCapability resolves the agents/<name> capability for the named
// agent. suite.Resolve emits one capability per declared agent, so the lookup
// always succeeds for a declared agent; the fail-safe exit 5 keeps the gate
// closed if it ever does not.
func resolveAgentCapability(f flags, ctx *mutationCtx, m *manifest.Manifest, name string, stdout io.Writer) (suite.Capability, int) {
	caps := suite.Resolve(m, ctx.repoRoot)
	for _, c := range caps {
		if c.ID == "agents/"+name {
			return c, 0
		}
	}
	return suite.Capability{}, capabilityNotGrantedExit(f, "agents/"+name, "", stdout)
}

// checkAgentGrant verifies the agents/<name> capability is granted before any
// side effect (L1, D1, invariant 7). Exit 0 when the grant is active; exit 5
// (capability_not_granted, or grant_expired) otherwise, with no spawn, no
// pidfile and no state-dir document. The refusal names the capability and asks
// a human — never a runnable grant command in next (S28.1). It also returns
// the grant state the gate decided, so the caller can append the execution
// audit event (U6) with the real verdict; gateStateUnknown covers the
// grants-mode refusal, where no state was decided.
func checkAgentGrant(f flags, cap suite.Capability, stdout io.Writer) (int, executionGrantState) {
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		var modeErr *grant.ErrGrantsMode
		if errors.As(err, &modeErr) {
			return grantsModeError(f, "launch", modeErr, nil, stdout), gateStateUnknown
		}
		// A missing grants file is OK: no grants → exit 5 below.
	}
	switch store.State(cap.Fingerprint) {
	case grant.GrantActive:
		return 0, gateStateGranted
	case grant.GrantExpired:
		return grantExpiredExit(f, "launch", []expiredGrantItem{
			{id: cap.ID, fingerprint: cap.Fingerprint, expiresAt: store.Expiry(cap.Fingerprint)},
		}, stdout), gateStateExpired
	default: // GrantMissing
		return capabilityNotGrantedExit(f, cap.ID, cap.Fingerprint, stdout), gateStateNone
	}
}

// capabilityNotGrantedExit is the exit-5 refusal for an ungranted capability
// (invariant 7, S28.1): the JSON refusal asks a human with the capability named
// and no runnable command, and the human text carries the narrow grant command.
func capabilityNotGrantedExit(f flags, id, fingerprint string, stdout io.Writer) int {
	msg := fmt.Sprintf("ungranted capability: %s; nothing was spawned", id)
	details := map[string]any{}
	if fingerprint != "" {
		details["fingerprint"] = fingerprint
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "launch", OK: false,
			// The envelope shape never varies (cli.go): a refusal carries an
			// empty warnings array, never null.
			Warnings: []string{},
			Error:    &EnvelopeError{Code: "capability_not_granted", Message: msg, Retryable: false, Details: details},
			Meta:     Meta{ExitCode: 5},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "a human has to grant " + id + " on this machine before `jai_faust launch` can run it",
			}},
		})
	} else {
		fmt.Fprintf(stdout, "launch: %s\n", msg)
		fmt.Fprintf(stdout, "run 'jai_faust grant --allow %s' to grant it\n", id)
	}
	return 5
}

// launchConfigInvalid is exit 2 for a launch configuration refusal: the manifest
// is valid but the launch cannot proceed (an unknown agent name, or an agent
// that declares no cmd). It is never a silent no-op.
func launchConfigInvalid(f flags, msg string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "launch", OK: false,
			Warnings: []string{},
			Error:    &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Meta:     Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "fix the agent declaration in jai_faust.yml, then re-run jai_faust launch",
			}},
		})
	} else {
		fmt.Fprintf(stdout, "launch: %s\n", msg)
	}
	return 2
}

// ── provisioning document assembly ────────────────────────────────────────

// assembleProvisioningDocument builds the provisioning document from the
// declared forms (L1) and the launch-time prompt selection (parent decision D,
// W4a):
//
//   - tools: the sorted names of the declared tools.allowed;
//   - paths: the declared context.docs in declaration order;
//   - prompts: every prompt with when==always; the when==task_match prompts
//     whose triggers match the task string under the prompt's match mode
//     (manifest.TriggerMatches — harness-major T1: substring, the default
//     and the absent value, is the same lowercase-substring rule context.
//     tasks triggers use; regex and glob match verbatim), selected only
//     when --task is supplied; the when==check_failed prompts are excluded
//     — that is the check-failure remediation surface, not a launch input.
//     Triggers, match and when ride as declared metadata;
//   - the agent's own declaration (name/why/when) and its spawn declaration
//     (cmd verbatim, cwd and env as declared).
//
// Without --task only the always prompts are selected.
func assembleProvisioningDocument(m *manifest.Manifest, ag manifest.AgentDecl, task string, hasTask bool) launchDocument {
	tools := []string{}
	if m.Tools != nil {
		tools = make([]string, 0, len(m.Tools.Allowed))
		for _, e := range m.Tools.Allowed {
			tools = append(tools, e.Name)
		}
		sort.Strings(tools)
	}
	paths := []string{}
	if m.Context != nil {
		paths = append(paths, m.Context.Docs...)
	}
	prompts := []launchPromptDoc{}
	for _, p := range m.Prompts {
		switch p.When {
		case "always":
			prompts = append(prompts, launchPromptDoc{
				ID: p.ID, When: p.When, Triggers: append([]string{}, p.Triggers...), Match: p.Match, Text: p.Text,
			})
		case "task_match":
			if hasTask && promptTriggersMatch(p.Match, p.Triggers, task) {
				prompts = append(prompts, launchPromptDoc{
					ID: p.ID, When: p.When, Triggers: append([]string{}, p.Triggers...), Match: p.Match, Text: p.Text,
				})
			}
		}
		// when==check_failed is the check-failure remediation surface: it is
		// never selected into a launch document.
	}
	env := ag.Env
	if env == nil {
		env = map[string]string{}
	}
	return launchDocument{
		Agent:   ag.Name,
		Why:     ag.Why,
		When:    ag.When,
		Tools:   tools,
		Paths:   paths,
		Prompts: prompts,
		Cmd:     ag.Cmd,
		Cwd:     ag.Cwd,
		Env:     env,
	}
}

// promptTriggersMatch reports whether any trigger of the entry matches the
// task string under the entry's match mode — the one deterministic matching
// rule every surface uses (manifest.TriggerMatches): substring (the default
// and the absent value — lowercase substrings, both sides lowercased at
// match time, the rule the context.tasks triggers use), regex (RE2 pattern
// against the task verbatim) or glob (filepath.Match against the whole task
// verbatim).
func promptTriggersMatch(match string, triggers []string, task string) bool {
	return manifest.TriggerMatches(match, triggers, task)
}

// ── reporting ─────────────────────────────────────────────────────────────

func writeLaunchSuccess(f flags, data launchData, warnings []string, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "launch", OK: true,
			Data: data, Warnings: nonNil(warnings), Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return
	}
	switch data.Action {
	case "started":
		fmt.Fprintf(stdout, "agent %s: started (pid %d)\n", data.Agent, data.PID)
	case "already_running":
		fmt.Fprintf(stdout, "agent %s: already_running (pid %d)\n", data.Agent, data.PID)
	case "would_start":
		fmt.Fprintf(stdout, "agent %s: would_start\n", data.Agent)
	case "would_be_left_alone":
		fmt.Fprintf(stdout, "agent %s: would_be_left_alone\n", data.Agent)
	}
	for _, w := range warnings {
		fmt.Fprintf(stdout, "warning: %s\n", w)
	}
	if data.DryRun && data.Document != nil {
		renderProvisioningText(stdout, *data.Document)
	}
	if data.Provisioning != "" && !data.DryRun {
		fmt.Fprintf(stdout, "provisioning: %s\n", data.Provisioning)
	}
}

// renderProvisioningText prints the provisioning document in text mode (dry-run
// renders it without spawning). Deterministic: declaration order, no timestamps.
func renderProvisioningText(w io.Writer, doc launchDocument) {
	fmt.Fprintf(w, "provisioning document for agent %s:\n", doc.Agent)
	tools := "none"
	if len(doc.Tools) > 0 {
		tools = strings.Join(doc.Tools, ", ")
	}
	fmt.Fprintf(w, "  tools: %s\n", tools)
	paths := "none"
	if len(doc.Paths) > 0 {
		paths = strings.Join(doc.Paths, ", ")
	}
	fmt.Fprintf(w, "  paths: %s\n", paths)
	fmt.Fprintf(w, "  prompts: %d\n", len(doc.Prompts))
	for _, p := range doc.Prompts {
		fmt.Fprintf(w, "    - %s (when: %s) triggers: %s\n", p.ID, p.When, strings.Join(p.Triggers, ", "))
	}
}
