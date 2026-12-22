package cli

// session implements `jai_faust session [path] [--parent <dir>]`: the thin
// read-only CLI surface over the session/ integration layer (the decoupled
// integration library of odd/tasks/faust-session-config.md). It resolves the
// session document for the repository at [path] (default cwd) with the
// optional --parent manifest — per section the nearest wins, absent sections
// fall back to the parent, every section carries its provenance, and every
// grant status is computed from the grant store — and serves it.
//
// It is a pure read (invariant 9): no writes, no spawns, no network. The
// output is deterministic: the library keeps declaration order, capabilities
// are sorted by id and no timestamp ever appears, so two runs against the
// same inputs are byte-identical.
//
// Exit codes come from the existing six (SPEC §4.4): 0 ok, 1 usage,
// 2 config_invalid (an invalid nearest manifest, an unusable grants file, or
// a --parent whose manifest is missing or invalid), 3 not_found (no
// jai_faust.yml at [path]). No other code is reachable.
//
// Text mode (no --json) prints a compact deterministic rendering — the
// session/parent/rules/tools/subagents/prompts/capabilities/contract_generation
// lines — documented in the help text; --json serves the resolved Session
// document as exactly one faust/v1 envelope whose data carries it.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/jai_faust/internal/manifest"
	"github.com/Javi3Code/jai_faust/session"
)

// runSession resolves the session document and serves it. positional holds
// at most one path (the repository root; default: the working directory).
func runSession(f flags, prog string, positional []string, stdout, stderr io.Writer) int {
	repoRoot, err := os.Getwd()
	if err != nil {
		return usageError(prog, f, "cannot determine the working directory: "+err.Error(), "session", stdout, stderr)
	}
	if len(positional) > 0 {
		p := positional[0]
		fi, serr := os.Stat(p)
		if serr != nil || !fi.IsDir() {
			return usageError(prog, f, fmt.Sprintf("session expects a repository directory, got %q", p), "session", stdout, stderr)
		}
		repoRoot = p
	}

	// Fail-closed classification before the library call: a missing nearest
	// manifest is not_found (3), the same verdict every core read surface
	// serves; a --parent whose manifest is missing is config_invalid (2) —
	// the parent is an explicit input the caller named, and the nearest repo
	// exists.
	manifestPath := filepath.Join(repoRoot, session.ManifestFileName)
	if _, err := os.Stat(manifestPath); err != nil {
		return sessionFailure(f, "not_found", fmt.Sprintf("jai_faust.yml not found at %s", manifestPath), manifestPath, 3,
			[]NextEntry{{
				By:          "user",
				Command:     strPtr("jai_faust init"),
				Description: "create jai_faust.yml at the repository root",
			}}, stdout)
	}
	if f.Parent != "" {
		parentManifest := filepath.Join(f.Parent, session.ManifestFileName)
		if _, err := os.Stat(parentManifest); err != nil {
			return sessionFailure(f, "config_invalid",
				fmt.Sprintf("jai_faust.yml not found at %s (--parent)", parentManifest), parentManifest, 2,
				[]NextEntry{{
					By:          "user",
					Command:     nil,
					Description: "point --parent at a repository root that declares jai_faust.yml",
				}}, stdout)
		}
	}

	s, err := session.Resolve(session.Options{RepoRoot: repoRoot, ParentRoot: f.Parent})
	if err != nil {
		// An invalid manifest, an unreadable manifest or an unusable grants
		// file: config_invalid (2), the same class every core reader serves.
		return sessionConfigInvalidFailure(f, err.Error(), manifestPath, manifestViolationNext(), stdout)
	}

	// U7: the additive budgets group rides from the NEAREST manifest only —
	// a per-manifest declaration that does not compose across --parent.
	// Read-only: the file was just decoded successfully by Resolve; the
	// re-read is a second look at the same bytes, never a new authority.
	// Fail-closed (mirrors the R1-003 hooks fix): an unreadable or invalid
	// manifest on the re-read is config_invalid (2), never a silent nil that
	// omits the key with no warning; the absence floor for a genuinely
	// budget-free manifest is kept.
	budgets, budgetsCode := nearestManifestBudgets(f, manifestPath, stdout)
	if budgetsCode != 0 {
		return budgetsCode
	}
	// harness-major T2: the additive hooks surface rides the same way — from
	// the NEAREST manifest only, a per-manifest declaration that does not
	// compose across --parent, omitted when the manifest declares no hooks.
	// Fail-closed (R1-003): an unreadable or invalid manifest on the re-read
	// is config_invalid (2), never a silent nil that omits the key with no
	// warning; the absence floor for a genuinely hook-free manifest is kept.
	hooks, hooksCode := nearestManifestHooks(f, manifestPath, stdout)
	if hooksCode != 0 {
		return hooksCode
	}
	// harness-major T3: the additive harness surface rides the same way —
	// from the NEAREST manifest only, a per-manifest declaration that does
	// not compose across --parent, omitted when the manifest declares no
	// stages. Fail-closed (R1-003): an unreadable or invalid manifest on the
	// re-read is config_invalid (2), never a silent nil that omits the key
	// with no warning; the absence floor for a genuinely stage-free manifest
	// is kept.
	harness, harnessCode := nearestManifestHarness(f, manifestPath, stdout)
	if harnessCode != 0 {
		return harnessCode
	}
	// harness-major T5: the additive acp connector surface rides the same
	// way — from the NEAREST manifest only, a per-manifest declaration that
	// does not compose across --parent, omitted when the manifest declares no
	// surface. Fail-closed (R1-003): an unreadable or invalid manifest on the
	// re-read is config_invalid (2), never a silent nil that omits the key
	// with no warning; the absence floor for a genuinely surface-free manifest
	// is kept.
	acp, acpCode := nearestManifestACP(f, manifestPath, stdout)
	if acpCode != 0 {
		return acpCode
	}
	// harness-major T6: the additive memory protocol surface rides the same
	// way — from the NEAREST manifest only, a per-manifest declaration that
	// does not compose across --parent, omitted when the manifest declares no
	// surface. Fail-closed (R1-003): an unreadable or invalid manifest on the
	// re-read is config_invalid (2), never a silent nil that omits the key
	// with no warning; the absence floor for a genuinely surface-free manifest
	// is kept.
	memory, memoryCode := nearestManifestMemory(f, manifestPath, stdout)
	if memoryCode != 0 {
		return memoryCode
	}
	// U4: the additive restrict-only agent profile surface rides the same
	// way — from the NEAREST manifest only, a per-manifest declaration that
	// does not compose across --parent, omitted when the manifest declares no
	// surface (or an empty one). Fail-closed (R1-003): an unreadable or
	// invalid manifest on the re-read is config_invalid (2), never a silent
	// nil that omits the key with no warning; the absence floor for a
	// genuinely surface-free manifest is kept.
	agentProfile, agentProfileCode := nearestManifestAgentProfile(f, manifestPath, stdout)
	if agentProfileCode != 0 {
		return agentProfileCode
	}

	// faust-audit-backlog T2 (S2): the additive --task flag embeds the
	// task_slice object next to the session document. The route comes from
	// the nearest manifest's context.tasks — the same manifest session.Resolve
	// just decoded successfully, re-read through the same manifest.Parse so
	// the route selection runs on exactly the document the session was
	// composed from. Read-only: no spawn, no network, no write.
	if f.HasTask {
		slice, code := sessionTaskSliceFor(f, s, manifestPath, stdout)
		if code != 0 {
			return code
		}
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema:   "faust/v1",
				Command:  "session",
				OK:       true,
				Data:     sessionTaskData{Session: s, TaskSlice: slice, Budgets: budgets, Hooks: hooks, Harness: harness, ACP: acp, Memory: memory, AgentProfile: agentProfile},
				Warnings: []string{},
				Error:    nil,
				Meta:     Meta{ExitCode: 0},
				Next:     []NextEntry{},
			})
			return 0
		}
		fmt.Fprintf(stdout, "session: %s\n", s.RepoRoot)
		if s.ParentRoot != "" {
			fmt.Fprintf(stdout, "parent: %s\n", s.ParentRoot)
		} else {
			fmt.Fprint(stdout, "parent: -\n")
		}
		fmt.Fprintf(stdout, "task: %s\n", f.Task)
		fmt.Fprint(stdout, slice.Content)
		fmt.Fprintf(stdout, "tokens_estimate: %d budget_tokens: %d over_budget: %t truncated: %t\n",
			slice.TokensEstimate, slice.BudgetTokens, slice.OverBudget, slice.Truncated)
		if slice.Truncated {
			fmt.Fprintf(stdout, "[truncated: slice exceeded the %d-token budget]\n", slice.BudgetTokens)
		}
		return 0
	}

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "session",
			OK:       true,
			Data:     sessionNearestData{Session: s, Budgets: budgets, Hooks: hooks, Harness: harness, ACP: acp, Memory: memory, AgentProfile: agentProfile},
			Warnings: []string{},
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}
	fmt.Fprint(stdout, renderSessionText(s, budgets, hooks, harness, acp, memory, agentProfile))
	return 0
}

// sessionBudgets is the JSON face of the budgets group (U7): declarative
// knowledge like tools — never enforced, never an activation surface. Only
// the declared members ride; an absent member means unlimited for that
// dimension and its key is omitted (the additive-field convention).
type sessionBudgets struct {
	MaxTokens      *int `json:"max_tokens,omitempty"`
	MaxCommands    *int `json:"max_commands,omitempty"`
	MaxWallSeconds *int `json:"max_wall_seconds,omitempty"`
	MaxWritesBytes *int `json:"max_writes_bytes,omitempty"`
}

// sessionNearestData is the --json data of `session --json`: the resolved
// Session document with the additive nearest-manifest-only groups riding
// after it when the nearest manifest declares them (U7 budgets, harness-major
// T2 hooks, harness-major T3 harness, harness-major T5 acp, harness-major
// T6 memory, U4 agent_profile). All are per-manifest declarations: they come
// from the nearest manifest only and do not compose across --parent. Each
// key is omitted when the nearest manifest declares no group, so an
// undeclared manifest's envelope is byte-identical to what it was before the
// group existed.
type sessionNearestData struct {
	*session.Session
	Budgets      *sessionBudgets    `json:"budgets,omitempty"`
	Hooks        *hooksFace         `json:"hooks,omitempty"`
	Harness      []harnessStageFace `json:"harness,omitempty"`
	ACP          *acpFace           `json:"acp,omitempty"`
	Memory       *memoryFace        `json:"memory,omitempty"`
	AgentProfile *agentProfileFace  `json:"agent_profile,omitempty"`
}

// nearestManifestBudgets reads the nearest manifest the session was composed
// from and returns its declared budgets group, or nil when the manifest
// declares none. Fail-closed (mirrors the R1-003 hooks fix): session.Resolve
// has already decoded the file successfully, so a re-read failure or a
// decode issue is unreachable in practice — but it is never a silent nil
// either: an I/O failure is config_invalid (2) classified as an unreadable
// manifest, and a re-read that decodes with issues is config_invalid (2)
// carrying the violation text — the same classification the hooks re-read
// (nearestManifestHooks) and the task-slice re-read (sessionTaskSliceFor)
// use. The additive absence floor is kept: a genuinely budget-free manifest
// yields nil (the key is omitted), exit 0. budgets is a per-manifest
// declaration: it comes from the nearest manifest only and never composes
// across --parent.
func nearestManifestBudgets(f flags, manifestPath string, stdout io.Writer) (*sessionBudgets, int) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		// An I/O failure reading the manifest: config_invalid (2), but an
		// unreadable file — never reported as a manifest violation.
		return nil, sessionConfigInvalidFailure(f, err.Error(), manifestPath, manifestUnreadableNext(), stdout)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		// A re-read that decodes with issues: a manifest violation,
		// config_invalid (2), never a silent omission of the additive key.
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, sessionConfigInvalidFailure(f, strings.Join(msgs, "; "), manifestPath, manifestViolationNext(), stdout)
	}
	if m.Budgets == nil {
		// The absence floor: a genuinely budget-free manifest yields nil
		// (the key is omitted), exit 0 — byte-identical to before the group
		// existed.
		return nil, 0
	}
	b := m.Budgets
	return &sessionBudgets{
		MaxTokens:      b.MaxTokens,
		MaxCommands:    b.MaxCommands,
		MaxWallSeconds: b.MaxWallSeconds,
		MaxWritesBytes: b.MaxWritesBytes,
	}, 0
}

// nearestManifestHooks reads the nearest manifest the session was composed
// from and returns its declared hooks surface, or nil when the manifest
// declares none. Fail-closed (R1-003): session.Resolve has already decoded
// the file successfully, so a re-read failure or a decode issue is
// unreachable in practice — but it is never a silent nil either: an I/O
// failure is config_invalid (2) classified as an unreadable manifest, and a
// re-read that decodes with issues is config_invalid (2) carrying the
// violation text — the same classification the task-slice re-read uses
// (sessionTaskSliceFor). The additive absence floor is kept: a genuinely
// hook-free manifest yields nil (the key is omitted), exit 0. hooks is a
// per-manifest declaration: it comes from the nearest manifest only and
// never composes across --parent (the same rule budgets follow).
func nearestManifestHooks(f flags, manifestPath string, stdout io.Writer) (*hooksFace, int) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		// An I/O failure reading the manifest: config_invalid (2), but an
		// unreadable file — never reported as a manifest violation.
		return nil, sessionConfigInvalidFailure(f, err.Error(), manifestPath, manifestUnreadableNext(), stdout)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		// A re-read that decodes with issues: a manifest violation,
		// config_invalid (2), never a silent omission of the additive key.
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, sessionConfigInvalidFailure(f, strings.Join(msgs, "; "), manifestPath, manifestViolationNext(), stdout)
	}
	return hooksFaceFrom(m), 0
}

// nearestManifestHarness reads the nearest manifest the session was composed
// from and returns its declared harness stages, or nil when the manifest
// declares none. Fail-closed (R1-003): session.Resolve has already decoded
// the file successfully, so a re-read failure or a decode issue is
// unreachable in practice — but it is never a silent nil either: an I/O
// failure is config_invalid (2) classified as an unreadable manifest, and a
// re-read that decodes with issues is config_invalid (2) carrying the
// violation text — the same classification the hooks re-read
// (nearestManifestHooks) uses. The additive absence floor is kept: a
// genuinely stage-free manifest yields nil (the key is omitted), exit 0.
// harness is a per-manifest declaration: it comes from the nearest manifest
// only and never composes across --parent (the same rule budgets and hooks
// follow).
func nearestManifestHarness(f flags, manifestPath string, stdout io.Writer) ([]harnessStageFace, int) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		// An I/O failure reading the manifest: config_invalid (2), but an
		// unreadable file — never reported as a manifest violation.
		return nil, sessionConfigInvalidFailure(f, err.Error(), manifestPath, manifestUnreadableNext(), stdout)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		// A re-read that decodes with issues: a manifest violation,
		// config_invalid (2), never a silent omission of the additive key.
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, sessionConfigInvalidFailure(f, strings.Join(msgs, "; "), manifestPath, manifestViolationNext(), stdout)
	}
	return harnessFaceFrom(m), 0
}

// nearestManifestACP reads the nearest manifest the session was composed
// from and returns its declared acp connector surface, or nil when the
// manifest declares none. Fail-closed (R1-003): session.Resolve has already
// decoded the file successfully, so a re-read failure or a decode issue is
// unreachable in practice — but it is never a silent nil either: an I/O
// failure is config_invalid (2) classified as an unreadable manifest, and a
// re-read that decodes with issues is config_invalid (2) carrying the
// violation text — the same classification the harness re-read
// (nearestManifestHarness) uses. The additive absence floor is kept: a
// genuinely surface-free manifest yields nil (the key is omitted), exit 0.
// acp is a per-manifest declaration: it comes from the nearest manifest only
// and never composes across --parent (the same rule budgets, hooks and
// harness follow).
func nearestManifestACP(f flags, manifestPath string, stdout io.Writer) (*acpFace, int) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		// An I/O failure reading the manifest: config_invalid (2), but an
		// unreadable file — never reported as a manifest violation.
		return nil, sessionConfigInvalidFailure(f, err.Error(), manifestPath, manifestUnreadableNext(), stdout)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		// A re-read that decodes with issues: a manifest violation,
		// config_invalid (2), never a silent omission of the additive key.
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, sessionConfigInvalidFailure(f, strings.Join(msgs, "; "), manifestPath, manifestViolationNext(), stdout)
	}
	return acpFaceFrom(m), 0
}

// nearestManifestMemory reads the nearest manifest the session was composed
// from and returns its declared memory protocol surface, or nil when the
// manifest declares none. Fail-closed (R1-003): session.Resolve has already
// decoded the file successfully, so a re-read failure or a decode issue is
// unreachable in practice — but it is never a silent nil either: an I/O
// failure is config_invalid (2) classified as an unreadable manifest, and a
// re-read that decodes with issues is config_invalid (2) carrying the
// violation text — the same classification the acp re-read
// (nearestManifestACP) uses. The additive absence floor is kept: a genuinely
// surface-free manifest yields nil (the key is omitted), exit 0. memory is a
// per-manifest declaration: it comes from the nearest manifest only and never
// composes across --parent (the same rule budgets, hooks, harness and acp
// follow).
func nearestManifestMemory(f flags, manifestPath string, stdout io.Writer) (*memoryFace, int) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		// An I/O failure reading the manifest: config_invalid (2), but an
		// unreadable file — never reported as a manifest violation.
		return nil, sessionConfigInvalidFailure(f, err.Error(), manifestPath, manifestUnreadableNext(), stdout)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		// A re-read that decodes with issues: a manifest violation,
		// config_invalid (2), never a silent omission of the additive key.
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, sessionConfigInvalidFailure(f, strings.Join(msgs, "; "), manifestPath, manifestViolationNext(), stdout)
	}
	return memoryFaceFrom(m), 0
}

// nearestManifestAgentProfile reads the nearest manifest the session was
// composed from and returns its declared restrict-only agent profile
// surface, or nil when the manifest declares none (or an empty one — the
// key is never empty). Fail-closed (R1-003): session.Resolve has already
// decoded the file successfully, so a re-read failure or a decode issue is
// unreachable in practice — but it is never a silent nil either: an I/O
// failure is config_invalid (2) classified as an unreadable manifest, and a
// re-read that decodes with issues is config_invalid (2) carrying the
// violation text — the same classification the memory re-read
// (nearestManifestMemory) uses. The additive absence floor is kept: a
// genuinely surface-free manifest yields nil (the key is omitted), exit 0.
// agent_profile is a per-manifest declaration: it comes from the nearest
// manifest only and never composes across --parent (the same rule budgets,
// hooks, harness, acp and memory follow).
func nearestManifestAgentProfile(f flags, manifestPath string, stdout io.Writer) (*agentProfileFace, int) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		// An I/O failure reading the manifest: config_invalid (2), but an
		// unreadable file — never reported as a manifest violation.
		return nil, sessionConfigInvalidFailure(f, err.Error(), manifestPath, manifestUnreadableNext(), stdout)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		// A re-read that decodes with issues: a manifest violation,
		// config_invalid (2), never a silent omission of the additive key.
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, sessionConfigInvalidFailure(f, strings.Join(msgs, "; "), manifestPath, manifestViolationNext(), stdout)
	}
	return agentProfileFaceFrom(m), 0
}

// sessionFailure writes the failure envelope (JSON) or the message line
// (text) and returns the exit code, following the manifestFailure pattern of
// the core read surfaces.
func sessionFailure(f flags, code, msg, path string, exitCode int, next []NextEntry, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "session",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      code,
				Message:   msg,
				Path:      path,
				Retryable: false,
			},
			Meta: Meta{ExitCode: exitCode},
			Next: next,
		})
	} else {
		fmt.Fprintf(stdout, "%s\n", msg)
	}
	return exitCode
}

// sessionConfigInvalidFailure is the one config_invalid (2) failure surface of
// the session command: the failure envelope (JSON) or message line (text) with
// the given next step. The config_invalid failure text lives here once, not
// duplicated at each call site.
func sessionConfigInvalidFailure(f flags, msg, path string, next []NextEntry, stdout io.Writer) int {
	return sessionFailure(f, "config_invalid", msg, path, 2, next, stdout)
}

// manifestViolationNext is the next step for a config_invalid whose cause is a
// decoded-but-invalid manifest: the violations are in the file.
func manifestViolationNext() []NextEntry {
	return []NextEntry{{
		By:          "user",
		Command:     nil,
		Description: "fix the violations in jai_faust.yml, then re-run jai_faust validate",
	}}
}

// manifestUnreadableNext is the next step for a config_invalid whose cause is
// an I/O failure reading the manifest: the file could not be read, which is
// not a manifest violation and is never reported as one.
func manifestUnreadableNext() []NextEntry {
	return []NextEntry{{
		By:          "user",
		Command:     nil,
		Description: "the manifest could not be read; check that the file exists and is readable, then re-run",
	}}
}

// renderSessionText is the compact deterministic text rendering of the
// resolved session document: one line per section, counts instead of entries,
// grant status per subagent and capability, "-" for an empty section. The
// rendering is part of the contract (documented in the help text): same
// inputs, same bytes. The budgets line (U7) rides after tools only when the
// nearest manifest declares the group, the hooks line (harness-major T2)
// rides after it only when the nearest manifest declares the surface, the
// harness line (harness-major T3) rides after it only when the nearest
// manifest declares the surface, the acp line (harness-major T5) rides
// after it only when the nearest manifest declares the surface, the
// memory line (harness-major T6) rides after it only when the nearest
// manifest declares the surface, and the agent_profile line (U4) rides
// after it only when the nearest manifest declares the restrict-only
// surface — a manifest without them renders byte-identically to what it
// rendered before.
func renderSessionText(s *session.Session, budgets *sessionBudgets, hooks *hooksFace, harness []harnessStageFace, acp *acpFace, memory *memoryFace, agentProfile *agentProfileFace) string {
	var b strings.Builder
	fmt.Fprintf(&b, "session: %s\n", s.RepoRoot)
	if s.ParentRoot != "" {
		fmt.Fprintf(&b, "parent: %s\n", s.ParentRoot)
	} else {
		b.WriteString("parent: -\n")
	}
	fmt.Fprintf(&b, "rules: source=%s deny_paths=%d deny_commands=%d deny_classes=%d protected_paths=%d\n",
		s.Rules.Source.Repo, len(s.Rules.DenyPaths), len(s.Rules.DenyCommands),
		len(s.Rules.DenyClasses), len(s.Rules.ProtectedPaths))
	fmt.Fprintf(&b, "tools: source=%s allowed=%d denied=%d\n",
		s.Tools.Source.Repo, len(s.Tools.Allowed), len(s.Tools.Denied))
	if budgets != nil {
		fmt.Fprintf(&b, "budgets: %s\n", budgetsLine(budgets.MaxTokens, budgets.MaxCommands, budgets.MaxWallSeconds, budgets.MaxWritesBytes))
	}
	if hooks != nil {
		fmt.Fprintf(&b, "hooks: %s\n", hooksLine(hooks))
	}
	if len(harness) > 0 {
		fmt.Fprintf(&b, "harness: %s\n", harnessLine(harness))
	}
	if acp != nil {
		fmt.Fprintf(&b, "acp: %s\n", acpLine(acp))
	}
	if memory != nil {
		fmt.Fprintf(&b, "memory: %s\n", memoryLine(memory))
	}
	if agentProfile != nil {
		fmt.Fprintf(&b, "agent_profile: %s\n", agentProfileLine(agentProfile))
	}

	renderSharedSections(&b, s.Subagents, s.Prompts, s.Procedures, nil, s.Capabilities, s.ContractGeneration)
	return b.String()
}

// renderSharedSections is the one renderer for the session sections both text
// surfaces share — subagents, prompts, procedures, capabilities and
// contract_generation — one line each, "-" for an empty section. Both
// renderSessionText and renderSessionSliceText call it, so the rendering
// discipline lives once instead of in a second renderer. procDecls is the
// declared procedures section (the plain session text face: one id:when
// entry per declaration, the line rendered only when the section is
// declared); procInjections is the matched injection record (the task-slice
// face: the one shared injected-procedure renderer). Both are nil on the
// face they do not belong to, so a manifest without procedures renders
// byte-identically.
func renderSharedSections(b *strings.Builder, subs []session.Subagent, prompts []session.Prompt,
	procDecls []session.Procedure, procInjections []showInjectedProcedure,
	caps []session.Capability, contractGeneration string) {
	saLines := make([]string, 0, len(subs))
	for _, sa := range subs {
		saLines = append(saLines, sa.Name+"="+sa.GrantStatus)
	}
	b.WriteString("subagents: " + joinOrDash(saLines) + "\n")
	promptLines := make([]string, 0, len(prompts))
	for _, p := range prompts {
		promptLines = append(promptLines, p.ID+":"+p.When)
	}
	b.WriteString("prompts: " + joinOrDash(promptLines) + "\n")
	if len(procDecls) > 0 {
		procLines := make([]string, 0, len(procDecls))
		for _, p := range procDecls {
			procLines = append(procLines, p.ID+":"+p.When)
		}
		b.WriteString("procedures: " + joinOrDash(procLines) + "\n")
	}
	if len(procInjections) > 0 {
		lines, _ := renderInjectedProcedureLines(procInjections)
		for _, line := range lines {
			b.WriteString(line + "\n")
		}
	}
	capLines := make([]string, 0, len(caps))
	for _, c := range caps {
		capLines = append(capLines, c.ID+"="+c.Status)
	}
	b.WriteString("capabilities: " + joinOrDash(capLines) + "\n")
	fmt.Fprintf(b, "contract_generation: %s\n", contractGeneration)
}

// joinOrDash joins the rendered entries with ", ", or "-" when the section is
// empty: the text rendering never prints an empty list.
func joinOrDash(entries []string) string {
	if len(entries) == 0 {
		return "-"
	}
	return strings.Join(entries, ", ")
}

// ── task slice (faust-audit-backlog T2, S2) ─────────────────────────────
//
// The additive --task flag of `jai_faust session [path]`: with it, the
// --json data carries an extra task_slice object selected through the SAME
// route selection rule and budget/truncation `show --task` uses
// (manifest.SelectTaskRoute*, the route's budget_tokens or
// ContextTaskBudgetDefault, estimateTokens/truncateToBudget), mapping the
// declared section names (boundaries→rules, tools→tools, tooling→subagents,
// context→prompts) onto the resolved Session. Capabilities and
// contract_generation are always retained because they are authorization
// facts; unmatched sections are empty arrays. Without the flag the output is
// byte-identical to what it was before the flag existed. Read-only: no
// spawn, no network, no write; exit codes stay 0/1/2/3.

// sessionTaskData is the --json data of `session --task`: the resolved
// Session document with the additive task_slice member riding after it, so
// every pre-existing key keeps its position, name, type and meaning
// (additive-only JSON). Budgets is the additive U7 group from the nearest
// manifest, omitted when the nearest manifest declares none; Hooks, Harness,
// ACP, Memory and AgentProfile ride the same way (harness-major T2/T3/T5/T6,
// U4).
type sessionTaskData struct {
	*session.Session
	TaskSlice    *sessionTaskSlice  `json:"task_slice"`
	Budgets      *sessionBudgets    `json:"budgets,omitempty"`
	Hooks        *hooksFace         `json:"hooks,omitempty"`
	Harness      []harnessStageFace `json:"harness,omitempty"`
	ACP          *acpFace           `json:"acp,omitempty"`
	Memory       *memoryFace        `json:"memory,omitempty"`
	AgentProfile *agentProfileFace  `json:"agent_profile,omitempty"`
}

// sessionTaskSlice is the additive task_slice object: the route the task
// matched ("none" when nothing matched), the mapped session sections, the
// always-retained authorization facts, and the same budget measurement
// `show --task` serves. tokens_estimate, over_budget and truncated are
// measured on the FINAL serialized slice as served, so the reported estimate
// matches the JSON face and can never understate the payload; content is the
// rendered slice, truncated at the budget when over. dropped_sections is the
// additive observability of declared route sections that map to no session
// member — never a silent drop.
type sessionTaskSlice struct {
	Task      string             `json:"task"`
	Route     string             `json:"route"`
	Sections  []string           `json:"sections"`
	Rules     session.Rules      `json:"rules"`
	Tools     session.Tools      `json:"tools"`
	Subagents []session.Subagent `json:"subagents"`
	Prompts   []session.Prompt   `json:"prompts"`
	// Procedures is the additive harness-major T1 injection record: the
	// procedures the task string matched from the resolved session section,
	// each with its resolved document content. Omitted when nothing was
	// injected, so every pre-existing key keeps its position, name, type and
	// meaning (additive-only JSON).
	Procedures         []showInjectedProcedure `json:"procedures,omitempty"`
	Capabilities       []session.Capability    `json:"capabilities"`
	ContractGeneration string                  `json:"contract_generation"`
	TokensEstimate     int                     `json:"tokens_estimate"`
	BudgetTokens       int                     `json:"budget_tokens"`
	OverBudget         bool                    `json:"over_budget"`
	Truncated          bool                    `json:"truncated"`
	Content            string                  `json:"content"`
	// DroppedSections rides after every pre-existing key (additive-only
	// JSON): the declared route sections that map to no session member, in
	// declaration order. Always present — an empty array when nothing was
	// dropped, never null.
	DroppedSections []string `json:"dropped_sections"`
}

// sessionTaskSliceFor loads the nearest manifest the session was composed
// from (the same file session.Resolve decoded successfully, through the same
// manifest.Parse) and builds the task slice. The re-read is fail-closed
// config_invalid (2), the same class every core reader serves, but the two
// failure causes are classified apart: an I/O failure reading the file is an
// unreadable-manifest failure and never claims a manifest violation, while a
// re-read that decodes with issues is a manifest violation. Both are
// unreachable in practice because Resolve already decoded the file.
func sessionTaskSliceFor(f flags, s *session.Session, manifestPath string, stdout io.Writer) (*sessionTaskSlice, int) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		// An I/O failure reading the manifest: config_invalid (2), but an
		// unreadable file — never reported as a manifest violation.
		return nil, sessionConfigInvalidFailure(f, err.Error(), manifestPath, manifestUnreadableNext(), stdout)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		// A re-read that decodes with issues: a manifest violation, config_invalid (2).
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, sessionConfigInvalidFailure(f, strings.Join(msgs, "; "), manifestPath, manifestViolationNext(), stdout)
	}
	slice := buildSessionTaskSlice(m, s, f.Task)
	return &slice, 0
}

// sessionTaskSectionID names the mappable sections of the task slice. The map
// sessionTaskSectionMap below is the single source of truth for the declared
// name → resolved Session member mapping.
type sessionTaskSectionID int

const (
	sessionSectionBoundaries sessionTaskSectionID = iota
	sessionSectionTools
	sessionSectionTooling
	sessionSectionContext
)

// sessionTaskSectionMap is the single source of truth for the task-slice
// section mapping: the declared section name → the resolved Session member it
// carries. A declared name absent from this map is unknown to the slice: the
// explicit unknown-section default in buildSessionTaskSlice skips it, so an
// unknown route section is never advertised in `sections` without data.
var sessionTaskSectionMap = map[string]sessionTaskSectionID{
	"boundaries": sessionSectionBoundaries,
	"tools":      sessionSectionTools,
	"tooling":    sessionSectionTooling,
	"context":    sessionSectionContext,
}

// buildSessionTaskSlice is the one slice builder: it selects the
// context.tasks route the task string matches through the SAME selector
// `show --task` uses (manifest.SelectTaskRoute: most trigger hits, ties by
// declaration order), maps the route's declared section names onto the
// resolved Session through the single source of truth sessionTaskSectionMap,
// retains capabilities and contract_generation (the authorization facts),
// leaves unmatched sections as empty arrays, and measures the whole
// serialized slice against the route's budget. No match falls back to route:
// none under the documented default budget.
func buildSessionTaskSlice(m *manifest.Manifest, s *session.Session, task string) sessionTaskSlice {
	var route *manifest.ContextTask
	if m.Context != nil {
		route = manifest.SelectTaskRoute(m.Context.Tasks, task)
	}
	routeID := "none"
	sections := []string{}
	dropped := []string{}
	budget := manifest.ContextTaskBudgetDefault
	rules := emptySessionRules()
	tools := emptySessionTools()
	subs := []session.Subagent{}
	prompts := []session.Prompt{}
	// harness-major T1: auto-inject the procedures the task string matches
	// from the resolved session section — the same selection rule the show
	// task slice uses (procedureSelected: when==always unconditionally,
	// when==task_match on a trigger match under the entry's match mode,
	// when==check_failed never) — with the content the session layer already
	// resolved. Independent of the route: a procedures trigger is the
	// injection condition itself.
	var injected []showInjectedProcedure
	for _, pr := range s.Procedures {
		if !procedureSelected(pr.When, pr.Match, pr.Triggers, task) {
			continue
		}
		injected = append(injected, showInjectedProcedure{
			ID:      pr.ID,
			Path:    pr.Path,
			When:    pr.When,
			Match:   pr.Match,
			Content: strings.TrimSuffix(pr.Content, "\n"),
		})
	}
	if route != nil {
		routeID = route.ID
		if route.BudgetTokens != nil {
			budget = *route.BudgetTokens
		}
		// The single source of truth for the section mapping: each declared
		// section name is looked up in sessionTaskSectionMap. A name the
		// mapping does not know has no session member: it is never advertised
		// in `sections` without data, and never a silent drop either — it is
		// observed in the additive dropped_sections array and the text marker.
		for _, sec := range route.Sections {
			id, known := sessionTaskSectionMap[sec]
			if !known {
				dropped = append(dropped, sec)
				continue
			}
			sections = append(sections, sec)
			switch id {
			case sessionSectionBoundaries:
				rules = s.Rules
			case sessionSectionTools:
				tools = s.Tools
			case sessionSectionTooling:
				subs = s.Subagents
			case sessionSectionContext:
				prompts = s.Prompts
			}
		}
	}
	slice := sessionTaskSlice{
		Task:               task,
		Route:              routeID,
		Sections:           sections,
		Rules:              rules,
		Tools:              tools,
		Subagents:          subs,
		Prompts:            prompts,
		Procedures:         injected,
		Capabilities:       s.Capabilities,
		ContractGeneration: s.ContractGeneration,
		BudgetTokens:       budget,
		Content:            renderSessionSliceText(routeID, sections, dropped, rules, tools, subs, prompts, injected, s.Capabilities, s.ContractGeneration),
		DroppedSections:    dropped,
	}
	// The route budget bounds the whole serialized task slice, not only its
	// content string: the measurement runs against the serialized slice — the
	// exact bytes the JSON face serves — and truncation shrinks content until
	// the whole slice fits the budget. Capabilities and contract_generation
	// are authorization facts and stay retained: content is the only member
	// truncation may shrink. When the retained members alone exceed the
	// budget, content is emptied and the slice is served over budget rather
	// than dropping an authorization fact.
	estimate := measureSessionTaskSlice(slice)
	over := estimate > budget
	truncated := false
	if over {
		truncated = true
		working := estimate
		// Cut content toward the budget reusing the one source of truth for
		// the conversion ratio — estimateTokens measures, truncateToBudget
		// cuts at a line boundary — plus the named margin that absorbs the
		// JSON escaping of the serialized form; no inline ratio duplicate.
		// Each pass strictly shrinks content, so the loop converges at the
		// budget or at empty content; the defensive iteration cap bounds it
		// even for a tiny or zero route budget, which then serves over budget
		// with the accurate final estimate instead of spinning.
		for iter := 0; slice.Content != "" && iter < sessionTruncationMaxIterations; iter++ {
			excess := working - budget
			keepTokens := estimateTokens(slice.Content) - excess - sessionTruncationMarginTokens
			if keepTokens < 0 {
				keepTokens = 0
			}
			slice.Content = truncateToBudget(slice.Content, keepTokens)
			working = measureSessionTaskSlice(slice)
			if working <= budget {
				break
			}
		}
	}
	// The reported measurement is the FINAL serialized slice as served: the
	// estimate matches the JSON face and can never understate the payload.
	finalEstimate := measureSessionTaskSlice(slice)
	slice.TokensEstimate = finalEstimate
	slice.OverBudget = finalEstimate > budget
	slice.Truncated = truncated
	return slice
}

// sessionTruncationMarginTokens is the one source of truth for the
// truncation margin: the eight-rune buffer (two tokens at the documented
// one-token-per-four-runes ratio) the truncation pass keeps back to absorb
// the JSON escaping of the serialized form. The conversion ratio itself
// lives in estimateTokens/truncateToBudget, which the truncation math above
// reuses instead of inlining it.
const sessionTruncationMarginTokens = 2

// sessionTruncationMaxIterations is the defensive cap on the truncation
// loop: the loop converges on its own (every pass strictly shrinks content),
// but a tiny or zero route budget must never spin — after the cap the slice
// is served as-is, over budget, with the accurate final estimate.
const sessionTruncationMaxIterations = 64

// measureSessionTaskSlice is the one measurement of the task slice: the
// estimate of its whole serialized form — the exact bytes the JSON face
// serves — so the route budget bounds the whole payload, not only the content
// string.
func measureSessionTaskSlice(sl sessionTaskSlice) int {
	b, err := json.Marshal(sl)
	if err != nil {
		// The slice carries only plain data (strings, ints, bools, declared
		// structs): marshalling cannot fail. If it ever does, fall back to the
		// content-only estimate so the slice is never served unmeasured.
		return estimateTokens(sl.Content)
	}
	return estimateTokens(string(b))
}

// emptySessionRules is the unmatched boundaries section: empty arrays, never
// null, and no provenance — provenance describes where a resolved section
// came from, and an unmatched slice section came from no manifest.
func emptySessionRules() session.Rules {
	return session.Rules{
		DenyPaths:      []session.RuleEntry{},
		DenyCommands:   []session.RuleEntry{},
		DenyClasses:    []string{},
		ProtectedPaths: []session.RuleEntry{},
	}
}

// emptySessionTools is the unmatched tools section: empty arrays, never null.
func emptySessionTools() session.Tools {
	return session.Tools{
		Allowed: []session.ToolEntry{},
		Denied:  []string{},
	}
}

// renderSessionSliceText is the compact deterministic rendering of the task
// slice: one line per section, the mapped entries as compact lists, "-" for
// an empty section — the same rendering discipline as renderSessionText.
// It is both the text-mode summary body and the content the budget measures
// and truncates.
func renderSessionSliceText(routeID string, sections []string, dropped []string, rules session.Rules, tools session.Tools,
	subs []session.Subagent, prompts []session.Prompt, injected []showInjectedProcedure,
	caps []session.Capability, contractGeneration string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "route: %s\n", routeID)
	fmt.Fprintf(&b, "sections: %s\n", joinOrDash(sections))
	if len(dropped) > 0 {
		// The text marker for declared route sections with no session member:
		// never a silent drop.
		fmt.Fprintf(&b, "dropped_sections: %s\n", strings.Join(dropped, ", "))
	}
	if len(rules.DenyPaths) > 0 {
		patterns := make([]string, 0, len(rules.DenyPaths))
		for _, e := range rules.DenyPaths {
			patterns = append(patterns, e.Pattern)
		}
		fmt.Fprintf(&b, "rules.deny_paths: %s\n", strings.Join(patterns, ", "))
	}
	if len(rules.DenyCommands) > 0 {
		patterns := make([]string, 0, len(rules.DenyCommands))
		for _, e := range rules.DenyCommands {
			patterns = append(patterns, e.Pattern)
		}
		fmt.Fprintf(&b, "rules.deny_commands: %s\n", strings.Join(patterns, ", "))
	}
	if len(rules.DenyClasses) > 0 {
		fmt.Fprintf(&b, "rules.deny_classes: %s\n", strings.Join(rules.DenyClasses, ", "))
	}
	if len(rules.ProtectedPaths) > 0 {
		patterns := make([]string, 0, len(rules.ProtectedPaths))
		for _, e := range rules.ProtectedPaths {
			patterns = append(patterns, e.Pattern)
		}
		fmt.Fprintf(&b, "rules.protected_paths: %s\n", strings.Join(patterns, ", "))
	}
	if len(tools.Allowed) > 0 {
		allowed := make([]string, 0, len(tools.Allowed))
		for _, e := range tools.Allowed {
			entry := e.Name
			var extras []string
			if e.Cost != "" {
				extras = append(extras, e.Cost)
			}
			if e.When != "" {
				extras = append(extras, "when: "+e.When)
			}
			if len(extras) > 0 {
				entry += " (" + strings.Join(extras, ", ") + ")"
			}
			allowed = append(allowed, entry)
		}
		fmt.Fprintf(&b, "tools.allowed: %s\n", strings.Join(allowed, ", "))
	}
	if len(tools.Denied) > 0 {
		fmt.Fprintf(&b, "tools.denied: %s\n", strings.Join(tools.Denied, ", "))
	}
	renderSharedSections(&b, subs, prompts, nil, injected, caps, contractGeneration)
	return b.String()
}
