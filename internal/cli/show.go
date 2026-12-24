package cli

// show renders the manifest for humans (text) and agents (--json), and
// emits the compact AGENTS.md delivery block (--agents-md) per SPEC §4.3.1.
// Pure read: spawns nothing, no network call (invariant 9).

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Javi3Code/jai_faust/internal/baseline"
	"github.com/Javi3Code/jai_faust/internal/grant"
	"github.com/Javi3Code/jai_faust/internal/manifest"
	"github.com/Javi3Code/jai_faust/internal/schema"
	"github.com/Javi3Code/jai_faust/internal/suite"
	"github.com/Javi3Code/jai_faust/internal/validate"
)

type showData struct {
	ManifestPath string             `json:"manifest_path"`
	Version      int                `json:"version"`
	Name         string             `json:"name"`
	Short        string             `json:"short"`
	Purpose      string             `json:"purpose"`
	Path         string             `json:"path"`
	Stack        []string           `json:"stack"`
	Commands     map[string]showCmd `json:"commands"`
	Services     []showSvc          `json:"services"`
	Boundaries   showBoundaries     `json:"boundaries"`
	Tooling      *showTooling       `json:"tooling"`
	// Tools and Handoff are the additive T7 sections (declarative knowledge,
	// never executed): absent when the manifest declares neither, so an
	// undeclared manifest's envelope is byte-identical to what it was before
	// (S3 preservation gate).
	Tools   *showTools   `json:"tools,omitempty"`
	Handoff *showHandoff `json:"handoff,omitempty"`
	Context *showContext `json:"context"`
	// Prompts and Jobs are the additive v5 provisioning sections (W3, R3):
	// the prompts[] and jobs[] declarations as declarative knowledge — never
	// executed, never resolved — omitted when the manifest declares neither,
	// so an undeclared manifest's envelope is byte-identical.
	Prompts []showPrompt `json:"prompts,omitempty"`
	Jobs    []showJob    `json:"jobs,omitempty"`
	// Procedures is the additive harness-major T1 section: the procedures[]
	// declarations as declarative knowledge — never executed, never an
	// activation surface — omitted when the manifest declares none, so an
	// undeclared manifest's envelope is byte-identical.
	Procedures []showProcedure `json:"procedures,omitempty"`
	// Hooks is the additive harness-major T2 section: the declarative hooks
	// surface ({pre_commit, pre_push, ci}) as declarative knowledge — never
	// executed, never an activation surface — omitted when the manifest
	// declares no hooks, so an undeclared manifest's envelope is
	// byte-identical.
	Hooks *hooksFace `json:"hooks,omitempty"`
	// Harness is the additive harness-major T3 section: the declarative
	// harness stages ({kind, gate?, stage?, when?, endpoint?, prompt?,
	// budget_tokens?}) as declarative knowledge — never executed, never an
	// activation surface (a probabilistic stage is DECLARED ONLY; the
	// invocation-plan members are the deterministic plan the harness
	// executes, faust-open-loops T6/S6) — omitted when the manifest
	// declares no stages, so an undeclared manifest's envelope is
	// byte-identical.
	Harness []harnessStageFace `json:"harness,omitempty"`
	// ACP is the additive harness-major T5 section: the declarative ACP
	// connector surface ({enabled?, endpoint?, protocol?, capabilities?}) as
	// declarative knowledge — it DECLARES how a connector would speak ACP,
	// never connects, opens no socket and calls no LLM — omitted when the
	// manifest declares no surface, so an undeclared manifest's envelope is
	// byte-identical.
	ACP *acpFace `json:"acp,omitempty"`
	// Memory is the additive harness-major T6 section: the declarative memory
	// protocol surface ({backend, endpoint?, scope?, ttl_seconds?}) as
	// declarative knowledge — it DECLARES how a memory protocol would be
	// reached, never reads or writes memory, opens no socket and starts
	// nothing — omitted when the manifest declares no surface, so an
	// undeclared manifest's envelope is byte-identical.
	Memory *memoryFace `json:"memory,omitempty"`
	// Budgets is the additive declarative budgets group (U7): the declared
	// members only — an absent member rides as unlimited (the key is
	// omitted), and the whole key is omitted when the manifest declares no
	// group, so an undeclared manifest's envelope is byte-identical.
	Budgets *showBudgets `json:"budgets,omitempty"`
	// AgentProfile is the additive U4 section: the restrict-only agent
	// profile surface ({deny_paths?, deny_commands?, deny_classes?, why?})
	// as declarative knowledge — it can only ADD restrictions on top of the
	// manifest's own boundaries and never grants (invariants 6-7) — omitted
	// when the manifest declares no surface or an empty one, so an
	// undeclared manifest's envelope is byte-identical.
	AgentProfile *agentProfileFace `json:"agent_profile,omitempty"`
	// Composition is the additive T2/S2 section (faust-external-review-
	// consolidation): the composition provenance + fingerprint of the resolved
	// composition — which layer contributed which top-level member, and the
	// sha256 of the composed effective manifest's canonical Faust YAML — the
	// same record the session face serves. Present only when the manifest
	// declares composition.refs, omitted otherwise so an undeclared manifest's
	// envelope is byte-identical.
	Composition *manifest.CompositionProvenance `json:"composition,omitempty"`
	// Profiles is the additive discovery surface (faust-profiles T3, S5): the
	// manifest's declared profiles with their inheritance, so a consumer can
	// discover which profiles exist and how they inherit instead of reading the
	// raw YAML ("el que llegue sabrá cuál debe usar o descubrir"). Present only
	// when the manifest declares profiles, omitted otherwise so an undeclared
	// manifest's envelope is byte-identical. It lists the DECLARED profiles
	// (the selection's input), independent of any --profile selection; when a
	// profile is selected the composed effective manifest does not carry the
	// profiles member, so this face is built from the manifest as declared.
	Profiles []showProfile `json:"profiles,omitempty"`
}

// showProfile is the JSON face of one declared profile for discovery (S5):
// the profile's name (its identity and --profile selector) and its declared
// inherits (the inheritance, an empty array — never null — when it stands
// alone). Declarative knowledge: discovery only, never a grant and never an
// activation.
type showProfile struct {
	Name     string   `json:"name"`
	Inherits []string `json:"inherits"`
}

type showCmd struct {
	Cmd            string            `json:"cmd"`
	Cwd            string            `json:"cwd"`
	TimeoutS       int               `json:"timeout_s"`
	Env            map[string]string `json:"env"`
	StdinMode      string            `json:"stdin_mode"`
	MaxOutputBytes int               `json:"max_output_bytes"`
	RequireTools   []string          `json:"require_tools"`
}

type showSvc struct {
	Name      string            `json:"name"`
	Cmd       string            `json:"cmd"`
	Cwd       string            `json:"cwd"`
	Env       map[string]string `json:"env"`
	Readiness showReadiness     `json:"readiness"`
	Stop      showStop          `json:"stop"`
}

type showReadiness struct {
	Port *int      `json:"port,omitempty"`
	HTTP *showHTTP `json:"http,omitempty"`
	Log  *showLog  `json:"log,omitempty"`
}

type showHTTP struct {
	URL          string `json:"url"`
	ExpectStatus []any  `json:"expect_status,omitempty"`
}

type showLog struct {
	Pattern string `json:"pattern"`
	Stream  string `json:"stream"`
}

type showStop struct {
	Signal   string `json:"signal"`
	TimeoutS int    `json:"timeout_s"`
}

type showBoundaries struct {
	DenyPaths    []string `json:"deny_paths"`
	DenyCommands []string `json:"deny_commands"`
	// DenyPathWhy / DenyCommandWhy map a boundary pattern to its optional
	// why documentation (T1, additive): empty when no entry declares one.
	DenyPathWhy    map[string]string `json:"deny_paths_why"`
	DenyCommandWhy map[string]string `json:"deny_commands_why"`
	// T5 additions (additive): the declared boundary classes with their
	// documented glob expansion, and the protected/generated paths.
	DenyClasses       []string            `json:"deny_classes"`
	ClassGlobs        map[string][]string `json:"class_globs"`
	ProtectedPaths    []string            `json:"protected_paths"`
	ProtectedPathsWhy map[string]string   `json:"protected_paths_why"`
}

type showTooling struct {
	MCP       []showMCP      `json:"mcp"`
	Skills    []string       `json:"skills"`
	Subagents []showSubagent `json:"subagents"`
	// Agents is the additive S1 surface (faust-agent-contract-ergonomics):
	// the declarative agent declarations, omitted when the manifest declares
	// none so an undeclared manifest's envelope is byte-identical.
	Agents      []showAgent `json:"agents,omitempty"`
	Permissions showPerms   `json:"permissions"`
	Model       *showModel  `json:"model"`
}

type showMCP struct {
	Name      string   `json:"name"`
	Transport string   `json:"transport"`
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
	EnvAllow  []string `json:"env_allow,omitempty"`
}

type showSubagent struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
}

// showAgent is the JSON face of one tooling.agents entry (S1): declarative
// knowledge, never a grant and never an activation. why/when ride only when
// declared. The face carries name/why/when only: the Faust Agent Spec fields
// (id, version, description, capabilities, references, constraints, inherits)
// are not rendered by the CLI `show` face — full Agent Spec resolution is
// served by the pkg/faust facade (ResolveAgentSpecs).
type showAgent struct {
	Name string `json:"name"`
	Why  string `json:"why,omitempty"`
	When string `json:"when,omitempty"`
}

type showPerms struct {
	Allow []string `json:"allow"`
	Deny  []string `json:"deny"`
}

type showModel struct {
	Hint   string `json:"hint"`
	Reason string `json:"reason"`
}

// showTools is the JSON face of the tools section: allowed entries with
// their optional why/cost/when and the denied names. Never a binary path:
// the section is declarative knowledge (T7).
type showTools struct {
	Allowed []showTool `json:"allowed"`
	Denied  []string   `json:"denied"`
}

type showTool struct {
	Name string `json:"name"`
	Why  string `json:"why,omitempty"`
	Cost string `json:"cost,omitempty"`
	When string `json:"when,omitempty"`
}

// showHandoff is the JSON face of the handoff obligations: rendered
// declaratively; the receipt cross-check belongs to the receipt owner.
type showHandoff struct {
	MustReport []string `json:"must_report"`
}

type showContext struct {
	Links []showLink `json:"links"`
	Docs  []string   `json:"docs"`
}

type showLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// showPrompt is the JSON face of one prompts[] entry (v5 provisioning, W3):
// declarative knowledge. The injection surface is resolved at launch time
// into the context of an agent jai_faust itself launches (W4); jai_faust never
// writes another harness's configuration. Match is the optional trigger
// grammar (harness-major T1): substring (the default and the absent value),
// regex or glob — omitted when the manifest declares none.
type showPrompt struct {
	ID       string   `json:"id"`
	Triggers []string `json:"triggers"`
	Match    string   `json:"match,omitempty"`
	When     string   `json:"when"`
	Text     string   `json:"text"`
}

// showProcedure is the JSON face of one procedures[] entry (harness-major
// T1): the declaration as declarative knowledge. Match rides only when
// declared; the whole key is omitted when the manifest declares no
// procedures, so an undeclared manifest's envelope is byte-identical.
type showProcedure struct {
	ID       string   `json:"id"`
	Triggers []string `json:"triggers"`
	Match    string   `json:"match,omitempty"`
	When     string   `json:"when"`
	Path     string   `json:"path"`
}

// showInjectedProcedure is the JSON face of one injected procedure
// (harness-major T1): the matched declaration plus its resolved document
// content — the machine face of the injection the text face renders. Match
// rides only when declared.
type showInjectedProcedure struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	When    string `json:"when"`
	Match   string `json:"match,omitempty"`
	Content string `json:"content"`
}

// showJob is the JSON face of one jobs[] entry (v5 provisioning, W3): the
// on-demand job declaration; each job is a jobs/<id> capability (W2). The
// optional fields ride only when declared.
type showJob struct {
	ID        string            `json:"id"`
	Cmd       string            `json:"cmd"`
	Cwd       string            `json:"cwd,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	DependsOn []string          `json:"depends_on,omitempty"`
	When      string            `json:"when,omitempty"`
}

// showBudgets is the JSON face of the budgets group (U7): declarative
// knowledge like tools — never enforced, never an activation surface. Only
// the declared members ride; an absent member means unlimited for that
// dimension and its key is omitted (the additive-field convention).
type showBudgets struct {
	MaxTokens      *int `json:"max_tokens,omitempty"`
	MaxCommands    *int `json:"max_commands,omitempty"`
	MaxWallSeconds *int `json:"max_wall_seconds,omitempty"`
	MaxWritesBytes *int `json:"max_writes_bytes,omitempty"`
}

func runShow(f flags, positional []string, stdout, stderr io.Writer) int {
	// T7: --mode belongs to show --agents-md alone. Usage fails before the
	// manifest is read: a mode without the block it governs, or a value
	// outside the documented pair, is exit 1 — never a guess.
	if f.HasMode {
		if !f.AgentsMD {
			fmt.Fprintf(stderr, "jai_faust: --mode applies to --agents-md only\n")
			return 1
		}
		if f.Mode != "pointer" && f.Mode != "compiled" {
			fmt.Fprintf(stderr, "jai_faust: --mode must be pointer or compiled, got %q\n", f.Mode)
			return 1
		}
	}
	// faust-context-budget S1: --cost belongs to show --agents-md alone and is
	// text-only. --cost with --json is a usage error that emits no JSON
	// document — the envelope would be the document — so the refusal goes to
	// stderr like the --mode usage errors above: exit 1, no new exit code, no
	// new error code. --cost without the block it governs is a usage error too.
	if f.Cost {
		if f.JSON {
			fmt.Fprintf(stderr, "jai_faust: --cost is text-only: --json is a usage error, no JSON document is emitted\n")
			return 1
		}
		if !f.AgentsMD {
			fmt.Fprintf(stderr, "jai_faust: --cost applies to --agents-md only\n")
			return 1
		}
	}
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, Strict: f.Strict, ConfigPath: f.Config})
	if code := manifestFailure("show", f, res, stdout); code != 0 {
		return code
	}
	// faust-profiles T3 (S5 + the CLI surface of S2/S6): the show face computes
	// from the EFFECTIVE profile-composed config when --profile selects one. The
	// selected profiles compose over the base manifest (the standard, the bottom
	// layer) through the one resolver — manifest.ResolveProfilesWithProvenance
	// (combinatoria: later selections override earlier ones, last wins; each
	// profile first resolved against its inherits chain). The base is ALWAYS the
	// bottom layer: members a selected profile does not declare fall through to
	// it. No --profile = the base manifest, byte-identical. Every profile failure
	// (profile_not_found, composition_cycle, composition_depth, decode errors)
	// fails closed through the same manifestFailure path: the named
	// config_invalid, exit 2, no new exit code. The composed effective manifest
	// does not carry the profiles member (the selection is consumed) nor the
	// composition member, so the composition block below is effectively skipped
	// when a profile is selected (combining the two axes is a later unit); with
	// no --profile the composition path is untouched. The DECLARED profiles are
	// captured before resolution for the discovery face (the effective manifest
	// drops the profiles member).
	declaredProfiles := res.Manifest.Profiles
	var prov *manifest.CompositionProvenance
	// composedEncoding is the canonical encoding of the composed effective
	// manifest, carried out by the resolver that produced the final composed
	// document (faust-v2.0.0 Q6, gap 7): the bytes the composition fingerprint
	// hashes. --composed-yaml reuses them instead of encoding the composed
	// document a second time; it stays nil on the identity paths (no
	// composition.refs, no --profile), which encode once, exactly as before.
	var composedEncoding []byte
	if len(f.Profiles) > 0 {
		composed, enc, p, iss := manifest.ResolveProfilesWithEncoding(res.Manifest, f.Profiles)
		if len(iss) > 0 {
			res.Violations = append(res.Violations, iss...)
			return manifestFailure("show", f, res, stdout)
		}
		res.Manifest = composed
		prov = p
		composedEncoding = enc
	}
	// faust-composition-resolver L3(a): the show face computes from the
	// EFFECTIVE composed config, exactly like the session faces
	// (session.resolveSession): when the nearest manifest declares
	// composition.refs, the refs are resolved and merged through the one
	// resolver — manifest.ResolveComposition (later refs override earlier
	// refs, the referring manifest's own members override all, LIST members
	// replaced, never concatenated) — BEFORE any face renders, so show and
	// session agree. Every composition failure (unreadable or invalid ref,
	// composition_cycle, composition_depth) fails closed through the same
	// manifestFailure path: the named config_invalid, exit 2, no new exit
	// code. A manifest without the section is untouched — ResolveComposition
	// returns it unchanged — so its render stays byte-identical.
	// faust-external-review-consolidation T2/S2: the resolver call carries the
	// provenance (which layer contributed which top-level member, plus the
	// fingerprint of the composed document); the show face serves it
	// additively as data.composition, the same record the session face
	// serves, and --composed-yaml re-emits the composed document itself.
	if res.Manifest.Composition != nil && len(res.Manifest.Composition.Refs) > 0 {
		composed, enc, p, iss := manifest.ResolveCompositionWithEncoding(res.Manifest, res.ManifestPath)
		if len(iss) > 0 {
			res.Violations = append(res.Violations, iss...)
			return manifestFailure("show", f, res, stdout)
		}
		res.Manifest = composed
		prov = p
		composedEncoding = enc
	}
	m := res.Manifest
	// faust-external-review-consolidation T2/S2: --composed-yaml re-emits the
	// composed effective manifest as Faust YAML — the same document the
	// composition face fingerprints — as exactly one deterministic document on
	// stdout: the canonical encoding of the effective manifest, so the emitted
	// document re-parses and re-encodes to the same fingerprint the composition
	// face carries. A manifest without composition.refs re-emits itself (the
	// effective manifest is the manifest). Text-only and mutually exclusive
	// with the other show output modes (refused in Main, exit 1); warnings go
	// to stderr, like the --toolkit branch: stdout stays exactly the document.
	if f.ComposedYAML {
		// faust-v2.0.0 Q6 (gap 7): reuse the canonical encoding the resolver
		// carried out (the exact bytes the composition fingerprint hashes)
		// instead of encoding the composed document a second time. The identity
		// paths carry no encoding and encode once, exactly as before. Either
		// way the bytes are the same canonical encoding — the output is
		// byte-identical (trim_test.go pins it).
		encoded := composedEncoding
		if encoded == nil {
			var encErr error
			encoded, encErr = manifest.Encode(m)
			if encErr != nil {
				fmt.Fprintf(stderr, "jai_faust: show: cannot encode the composed manifest: %v\n", encErr)
				return 1
			}
		}
		if _, werr := stdout.Write(encoded); werr != nil {
			return 1
		}
		for _, wmsg := range res.Warnings {
			fmt.Fprintf(stderr, "jai_faust: warning: %s\n", wmsg)
		}
		return 0
	}
	// faust-audit-round2 S2: --routes lists the manifest's declared
	// context.tasks routes deterministically — route id, sections, budget,
	// trigger count, hint count — without the full render. Pure read: no
	// spawn, no network, no write (invariant 9); exit 0 even when the
	// manifest declares no routes; two runs are byte-identical (invariant 5).
	// Warnings go to stdout, like the --task branch: the listing stays the
	// whole document of the read.
	if f.Routes {
		return runShowRoutes(f, m, res, stdout)
	}
	// faust-toolkit-language S1.1-S1.3: --toolkit renders the deterministic
	// pseudo-language block — the one compact rendering of the declared
	// toolkit — as exactly one block on stdout: two runs on the same
	// manifest + grants state are byte-identical (invariant 5), a manifest
	// with no tooling declarations emits only the header, and the read
	// executes nothing and writes nothing (invariant 9). Warnings go to
	// stderr, like the --agents-md branch: stdout stays exactly the block.
	if f.Toolkit {
		renderToolkitBlock(m, showRepoRoot(res), stdout)
		for _, wmsg := range res.Warnings {
			fmt.Fprintf(stderr, "jai_faust: warning: %s\n", wmsg)
		}
		return 0
	}
	// T6 (S4): --task renders the task-routed slice instead of the whole
	// contract — the agent's window is its scarcest resource. It is a pure
	// function of the manifest and the task string: no machine-state note,
	// no spawn, no write, deterministic (same manifest + same task, same
	// bytes).
	if f.HasTask {
		return runShowTask(f, m, res, stdout)
	}
	// S27.2: the refusal is declared where the agent reads. One factual line,
	// only when the manifest declares checks and this machine has not granted
	// the resolved check set; empty otherwise, so a granted machine and a
	// manifest without checks render exactly what they rendered before.
	note := checksGrantNote(m, showRepoRoot(res))
	switch {
	case f.AgentsMD:
		if f.Mode == "pointer" {
			renderAgentsMDPointer(m, showContractPath(res), stdout)
		} else {
			renderAgentsMD(m, stdout)
		}
		// The note states machine state, and AGENTS.md is committed repository
		// content: it is printed after the block, never inside it, so
		// `init --agents-md` keeps installing exactly the block — on every
		// machine, byte for byte.
		if note != "" {
			fmt.Fprintln(stdout, note)
		}
		if f.Cost {
			// faust-context-budget S1: the deterministic cost of the rendered
			// block — the one estimateTokens value of the block bytes the
			// effective mode renders — as exactly one factual stderr line.
			// stdout stays byte-identical to `show --agents-md`; the note tail
			// is machine state, never part of the block's cost.
			mode := "compiled"
			if f.Mode == "pointer" {
				mode = "pointer"
			}
			block := agentsMDBlockMode(m, f.Mode, showContractPath(res))
			fmt.Fprintf(stderr, "tokens_estimate: %d (mode: %s)\n", estimateTokens(block), mode)
		}
		for _, wmsg := range res.Warnings {
			fmt.Fprintf(stderr, "jai_faust: warning: %s\n", wmsg)
		}
		return 0
	case f.JSON:
		warnings := nonNil(res.Warnings)
		if note != "" {
			warnings = append(warnings, note)
		}
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "show",
			OK:       true,
			Data:     buildShowData(res, prov, declaredProfiles),
			Warnings: warnings,
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	default:
		renderShowText(m, declaredProfiles, res.Warnings, note, stdout)
		return 0
	}
}

// showRepoRoot is the repository the manifest was read from: the directory of
// the resolved manifest path, the same root the mutation commands and the
// attribution commands use to resolve a declared cwd.
func showRepoRoot(res *validate.Result) string {
	abs, err := filepath.Abs(res.ManifestPath)
	if err != nil {
		abs = res.ManifestPath
	}
	return filepath.Dir(abs)
}

// showContractPath is the manifest path relative to the repository root —
// the pointer block names the contract where a reader finds it.
func showContractPath(res *validate.Result) string {
	return contractPathFor(showRepoRoot(res), res.ManifestPath)
}

// contractPathFor names the manifest relative to repoRoot, so the pointer
// block names the contract where a reader finds it. When the relative form
// does not resolve cleanly (the manifest lives outside the root), the base
// name is the stable fallback: the block stays a function of the repository,
// not of the machine. show and init share it, so the pointer block `init`
// installs names the same contract path `show --agents-md --mode pointer`
// names.
func contractPathFor(repoRoot, manifestPath string) string {
	abs, err := filepath.Abs(manifestPath)
	if err != nil {
		abs = manifestPath
	}
	if rel, rerr := filepath.Rel(repoRoot, abs); rerr == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return filepath.Base(abs)
}

// checksGrantNote is S27.2's one factual line, or "" when there is nothing to
// declare: a manifest that declares no check has nothing to grant, and a
// granted machine has nothing to refuse. It names the capability as type/name
// (S27.3) and the command that grants it, and it states a fact rather than
// issuing an instruction — the reader decides.
func checksGrantNote(m *manifest.Manifest, repoRoot string) string {
	checkSet := suite.CheckSet(m, repoRoot)
	if checkSet == nil {
		return ""
	}
	store := grant.NewStore(grant.GrantsPath())
	// Any load problem — a missing file, a wrong mode, an unparsable file —
	// means nothing in it is granted; `show` is a read and must not turn that
	// into a failure of its own.
	if err := store.Load(); err == nil {
		switch store.State(checkSet.Fingerprint) {
		case grant.GrantActive:
			return ""
		case grant.GrantExpired:
			// T8/S7: an expired grant is reported as expired, not silently as
			// "never granted" (static check at read time, no daemon).
			return fmt.Sprintf("declared checks: grant expired on this machine (%s, expired %s); a human must re-grant", capabilityRef(checkSet), store.Expiry(checkSet.Fingerprint))
		}
	}
	return fmt.Sprintf("declared checks: not granted on this machine (%s); `jai_faust grant --allow %s` grants them", capabilityRef(checkSet), baseline.CheckSetID)
}

func buildShowData(res *validate.Result, prov *manifest.CompositionProvenance, declaredProfiles []manifest.Profile) showData {
	m := res.Manifest
	d := showData{
		ManifestPath: res.ManifestPath,
		Version:      m.Version,
		Name:         m.Name,
		Short:        m.Short,
		Purpose:      m.Purpose,
		Path:         m.Path,
		Stack:        nonNil(m.Stack),
		Commands:     map[string]showCmd{},
		Services:     []showSvc{},
		Boundaries: showBoundaries{
			DenyPaths:         []string{},
			DenyCommands:      []string{},
			DenyPathWhy:       map[string]string{},
			DenyCommandWhy:    map[string]string{},
			DenyClasses:       []string{},
			ClassGlobs:        map[string][]string{},
			ProtectedPaths:    []string{},
			ProtectedPathsWhy: map[string]string{},
		},
		Tooling: &showTooling{
			MCP:       []showMCP{},
			Skills:    []string{},
			Subagents: []showSubagent{},
			Permissions: showPerms{
				Allow: []string{},
				Deny:  []string{},
			},
		},
		Context: &showContext{
			Links: []showLink{},
			Docs:  []string{},
		},
	}
	for k, c := range m.Commands {
		sc := showCmd{
			Cmd:            commandString(c),
			Cwd:            defaultStr(c.Cwd, "."),
			TimeoutS:       defaultInt(c.TimeoutS, 600),
			Env:            nonNilMap(c.Env),
			StdinMode:      defaultStr(c.StdinMode, "close"),
			MaxOutputBytes: defaultInt(c.MaxOutputBytes, 65536),
			RequireTools:   nonNil(c.RequireTools),
		}
		d.Commands[k] = sc
	}
	for _, svc := range m.Services {
		ss := showSvc{
			Name: svc.Name,
			Cmd:  svc.Cmd,
			Cwd:  defaultStr(svc.Cwd, "."),
			Env:  nonNilMap(svc.Env),
		}
		if svc.Readiness.Port != nil {
			ss.Readiness.Port = svc.Readiness.Port
		}
		if svc.Readiness.HTTP != nil {
			ss.Readiness.HTTP = &showHTTP{URL: svc.Readiness.HTTP.URL, ExpectStatus: svc.Readiness.HTTP.ExpectStatus}
		}
		if svc.Readiness.Log != nil {
			ss.Readiness.Log = &showLog{Pattern: svc.Readiness.Log.Pattern, Stream: defaultStr(svc.Readiness.Log.Stream, "stdout")}
		}
		if svc.Stop != nil {
			ss.Stop = showStop{
				Signal:   defaultStr(svc.Stop.Signal, "SIGTERM"),
				TimeoutS: defaultInt(svc.Stop.TimeoutS, 10),
			}
		} else {
			ss.Stop = showStop{Signal: "SIGTERM", TimeoutS: 10}
		}
		d.Services = append(d.Services, ss)
	}
	if m.Boundaries != nil {
		d.Boundaries.DenyPaths = nonNil(m.Boundaries.DenyPaths)
		d.Boundaries.DenyCommands = nonNil(m.Boundaries.DenyCommands)
		d.Boundaries.DenyPathWhy = nonNilMap(m.Boundaries.DenyPathWhys)
		d.Boundaries.DenyCommandWhy = nonNilMap(m.Boundaries.DenyCommandWhys)
		// T5: report the declared classes and their expansion, and the
		// protected/generated paths (both empty when not declared, so a
		// manifest without them renders exactly what it rendered before).
		d.Boundaries.DenyClasses = nonNil(m.Boundaries.DenyClasses)
		globs := map[string][]string{}
		for _, id := range m.Boundaries.DenyClasses {
			globs[id] = manifest.BoundaryClassGlobs(id)
		}
		d.Boundaries.ClassGlobs = globs
		d.Boundaries.ProtectedPaths = nonNil(m.Boundaries.ProtectedPaths)
		d.Boundaries.ProtectedPathsWhy = nonNilMap(m.Boundaries.ProtectedPathWhys)
	}
	if t := m.Tooling; t != nil {
		for _, s := range t.MCP {
			d.Tooling.MCP = append(d.Tooling.MCP, showMCP{
				Name:      s.Name,
				Transport: s.Transport,
				Command:   s.Command,
				Args:      nonNil(s.Args),
				URL:       s.URL,
				EnvAllow:  nonNil(s.EnvAllow),
			})
		}
		d.Tooling.Skills = nonNil(t.Skills)
		for _, sa := range t.Subagents {
			d.Tooling.Subagents = append(d.Tooling.Subagents, showSubagent{
				Name:        sa.Name,
				Path:        sa.Path,
				Description: sa.Description,
			})
		}
		// S1: the declarative agents ride additively; the slice stays nil
		// when the manifest declares none, so the key is omitted.
		for _, a := range t.Agents {
			d.Tooling.Agents = append(d.Tooling.Agents, showAgent{Name: a.Name, Why: a.Why, When: a.When})
		}
		if t.Permissions != nil {
			d.Tooling.Permissions = showPerms{
				Allow: nonNil(t.Permissions.Allow),
				Deny:  nonNil(t.Permissions.Deny),
			}
		}
		if t.Model != nil {
			d.Tooling.Model = &showModel{Hint: t.Model.Hint, Reason: t.Model.Reason}
		}
	}
	// T7: the declarative tools allowlist and the handoff obligations. The
	// pointers stay nil when the manifest declares neither section, so the
	// envelope omits them and an undeclared manifest's bytes do not move.
	if t := m.Tools; t != nil {
		st := &showTools{Allowed: []showTool{}, Denied: []string{}}
		for _, e := range t.Allowed {
			st.Allowed = append(st.Allowed, showTool{Name: e.Name, Why: e.Why, Cost: e.Cost, When: e.When})
		}
		st.Denied = nonNil(t.Denied)
		d.Tools = st
	}
	if h := m.Handoff; h != nil {
		d.Handoff = &showHandoff{MustReport: nonNil(h.MustReport)}
	}
	if ctx := m.Context; ctx != nil {
		for _, l := range ctx.Links {
			d.Context.Links = append(d.Context.Links, showLink{Title: l.Title, URL: l.URL})
		}
		d.Context.Docs = nonNil(ctx.Docs)
	}
	// v5 provisioning (W3, R3): the prompts[] and jobs[] declarations ride
	// additively; the slices stay nil when the manifest declares neither, so
	// the keys are omitted and an undeclared manifest's bytes do not move.
	for _, p := range m.Prompts {
		d.Prompts = append(d.Prompts, showPrompt{ID: p.ID, Triggers: nonNil(p.Triggers), Match: p.Match, When: p.When, Text: p.Text})
	}
	for _, j := range m.Jobs {
		d.Jobs = append(d.Jobs, showJob{ID: j.ID, Cmd: j.Cmd, Cwd: j.Cwd, Env: j.Env, DependsOn: j.DependsOn, When: j.When})
	}
	// harness-major T1: the procedures[] declarations ride additively; the
	// slice stays nil when the manifest declares none, so the key is omitted
	// and an undeclared manifest's bytes do not move.
	for _, p := range m.Procedures {
		d.Procedures = append(d.Procedures, showProcedure{
			ID: p.ID, Triggers: nonNil(p.Triggers), Match: p.Match, When: p.When, Path: p.Path,
		})
	}
	// harness-major T2: the declarative hooks surface rides additively; the
	// pointer stays nil when the manifest declares no hooks, so the key is
	// omitted and an undeclared manifest's bytes do not move.
	d.Hooks = hooksFaceFrom(m)
	// harness-major T3: the declarative harness surface rides additively; the
	// slice stays nil when the manifest declares no stages, so the key is
	// omitted and an undeclared manifest's bytes do not move.
	d.Harness = harnessFaceFrom(m)
	// harness-major T5: the declarative ACP connector surface rides
	// additively; the pointer stays nil when the manifest declares no
	// surface, so the key is omitted and an undeclared manifest's bytes do
	// not move.
	d.ACP = acpFaceFrom(m)
	// harness-major T6: the declarative memory protocol surface rides
	// additively; the pointer stays nil when the manifest declares no
	// surface, so the key is omitted and an undeclared manifest's bytes do
	// not move.
	d.Memory = memoryFaceFrom(m)
	// U7: the declarative budgets group rides additively; the pointer stays
	// nil when the manifest declares no group, so the key is omitted and an
	// undeclared manifest's bytes do not move.
	if b := m.Budgets; b != nil {
		d.Budgets = &showBudgets{
			MaxTokens:      b.MaxTokens,
			MaxCommands:    b.MaxCommands,
			MaxWallSeconds: b.MaxWallSeconds,
			MaxWritesBytes: b.MaxWritesBytes,
		}
	}
	// U4: the restrict-only agent profile surface rides additively; the
	// pointer stays nil when the manifest declares no surface (or an empty
	// one — the key is never empty), so an undeclared manifest's bytes do
	// not move.
	d.AgentProfile = agentProfileFaceFrom(m)
	// faust-external-review-consolidation T2/S2: the composition provenance +
	// fingerprint ride additively; the pointer stays nil when the manifest
	// declares no composition.refs, so the key is omitted and an undeclared
	// manifest's envelope is byte-identical.
	d.Composition = prov
	// faust-profiles T3 (S5): the discovery face rides additively — the declared
	// profiles with their inheritance, so a consumer can discover which profiles
	// exist and how they inherit. The slice stays nil when the manifest declares
	// no profiles, so the key is omitted and an undeclared manifest's envelope
	// is byte-identical. Built from the manifest as declared (declaredProfiles),
	// independent of any --profile selection: the composed effective manifest
	// drops the profiles member, so this face never reads it from m.
	for _, p := range declaredProfiles {
		d.Profiles = append(d.Profiles, showProfile{Name: p.Name, Inherits: nonNilStrings(p.Inherits)})
	}
	return d
}

func renderShowText(m *manifest.Manifest, declaredProfiles []manifest.Profile, warnings []string, note string, w io.Writer) {
	fmt.Fprintf(w, "%s (%s)\n", m.Short, m.Name)
	fmt.Fprintf(w, "purpose: %s\n", m.Purpose)
	fmt.Fprintf(w, "path: %s\n", m.Path)
	if len(m.Stack) > 0 {
		fmt.Fprintf(w, "stack: %s\n", strings.Join(m.Stack, ", "))
	}
	if len(m.Commands) > 0 {
		fmt.Fprintln(w, "\ncommands:")
		for _, k := range sortedKeys(m.Commands) {
			c := m.Commands[k]
			fmt.Fprintf(w, "  %s: %s\n", k, commandString(c))
			if c.Cwd != "" {
				fmt.Fprintf(w, "    cwd: %s\n", c.Cwd)
			}
			if c.TimeoutS != nil {
				fmt.Fprintf(w, "    timeout_s: %d\n", *c.TimeoutS)
			}
			if len(c.Env) > 0 {
				fmt.Fprintln(w, "    env:")
				for _, ek := range sortedKeys(c.Env) {
					fmt.Fprintf(w, "      %s: %s\n", ek, c.Env[ek])
				}
			}
			if c.StdinMode != "" {
				fmt.Fprintf(w, "    stdin_mode: %s\n", c.StdinMode)
			}
			if c.MaxOutputBytes != nil {
				fmt.Fprintf(w, "    max_output_bytes: %d\n", *c.MaxOutputBytes)
			}
			if len(c.RequireTools) > 0 {
				fmt.Fprintf(w, "    require_tools: %s\n", strings.Join(c.RequireTools, ", "))
			}
		}
	}
	if len(m.Services) > 0 {
		fmt.Fprintln(w, "\nservices:")
		for _, s := range m.Services {
			fmt.Fprintf(w, "  %s\n", s.Name)
			fmt.Fprintf(w, "    cmd: %s\n", s.Cmd)
			if s.Cwd != "" {
				fmt.Fprintf(w, "    cwd: %s\n", s.Cwd)
			}
			if len(s.Env) > 0 {
				fmt.Fprintln(w, "    env:")
				for _, ek := range sortedKeys(s.Env) {
					fmt.Fprintf(w, "      %s: %s\n", ek, s.Env[ek])
				}
			}
			fmt.Fprintf(w, "    readiness: %s\n", readinessDetail(s.Readiness))
			if s.Stop != nil {
				sig := s.Stop.Signal
				if sig == "" {
					sig = "SIGTERM"
				}
				to := 10
				if s.Stop.TimeoutS != nil {
					to = *s.Stop.TimeoutS
				}
				fmt.Fprintf(w, "    stop: %s after %ds\n", sig, to)
			}
		}
	}
	if m.Boundaries != nil && (len(m.Boundaries.DenyPaths) > 0 || len(m.Boundaries.DenyCommands) > 0 ||
		len(m.Boundaries.DenyClasses) > 0 || len(m.Boundaries.ProtectedPaths) > 0) {
		fmt.Fprintln(w, "\nboundaries:")
		if len(m.Boundaries.DenyPaths) > 0 {
			fmt.Fprintln(w, "  deny_paths:")
			for _, p := range m.Boundaries.DenyPaths {
				fmt.Fprintf(w, "    - %s\n", p)
				if why := m.Boundaries.DenyPathWhys[p]; why != "" {
					fmt.Fprintf(w, "      why: %s\n", why)
				}
			}
		}
		if len(m.Boundaries.DenyCommands) > 0 {
			fmt.Fprintln(w, "  deny_commands:")
			for _, c := range m.Boundaries.DenyCommands {
				fmt.Fprintf(w, "    - %s\n", c)
				if why := m.Boundaries.DenyCommandWhys[c]; why != "" {
					fmt.Fprintf(w, "      why: %s\n", why)
				}
			}
		}
		// T5: classes render with their documented expansion; protected
		// paths render like deny_paths, with their why.
		if len(m.Boundaries.DenyClasses) > 0 {
			fmt.Fprintln(w, "  deny_classes:")
			for _, id := range m.Boundaries.DenyClasses {
				fmt.Fprintf(w, "    - %s (resolves to: %s)\n", id, strings.Join(manifest.BoundaryClassGlobs(id), ", "))
			}
		}
		if len(m.Boundaries.ProtectedPaths) > 0 {
			fmt.Fprintln(w, "  protected_paths:")
			for _, p := range m.Boundaries.ProtectedPaths {
				fmt.Fprintf(w, "    - %s\n", p)
				if why := m.Boundaries.ProtectedPathWhys[p]; why != "" {
					fmt.Fprintf(w, "      why: %s\n", why)
				}
			}
		}
	}
	if t := m.Tooling; t != nil {
		var toolingLines []string
		if len(t.MCP) > 0 {
			toolingLines = append(toolingLines, "  mcp:")
			for _, s := range t.MCP {
				toolingLines = append(toolingLines, fmt.Sprintf("    - name: %s", s.Name))
				toolingLines = append(toolingLines, fmt.Sprintf("      transport: %s", s.Transport))
				if s.Command != "" {
					toolingLines = append(toolingLines, fmt.Sprintf("      command: %s", s.Command))
					if len(s.Args) > 0 {
						toolingLines = append(toolingLines, fmt.Sprintf("      args: %s", strings.Join(s.Args, " ")))
					}
				}
				if s.URL != "" {
					toolingLines = append(toolingLines, fmt.Sprintf("      url: %s", s.URL))
				}
				if len(s.EnvAllow) > 0 {
					toolingLines = append(toolingLines, fmt.Sprintf("      env_allow: %s", strings.Join(s.EnvAllow, ", ")))
				}
			}
		}
		if len(t.Skills) > 0 {
			toolingLines = append(toolingLines, "  skills:")
			for _, sk := range t.Skills {
				toolingLines = append(toolingLines, fmt.Sprintf("    - %s", sk))
			}
		}
		if len(t.Subagents) > 0 {
			toolingLines = append(toolingLines, "  subagents:")
			for _, sa := range t.Subagents {
				toolingLines = append(toolingLines, fmt.Sprintf("    - name: %s", sa.Name))
				toolingLines = append(toolingLines, fmt.Sprintf("      path: %s", sa.Path))
				if sa.Description != "" {
					toolingLines = append(toolingLines, fmt.Sprintf("      description: %s", sa.Description))
				}
			}
		}
		// S1: the declarative agents render like the subagents, with their
		// optional why/when documentation. Declarative knowledge only: never
		// a grant, never an activation. W3 (R3): every declared value is
		// flattened by agentsLineSafe, so one declaration stays one line.
		if len(t.Agents) > 0 {
			toolingLines = append(toolingLines, "  agents:")
			for _, a := range t.Agents {
				toolingLines = append(toolingLines, fmt.Sprintf("    - name: %s", agentsLineSafe(a.Name)))
				if a.Why != "" {
					toolingLines = append(toolingLines, fmt.Sprintf("      why: %s", agentsLineSafe(a.Why)))
				}
				if a.When != "" {
					toolingLines = append(toolingLines, fmt.Sprintf("      when: %s", agentsLineSafe(a.When)))
				}
			}
		}
		if t.Permissions != nil && (len(t.Permissions.Allow) > 0 || len(t.Permissions.Deny) > 0) {
			toolingLines = append(toolingLines, "  permissions:")
			if len(t.Permissions.Allow) > 0 {
				toolingLines = append(toolingLines, "    allow:")
				for _, a := range t.Permissions.Allow {
					toolingLines = append(toolingLines, fmt.Sprintf("      - %s", a))
				}
			}
			if len(t.Permissions.Deny) > 0 {
				toolingLines = append(toolingLines, "    deny:")
				for _, d := range t.Permissions.Deny {
					toolingLines = append(toolingLines, fmt.Sprintf("      - %s", d))
				}
			}
		}
		if t.Model != nil {
			toolingLines = append(toolingLines, "  model:")
			if t.Model.Hint != "" {
				toolingLines = append(toolingLines, fmt.Sprintf("    hint: %s", t.Model.Hint))
			}
			if t.Model.Reason != "" {
				toolingLines = append(toolingLines, fmt.Sprintf("    reason: %s", t.Model.Reason))
			}
		}
		if len(toolingLines) > 0 {
			fmt.Fprintln(w, "\ntooling:")
			for _, l := range toolingLines {
				fmt.Fprintln(w, l)
			}
		}
	}
	// T7: the declarative tools allowlist and the handoff obligations. Both
	// render only when declared with content, so a manifest without them is
	// byte-identical (S3 preservation gate).
	if t := m.Tools; t != nil && (len(t.Allowed) > 0 || len(t.Denied) > 0) {
		fmt.Fprintln(w, "\ntools:")
		if len(t.Allowed) > 0 {
			fmt.Fprintln(w, "  allowed:")
			for _, e := range t.Allowed {
				line := fmt.Sprintf("    - %s", e.Name)
				if e.Cost != "" || e.When != "" {
					inner := e.Cost
					if e.When != "" {
						if inner != "" {
							inner += ", "
						}
						inner += "when " + e.When
					}
					line += fmt.Sprintf(" (%s)", inner)
				}
				if e.Why != "" {
					line += fmt.Sprintf(": %s", e.Why)
				}
				fmt.Fprintln(w, line)
			}
		}
		if len(t.Denied) > 0 {
			fmt.Fprintln(w, "  denied:")
			for _, d := range t.Denied {
				fmt.Fprintf(w, "    - %s\n", d)
			}
		}
	}
	if h := m.Handoff; h != nil && len(h.MustReport) > 0 {
		fmt.Fprintln(w, "\nhandoff:")
		fmt.Fprintln(w, "  must_report:")
		for _, item := range h.MustReport {
			fmt.Fprintf(w, "    - %s\n", item)
		}
	}
	if ctx := m.Context; ctx != nil && (len(ctx.Links) > 0 || len(ctx.Docs) > 0) {
		fmt.Fprintln(w, "\ncontext:")
		if len(ctx.Links) > 0 {
			fmt.Fprintln(w, "  links:")
			for _, l := range ctx.Links {
				fmt.Fprintf(w, "    - %s: %s\n", l.Title, l.URL)
			}
		}
		if len(ctx.Docs) > 0 {
			fmt.Fprintln(w, "  docs:")
			for _, d := range ctx.Docs {
				fmt.Fprintf(w, "    - %s\n", d)
			}
		}
	}
	// v5 provisioning (W3, R3): the prompts[] and jobs[] declarations render
	// as declarative knowledge — one line per entry, every declared value
	// flattened by agentsLineSafe — after context, the manifest's own encode
	// order. A manifest without them is byte-identical.
	if len(m.Prompts) > 0 {
		fmt.Fprintln(w, "\nprompts:")
		for _, p := range m.Prompts {
			fmt.Fprintf(w, "  %s\n", promptLine(p))
		}
	}
	if len(m.Jobs) > 0 {
		fmt.Fprintln(w, "\njobs:")
		for _, j := range m.Jobs {
			fmt.Fprintf(w, "  %s\n", jobLine(j))
		}
	}
	// harness-major T1: the procedures[] declarations render as declarative
	// knowledge — one line per entry, every declared value flattened by
	// agentsLineSafe — after jobs, the manifest's own encode order. A
	// manifest without them is byte-identical.
	if len(m.Procedures) > 0 {
		fmt.Fprintln(w, "\nprocedures:")
		for _, p := range m.Procedures {
			fmt.Fprintf(w, "  %s\n", procedureLine(p))
		}
	}
	// harness-major T2: the declarative hooks surface renders as declarative
	// knowledge — one line per declared entry in the canonical order — after
	// procedures, the manifest's own encode order. A manifest without the
	// surface is byte-identical.
	if h := m.Hooks; h != nil {
		fmt.Fprintln(w, "\nhooks:")
		hookLine := func(key string, e *manifest.HookEntry) {
			if e == nil {
				return
			}
			if e.Cmd != "" {
				fmt.Fprintf(w, "  %s: cmd %q\n", key, agentsLineSafe(e.Cmd))
				return
			}
			fmt.Fprintf(w, "  %s: %s\n", key, agentsLineSafe(e.Shorthand))
		}
		hookLine("pre_commit", h.PreCommit)
		hookLine("pre_push", h.PrePush)
		hookLine("ci", h.Ci)
	}
	// harness-major T3: the declarative harness surface renders as
	// declarative knowledge — one line per stage in declaration order, the
	// when annotation only when declared — after hooks, the manifest's own
	// encode order. A manifest without the surface is byte-identical.
	if stages := harnessFaceFrom(m); len(stages) > 0 {
		fmt.Fprintln(w, "\nharness:")
		for _, s := range stages {
			fmt.Fprintf(w, "  %s\n", harnessStageTextLine(s))
		}
	}
	// harness-major T5: the declarative ACP connector surface renders as
	// declarative knowledge — one `key: value` line per declared member —
	// after harness, the manifest's own encode order. A manifest without the
	// surface is byte-identical.
	if a := acpFaceFrom(m); a != nil {
		fmt.Fprintln(w, "\nacp:")
		if a.Enabled != nil {
			fmt.Fprintf(w, "  enabled: %t\n", *a.Enabled)
		}
		if a.Endpoint != "" {
			fmt.Fprintf(w, "  endpoint: %s\n", agentsLineSafe(a.Endpoint))
		}
		if a.Protocol != "" {
			fmt.Fprintf(w, "  protocol: %s\n", agentsLineSafe(a.Protocol))
		}
		if len(a.Capabilities) > 0 {
			fmt.Fprintf(w, "  capabilities: %s\n", strings.Join(a.Capabilities, ", "))
		}
	}
	// harness-major T6: the declarative memory protocol surface renders as
	// declarative knowledge — one `key: value` line per declared member —
	// after acp, the manifest's own encode order. A manifest without the
	// surface is byte-identical.
	if mem := memoryFaceFrom(m); mem != nil {
		fmt.Fprintln(w, "\nmemory:")
		if mem.Backend != "" {
			fmt.Fprintf(w, "  backend: %s\n", agentsLineSafe(mem.Backend))
		}
		if mem.Endpoint != "" {
			fmt.Fprintf(w, "  endpoint: %s\n", agentsLineSafe(mem.Endpoint))
		}
		if mem.Scope != "" {
			fmt.Fprintf(w, "  scope: %s\n", agentsLineSafe(mem.Scope))
		}
		if mem.TTLSeconds != nil {
			fmt.Fprintf(w, "  ttl_seconds: %d\n", *mem.TTLSeconds)
		}
	}
	// U7: the declarative budgets group renders as one compact line when
	// declared — the declared members in the fixed order, key=value. Absence
	// is unlimited and renders nothing, so a manifest without the group is
	// byte-identical.
	if b := m.Budgets; b != nil {
		fmt.Fprintf(w, "\nbudgets: %s\n", budgetsLine(b.MaxTokens, b.MaxCommands, b.MaxWallSeconds, b.MaxWritesBytes))
	}
	// U4: the restrict-only agent profile surface renders as declarative
	// knowledge — one `key: value` line per declared member — after budgets,
	// the manifest's own encode order. A manifest without the surface (or
	// with an empty one) is byte-identical.
	if ap := agentProfileFaceFrom(m); ap != nil {
		fmt.Fprintln(w, "\nagent_profile:")
		if len(ap.DenyPaths) > 0 {
			fmt.Fprintf(w, "  deny_paths: %s\n", agentProfileListText(ap.DenyPaths))
		}
		if len(ap.DenyCommands) > 0 {
			fmt.Fprintf(w, "  deny_commands: %s\n", agentProfileListText(ap.DenyCommands))
		}
		if len(ap.DenyClasses) > 0 {
			fmt.Fprintf(w, "  deny_classes: %s\n", agentProfileListText(ap.DenyClasses))
		}
		if ap.Why != "" {
			fmt.Fprintf(w, "  why: %s\n", agentsLineSafe(ap.Why))
		}
	}
	// faust-profiles T3 (S5): the discovery face — the declared profiles with
	// their inheritance, so a consumer can discover which profiles exist and how
	// they inherit ("el que llegue sabrá cuál debe usar o descubrir"). Rendered
	// only when the manifest declares profiles, so a manifest without them is
	// byte-identical. Built from the manifest as declared (declaredProfiles),
	// independent of any --profile selection. Declarative knowledge: discovery
	// only, never a grant and never an activation.
	if len(declaredProfiles) > 0 {
		fmt.Fprintln(w, "\nprofiles:")
		for _, p := range declaredProfiles {
			fmt.Fprintf(w, "  - %s\n", agentsLineSafe(p.Name))
			if len(p.Inherits) > 0 {
				fmt.Fprintf(w, "    inherits: %s\n", agentsLineSafe(strings.Join(p.Inherits, ", ")))
			} else {
				fmt.Fprintf(w, "    inherits: -\n")
			}
		}
	}
	if note != "" {
		fmt.Fprintln(w, note)
	}
	for _, wmsg := range warnings {
		fmt.Fprintf(w, "warning: %s\n", wmsg)
	}
}

// budgetsLine renders the declared budgets members as one compact line:
// key=value pairs in the fixed order max_tokens, max_commands,
// max_wall_seconds, max_writes_bytes; an absent member is unlimited and
// does not ride. An empty group renders "unlimited" (every dimension
// unlimited). Shared by the show and session text renderings.
func budgetsLine(maxTokens, maxCommands, maxWallSeconds, maxWritesBytes *int) string {
	var parts []string
	add := func(k string, v *int) {
		if v != nil {
			parts = append(parts, fmt.Sprintf("%s=%d", k, *v))
		}
	}
	add("max_tokens", maxTokens)
	add("max_commands", maxCommands)
	add("max_wall_seconds", maxWallSeconds)
	add("max_writes_bytes", maxWritesBytes)
	if len(parts) == 0 {
		return "unlimited"
	}
	return strings.Join(parts, " ")
}

// ── agent profile (U4): the restrict-only surface faces ──────────────────
//
// The agent_profile surface is RESTRICT-ONLY by construction: it has no
// allow members, it can only ADD restrictions on top of the manifest's own
// boundaries, and it NEVER grants (invariants 6-7): no capability, no
// fingerprint, no lockfile entry, no grant interaction, no spawn, no
// activation. It is declarative knowledge the harness loads and composes;
// jai_faust renders it and nothing more — it never changes a guard verdict
// and never exits differently because of one. The faces carry the declared
// members only — an absent member is omitted, never empty — and the whole
// key is omitted when the manifest declares no surface or an empty one, so
// an undeclared manifest's envelope is byte-identical to what it was before
// the surface existed.

// agentProfileFace is the JSON face of the restrict-only agent profile
// surface (U4): the declared members only. Shared by the show and session
// faces.
type agentProfileFace struct {
	DenyPaths    []string `json:"deny_paths,omitempty"`
	DenyCommands []string `json:"deny_commands,omitempty"`
	DenyClasses  []string `json:"deny_classes,omitempty"`
	Why          string   `json:"why,omitempty"`
}

// agentProfileFaceFrom maps the decoded manifest agent_profile surface to
// its JSON face; nil when the manifest declares no surface or an empty one
// (the key is absent, never empty).
func agentProfileFaceFrom(m *manifest.Manifest) *agentProfileFace {
	if m == nil || m.AgentProfile == nil {
		return nil
	}
	ap := m.AgentProfile
	if len(ap.DenyPaths) == 0 && len(ap.DenyCommands) == 0 && len(ap.DenyClasses) == 0 && ap.Why == "" {
		return nil
	}
	return &agentProfileFace{
		DenyPaths:    ap.DenyPaths,
		DenyCommands: ap.DenyCommands,
		DenyClasses:  ap.DenyClasses,
		Why:          ap.Why,
	}
}

// agentProfileListText renders one declared profile list as one line: the
// entries comma-joined, each flattened by agentsLineSafe so a newline inside
// an entry can never forge an additional contract line.
func agentProfileListText(items []string) string {
	flat := make([]string, 0, len(items))
	for _, it := range items {
		flat = append(flat, agentsLineSafe(it))
	}
	return strings.Join(flat, ", ")
}

// agentProfileLine renders the declared agent profile surface as one compact
// session-text line: key=value per declared member in the fixed order
// deny_paths, deny_commands, deny_classes, why (list entries comma-joined
// WITHOUT a space so the pairs stay unambiguous against the space-joined
// pair separator, like the budgets line), "-" when the surface is declared
// but empty. Every declared string is flattened by agentsLineSafe so the
// surface stays one line.
func agentProfileLine(ap *agentProfileFace) string {
	if ap == nil {
		return "-"
	}
	var parts []string
	addList := func(k string, items []string) {
		if len(items) == 0 {
			return
		}
		flat := make([]string, 0, len(items))
		for _, it := range items {
			flat = append(flat, agentsLineSafe(it))
		}
		parts = append(parts, k+"="+strings.Join(flat, ","))
	}
	addList("deny_paths", ap.DenyPaths)
	addList("deny_commands", ap.DenyCommands)
	addList("deny_classes", ap.DenyClasses)
	if ap.Why != "" {
		parts = append(parts, "why="+agentsLineSafe(ap.Why))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, " ")
}

func readinessDetail(r manifest.Readiness) string {
	switch {
	case r.Port != nil:
		return fmt.Sprintf("port %d", *r.Port)
	case r.HTTP != nil:
		return "http " + r.HTTP.URL
	case r.Log != nil:
		stream := r.Log.Stream
		if stream == "" {
			stream = "stdout"
		}
		return fmt.Sprintf("log %s (%s)", r.Log.Pattern, stream)
	}
	return "unknown"
}

// ── task-routed context (T6, S4) ─────────────────────────────────────────
//
// show --task <s> selects the context.tasks route the task string matches
// (most trigger hits, ties by declaration order, manifest.SelectTaskRoute)
// and renders ONLY the declared sections as compact text, measured against
// the route's budget. No match falls back to the documented default — the
// same content as plain show, clearly marked route: none, under the default
// budget — deterministically and non-interactively: exit 3 would treat a
// task string as an entity lookup, but a task is a routing query, and the
// agent's window must always receive something useful. Pure read: nothing is
// executed, nothing is written, and the output is a function of the manifest
// and the task string alone.

// showTaskData is the measurement carried in the faust/v1 envelope: what was
// asked, which route answered, which sections it rendered, and the cost of
// the call, so an agent can see what the slice cost before reading it.
type showTaskData struct {
	Task           string   `json:"task"`
	Route          string   `json:"route"`
	Sections       []string `json:"sections"`
	TokensEstimate int      `json:"tokens_estimate"`
	BudgetTokens   int      `json:"budget_tokens"`
	OverBudget     bool     `json:"over_budget"`
	Truncated      bool     `json:"truncated"`
	Content        string   `json:"content"`
	// Digest is the additive compact task-scoped digest (S1.1 of
	// faust-compact-digest): routed section names, the declared command route,
	// the declared boundaries and the capability/grant status in a few hundred
	// tokens. It rides before the intent-precision keys, so every pre-existing
	// key keeps its position, name and type (additive-only JSON).
	Digest *showTaskDigest `json:"digest,omitempty"`
	// RoutesDeclared and MatchedTriggers are the additive intent-precision
	// surface (SPEC §4.3, faust-intent-precision S1/S2): routes_declared is
	// the integer count of declared context.tasks routes (0 when the manifest
	// declares none), and matched_triggers carries exactly the literal trigger
	// strings of the winning route that matched the task, in declaration order
	// ([] on route: none). They ride before contract_generation, so every
	// pre-existing key — including contract_generation's documented last
	// position — keeps its position, name, type and meaning (additive-only
	// JSON). The triggers are observed inside the one selection pass
	// (manifest.SelectTaskRoutes) — one matching rule, one winner — never a
	// second matching rule, and they report the match, never re-route.
	RoutesDeclared  int      `json:"routes_declared"`
	MatchedTriggers []string `json:"matched_triggers"`
	// MatchedRouteIDs is the additive faust-audit-round2 S2 surface: every
	// route id whose triggers match the task string, in declaration order
	// ([] when none match and when the manifest declares no routes, so the key
	// is always present and never null). It rides after matched_triggers and
	// before the omitempty keys, so every pre-existing key keeps its name,
	// type and meaning, and contract_generation keeps its documented last
	// position. The ids come from the same single matching pass as the winner
	// (manifest.SelectTaskRoutes) — the one lowercase-substring rule, never a
	// second opinion and never a second pass — and they report which routes
	// the task touches; the winning route is still the one SelectTaskRoute
	// picks.
	MatchedRouteIDs []string `json:"matched_route_ids"`
	// Hints is the additive S2 surface (faust-agent-contract-ergonomics):
	// the winning route's declared hints actually emitted in the budgeted
	// content, in declaration order — a hint cut by truncation does not ride,
	// so the JSON face carries the same budget protection as the text ([] on
	// route: none and on a route whose emitted hints are none, so the key is
	// omitted and every pre-existing key — including contract_generation's
	// documented last position — keeps its position, name, type and meaning
	// (additive-only JSON). The hints also render inside content, after the
	// route's sections and its composed rules, and participate in the
	// budget and truncation like any other rendered text.
	Hints []string `json:"hints,omitempty"`
	// Procedures is the additive harness-major T1 injection record: the
	// procedures the task string matched, in declaration order, each with
	// its resolved document content — the machine face of the injection the
	// text face renders. Only the entries the budgeted content actually
	// emitted ride (a procedure cut by truncation does not ride, the same
	// discipline data.hints keeps), so the key is omitted when nothing was
	// injected and every pre-existing key — including contract_generation's
	// documented last position — keeps its position, name, type and meaning
	// (additive-only JSON).
	Procedures []showInjectedProcedure `json:"procedures,omitempty"`
	// ContractGeneration is the additive S1 surface (SPEC §4.3): the
	// deterministic identifier of the contract generation this binary serves,
	// the same value `schema --json` carries in its data, riding as the last
	// key of data so every pre-existing key keeps its position, name, type
	// and meaning (additive-only JSON). Because buildTaskSlice is the one
	// shared builder, `plan --task`'s embedded task_slice carries the same
	// value: it is the same object `show --task --json` serves.
	ContractGeneration string `json:"contract_generation"`
}

// taskDigestBudget is the documented token budget of the compact digest
// (SPEC §3.3): a few hundred tokens, measured with estimateTokens and
// truncated with truncateToBudget at a line boundary, exactly like the slice.
const taskDigestBudget = 300

// showTaskDigest is the compact, task-scoped digest: what the route names,
// which commands the manifest declares, which boundaries limit the work and
// the capability/grant status on this machine — the cheap expansion inside
// the slice object, never a substitute for the slice itself.
type showTaskDigest struct {
	Route        string   `json:"route"`
	Sections     []string `json:"sections"`
	Commands     []string `json:"commands"`
	Boundaries   []string `json:"boundaries"`
	Capabilities []string `json:"capabilities"`
	// CapabilityStates (faust-review-consolidation T3/S6) is the additive
	// SPEC §14 lifecycle state per capability id — authorized when granted,
	// resolved when not_granted or expired — derived from the grant status
	// the Capabilities entries already carry by the one mapping every
	// capability face uses (manifest.LifecycleStateForGrant). One entry per
	// capability, alongside — never instead of — the grant status.
	CapabilityStates map[string]string `json:"capability_states"`
	TokensEstimate   int               `json:"tokens_estimate"`
	BudgetTokens     int               `json:"budget_tokens"`
	Truncated        bool              `json:"truncated"`
	Content          string            `json:"content"`
}

func runShowTask(f flags, m *manifest.Manifest, res *validate.Result, stdout io.Writer) int {
	// The slice is built by the one shared builder (buildTaskSlice): `plan
	// --task` embeds the very same object, so route selection, budget,
	// truncation and the route: none fallback are one deterministic
	// behaviour, never restated (S2.2 of faust-agent-accessibility).
	slice := buildTaskSlice(m, filepath.Dir(res.ManifestPath), f.Task)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "show",
			OK:       true,
			Data:     slice,
			Warnings: nonNil(res.Warnings),
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}
	fmt.Fprintf(stdout, "route: %s\n", slice.Route)
	fmt.Fprint(stdout, slice.Content)
	if slice.Truncated {
		fmt.Fprintf(stdout, "[truncated: slice exceeded the %d-token budget]\n", slice.BudgetTokens)
	}
	for _, wmsg := range res.Warnings {
		fmt.Fprintf(stdout, "warning: %s\n", wmsg)
	}
	return 0
}

// buildTaskSlice is the deterministic slice builder shared by `show --task`
// and `plan --task` (S2.2 of faust-agent-accessibility): it selects the
// context.tasks route the task string matches (manifest.SelectTaskRoute: most
// trigger hits, ties by declaration order), renders ONLY the route's declared
// sections, measures the estimate against the route's budget, truncates at
// the budget when over, falls back to the full render marked route: none
// under the default budget when nothing matches, and attaches the additive
// compact digest (buildTaskDigest, which resolves capabilities against
// repoRoot). One implementation, both commands — plan never restates it.
func buildTaskSlice(m *manifest.Manifest, repoRoot, task string) showTaskData {
	var route *manifest.ContextTask
	var matched []string
	var matchedRouteIDs []string
	routesDeclared := 0
	if m.Context != nil {
		routesDeclared = len(m.Context.Tasks)
		// One matching pass, one rule (faust-intent-precision S2.2 +
		// faust-audit-round2 S2): the winner, its matched literal triggers and
		// every matched route id are observed together from the same
		// matchTaskRoutes result — never re-matched, never a second opinion,
		// and matched_route_ids never changes which route wins.
		sel := manifest.SelectTaskRoutes(m.Context.Tasks, task)
		route = sel.Route
		matched = sel.MatchedTriggers
		matchedRouteIDs = sel.MatchedRouteIDs
	}
	routeID := "none"
	sections := []string{}
	budget := manifest.ContextTaskBudgetDefault
	var content string
	var hints []string
	var hintLines string
	hintStart := 0
	// harness-major T1 injection state: the matched procedures, their
	// rendered lines and the per-entry line counts (the budget-truncated
	// face carries only the entries the text face actually emitted).
	var injected []showInjectedProcedure
	var procRendered []string
	var procEntryLines []int
	if route != nil {
		routeID = route.ID
		sections = append(sections, route.Sections...)
		if route.BudgetTokens != nil {
			budget = *route.BudgetTokens
		}
		content = renderTaskSections(m, route.Sections)
		// S3: compose the matching declared why text of the route's rules
		// (each an existing deny_classes id). Read-only: it renders text,
		// it never changes a verdict.
		for _, line := range composeRuleLines(m, route.Rules) {
			content += line + "\n"
		}
		// R5 (W3, v5 provisioning): compose the matching prompts[] text for
		// the matched route — the prompts whose triggers match the task
		// string, in declaration order, one flattened line each. Rendering
		// only: no process spawn, no prompt to jai_faust itself, no write into
		// another harness's configuration; trigger and when resolution here
		// is rendering, the launch-time assembly belongs to W4.
		for _, line := range composePromptLines(m.Prompts, task) {
			content += line + "\n"
		}
		// harness-major T1: auto-inject the procedures whose triggers match
		// the task — independent of the route (a procedures trigger is the
		// injection condition itself) — after the composed prompts and before
		// the route's hints, participating in the budget and truncation like
		// any other rendered text. Rendering only: no process spawn, no write
		// into another harness's configuration.
		content, injected, procRendered, procEntryLines = appendInjectedProcedures(
			content, m.Procedures, task, repoRoot)
		// S2: the route's hints render after the composed rules and
		// participate in the budget and truncation below like any other
		// rendered text. They are text for the harness to read — never an
		// injected prompt, never executed, never interactive. H1: the
		// declared free text is flattened (agentsLineSafe), so one hint
		// stays one line and an embedded newline can never forge a contract
		// line; the JSON face keeps the verbatim values.
		hints = route.Hints
		hintStart = len(content)
		for _, h := range hints {
			content += "hint: " + agentsLineSafe(h) + "\n"
		}
		hintLines = content[hintStart:]
	} else {
		// No match: the documented default — the same content as plain show.
		content = plainShowBody(m)
		// harness-major T1: the injection is independent of the route, so the
		// no-route fallback injects the matched procedures too.
		content, injected, procRendered, procEntryLines = appendInjectedProcedures(
			content, m.Procedures, task, repoRoot)
	}
	// The estimate is the cost of the whole slice the route wants to return,
	// measured before truncation; over_budget and truncated follow it.
	estimate := estimateTokens(content)
	over := estimate > budget
	truncated := false
	if over {
		content = truncateToBudget(content, budget)
		truncated = true
	}
	// H2: data.hints carries only the hints actually emitted in the
	// budgeted content. The hint lines are the slice's tail, rendered
	// consecutively, so the emitted set is the longest prefix whose rendered
	// line fits entirely inside the truncated content; a hint cut by
	// truncation does not ride, and the key stays omitted when none was
	// emitted (the additive omitempty shape).
	if truncated {
		emitted := 0
		off := hintStart
		for _, line := range strings.SplitAfter(hintLines, "\n") {
			if line == "" {
				break
			}
			if off+len(line) > len(content) {
				break
			}
			emitted++
			off += len(line)
		}
		hints = hints[:emitted]
		// harness-major T1: the injection record rides only the entries the
		// budgeted content actually emitted (the same discipline data.hints
		// keeps): a procedure cut by truncation does not ride.
		if len(injected) > 0 {
			injected = injected[:emittedProcedureEntries(content, procRendered, procEntryLines)]
		}
	}
	return showTaskData{
		Task:               task,
		Route:              routeID,
		Sections:           sections,
		TokensEstimate:     estimate,
		BudgetTokens:       budget,
		OverBudget:         over,
		Truncated:          truncated,
		ContractGeneration: schema.ContractGeneration(),
		Content:            content,
		Digest:             buildTaskDigest(m, repoRoot, routeID, sections),
		RoutesDeclared:     routesDeclared,
		MatchedTriggers:    nonNilStrings(matched),
		MatchedRouteIDs:    nonNilStrings(matchedRouteIDs),
		Hints:              nonNilStrings(hints),
		Procedures:         injected,
	}
}

// ── route listing (faust-audit-round2 S2) ────────────────────────────────
//
// show --routes is the compact discovery read: it lists the manifest's
// declared context.tasks routes — id, sections, budget, trigger count, hint
// count — without the full render, so an agent can choose a task phrase
// before spending a slice. Pure read: no spawn, no network, no write;
// deterministic (declaration order, no timestamps); exit 0 even when the
// manifest declares no routes.

// showRoutesData is the additive faust/v1 data payload of show --routes: the
// declared routes in declaration order and their count.
type showRoutesData struct {
	Routes         []showRoute `json:"routes"`
	RoutesDeclared int         `json:"routes_declared"`
}

// showRoute is one declared context.tasks route in its compact face: the id,
// the declared sections, the effective budget (the declared value, or
// ContextTaskBudgetDefault when the route declares none — the same effective
// budget the task slice renders under), the trigger count and the hint count.
type showRoute struct {
	ID           string   `json:"id"`
	Sections     []string `json:"sections"`
	BudgetTokens int      `json:"budget_tokens"`
	TriggerCount int      `json:"trigger_count"`
	HintCount    int      `json:"hint_count"`
}

// buildRoutesList lists the declared routes in declaration order, each with
// its effective budget; an empty manifest section yields an empty list, never
// nil, so the JSON face serializes routes as [] and never null.
func buildRoutesList(m *manifest.Manifest) []showRoute {
	routes := []showRoute{}
	if m.Context == nil {
		return routes
	}
	for _, t := range m.Context.Tasks {
		budget := manifest.ContextTaskBudgetDefault
		if t.BudgetTokens != nil {
			budget = *t.BudgetTokens
		}
		routes = append(routes, showRoute{
			ID:           t.ID,
			Sections:     nonNilStrings(t.Sections),
			BudgetTokens: budget,
			TriggerCount: len(t.Triggers),
			HintCount:    len(t.Hints),
		})
	}
	return routes
}

// runShowRoutes serves the route listing: one faust/v1 envelope with the
// additive data.routes and data.routes_declared on --json, or the compact
// text listing — exit 0 in both faces, even with no routes declared.
func runShowRoutes(f flags, m *manifest.Manifest, res *validate.Result, stdout io.Writer) int {
	routes := buildRoutesList(m)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "show",
			OK:       true,
			Data:     showRoutesData{Routes: routes, RoutesDeclared: len(routes)},
			Warnings: nonNil(res.Warnings),
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}
	fmt.Fprintf(stdout, "routes: %d\n", len(routes))
	for _, r := range routes {
		fmt.Fprintf(stdout, "- %s: sections=%s budget_tokens=%d triggers=%d hints=%d\n",
			r.ID, strings.Join(r.Sections, ","), r.BudgetTokens, r.TriggerCount, r.HintCount)
	}
	for _, wmsg := range res.Warnings {
		fmt.Fprintf(stdout, "warning: %s\n", wmsg)
	}
	return 0
}

// composeRuleLines renders the S3 rule composition of a route (faust-agent-
// contract-ergonomics): for each declared rule — an existing deny_classes id,
// validated at decode — the declared why text of every boundary entry that
// matches the class's documented expansion, in declaration order (deny_paths,
// then deny_commands, then protected_paths). An entry matches when either
// side covers the other under the deny_paths glob semantics
// (manifest.MatchPathGlob): the class glob read as the pattern against the
// declared entry — the codebase's class-matching convention (internal/cli/
// diff.go, detect.go) — or the declared entry read as the pattern against the
// class glob, so a specific declared entry such as `.git/hooks/pre-commit`
// composes a rule line and a `**` entry does not regress. An entry without a
// why contributes no line. Read-only: it composes text into the rendered
// slice; guard verdicts and the always-blocked tier are unchanged.
func composeRuleLines(m *manifest.Manifest, rules []string) []string {
	if m.Boundaries == nil || len(rules) == 0 {
		return nil
	}
	type boundaryEntry struct{ pattern, why string }
	var declared []boundaryEntry
	for _, p := range m.Boundaries.DenyPaths {
		declared = append(declared, boundaryEntry{p, m.Boundaries.DenyPathWhys[p]})
	}
	for _, c := range m.Boundaries.DenyCommands {
		declared = append(declared, boundaryEntry{c, m.Boundaries.DenyCommandWhys[c]})
	}
	for _, p := range m.Boundaries.ProtectedPaths {
		declared = append(declared, boundaryEntry{p, m.Boundaries.ProtectedPathWhys[p]})
	}
	var out []string
	for _, id := range rules {
		globs := manifest.BoundaryClassGlobs(id)
		for _, e := range declared {
			if e.why == "" {
				continue
			}
			for _, g := range globs {
				if manifest.MatchPathGlob(g, e.pattern) || manifest.MatchPathGlob(e.pattern, g) {
					// H1: the declared free text is flattened (agentsLineSafe),
					// so one declaration stays one line; the JSON faces keep
					// the verbatim values.
					out = append(out, fmt.Sprintf("rules.%s %s: %s", id, agentsLineSafe(e.pattern), agentsLineSafe(e.why)))
					break
				}
			}
		}
	}
	return out
}

// nonNilStrings returns items as an empty (never nil) slice, so an additive
// JSON array key serializes as [] and never null (faust-intent-precision
// S2.1: matched_triggers is [] on route: none).
func nonNilStrings(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

// promptLine renders one declared prompt as a single line: id, when,
// triggers and text. Every declared value is flattened by agentsLineSafe, so
// one entry stays one line and an embedded newline can never forge a
// contract line (W3, R3).
func promptLine(p manifest.Prompt) string {
	line := fmt.Sprintf("- %s (when: %s) triggers: %s",
		agentsLineSafe(p.ID), agentsLineSafe(p.When),
		agentsLineSafe(strings.Join(p.Triggers, ", ")))
	// harness-major T1: the match annotation rides only for a non-default
	// mode — a declared substring match renders byte-identically to the
	// absent default (the JSON declaration face carries the declared value).
	if p.Match != "" && p.Match != manifest.MatchSubstring {
		line += fmt.Sprintf(" (match: %s)", agentsLineSafe(p.Match))
	}
	return line + ": " + agentsLineSafe(p.Text)
}

// procedureLine renders one procedures[] declaration (harness-major T1) as
// one compact line: id, when, triggers, the document path, and the match
// annotation only for a non-default mode — a declared substring match
// renders byte-identically to the absent default (the JSON declaration
// face carries the declared value). Every declared value is flattened by
// agentsLineSafe so one entry stays one line.
func procedureLine(p manifest.Procedure) string {
	line := fmt.Sprintf("- %s (when: %s) triggers: %s",
		agentsLineSafe(p.ID), agentsLineSafe(p.When),
		agentsLineSafe(strings.Join(p.Triggers, ", ")))
	if p.Match != "" && p.Match != manifest.MatchSubstring {
		line += fmt.Sprintf(" (match: %s)", agentsLineSafe(p.Match))
	}
	line += fmt.Sprintf(" path: %s", agentsLineSafe(p.Path))
	return line
}

// jobLine renders one declared job as a single line: id, cmd, then the
// optional cwd/env/depends_on/when in parentheses. Every declared value is
// flattened by agentsLineSafe (W3, R3).
func jobLine(j manifest.Job) string {
	line := fmt.Sprintf("- %s: %s", agentsLineSafe(j.ID), agentsLineSafe(j.Cmd))
	var extras []string
	if j.Cwd != "" {
		extras = append(extras, "cwd: "+agentsLineSafe(j.Cwd))
	}
	if len(j.Env) > 0 {
		var envs []string
		for _, k := range sortedKeys(j.Env) {
			envs = append(envs, agentsLineSafe(k)+"="+agentsLineSafe(j.Env[k]))
		}
		extras = append(extras, "env: "+strings.Join(envs, ", "))
	}
	if len(j.DependsOn) > 0 {
		var deps []string
		for _, d := range j.DependsOn {
			deps = append(deps, agentsLineSafe(d))
		}
		extras = append(extras, "depends_on: "+strings.Join(deps, ", "))
	}
	if j.When != "" {
		extras = append(extras, "when: "+agentsLineSafe(j.When))
	}
	if len(extras) > 0 {
		line += " (" + strings.Join(extras, ", ") + ")"
	}
	return line
}

// composePromptLines renders the v5 provisioning prompt composition of a
// matched task route (W3, R5): for every declared prompt whose triggers
// match the task string under the prompt's match mode (manifest.
// TriggerMatches — harness-major T1: substring, the default and the absent
// value, is the same lowercase-substring rule the context.tasks triggers
// use; regex and glob match verbatim), one line
// `prompt: <id> (when: <when>): <text>` in declaration order, every
// declared value flattened by agentsLineSafe so one entry stays one line.
// Rendering only: it composes text for the reader, it never spawns a
// process, never prompts jai_faust itself and never writes another
// harness's configuration; the launch-time assembly by when and triggers
// belongs to W4.
func composePromptLines(prompts []manifest.Prompt, task string) []string {
	if len(prompts) == 0 {
		return nil
	}
	var out []string
	for _, p := range prompts {
		if !manifest.TriggerMatches(p.Match, p.Triggers, task) {
			continue
		}
		out = append(out, fmt.Sprintf("prompt: %s (when: %s): %s",
			agentsLineSafe(p.ID), agentsLineSafe(p.When), agentsLineSafe(p.Text)))
	}
	return out
}

// ── procedures injection (harness-major T1) ───────────────────────────────
//
// The auto-injectable procedure surface: when a procedures[] trigger
// matches the task under the entry's match mode, the procedure document is
// injected into the task slice — its header and content render as text and
// the matched entries ride as the additive data.procedures record. The
// selection mirrors the launch-time prompt selection: when==always injects
// unconditionally, when==task_match injects on a trigger match of a
// non-empty task, when==check_failed is the check-failure remediation
// surface and is never injected on a task surface. Rendering only: no
// process spawn, no write into another harness's configuration (invariant
// 9); the document is data, never executed.

// injectProcedures selects the procedures the task surface injects for the
// task string and resolves each selected document's content from the repo.
// A document the read cannot reach is skipped: the containment machinery
// (the validate layer for show, the session layer for session) has already
// failed those manifests closed, so the skip is unreachable on a valid
// manifest and a read never turns a declared procedure into a crash.
func injectProcedures(procedures []manifest.Procedure, task, repoRoot string) []showInjectedProcedure {
	var out []showInjectedProcedure
	for _, p := range procedures {
		if !procedureSelected(p.When, p.Match, p.Triggers, task) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(repoRoot, p.Path))
		if err != nil {
			continue
		}
		out = append(out, showInjectedProcedure{
			ID:      p.ID,
			Path:    p.Path,
			When:    p.When,
			Match:   p.Match,
			Content: strings.TrimSuffix(string(data), "\n"),
		})
	}
	return out
}

// procedureSelected reports whether a declaration is selected for injection
// on a task surface: when==always unconditionally; when==task_match on a
// non-empty task whose string matches any trigger under the entry's match
// mode (manifest.TriggerMatches — the one deterministic matching rule);
// when==check_failed never (the check-failure remediation surface the
// launch selection also excludes).
func procedureSelected(when, match string, triggers []string, task string) bool {
	switch when {
	case "always":
		return true
	case "task_match":
		return task != "" && manifest.TriggerMatches(match, triggers, task)
	default:
		return false
	}
}

// appendInjectedProcedures renders the procedures the task string matches
// (harness-major T1) onto content and returns the new content plus the
// injection state: the matched entries, their rendered lines and the
// per-entry line counts the truncation protection consumes.
func appendInjectedProcedures(content string, procedures []manifest.Procedure, task, repoRoot string) (string, []showInjectedProcedure, []string, []int) {
	injected := injectProcedures(procedures, task, repoRoot)
	rendered, entryLines := renderInjectedProcedureLines(injected)
	for _, line := range rendered {
		content += line + "\n"
	}
	return content, injected, rendered, entryLines
}

// renderInjectedProcedureLines renders the injected procedures as text
// lines — one header line `procedure: <id> (when: <when>) <path>:` per
// entry followed by the document content indented two spaces — and returns,
// per entry, how many lines it rendered. It is the one renderer the show
// task slice and the session task slice share, so an injected procedure
// looks the same on both faces.
func renderInjectedProcedureLines(injected []showInjectedProcedure) (lines []string, entryLines []int) {
	for _, inj := range injected {
		lines = append(lines, fmt.Sprintf("procedure: %s (when: %s) %s:",
			agentsLineSafe(inj.ID), agentsLineSafe(inj.When), agentsLineSafe(inj.Path)))
		n := 1
		for _, cl := range strings.Split(inj.Content, "\n") {
			if cl == "" {
				lines = append(lines, "")
			} else {
				lines = append(lines, "  "+cl)
			}
			n++
		}
		entryLines = append(entryLines, n)
	}
	return lines, entryLines
}

// emittedProcedureEntries counts how many of the injected entries were
// fully emitted in the budget-truncated content: the rendered lines are
// consumed in order and an entry whose lines are cut by truncation does not
// ride (the same discipline data.hints keeps). rendered carries the lines
// without their trailing newlines; each contributed line+"\n" to content.
func emittedProcedureEntries(content string, rendered []string, entryLines []int) int {
	off := 0
	emitted := 0
	for i, n := range entryLines {
		full := true
		for _, line := range rendered[off : off+n] {
			if off+len(line)+1 > len(content) {
				full = false
				break
			}
			off += len(line) + 1
		}
		if !full {
			break
		}
		emitted = i + 1
	}
	return emitted
}

// buildTaskDigest builds the compact task-scoped digest (S1.1): the routed
// section names, the declared command route (sorted keys), the declared
// boundaries and the capability/grant status on this machine, measured with
// estimateTokens and bounded by taskDigestBudget via truncateToBudget. It is
// a pure function of the manifest, the routes and the grants state; a grants
// file the read cannot trust grants nothing here, exactly like the slice
// builder's caller expects of a read.
func buildTaskDigest(m *manifest.Manifest, repoRoot, routeID string, sections []string) *showTaskDigest {
	d := &showTaskDigest{
		Route:            routeID,
		Sections:         append([]string{}, sections...),
		Commands:         []string{},
		Boundaries:       []string{},
		Capabilities:     []string{},
		CapabilityStates: map[string]string{},
		BudgetTokens:     taskDigestBudget,
	}
	for _, k := range sortedKeys(m.Commands) {
		if m.Commands[k] != nil {
			d.Commands = append(d.Commands, k)
		}
	}
	var bb strings.Builder
	renderTaskSection(&bb, m, "boundaries")
	for _, line := range strings.Split(strings.TrimSuffix(bb.String(), "\n"), "\n") {
		if line != "" {
			d.Boundaries = append(d.Boundaries, line)
		}
	}
	store := grant.NewStore(grant.GrantsPath())
	// A read never fails over an unusable grants file: a failed load leaves
	// the store empty, so every capability reports not_granted.
	_ = store.Load()
	for _, cap := range suite.Resolve(m, repoRoot) {
		status := "not_granted"
		switch store.State(cap.Fingerprint) {
		case grant.GrantActive:
			status = "granted"
		case grant.GrantExpired:
			status = "expired"
		}
		d.Capabilities = append(d.Capabilities, cap.ID+" "+status)
		// T3/S6: the additive §14 lifecycle state per capability id, derived
		// from the grant status by the one mapping every capability face uses.
		d.CapabilityStates[cap.ID] = manifest.LifecycleStateForGrant(status)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "route: %s\n", routeID)
	fmt.Fprintf(&b, "sections: %s\n", joinOrNone(d.Sections))
	fmt.Fprintf(&b, "commands: %s\n", joinOrNone(d.Commands))
	for _, line := range d.Boundaries {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	// R4 (W3): the capabilities line flattens every capability id with
	// agentsLineSafe, so a newline inside an agent or job name can never
	// forge an additional contract line; the JSON face above keeps the
	// verbatim ids (H1: the JSON faces are never flattened).
	capLines := make([]string, 0, len(d.Capabilities))
	for _, c := range d.Capabilities {
		capLines = append(capLines, agentsLineSafe(c))
	}
	fmt.Fprintf(&b, "capabilities: %s\n", joinOrNone(capLines))
	content := b.String()
	if estimateTokens(content) > taskDigestBudget {
		content = truncateToBudget(content, taskDigestBudget)
		d.Truncated = true
	}
	d.Content = content
	d.TokensEstimate = estimateTokens(content)
	return d
}

// joinOrNone joins items for a digest line, naming an empty list as "none".
func joinOrNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}

// plainShowBody renders the same body plain show renders — header plus every
// declared section — without the machine-state note or the warnings tail, so
// the no-match fallback stays a pure function of the manifest. The profiles
// discovery face is a plain-show discovery surface, not a contract section, so
// the task-slice fallback does not carry it (nil declared profiles).
func plainShowBody(m *manifest.Manifest) string {
	var b strings.Builder
	renderShowText(m, nil, nil, "", &b)
	return b.String()
}

// renderTaskSections renders only the declared sections as compact text, in
// declaration order: one line per entry, no header, no why documentation, no
// glob expansion — the slice is the cheap pointer; the full contract stays
// one command away (plain show).
func renderTaskSections(m *manifest.Manifest, sections []string) string {
	var b strings.Builder
	for _, sec := range sections {
		renderTaskSection(&b, m, sec)
	}
	return b.String()
}

func renderTaskSection(b *strings.Builder, m *manifest.Manifest, sec string) {
	switch {
	case sec == "commands" || strings.HasPrefix(sec, "commands."):
		keys := sortedKeys(m.Commands)
		if key, ok := strings.CutPrefix(sec, "commands."); ok && key != "" {
			// Existence was validated at decode (unknown_section).
			keys = []string{key}
		}
		for _, k := range keys {
			c := m.Commands[k]
			if c == nil {
				continue
			}
			fmt.Fprintf(b, "commands.%s: %s\n", k, commandString(c))
		}
	case sec == "services":
		for _, s := range m.Services {
			fmt.Fprintf(b, "services.%s: %s (ready: %s)\n", s.Name, s.Cmd, readinessDetail(s.Readiness))
		}
	case sec == "boundaries":
		if bd := m.Boundaries; bd != nil {
			renderListLine(b, "boundaries.deny_paths", bd.DenyPaths)
			renderListLine(b, "boundaries.deny_commands", bd.DenyCommands)
			renderListLine(b, "boundaries.deny_classes", bd.DenyClasses)
			renderListLine(b, "boundaries.protected_paths", bd.ProtectedPaths)
		}
	case sec == "tooling":
		if t := m.Tooling; t != nil {
			renderListLine(b, "tooling.skills", t.Skills)
			for _, s := range t.MCP {
				fmt.Fprintf(b, "tooling.mcp: %s (%s)\n", s.Name, s.Transport)
			}
			for _, sa := range t.Subagents {
				fmt.Fprintf(b, "tooling.subagents: %s (%s)\n", sa.Name, sa.Path)
			}
			// S1: the declarative agents travel inside a task slice's budget
			// as one compact line per entry — name with its why, no other
			// prose. H3: a declared `when` renders on that same line
			// (`tooling.agents: <name> (<why>) when: <when>`); an agent
			// without `when` keeps the previous format. H1: every declared
			// value is flattened (agentsLineSafe), so one declaration stays
			// one line.
			for _, a := range t.Agents {
				line := fmt.Sprintf("tooling.agents: %s", agentsLineSafe(a.Name))
				if a.Why != "" {
					line += " (" + agentsLineSafe(a.Why) + ")"
				}
				if a.When != "" {
					line += " when: " + agentsLineSafe(a.When)
				}
				fmt.Fprintln(b, line)
			}
			if t.Permissions != nil {
				renderListLine(b, "tooling.permissions.allow", t.Permissions.Allow)
				renderListLine(b, "tooling.permissions.deny", t.Permissions.Deny)
			}
			if t.Model != nil && t.Model.Hint != "" {
				fmt.Fprintf(b, "tooling.model: %s\n", t.Model.Hint)
			}
		}
	case sec == "tools":
		// T7: the tools allowlist travels inside a task slice's budget as one
		// compact line per side — name with cost and when, no why prose.
		if t := m.Tools; t != nil {
			var allowed []string
			for _, e := range t.Allowed {
				s := e.Name
				if e.Cost != "" || e.When != "" {
					inner := e.Cost
					if e.When != "" {
						if inner != "" {
							inner += ", "
						}
						inner += "when " + e.When
					}
					s += " (" + inner + ")"
				}
				allowed = append(allowed, s)
			}
			renderListLine(b, "tools.allowed", allowed)
			renderListLine(b, "tools.denied", t.Denied)
		}
	case sec == "context":
		if ctx := m.Context; ctx != nil {
			renderListLine(b, "context.docs", ctx.Docs)
			for _, l := range ctx.Links {
				fmt.Fprintf(b, "context.links: %s (%s)\n", l.Title, l.URL)
			}
		}
	case sec == "environment":
		if s := m.Setup; s != nil {
			var deps []string
			if s.Dependencies.Language != "" {
				deps = append(deps, s.Dependencies.Language)
			}
			if s.Dependencies.Version != "" {
				deps = append(deps, s.Dependencies.Version)
			}
			if len(deps) > 0 {
				line := strings.Join(deps, " ")
				if s.Dependencies.PackageManager != "" {
					line += " (" + s.Dependencies.PackageManager + ")"
				}
				fmt.Fprintf(b, "environment.dependencies: %s\n", line)
			}
			for _, e := range s.Environment {
				fmt.Fprintf(b, "environment: %s\n", e)
			}
		}
	}
}

func renderListLine(b *strings.Builder, label string, items []string) {
	if len(items) > 0 {
		fmt.Fprintf(b, "%s: %s\n", label, strings.Join(items, ", "))
	}
}

// ── toolkit pseudo-language (faust-toolkit-language S1) ───────────────────
//
// show --toolkit renders one compact, deterministic pseudo-language block of
// the declared toolkit: tools, denied tools, MCP servers, skills, subagents,
// permissions and the model hint, each with its declared purpose/cost/when
// and its computed grant status. It is a pure rendering of jai_faust.yml plus
// machine grant state — never a loader, never policy, and it executes
// nothing (S2): no fingerprints in text (they stay in plan --json), no `how`
// for tooling types (jai_faust has no loader semantics), no invocation recipes
// that imply execution, no environment expansion, no LLM judgement, no
// relevance scoring. The block is never authoritative policy: jai_faust.yml,
// guard verdicts and grants remain the contract.

// renderToolkitBlock writes the block: the header line always, then one
// record per line in the fixed field order of S1.2 — tool, denied, mcp,
// skill, subagent, perm, model, report, procedure — each section omitted
// when empty. Values are verbatim with newlines flattened by agentsLineSafe
// (the existing line-safety helper); a missing or unknown value renders as
// "-". Declaration order is preserved for every list, so the block is a pure
// function of the manifest and the grants state (invariant 5).
func renderToolkitBlock(m *manifest.Manifest, repoRoot string, w io.Writer) {
	fmt.Fprintln(w, "toolkit: v1")
	statuses := toolkitGrantStatuses(m, repoRoot)
	if t := m.Tools; t != nil {
		for _, e := range t.Allowed {
			fmt.Fprintf(w, "tool %s cost=%s when=%s why=%s\n",
				agentsLineSafe(e.Name), toolkitField(e.Cost), toolkitField(e.When), toolkitField(e.Why))
		}
		for _, d := range t.Denied {
			fmt.Fprintf(w, "denied %s\n", agentsLineSafe(d))
		}
	}
	if t := m.Tooling; t != nil {
		for _, s := range t.MCP {
			fmt.Fprintf(w, "mcp %s transport=%s tools=%d grant=%s\n",
				agentsLineSafe(s.Name), toolkitField(s.Transport), len(s.Tools),
				toolkitGrantOf(statuses, "mcp/"+s.Name))
		}
		for _, sk := range t.Skills {
			fmt.Fprintf(w, "skill %s grant=%s\n", agentsLineSafe(sk), toolkitGrantOf(statuses, "skills/"+sk))
		}
		for _, sa := range t.Subagents {
			fmt.Fprintf(w, "subagent %s grant=%s\n", agentsLineSafe(sa.Name), toolkitGrantOf(statuses, "subagents/"+sa.Name))
		}
		if p := t.Permissions; p != nil && (len(p.Allow) > 0 || len(p.Deny) > 0) {
			fmt.Fprintf(w, "perm allow=%d deny=%d\n", len(p.Allow), len(p.Deny))
		}
		if mo := t.Model; mo != nil {
			fmt.Fprintf(w, "model hint=%s\n", toolkitField(mo.Hint))
		}
	}
	if h := m.Handoff; h != nil {
		for _, item := range h.MustReport {
			fmt.Fprintf(w, "report %s\n", agentsLineSafe(item))
		}
	}
	// harness-major T1: the declared procedures[] render additively as one
	// record per entry after the report records — the id, the declared when,
	// the triggers, the declared match mode ("-" when absent, the toolkit
	// convention for a missing value) and the document path. Procedures are
	// declarative knowledge, never capabilities: no grant status rides. The
	// section renders only when declared: a manifest without procedures
	// keeps the block it had before (byte-identical).
	if len(m.Procedures) > 0 {
		for _, p := range m.Procedures {
			fmt.Fprintf(w, "procedure %s when=%s triggers=%s match=%s path=%s\n",
				agentsLineSafe(p.ID), toolkitField(p.When),
				toolkitField(strings.Join(p.Triggers, ",")),
				toolkitField(p.Match), toolkitField(p.Path))
		}
	}
}

// toolkitField renders one verbatim value: newlines flattened by the
// existing line-safety helper, missing or empty as "-".
func toolkitField(s string) string {
	if s == "" {
		return "-"
	}
	return agentsLineSafe(s)
}

// toolkitGrantStatuses computes the grant status of every capability the
// manifest declares, keyed by capability id, with the same fail-closed rule
// as the task digest (buildTaskDigest): a grants file the load cannot trust
// leaves the store empty, so every capability reports not_granted. The
// vocabulary is exactly the one plan/digest serve: granted|not_granted|expired.
func toolkitGrantStatuses(m *manifest.Manifest, repoRoot string) map[string]string {
	store := grant.NewStore(grant.GrantsPath())
	// A read never fails over an unusable grants file: a failed load leaves
	// the store empty, so every capability reports not_granted.
	_ = store.Load()
	statuses := map[string]string{}
	for _, cap := range suite.Resolve(m, repoRoot) {
		status := "not_granted"
		switch store.State(cap.Fingerprint) {
		case grant.GrantActive:
			status = "granted"
		case grant.GrantExpired:
			status = "expired"
		}
		statuses[cap.ID] = status
	}
	return statuses
}

// toolkitGrantOf looks up one capability's status; an id the resolution
// never produced fails closed as not_granted, exactly like an unusable
// grants file.
func toolkitGrantOf(statuses map[string]string, id string) string {
	if s, ok := statuses[id]; ok {
		return s
	}
	return "not_granted"
}

// estimateTokens approximates a token count as one token per four characters
// (runes): deterministic, dependency-free and stable across jai_faust versions —
// the documented approximation the budget is measured against (SPEC §3.3).
func estimateTokens(s string) int {
	return (utf8.RuneCountInString(s) + 3) / 4
}

// truncateToBudget cuts s to the documented budget (one token per four
// characters), at the last line boundary within the budget when there is one,
// so the slice never ends mid-line and never exceeds the budget.
func truncateToBudget(s string, budget int) string {
	runes := []rune(s)
	if len(runes) <= budget*4 {
		return s
	}
	cut := budget * 4
	for cut > 0 && runes[cut-1] != '\n' {
		cut--
	}
	if cut == 0 {
		return string(runes[:budget*4])
	}
	return string(runes[:cut])
}

// agentsBeginMarker / agentsEndMarker delimit the jai_faust delivery block inside
// AGENTS.md (SPEC §4.3.1). init --agents-md installs exactly this block; show
// --agents-md renders it.
const (
	agentsBeginMarker = "<!-- jai_faust:begin -->"
	agentsEndMarker   = "<!-- jai_faust:end -->"
)

// agentsDegradedModeLine is the one factual line both delivery modes carry
// (SPEC §4.3.1, degraded-mode fallback, S1 of faust-agent-accessibility):
// the committed contract path is named ONLY as the degraded-mode fallback —
// never as the primary interface, the commands remain the interface — and it
// states that machine grants are not in the committed file. Both modes render
// the same bytes, so `init --agents-md` stays byte-identical to
// `show --agents-md` and the pointer's fallback needs no second wording.
// Behaviour-only: it names no grant command (S28.1), no service env values,
// no readiness URLs and no manifest command strings.
const agentsDegradedModeLine = "Degraded mode: the committed `jai_faust.yml` at the repository root is the contract to read directly when `jai_faust` is unavailable or reports `unknown_field`; machine grants are not in it. `jai_faust show --task \"<task>\"` with a task matching no route renders the whole contract."

// agentsMDBlock renders the AGENTS.md delivery block as a string. init
// --agents-md installs it through this same rendering so the installed block
// is byte-identical to `show --agents-md`.
func agentsMDBlock(m *manifest.Manifest) string {
	var b strings.Builder
	renderAgentsMD(m, &b)
	return b.String()
}

// agentsMDBlockMode renders the AGENTS.md delivery block in the requested
// delivery mode (S5.1): pointer reuses renderAgentsMDPointer — the one
// pointer renderer `show --agents-md --mode pointer` reads — so the block
// `init --agents-md --mode pointer` installs is byte-identical to that read
// surface; anything else renders the compiled block, which stays byte-
// identical to what flagless `init --agents-md` installed before the mode
// existed. contractPath is the manifest path relative to the repository root
// (contractPathFor).
func agentsMDBlockMode(m *manifest.Manifest, mode, contractPath string) string {
	if mode == "pointer" {
		var b strings.Builder
		renderAgentsMDPointer(m, contractPath, &b)
		return b.String()
	}
	return agentsMDBlock(m)
}

func renderAgentsMD(m *manifest.Manifest, w io.Writer) {
	fmt.Fprintln(w, agentsBeginMarker)
	fmt.Fprintln(w, "## jai_faust")
	// S28.8: the block opens with behaviour, not with a provenance sentence.
	// Every section below brings its own leading blank line, so the header is
	// separated from the first one and no section is doubled.
	build, hasBuild := m.Commands["build"]
	test, hasTest := m.Commands["test"]
	buildStr := ""
	testStr := ""
	if hasBuild {
		buildStr = commandString(build)
	}
	if hasTest {
		testStr = commandString(test)
	}
	if buildStr != "" || testStr != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Commands:")
		if buildStr != "" {
			fmt.Fprintf(w, "- build: `%s`\n", buildStr)
		}
		if testStr != "" {
			fmt.Fprintf(w, "- test: `%s`\n", testStr)
		}
	}
	if declaresChecks(m) {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Attribution:")
		fmt.Fprintln(w, "- baseline: `jai_faust baseline` records what each declared check returned at this tree.")
		fmt.Fprintln(w, "- delta: `jai_faust delta` names the declared checks that newly fail against that record.")
		fmt.Fprintln(w, "- check: `jai_faust check` measures the declared checks and attributes them against that record in one invocation.")
	}
	if len(m.Services) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Services:")
		for _, s := range m.Services {
			switch {
			case s.Readiness.HTTP != nil:
				fmt.Fprintf(w, "- %s: %s\n", agentsLineSafe(s.Name), agentsLineSafe(s.Readiness.HTTP.URL))
			case s.Readiness.Port != nil:
				fmt.Fprintf(w, "- %s: port %d\n", agentsLineSafe(s.Name), *s.Readiness.Port)
			default:
				fmt.Fprintf(w, "- %s\n", agentsLineSafe(s.Name))
			}
		}
		fmt.Fprintln(w)
		fmt.Fprintln(w, "`jai_faust up [service...]` starts the named services (all when none are named) and returns only once the declared readiness passes; a service that fails readiness is killed and `jai_faust up` exits 4. `jai_faust down [service...]` stops them together with the processes they started. Starting them requires a grant; without one `jai_faust up` exits 5 (`capability_not_granted`).")
	}
	// v5 provisioning (W3, R3): the declared agents, prompts and jobs render
	// as declarative knowledge — never a grant, never an activation — with
	// their why documentation, one line per entry, every declared value
	// flattened by agentsLineSafe. Each section renders only when declared: a
	// manifest without them keeps the block it had before (byte-identical).
	if t := m.Tooling; t != nil && len(t.Agents) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Agents:")
		for _, a := range t.Agents {
			line := fmt.Sprintf("- %s", agentsLineSafe(a.Name))
			if a.Why != "" {
				line += ": " + agentsLineSafe(a.Why)
			}
			if a.When != "" {
				line += " when: " + agentsLineSafe(a.When)
			}
			fmt.Fprintln(w, line)
		}
	}
	if len(m.Prompts) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Prompts:")
		for _, p := range m.Prompts {
			fmt.Fprintln(w, promptLine(p))
		}
	}
	if len(m.Jobs) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Jobs:")
		for _, j := range m.Jobs {
			fmt.Fprintln(w, jobLine(j))
		}
	}
	// harness-major T1: the declared procedures[] render as declarative
	// knowledge — one procedureLine per entry, in declaration order — after
	// jobs, the manifest's own encode order. The section renders only when
	// declared: a manifest without procedures keeps the block it had before
	// (byte-identical).
	if len(m.Procedures) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Procedures:")
		for _, p := range m.Procedures {
			fmt.Fprintln(w, procedureLine(p))
		}
	}
	if m.Boundaries != nil && len(m.Boundaries.DenyPaths) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Denied paths:")
		for _, p := range m.Boundaries.DenyPaths {
			fmt.Fprintf(w, "- `%s`\n", p)
		}
	}
	// T7: the tools allowlist and the handoff obligations, inlined in the
	// compiled block so a harness can avoid injecting a full tool manifest.
	// Both render only when declared with content: a manifest without them
	// keeps the block it had before (byte-identical pin).
	if t := m.Tools; t != nil && (len(t.Allowed) > 0 || len(t.Denied) > 0) {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Tools:")
		for _, e := range t.Allowed {
			line := fmt.Sprintf("- %s", agentsLineSafe(e.Name))
			if e.Cost != "" || e.When != "" {
				inner := agentsLineSafe(e.Cost)
				if e.When != "" {
					if inner != "" {
						inner += ", "
					}
					inner += "when " + agentsLineSafe(e.When)
				}
				line += fmt.Sprintf(" (%s)", inner)
			}
			if e.Why != "" {
				line += fmt.Sprintf(": %s", agentsLineSafe(e.Why))
			}
			fmt.Fprintln(w, line)
		}
		if len(t.Denied) > 0 {
			fmt.Fprintln(w, "Denied tools:")
			for _, d := range t.Denied {
				fmt.Fprintf(w, "- `%s`\n", agentsLineSafe(d))
			}
		}
	}
	if h := m.Handoff; h != nil && len(h.MustReport) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Handoff (report every one at the end of every work unit):")
		for _, item := range h.MustReport {
			fmt.Fprintf(w, "- [ ] %s\n", agentsLineSafe(item))
		}
	}
	// The degraded-mode fallback rides in both modes, immediately before the
	// end marker: unconditional, same bytes as the pointer (S1.1/S1.2).
	fmt.Fprintln(w)
	fmt.Fprintln(w, agentsDegradedModeLine)
	fmt.Fprintln(w, agentsEndMarker)
}

// renderAgentsMDPointer renders the pointer-mode delivery block (T7): a
// short block that names the contract and the commands that expand it
// instead of inlining a copy — drift becomes impossible because there is no
// copy to rot. The tools and handoff obligations appear as one line each
// with the command that expands them. contractPath is the manifest path
// relative to the repository root when that resolves cleanly.
func renderAgentsMDPointer(m *manifest.Manifest, contractPath string, w io.Writer) {
	fmt.Fprintln(w, agentsBeginMarker)
	fmt.Fprintln(w, "## jai_faust")
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Pointer mode: the contract of this repository is `%s`; no compiled copy lives here, so none can rot. Read the contract with the jai_faust CLI, never paraphrase it from memory.\n",
		agentsLineSafe(contractPath))
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Expand the contract with:")
	fmt.Fprintln(w, "- `jai_faust show --task \"<task>\"` — the task-relevant slice under a measured token budget")
	fmt.Fprintln(w, "- `jai_faust show --task \"<task>\" --json` — the compact digest: routed sections, declared commands, declared boundaries and capability/grant status in a few hundred tokens")
	fmt.Fprintln(w, "- `jai_faust show` — the full contract in text")
	// `plan` is named in the pointer itself: the block carries the reason to
	// call it, and `plan --json` is where the orientation envelope is served.
	fmt.Fprintln(w, "- `jai_faust plan --json` — what is granted here, what is next, and the orientation prompt for an agent")
	// The attribution verbs ride in the pointer too: `check` is the one-shot
	// form, and `baseline`/`delta` are named as its siblings, so the agent
	// reading this block knows the verb that attributes a failure to the base
	// instead of guessing at it. Unconditional: the pointer names the verbs,
	// the manifest's declared checks decide what they measure (SPEC 4.3.1).
	fmt.Fprintln(w, "- `jai_faust check` — record the declared checks at this tree and attribute failures against the recorded base; siblings: `jai_faust baseline` and `jai_faust delta`")
	if t := m.Tools; t != nil && (len(t.Allowed) > 0 || len(t.Denied) > 0) {
		var parts []string
		if len(t.Allowed) > 0 {
			var names []string
			for _, e := range t.Allowed {
				s := agentsLineSafe(e.Name)
				if e.Cost != "" || e.When != "" {
					inner := agentsLineSafe(e.Cost)
					if e.When != "" {
						if inner != "" {
							inner += ", "
						}
						inner += "when " + agentsLineSafe(e.When)
					}
					s += " (" + inner + ")"
				}
				names = append(names, s)
			}
			parts = append(parts, "allowed "+strings.Join(names, ", "))
		}
		if len(t.Denied) > 0 {
			var denied []string
			for _, d := range t.Denied {
				denied = append(denied, agentsLineSafe(d))
			}
			parts = append(parts, "denied "+strings.Join(denied, ", "))
		}
		fmt.Fprintf(w, "Tools: %s — expand: `jai_faust show`\n", strings.Join(parts, "; "))
	}
	if h := m.Handoff; h != nil && len(h.MustReport) > 0 {
		fmt.Fprintf(w, "Handoff obligations: %s — report every one at the end of every work unit; expand: `jai_faust show`\n",
			strings.Join(h.MustReport, ", "))
	}
	// Same degraded-mode fallback line as the compiled block, same bytes
	// (SPEC §4.3.1): the pointer names the contract path at the top, and the
	// fallback names it again as the degraded case only.
	fmt.Fprintln(w)
	fmt.Fprintln(w, agentsDegradedModeLine)
	fmt.Fprintln(w, agentsEndMarker)
}

// declaresChecks reports whether jai_faust.yml declares at least one check, as S16
// defines the set: verification.checks[] and commands.*. The block names
// baseline and delta only then (S23): with nothing declared there is nothing to
// attribute, and a manifest without checks keeps the block it had before them.
//
// The enumeration is the same one `jai_faust baseline` and the checks/declared
// capability use, so the block advertises attribution exactly when the pair can
// measure something. Only the number of checks is read, and the repository root
// decides nothing but each check's resolved cwd, so the empty root is not a
// placeholder that could skew the answer.
func declaresChecks(m *manifest.Manifest) bool {
	return len(baseline.Enumerate(m, "", nil)) > 0
}

// agentsLineSafe flattens newlines and neutralizes the block markers so a
// manifest-supplied string can never inject a line, a delimiter, or a wrong
// region cut (init replaces the region between the markers by index).
func agentsLineSafe(s string) string {
	return strings.NewReplacer(
		"\r", " ", "\n", " ",
		agentsBeginMarker, "[jai_faust:begin]",
		agentsEndMarker, "[jai_faust:end]",
	).Replace(s)
}

func defaultStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func defaultInt(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

func nonNilMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
