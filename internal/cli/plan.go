package cli

// plan implements `jai_faust plan [path]` (S3-S6 of the faust-agent-baseline
// batch): the resolved environment plan an agent consumes on landing, and the
// first shipped slice of docs/ai/AGENT-ENV.md H2. It is a pure read
// (invariant 9): it loads nothing, executes nothing, writes nothing and makes
// no network call. It states what the repository declares and what this
// machine has granted; enabling anything stays a granted act elsewhere — the
// plan is not a loader. For the landing agent (S2/S3): an ungranted or
// expired capability states the owner-only grant path in `next` (never a
// runnable grant, S28.1), and a granted one carries the one-line `how` that
// exercises it when jai_faust has an invocation for its type. Every capability
// also carries the additive one-line `summary` of what it IS (faust-completion-
// pass S2), and data hands over the contract the manifest already declares —
// `context_docs`, `context_links` and `manifest_version` (S1) — the same
// pointers `show --json` serves under data.context. The additive `orientation`
// object (faust-orientation S1) hands over the machine facts a landing agent
// cites — the self-orientation prompt, the fixed exit-code vocabulary, the
// limiting invariants and an envelope fingerprint binding them to the manifest
// and grants state they were computed from — and nothing in it executes.
//
// Idempotency statement (SPEC §4.5, written before the implementation): the
// output is a pure function of jai_faust.yml, the grants file and the clock at
// read time (expiry is a static check, no daemon). Running the same command
// twice against the same inputs emits a byte-identical faust/v1 document and
// exits 0; the second run changes no observable state, because there is none.
// Capabilities arrive sorted by id from suite.Resolve, commands marshal as a
// JSON object (encoding/json sorts map keys), checks and context routes keep
// declaration order, and no timestamp ever appears.

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/schema"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// planCapability is one declared capability with its grant state. The status
// vocabulary is the one mcp --list already serves: granted | not_granted |
// expired (SPEC §5.1); expires_at travels exactly when the grant carries one.
// State (faust-review-consolidation T3/S6) is the additive SPEC §14 lifecycle
// state — authorized when granted, resolved when not_granted or expired —
// derived from the grant status by the one mapping every capability face uses
// (manifest.LifecycleStateForGrant), alongside — never instead of — the grant
// status, which keeps its name, type and meaning.
// How (S3) travels only on a granted capability whose type jai_faust can
// exercise, and is omitted entirely otherwise — never null, never empty.
// Summary (faust-completion-pass S2) travels on every capability, granted and
// ungranted alike: the one-line statement of what the capability IS in jai_faust's
// vocabulary (declaration vs invocation; the tooling types are declared and
// never loaded by jai_faust). It never presents an ungranted capability as usable
// and never names a runnable grant command.
type planCapability struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	Status      string `json:"status"`
	State       string `json:"state"`
	Summary     string `json:"summary"`
	How         string `json:"how,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
}

// capabilitySummary is the one-line statement of what a capability is, for
// exactly the capability types suite.Resolve emits (faust-completion-pass S2,
// E1 display-gap closure): checks, services, setup, agents, jobs and memory
// are invocations jai_faust performs only once granted; acp is a bounded
// exchange jai_faust performs only once granted; mcp, skills, subagents,
// permissions and model are declarations jai_faust never loads — the harness
// loads them, once granted. Every summary states the grant gate, so no
// ungranted capability is ever presented as usable, and none names a runnable
// grant command (never `jai_faust grant --allow ...`, never `jai_faust
// grant --all`).
func capabilitySummary(typ string) string {
	switch typ {
	case "checks":
		return "the declared check set: jai_faust measures these commands (jai_faust check, baseline, delta) only when this capability is granted"
	case "services":
		return "a declared service: jai_faust starts it and probes its readiness (jai_faust up) only when this capability is granted"
	case "setup":
		return "the declared setup validation commands: jai_faust runs them with jai_faust up after services are ready, only when this capability is granted"
	case "agents":
		return "a declared agent: jai_faust launches it (jai_faust launch <name>) only when this capability is granted"
	case "jobs":
		return "a declared job: jai_faust runs it (jai_faust job <id>) only when this capability is granted"
	case "memory":
		return "the declared memory backend: jai_faust reads and writes it (jai_faust memory put|get|list) only when this capability is granted"
	case "acp":
		return "the declared ACP connector surface: jai_faust performs one bounded JSON-RPC exchange against it (jai_faust acp connect) only when this capability is granted"
	case "mcp":
		return "a declared MCP server: jai_faust never loads it; the harness loads it when this capability is granted"
	case "skills":
		return "a declared skill file: jai_faust never loads skills; the harness loads it when this capability is granted"
	case "subagents":
		return "a declared subagent definition: jai_faust never loads subagents; the harness loads it when this capability is granted"
	case "permissions":
		return "a declared permission token set: jai_faust states the declaration and never applies it; any consumer sees the tokens only once this capability is granted"
	case "model":
		return "a declared model hint: jai_faust never loads models; the harness selects one only when this capability is granted"
	}
	// suite.Resolve emits only the twelve types above; the fallback keeps the
	// additive member non-empty for any future type instead of shipping a hole.
	return "a declared capability: jai_faust states the declaration and never loads or invokes it; it is effective only once granted"
}

// capabilityHow names the jai_faust invocation that exercises a granted
// capability (S3), for exactly the capability types suite.Resolve emits:
// checks → jai_faust check, services → jai_faust up <name>, setup → jai_faust up,
// agents → jai_faust launch <name>, jobs → jai_faust job <id>, memory →
// jai_faust memory list, acp → jai_faust acp connect. Every other type
// (mcp, skills, subagents, permissions, model) is loaded by the harness —
// jai_faust has no loader semantics — so those carry no invocation and no `how`
// key.
func capabilityHow(typ, name string) (string, bool) {
	switch typ {
	case "checks":
		return "jai_faust check", true
	case "services":
		return "jai_faust up " + name, true
	case "setup":
		return "jai_faust up", true
	case "agents":
		return "jai_faust launch " + name, true
	case "jobs":
		return "jai_faust job " + name, true
	case "memory":
		return "jai_faust memory list", true
	case "acp":
		return "jai_faust acp connect", true
	}
	return "", false
}

// planNext is the envelope's ask-the-human entry for one ungranted or
// expired capability (S2, shaped by SPEC §4.2): by "user", command null, the
// capability named as type/name, and the statement that only the machine's
// owner grants it. Never a runnable grant command and never `jai_faust grant
// --all` (S28.1): the agent's ask is the proposal, the owner's disposition
// is the grant.
func planNext(cap planCapability) NextEntry {
	return NextEntry{
		By:      "user",
		Command: nil,
		Description: fmt.Sprintf(
			"capability %s is %s: only the machine's owner grants capabilities; the agent asks with jai_faust grant --propose %s and the owner decides",
			cap.ID, cap.Status, cap.ID),
	}
}

type planCounts struct {
	Total      int `json:"total"`
	Granted    int `json:"granted"`
	NotGranted int `json:"not_granted"`
	Expired    int `json:"expired"`
}

type planBoundaries struct {
	DenyPaths      []string `json:"deny_paths"`
	DenyCommands   []string `json:"deny_commands"`
	DenyClasses    []string `json:"deny_classes"`
	ProtectedPaths []string `json:"protected_paths"`
}

type planModel struct {
	Hint   string `json:"hint"`
	Reason string `json:"reason"`
}

type planTooling struct {
	Model            *planModel `json:"model"`
	ToolsAllowed     []string   `json:"tools_allowed"`
	ToolsDenied      []string   `json:"tools_denied"`
	MCP              int        `json:"mcp"`
	Skills           int        `json:"skills"`
	Subagents        int        `json:"subagents"`
	PermissionsAllow int        `json:"permissions_allow"`
	PermissionsDeny  int        `json:"permissions_deny"`
}

type planData struct {
	ManifestPath       string            `json:"manifest_path"`
	GrantsPath         string            `json:"grants_path"`
	Capabilities       []planCapability  `json:"capabilities"`
	Counts             planCounts        `json:"counts"`
	Commands           map[string]string `json:"commands"`
	VerificationChecks []string          `json:"verification_checks"`
	Boundaries         planBoundaries    `json:"boundaries"`
	ContextRoutes      []string          `json:"context_routes"`
	// ContextDocs and ContextLinks are the additive handover members
	// (faust-completion-pass S1): the contract the manifest already declares —
	// the same context.docs paths and context.links show --json serves under
	// data.context, empty arrays when the manifest declares none, never null.
	// Faust assumes no path name: the declared pointers are the repo's own.
	ContextDocs  []string   `json:"context_docs"`
	ContextLinks []showLink `json:"context_links"`
	// ManifestVersion is the integer version: the manifest declares (S1).
	ManifestVersion int         `json:"manifest_version"`
	Tooling         planTooling `json:"tooling"`
	// Orientation is the additive machine-facts envelope (faust-orientation
	// S1): the prompt an agent runs before acting, the fixed exit-code
	// vocabulary, the limiting invariants, and a fingerprint binding these
	// facts to the manifest and grants state they were computed from. It is
	// the last member of data, so every pre-existing key keeps its position,
	// name, type and meaning (additive-only JSON).
	Orientation planOrientation `json:"orientation"`
	// TaskSlice is the additive task-routed slice (S2 of
	// faust-agent-accessibility): with `plan --task <s>`, data carries the
	// same object `show --task --json` serves under this one new key, built
	// by the same selector and slice builder (S2.2). It is a pointer with
	// omitempty: without the flag the key is absent and the document stays
	// byte-identical to before (additive-only JSON). It rides after
	// Orientation, before the additive context_route_triggers, so no
	// pre-existing key moves.
	TaskSlice *showTaskData `json:"task_slice,omitempty"`
	// ContextRouteTriggers is the additive intent-precision surface (SPEC
	// §4.3, faust-intent-precision S3): the declared context.tasks routes
	// mirrored as {id, triggers} objects in declaration order, empty array
	// when the manifest declares none. It rides before contract_generation,
	// so every pre-existing key — including contract_generation's documented
	// last position — keeps its position, name, type and meaning
	// (additive-only JSON); context_routes and orientation stay untouched.
	// The array is a pure function of the manifest declaration —
	// deterministic (invariant 5).
	ContextRouteTriggers []planContextRouteTrigger `json:"context_route_triggers"`
	// Session is the additive session object (faust-session-config): the
	// machine-state handover in one object — the boundaries as the guard
	// verdicts and `diff check` judge them (with their declared why text),
	// the manifest tools allowlist and denied list, the tooling.agents
	// declarations with their agents/<name> grant status, the declared
	// prompts[] verbatim, the declared procedures[] in the exact show
	// declaration shape, the same resolved capabilities array
	// data.capabilities serves and the same computed contract_generation.
	// Every list is an empty array when the manifest declares none, never
	// omitted — the additive procedures[] section (harness-major T1) is the
	// documented exception: its key is omitted when the manifest declares no
	// procedures, so an undeclared manifest's envelope is byte-identical;
	// nothing in it executes (invariant 9). It rides before
	// contract_generation, so every pre-existing key — including
	// contract_generation's documented last position — keeps its position,
	// name, type and meaning (additive-only JSON).
	Session planSession `json:"session"`
	// ContractGeneration is the additive S1 surface (SPEC §4.3): the
	// deterministic identifier of the contract generation this binary serves,
	// the same value `schema --json` carries in its data. It is the last key
	// of data, so every pre-existing key keeps its position, name, type and
	// meaning (additive-only JSON). Computed by the binary, never
	// hand-maintained: the same binary on the same state emits the same
	// bytes (invariant 5).
	ContractGeneration string `json:"contract_generation"`
}

// planContextRouteTrigger mirrors one declared context.tasks route in the
// plan: its id and its declared trigger strings, in declaration order.
type planContextRouteTrigger struct {
	ID       string   `json:"id"`
	Triggers []string `json:"triggers"`
}

// planSession is the additive session object of the plan payload
// (faust-session-config): one object carrying the session facts a landing
// agent consumes — the boundaries as the guard verdicts and `diff check`
// judge them, the manifest tools allowlist and denied list, the
// tooling.agents declarations with their agents/<name> grant status, the
// declared prompts[] verbatim, the declared procedures[] in the exact show
// declaration shape, the same resolved capabilities array data.capabilities
// serves and the same computed contract_generation. Field order is the
// declaration order below (deterministic); every list is an empty array
// when the manifest declares none, never omitted and never null — the
// additive procedures[] section (harness-major T1) is the documented
// exception: its key is omitted when the manifest declares no procedures,
// so an undeclared manifest's envelope is byte-identical. Nothing in it
// executes (invariant 9).
type planSession struct {
	Rules     planSessionRules      `json:"rules"`
	Tools     planSessionTools      `json:"tools"`
	Subagents []planSessionSubagent `json:"subagents"`
	Prompts   []planSessionPrompt   `json:"prompts"`
	// Procedures is the additive harness-major T1 section: the declared
	// procedures[] in the exact JSON shape show --json serves under
	// data.procedures ({id, triggers, match, when, path}, match only when
	// declared), in declaration order. Unlike the other lists the key is
	// omitted when the manifest declares none (the T1 absence floor), so a
	// manifest without procedures renders byte-identically.
	Procedures         []showProcedure  `json:"procedures,omitempty"`
	Capabilities       []planCapability `json:"capabilities"`
	ContractGeneration string           `json:"contract_generation"`
}

// planSessionRules carries the boundaries as the guard verdicts and
// `diff check` judge them: the pattern lists as {pattern, why} objects
// (why the declared documentation of the entry, empty when the manifest
// declares none) and the deny_classes as bare class ids. The entries are
// the same declaration-order patterns data.boundaries serves.
type planSessionRules struct {
	DenyPaths      []planSessionRuleEntry `json:"deny_paths"`
	DenyCommands   []planSessionRuleEntry `json:"deny_commands"`
	DenyClasses    []string               `json:"deny_classes"`
	ProtectedPaths []planSessionRuleEntry `json:"protected_paths"`
}

// planSessionRuleEntry is one boundary entry with its why text: the pattern
// and the declared why documentation (empty string when the manifest
// declares none — the key is always present).
type planSessionRuleEntry struct {
	Pattern string `json:"pattern"`
	Why     string `json:"why"`
}

// planSessionTools carries the manifest tools section: the allowlist
// entries with their declared why/cost/when (empty strings when the
// manifest declares none) and the denied names.
type planSessionTools struct {
	Allowed []planSessionToolEntry `json:"allowed"`
	Denied  []string               `json:"denied"`
}

// planSessionToolEntry is one tools.allowed entry as declared: name,
// why, cost and when, every key always present (empty string when the
// manifest declares none).
type planSessionToolEntry struct {
	Name string `json:"name"`
	Why  string `json:"why"`
	Cost string `json:"cost"`
	When string `json:"when"`
}

// planSessionSubagent is one tooling.agents declaration ({name, why, when})
// with the grant status of its agents/<name> capability: the same
// store.State mapping data.capabilities uses (granted|not_granted|expired).
type planSessionSubagent struct {
	Name        string `json:"name"`
	Why         string `json:"why"`
	When        string `json:"when"`
	GrantStatus string `json:"grant_status"`
}

// planSessionPrompt is one declared prompts[] entry verbatim: id, triggers,
// when and text exactly as the manifest declares them.
type planSessionPrompt struct {
	ID       string   `json:"id"`
	Triggers []string `json:"triggers"`
	When     string   `json:"when"`
	Text     string   `json:"text"`
}

func runPlan(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) > 2 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), "plan", stdout, stderr)
	}
	mp := resolveManifestPath(f, positional[1:])
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("plan", f, res, stdout); code != 0 {
		return code
	}
	caps := suite.Resolve(res.Manifest, filepath.Dir(res.ManifestPath))

	grantsPath := grant.GrantsPath()
	store := grant.NewStore(grantsPath)
	if err := store.Load(); err != nil {
		// A grants file the machine cannot trust is a named config error at
		// load (SPEC §5.1), never a per-capability verdict: a mode other than
		// 0600 or an unparseable entry refuses here, through the same helpers
		// every grant reader uses. A missing file is not an error: every
		// capability is then not_granted.
		if code, handled := mcpGrantsLoadError(f, "plan", err, stdout); handled {
			return code
		}
	}

	data := planData{
		ManifestPath:         res.ManifestPath,
		GrantsPath:           grantsPath,
		Capabilities:         []planCapability{},
		Commands:             map[string]string{},
		VerificationChecks:   []string{},
		ContextRoutes:        []string{},
		ContextRouteTriggers: []planContextRouteTrigger{},
		ContextDocs:          []string{},
		ContextLinks:         []showLink{},
		ManifestVersion:      res.Manifest.Version,
		Tooling: planTooling{
			ToolsAllowed: []string{},
			ToolsDenied:  []string{},
		},
		Boundaries: planBoundaries{
			DenyPaths:      []string{},
			DenyCommands:   []string{},
			DenyClasses:    []string{},
			ProtectedPaths: []string{},
		},
		ContractGeneration: schema.ContractGeneration(),
	}
	// S2: one ask-the-human entry per ungranted or expired capability, in the
	// same sorted-by-id order as data.capabilities; granted ones contribute
	// nothing and next stays an empty array, never null.
	next := []NextEntry{}
	// statusByID maps a capability id to its grant status, so the session
	// object's agents/<name> rows reuse the same store.State mapping the
	// capabilities array serves — one mapping, never restated.
	statusByID := map[string]string{}

	for _, cap := range caps {
		state := store.State(cap.Fingerprint)
		status := "not_granted"
		switch state {
		case grant.GrantActive:
			status = "granted"
			data.Counts.Granted++
		case grant.GrantExpired:
			status = "expired"
			data.Counts.Expired++
		default:
			data.Counts.NotGranted++
		}
		statusByID[cap.ID] = status
		pc := planCapability{
			ID:          cap.ID,
			Type:        cap.Type,
			Name:        cap.Name,
			Fingerprint: cap.Fingerprint,
			Status:      status,
			// T3/S6: the additive §14 lifecycle state, derived from the grant
			// status by the one mapping every capability face uses.
			State:   manifest.LifecycleStateForGrant(status),
			Summary: capabilitySummary(cap.Type),
		}
		if status == "granted" {
			if how, ok := capabilityHow(cap.Type, cap.Name); ok {
				pc.How = how
			}
		} else {
			next = append(next, planNext(pc))
		}
		if state != grant.GrantMissing {
			pc.ExpiresAt = store.Expiry(cap.Fingerprint)
		}
		data.Capabilities = append(data.Capabilities, pc)
	}
	data.Counts.Total = len(caps)

	m := res.Manifest
	for key, c := range m.Commands {
		if c == nil {
			continue
		}
		cmd := c.Cmd
		if cmd == "" {
			cmd = c.Shorthand // SPEC §3.3 shorthand form
		}
		data.Commands[key] = cmd
	}
	if m.Verification != nil {
		data.VerificationChecks = append(data.VerificationChecks, m.Verification.Checks...)
	}
	if b := m.Boundaries; b != nil {
		data.Boundaries.DenyPaths = append(data.Boundaries.DenyPaths, b.DenyPaths...)
		data.Boundaries.DenyCommands = append(data.Boundaries.DenyCommands, b.DenyCommands...)
		data.Boundaries.DenyClasses = append(data.Boundaries.DenyClasses, b.DenyClasses...)
		data.Boundaries.ProtectedPaths = append(data.Boundaries.ProtectedPaths, b.ProtectedPaths...)
	}
	if t := m.Tooling; t != nil {
		data.Tooling.MCP = len(t.MCP)
		data.Tooling.Skills = len(t.Skills)
		data.Tooling.Subagents = len(t.Subagents)
		if p := t.Permissions; p != nil {
			data.Tooling.PermissionsAllow = len(p.Allow)
			data.Tooling.PermissionsDeny = len(p.Deny)
		}
		if mo := t.Model; mo != nil {
			data.Tooling.Model = &planModel{Hint: mo.Hint, Reason: mo.Reason}
		}
	}
	if tools := m.Tools; tools != nil {
		for _, e := range tools.Allowed {
			data.Tooling.ToolsAllowed = append(data.Tooling.ToolsAllowed, e.Name)
		}
		data.Tooling.ToolsDenied = append(data.Tooling.ToolsDenied, tools.Denied...)
	}
	if m.Context != nil {
		for _, task := range m.Context.Tasks {
			data.ContextRoutes = append(data.ContextRoutes, task.ID)
			// S3: the same declaration mirrored with its triggers, in
			// declaration order — a copy, so the plan never aliases the
			// manifest's own slices.
			data.ContextRouteTriggers = append(data.ContextRouteTriggers, planContextRouteTrigger{
				ID:       task.ID,
				Triggers: append([]string{}, task.Triggers...),
			})
		}
		// S1: the declared contract pointers travel as declared — repo-relative
		// paths and {title, url} objects, in declaration order, exactly the
		// values show --json serves under data.context.
		data.ContextDocs = append(data.ContextDocs, m.Context.Docs...)
		for _, l := range m.Context.Links {
			data.ContextLinks = append(data.ContextLinks, showLink{Title: l.Title, URL: l.URL})
		}
	}

	// faust-orientation S1: the additive orientation object binds the machine
	// facts above to the manifest and grants state they were computed from.
	// S4: if it cannot be built, the existing plan failure path refuses
	// fail-closed (exit 2, no new code, no partial document) — the envelope
	// is never served without its fingerprint.
	fp, built := planEnvelopeFingerprint(res.ManifestPath, data.Capabilities)
	if !built {
		return planOrientationFailure(f,
			fmt.Sprintf("orientation envelope: manifest %s could not be re-read", res.ManifestPath),
			stdout)
	}
	data.Orientation = planOrientation{
		Schema:              "faust/orientation/v1",
		Prompt:              orientationPrompt,
		ExitCodes:           orientationExitCodes(),
		Limits:              orientationLimits,
		EnvelopeFingerprint: fp,
		Source:              "plan",
	}

	// S2 of faust-agent-accessibility: `plan --task <s>` embeds the routed
	// contract slice for a one-call landing — the same deterministic
	// behaviour `show --task` uses (route selection, budget, truncation, the
	// route: none full-render fallback), built by the same shared builder
	// (S2.2). Without the flag the pointer stays nil and the key is absent:
	// the flagless envelope is byte-identical to before (S2.1).
	if f.HasTask {
		slice := buildTaskSlice(res.Manifest, filepath.Dir(res.ManifestPath), f.Task)
		data.TaskSlice = &slice
	}

	// faust-session-config: the additive session object binds the session
	// facts into one object — the boundaries as the guard verdicts and
	// `diff check` judge them (with their declared why text), the manifest
	// tools allowlist and denied list, the tooling.agents declarations with
	// their agents/<name> grant status (the same statusByID mapping the
	// capabilities array serves), the declared prompts[] verbatim, the
	// declared procedures[] in the exact show declaration shape (harness-
	// major T1: the key is omitted when the manifest declares none, so an
	// undeclared manifest's envelope is byte-identical), the same
	// resolved capabilities array data.capabilities serves and the same
	// computed contract_generation. Every list is an empty array when the
	// manifest declares none, never omitted (procedures excepted, above);
	// nothing here executes (invariant 9) and the object is a pure function
	// of the manifest and the grants state (deterministic, invariant 5).
	session := planSession{
		Rules: planSessionRules{
			DenyPaths:      []planSessionRuleEntry{},
			DenyCommands:   []planSessionRuleEntry{},
			DenyClasses:    []string{},
			ProtectedPaths: []planSessionRuleEntry{},
		},
		Tools: planSessionTools{
			Allowed: []planSessionToolEntry{},
			Denied:  []string{},
		},
		Subagents:          []planSessionSubagent{},
		Prompts:            []planSessionPrompt{},
		Capabilities:       data.Capabilities,
		ContractGeneration: data.ContractGeneration,
	}
	if b := m.Boundaries; b != nil {
		for _, p := range b.DenyPaths {
			session.Rules.DenyPaths = append(session.Rules.DenyPaths,
				planSessionRuleEntry{Pattern: p, Why: b.DenyPathWhys[p]})
		}
		for _, p := range b.DenyCommands {
			session.Rules.DenyCommands = append(session.Rules.DenyCommands,
				planSessionRuleEntry{Pattern: p, Why: b.DenyCommandWhys[p]})
		}
		session.Rules.DenyClasses = append(session.Rules.DenyClasses, b.DenyClasses...)
		for _, p := range b.ProtectedPaths {
			session.Rules.ProtectedPaths = append(session.Rules.ProtectedPaths,
				planSessionRuleEntry{Pattern: p, Why: b.ProtectedPathWhys[p]})
		}
	}
	if tools := m.Tools; tools != nil {
		for _, e := range tools.Allowed {
			session.Tools.Allowed = append(session.Tools.Allowed, planSessionToolEntry{
				Name: e.Name, Why: e.Why, Cost: e.Cost, When: e.When,
			})
		}
		session.Tools.Denied = append(session.Tools.Denied, tools.Denied...)
	}
	if t := m.Tooling; t != nil {
		for _, a := range t.Agents {
			// The agents/<name> capability always resolves for a declared
			// agent; the fallback keeps the status vocabulary total.
			status := statusByID["agents/"+a.Name]
			if status == "" {
				status = "not_granted"
			}
			session.Subagents = append(session.Subagents, planSessionSubagent{
				Name: a.Name, Why: a.Why, When: a.When, GrantStatus: status,
			})
		}
	}
	for _, p := range m.Prompts {
		triggers := append([]string{}, p.Triggers...)
		session.Prompts = append(session.Prompts, planSessionPrompt{
			ID: p.ID, Triggers: triggers, When: p.When, Text: p.Text,
		})
	}
	// harness-major T1: the declared procedures[] ride additively in the
	// exact JSON shape show --json serves under data.procedures, in
	// declaration order. The slice stays nil when the manifest declares
	// none, so the key is omitted and an undeclared manifest's envelope is
	// byte-identical (the T1 absence floor).
	for _, p := range m.Procedures {
		session.Procedures = append(session.Procedures, showProcedure{
			ID: p.ID, Triggers: nonNil(p.Triggers), Match: p.Match, When: p.When, Path: p.Path,
		})
	}
	data.Session = session

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "plan", OK: true,
			Data: data, Warnings: nonNil(res.Warnings), Meta: Meta{ExitCode: 0}, Next: next,
		})
		return 0
	}

	// Text mode: a short human summary in the style of the other read
	// commands, carrying no machine-only fact — no fingerprints, no hashes,
	// no timestamps. Sorted command keys and declared-order slices keep the
	// output deterministic.
	fmt.Fprintf(stdout, "resolved environment plan:\n")
	fmt.Fprintf(stdout, "  manifest: %s\n", data.ManifestPath)
	fmt.Fprintf(stdout, "  grants: %s\n", data.GrantsPath)
	fmt.Fprintf(stdout, "  counts: %d (%d granted, %d not granted, %d expired)\n",
		data.Counts.Total, data.Counts.Granted, data.Counts.NotGranted, data.Counts.Expired)
	for _, cap := range data.Capabilities {
		line := fmt.Sprintf("    %s: %s", cap.ID, cap.Status)
		if cap.How != "" {
			line += fmt.Sprintf(" (%s)", cap.How)
		}
		fmt.Fprintln(stdout, line)
	}
	// S2 in text: the same owner-only grant path the envelope's next carries,
	// in the same sorted order, still never a runnable grant command.
	for _, n := range next {
		fmt.Fprintf(stdout, "  next: %s\n", n.Description)
	}
	cmdKeys := make([]string, 0, len(data.Commands))
	for key := range data.Commands {
		cmdKeys = append(cmdKeys, key)
	}
	sort.Strings(cmdKeys)
	commands := "none"
	if len(cmdKeys) > 0 {
		commands = strings.Join(cmdKeys, ", ")
	}
	fmt.Fprintf(stdout, "  commands: %s\n", commands)
	fmt.Fprintf(stdout, "  declared checks: %d\n", len(data.VerificationChecks))
	fmt.Fprintf(stdout, "  boundaries: deny_paths %d, deny_commands %d, deny_classes %d, protected_paths %d\n",
		len(data.Boundaries.DenyPaths), len(data.Boundaries.DenyCommands),
		len(data.Boundaries.DenyClasses), len(data.Boundaries.ProtectedPaths))
	routes := "none"
	if len(data.ContextRoutes) > 0 {
		routes = strings.Join(data.ContextRoutes, ", ")
	}
	fmt.Fprintf(stdout, "  context routes: %s\n", routes)
	model := "none"
	if data.Tooling.Model != nil {
		model = data.Tooling.Model.Hint
	}
	fmt.Fprintf(stdout, "  tooling: model %s, mcp %d, skills %d, subagents %d, permissions allow %d / deny %d, tools allowed %d / denied %d\n",
		model, data.Tooling.MCP, data.Tooling.Skills, data.Tooling.Subagents,
		data.Tooling.PermissionsAllow, data.Tooling.PermissionsDeny,
		len(data.Tooling.ToolsAllowed), len(data.Tooling.ToolsDenied))
	// S2.3: the task-slice block is additive — every line above stays — and
	// reproducible: the slice is a pure function of the manifest and the task
	// string (same bytes on rerun). It carries the route, the measured cost
	// and the slice itself, in the same shape `show --task` prints.
	if f.HasTask && data.TaskSlice != nil {
		s := data.TaskSlice
		fmt.Fprintf(stdout, "\ntask slice: route %s, tokens_estimate %d / budget %d\n", s.Route, s.TokensEstimate, s.BudgetTokens)
		fmt.Fprint(stdout, s.Content)
		if s.Truncated {
			fmt.Fprintf(stdout, "[truncated: slice exceeded the %d-token budget]\n", s.BudgetTokens)
		}
	}
	return 0
}
