package runtime

// launch implements `jai_faust launch <name>` (v5 provisioning W4a of
// odd/tasks/faust-v5-provisioning.md, decisions D1/D2, S1-S5): the grant-gated
// spawn of one declared agent. It is the runtime that turns the declarative
// tooling.agents[] entries into a provisioned process:
//
//   - resolve the EFFECTIVE agent declaration (tooling.agents[].name ==
//     <name>, inheritance applied via manifest.ResolveAgentSpecs — OQ4);
//     an agent that declares no cmd after resolution, or a name the manifest
//     does not declare, is exit 2 (invalid configuration), never a silent
//     no-op (SPEC §4.3).
//   - assemble the provisioning document from the declared forms — the sorted
//     tools.allowed names, the declared context.docs paths, the prompts selected
//     at launch time, and the agent's EFFECTIVE declaration (OQ4: inheritance
//     applied) plus its spawn declaration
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
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/runtime/service"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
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
// agent's EFFECTIVE declaration (OQ4: inheritance applied) plus its spawn
// declaration (cmd verbatim, cwd and env as resolved). It is written into the
// machine state dir only and handed to the child via FAUST_PROVISIONING;
// jai_faust never writes another harness's configuration file.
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

// Launch runs one `jai_faust launch <name>` invocation against the Host.
func Launch(h Host, positional []string) int {
	f := h.Flags()
	if len(positional) < 2 {
		return h.Usage("launch requires an agent name: jai_faust launch <name>", "launch")
	}
	if len(positional) > 2 {
		return h.Usage("too many arguments: "+strings.Join(positional[2:], " "), "launch")
	}
	name := positional[1]

	ld, code := h.LoadManifest("launch")
	if code != 0 {
		return code
	}
	m := ld.Manifest

	// Resolve the declared agent (L1, OQ4): the EFFECTIVE declaration —
	// inheritance applied via manifest.ResolveAgentSpecs. An unknown name or a
	// missing cmd AFTER resolution is an invalid configuration (exit 2), never
	// a silent no-op.
	ag, ok := findAgent(m, name)
	if !ok {
		return launchConfigInvalid(h, fmt.Sprintf("agent %q is not declared in tooling.agents of %s", name, ld.ManifestPath))
	}
	if ag.Cmd == "" {
		return launchConfigInvalid(h, fmt.Sprintf("agent %q declares no cmd; launch spawns the declared cmd via sh -c (invariant 11)", name))
	}

	opts, err := runtimeOpts(f, ld.RepoRoot)
	if err != nil {
		return runtimeConfigInvalid(h, "launch", err)
	}

	// Resolve the agents/<name> capability: the grant gate and the pidfile
	// fingerprint both key on it.
	cap, code := resolveAgentCapability(h, ld, name)
	if code != 0 {
		// Fail-safe exit-5 refusal: audit it too (U6, SPEC §8.7) with the
		// capability id — no capability document resolved, so the event omits
		// the fingerprint (omitempty). Dry-run performs no write of any kind,
		// so it stays silent.
		if !f.DryRun {
			if err := h.Audit("launch", suite.Capability{ID: "agents/" + name}, code, GrantStateNone, h.AuditPolicy(m)); err != nil {
				return AuditAbortExit
			}
		}
		return code
	}

	// Grant gate BEFORE any side effect (L1, D1, invariant 7): an absent, stale
	// or expired grant exits 5 with no spawn, no pidfile and no state-dir
	// document. --dry-run needs no grant (the up precedent).
	if !f.DryRun {
		code, gs := checkAgentGrant(h, cap)
		if code != 0 {
			// The exit-5 refusal is a decision too: one execution audit event
			// with the real verdict (U6, SPEC §8.7). Under fail_closed a
			// failed audit write aborts with exit 4.
			if err := h.Audit("launch", cap, code, gs, h.AuditPolicy(m)); err != nil {
				return AuditAbortExit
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
		code := runtimeExternal(h, "launch", fmt.Sprintf("agent %s: %v", name, perr), false)
		if !f.DryRun {
			if err := h.Audit("launch", cap, code, GrantStateGranted, h.AuditPolicy(m)); err != nil {
				return AuditAbortExit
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
		writeLaunchSuccess(h, launchData{
			Path: ld.ManifestPath, Agent: name, Action: action,
			DryRun: true, Changed: false, Document: &doc,
		}, nil)
		return 0
	}

	if matching {
		// Invariant 5: a matching running agent is left alone, not restarted,
		// not duplicated.
		writeLaunchSuccess(h, launchData{
			Path: ld.ManifestPath, Agent: name, Action: "already_running",
			PID: pf.PID, Fingerprint: cap.Fingerprint, Provisioning: provPath,
			Changed: false, Document: &doc,
		}, nil)
		if err := h.Audit("launch", cap, 0, GrantStateGranted, h.AuditPolicy(m)); err != nil {
			return AuditAbortExit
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
		code := runtimeExternal(h, "launch", fmt.Sprintf("agent %s: cannot encode provisioning document: %v", name, err), false)
		if err := h.Audit("launch", cap, code, GrantStateGranted, h.AuditPolicy(m)); err != nil {
			return AuditAbortExit
		}
		return code
	}
	docBytes = append(docBytes, '\n')
	if err := service.WriteAgentProvisioning(opts.StateDir, key, docBytes); err != nil {
		code := runtimeExternal(h, "launch", fmt.Sprintf("agent %s: cannot write provisioning document: %v", name, err), false)
		if err := h.Audit("launch", cap, code, GrantStateGranted, h.AuditPolicy(m)); err != nil {
			return AuditAbortExit
		}
		return code
	}

	hnd, serr := service.StartAgent(ag, opts, cap.Fingerprint, provPath)
	if serr != nil {
		// No orphan and no leftover state: drop any pidfile and the
		// provisioning document before reporting the failure.
		service.AgentRemovePidFile(opts.StateDir, key)
		service.RemoveAgentProvisioning(opts.StateDir, key)
		code := runtimeExternal(h, "launch", fmt.Sprintf("agent %s: %v", name, serr), false)
		if err := h.Audit("launch", cap, code, GrantStateGranted, h.AuditPolicy(m)); err != nil {
			return AuditAbortExit
		}
		return code
	}

	writeLaunchSuccess(h, launchData{
		Path: ld.ManifestPath, Agent: name, Action: "started",
		PID: hnd.PID, Fingerprint: cap.Fingerprint, Provisioning: provPath,
		Changed: true, Document: &doc,
	}, warnings)
	// One execution audit event per invocation, appended AFTER the verdict is
	// decided so the recorded verdict is the real one (U6, SPEC §8.7). The
	// agent cmd and env are never logged — fingerprint and ids only. Under
	// fail_closed a failed audit write aborts with exit 4.
	if err := h.Audit("launch", cap, 0, GrantStateGranted, h.AuditPolicy(m)); err != nil {
		return AuditAbortExit
	}
	return 0
}

// findAgent resolves the EFFECTIVE declaration of tooling.agents[].name ==
// name (OQ4: launch is the activation surface — inheritance is applied here,
// via manifest.ResolveAgentSpecs, before anything else reads the declaration).
// A name the manifest does not declare is not found; the caller turns that —
// and a missing cmd AFTER resolution — into exit 2 (invalid configuration),
// never a silent no-op.
func findAgent(m *manifest.Manifest, name string) (manifest.AgentDecl, bool) {
	if m.Tooling == nil {
		return manifest.AgentDecl{}, false
	}
	resolved, issues := manifest.ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) > 0 {
		// Unreachable for a validated manifest: decode-time validation already
		// refuses unknown parents, cycles, over-deep chains and duplicate names
		// (agent_inherit_* / agent_name_dup, exit 2). Fail closed as not-found
		// rather than launch on a partially resolved declaration.
		return manifest.AgentDecl{}, false
	}
	for _, ag := range resolved {
		if ag.Name == name {
			return ag, true
		}
	}
	return manifest.AgentDecl{}, false
}

// resolveAgentCapability resolves the agents/<name> capability for the named
// agent. suite.Resolve emits one capability per declared agent, so the lookup
// always succeeds for a declared agent; the fail-safe exit 5 keeps the gate
// closed if it ever does not.
func resolveAgentCapability(h Host, ld *Loaded, name string) (suite.Capability, int) {
	caps := suite.Resolve(ld.Manifest, ld.RepoRoot)
	for _, c := range caps {
		if c.ID == "agents/"+name {
			return c, 0
		}
	}
	return suite.Capability{}, capabilityNotGrantedExit(h, "agents/"+name, "")
}

// checkAgentGrant verifies the agents/<name> capability is granted before any
// side effect (L1, D1, invariant 7). Exit 0 when the grant is active; exit 5
// (capability_not_granted, or grant_expired) otherwise, with no spawn, no
// pidfile and no state-dir document. The refusal names the capability and asks
// a human — never a runnable grant command in next (S28.1). It also returns
// the grant state the gate decided, so the caller can append the execution
// audit event (U6) with the real verdict; GrantStateUnknown covers the
// grants-mode refusal, where no state was decided.
func checkAgentGrant(h Host, cap suite.Capability) (int, GrantState) {
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		// A grants file the machine cannot load is a config error (exit 2),
		// never a silent "no grants" (exit 5): the same config-invalid path
		// plan serves (finding 2.4). A missing file loads clean and keeps the
		// exit-5 path below.
		return grantsLoadRefusal(h, "launch", err), GrantStateUnknown
	}
	switch store.State(cap.Fingerprint) {
	case grant.GrantActive:
		return 0, GrantStateGranted
	case grant.GrantExpired:
		return h.GrantExpiredExit("launch", []ExpiredGrantItem{
			{ID: cap.ID, Fingerprint: cap.Fingerprint, ExpiresAt: store.Expiry(cap.Fingerprint)},
		}), GrantStateExpired
	default: // GrantMissing
		return capabilityNotGrantedExit(h, cap.ID, cap.Fingerprint), GrantStateNone
	}
}

// capabilityNotGrantedExit is the exit-5 refusal for an ungranted capability
// (invariant 7, S28.1): the JSON refusal asks a human with the capability named
// and no runnable command, and the human text carries the narrow grant command.
func capabilityNotGrantedExit(h Host, id, fingerprint string) int {
	f := h.Flags()
	stdout := h.Stdout()
	msg := fmt.Sprintf("ungranted capability: %s; nothing was spawned", id)
	details := map[string]any{}
	if fingerprint != "" {
		details["fingerprint"] = fingerprint
	}
	if f.JSON {
		WriteJSON(stdout, Envelope{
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
func launchConfigInvalid(h Host, msg string) int {
	f := h.Flags()
	stdout := h.Stdout()
	if f.JSON {
		WriteJSON(stdout, Envelope{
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
// W4a). The agent declaration members are the EFFECTIVE declaration (OQ4:
// inheritance already applied by findAgent):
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
//   - the agent's effective declaration (name/why/when) and its spawn
//     declaration (cmd verbatim, cwd and env as resolved).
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

func writeLaunchSuccess(h Host, data launchData, warnings []string) {
	f := h.Flags()
	stdout := h.Stdout()
	if f.JSON {
		WriteJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "launch", OK: true,
			Data: data, Warnings: NonNil(warnings), Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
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
