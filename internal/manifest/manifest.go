// Package manifest models jai_faust.yml: strict decode (unknown fields are
// errors), version enforcement, and the ${VAR} whitelist grammar of SPEC
// §3.4. It imports no other internal package, so the data layer stays
// testable without a filesystem graph.
package manifest

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Issue is one decode or grammar problem. Code is the stable code reported
// by jai_faust validate (SPEC §3.5 plus the documented additions); Field is the
// manifest field path when known.
type Issue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
	// Guard explainability (T1, additive): the stable rule id and the
	// failure-as-instruction reason of a guard violation, plus the pattern,
	// input and boundary the violation object carries. Only the guard
	// envelope populates them; every other producer leaves them empty and
	// their JSON is unchanged (omitempty).
	Rule     string `json:"rule,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Pattern  string `json:"pattern,omitempty"`
	Input    string `json:"input,omitempty"`
	Boundary string `json:"boundary,omitempty"`
}

// Manifest is the decoded jai_faust.yml. Both directions of encode/decode use
// these structs so key order and formatting stay stable.
type Manifest struct {
	Version    int                 `yaml:"version"`
	Name       string              `yaml:"name"`
	Short      string              `yaml:"short"`
	Purpose    string              `yaml:"purpose"`
	Path       string              `yaml:"path"`
	Stack      []string            `yaml:"stack"`
	Commands   map[string]*Command `yaml:"-"`
	Services   []Service           `yaml:"services"`
	Boundaries *Boundaries         `yaml:"boundaries"`
	Tooling    *Tooling            `yaml:"tooling"`
	// Tools and Handoff are the additive T7 sections: declarative knowledge
	// (the sanctioned tools, the work-unit reporting obligations). Optional
	// and omitempty: a manifest without them decodes and encodes exactly as
	// before. Tools is never executed and never path-resolved.
	Tools   *Tools   `yaml:"tools,omitempty"`
	Handoff *Handoff `yaml:"handoff,omitempty"`
	Context *Context `yaml:"context"`
	// Prompts and Jobs are the additive v5 provisioning sections
	// (odd/tasks/faust-v5-provisioning.md W1, S1-S5): prompts[] is the
	// injection surface (declarations resolved at launch time into the
	// context of an agent jai_faust itself launches — W4) and jobs[] the
	// on-demand job shape (each a jobs/<name> capability — W2). Optional and
	// omitempty: a manifest without them decodes and encodes exactly as
	// before. W1 decodes, validates and encodes them; nothing is executed,
	// resolved or spawned (invariant 9).
	Prompts []Prompt `yaml:"prompts,omitempty"`
	Jobs    []Job    `yaml:"jobs,omitempty"`
	// Procedures is the additive harness-major T1 surface: the
	// auto-injectable procedure declarations ({id, triggers, match, when,
	// path}) whose documents show and session inject when a trigger matches
	// the task. Declarative knowledge like tools: never executed, never an
	// activation surface. Optional and omitempty: a manifest without it
	// decodes and encodes exactly as before.
	Procedures []Procedure `yaml:"procedures,omitempty"`
	// Hooks is the additive harness-major T2 surface: the declarative hooks
	// map ({pre_commit, pre_push, ci}) — each a repo-relative script path or
	// a {cmd} inline command — wired by the internal/hook generator through
	// `jai_faust hooks emit`. Declarative knowledge like tools: jai_faust
	// never executes a hook, never writes into .git/ and never spawns — no
	// capability, no fingerprint, no grant interaction, no exit-code change.
	// Optional and omitempty: a manifest without it decodes and encodes
	// exactly as before.
	Hooks *Hooks `yaml:"hooks,omitempty"`
	// Harness is the additive harness-major T3 surface: the declarative
	// composition of deterministic and probabilistic stages
	// ({kind, gate?, stage?, when?}) — config/knowledge, never an
	// activation surface. Nothing executes: a deterministic stage references
	// an existing gate read-only, a probabilistic stage is DECLARED ONLY
	// (no connector, no LLM call). No capability, no fingerprint, no grant
	// interaction, no exit-code change, no spawn. Optional and omitempty: a
	// manifest without it decodes and encodes exactly as before.
	Harness []HarnessStage `yaml:"harness,omitempty"`
	// ACP is the additive harness-major T5 surface: the declarative ACP
	// connector surface ({enabled?, endpoint?, protocol?, capabilities?}) —
	// it DECLARES how a connector would speak ACP (the JSON-RPC
	// editor↔agent standard, protocol v1), provider-agnostic. DECLARED ONLY:
	// jai_faust never connects, never opens a socket and never calls an LLM
	// (execution is a later unit). Config/knowledge, never an activation
	// surface: no capability, no fingerprint, no grant interaction, no
	// exit-code change, no spawn. Optional and omitempty: a manifest without
	// it decodes and encodes exactly as before.
	//
	// Memory is the additive harness-major T6 surface: the declarative memory
	// protocol pointer ({backend, endpoint?, scope?, ttl_seconds?}) — it
	// DECLARES how a memory protocol would be reached ("especie de hermes"
	// pointed at from the faust YAML), provider-agnostic. DECLARED ONLY:
	// jai_faust never reads or writes memory, never opens a socket and never
	// starts anything (execution is a later unit). Config/knowledge, never an
	// activation surface: no capability, no fingerprint, no grant interaction,
	// no exit-code change, no spawn. Optional and omitempty: a manifest
	// without it decodes and encodes exactly as before.
	ACP          *ACP          `yaml:"acp,omitempty"`
	Memory       *Memory       `yaml:"memory,omitempty"`
	Setup        *Setup        `yaml:"setup,omitempty"`
	Verification *Verification `yaml:"verification,omitempty"`
	// Budgets is the additive declarative budgets group (U7): optional
	// knowledge like tools — never enforced, never an activation surface.
	// Absence means unlimited; a manifest without it decodes and encodes
	// exactly as before.
	Budgets *Budgets `yaml:"budgets,omitempty"`
	// AgentProfile is the additive U4 surface (odd/tasks/faust-next-units.md,
	// S3 of odd/tasks/faust-backlog-sweep.md): the optional top-level
	// agent_profile object — RESTRICT-ONLY by construction (no allow
	// members: it can only ADD restrictions on top of the manifest's own
	// boundaries). A profile NEVER grants (invariants 6-7): no capability, no
	// fingerprint, no lockfile entry, no grant interaction, no spawn, no
	// activation — declarative knowledge the harness loads and composes as
	// ADDITIONAL restrictions. Optional and omitempty: a manifest without it
	// decodes and encodes exactly as before.
	AgentProfile *AgentProfile `yaml:"agent_profile,omitempty"`
	// Audit is the additive audit policy member (audit priority 3): the
	// optional top-level audit section {policy} — fail_open (the default,
	// byte-identical to absent: the audit log is observability, never a gate)
	// or fail_closed (an audit-write failure aborts the operation and exits
	// 4, external_failure). Optional and omitempty: a manifest without the
	// section decodes and encodes exactly as before.
	Audit *Audit `yaml:"audit,omitempty"`
	// Guard is the additive guard enforcement member (faust-open-loops T3/S3):
	// the optional top-level guard section {mode} — enforce (the default,
	// byte-identical to absent: a boundary deny serves exit 5) or observe
	// (verdicts are still computed and audited, but enforcement does not deny:
	// the guard exit stays 0 and the would-deny verdict is annotated
	// additively — would_deny in the audit event tail and in the guard JSON
	// data). The mode never changes grants, fingerprints or the always-blocked
	// tier: the tier still denies in observe mode. Optional and omitempty: a
	// manifest without the section decodes and encodes exactly as before.
	Guard *Guard `yaml:"guard,omitempty"`
	// Composition is the additive composition member (faust-composition-
	// resolver T1/S1): the optional top-level composition section {refs} — an
	// ordered list of paths to other Faust manifests, relative to the
	// referring manifest's directory (SPEC §13 principle 5: declarative
	// composition). ResolveComposition composes them into the effective
	// manifest the session faces compute from: later refs override earlier
	// refs, the referring manifest's own members override all refs (nearest
	// wins), and LIST members are REPLACED by the nearest layer that sets
	// them, never concatenated. A cycle is composition_cycle and a chain
	// beyond CompositionMaxDepth is composition_depth (both exit 2, fail
	// closed); the member never grants, never activates — no capability, no
	// fingerprint beyond the manifest document, no new exit code. Optional
	// and omitempty: a manifest without the section decodes and encodes
	// exactly as before.
	Composition *Composition `yaml:"composition,omitempty"`
	// Profiles is the additive profiles member (faust-profiles T1/S2,
	// S2/S3/S6): the optional top-level profiles list — named faust-yaml
	// fragments nested INLINE within the manifest, combinable
	// ("combinatoria"), with optional (multiple) inheritance and no
	// "current"/default marker. Each profile carries every base faust
	// manifest field inline (a full faust-yaml fragment) plus the one
	// profile-only member inherits; name is the required unique identity —
	// the profile's identity, its --profile selector and its effective
	// manifest name when active. ResolveProfiles composes the selected
	// profiles over this base manifest (the default bottom layer), reusing
	// the composition merge: selection order is the composition order (last
	// wins), each profile first resolved against its inherits chain, LIST
	// members REPLACED wholesale, fail-closed (composition_cycle /
	// composition_depth, exit 2). Profiles never grant, never activate — no
	// capability, no new exit code. Optional and omitempty: a manifest
	// without the section decodes and encodes exactly as before.
	Profiles []Profile `yaml:"profiles,omitempty"`
	// RegistrySignature is the optional T43/S11 integrity attestation: a
	// top-level string "sha256:<64 lowercase hex>" over the canonical form of
	// the manifest (RegistrySignatureDigest). Optional and additive: absent
	// means no behavior change anywhere; present and wrong fails closed.
	RegistrySignature string `yaml:"registry_signature,omitempty"`
}

// Setup declares language, version pins, environment expectations, and
// deterministic validation commands that run after services are ready (T40/S11).
type Setup struct {
	Dependencies       Dependencies `yaml:"dependencies,omitempty"`
	Environment        []string     `yaml:"environment,omitempty"`
	ValidationCommands []string     `yaml:"validation_commands,omitempty"`
}

// Dependencies describes the project's language, version, and package manager.
type Dependencies struct {
	Language       string `yaml:"language,omitempty"`
	Version        string `yaml:"version,omitempty"`
	PackageManager string `yaml:"package_manager,omitempty"`
}

// Verification declares lightweight state-check commands that assert the
// repo/task state independently (T40/S11).
// jai_faust reads them without executing them, and the only commands that do run
// them are `jai_faust baseline` and `jai_faust delta`, behind a grant of the resolved
// check set (`checks/declared`, SPEC §5.1): reading stays execution-free
// (invariant 9), execution is a granted act.
type Verification struct {
	Checks []string `yaml:"checks,omitempty"`
}

// Budgets is the optional top-level budgets group (U7 of
// odd/tasks/faust-next-units.md, C1/C2 decisions): declarative budget
// declarations for the repo's agent work. Every member is optional; absence
// of the group, or of a member, means UNLIMITED for that dimension.
// Declarative only: jai_faust never enforces a budget, never spawns and
// never exits differently because of one — "faust states, harness loads";
// enforcement is host-side (container, unprivileged user, harness-side
// timeout) or harness-side, and the deadline pattern for job/launch is the
// host enforcing max_wall_seconds or the documented pidfile +
// command-fingerprint kill pattern. Knowledge like tools: never an
// activation surface, no fingerprint, no grant interaction, no exit-code
// change.
type Budgets struct {
	MaxTokens      *int `yaml:"max_tokens,omitempty"`
	MaxCommands    *int `yaml:"max_commands,omitempty"`
	MaxWallSeconds *int `yaml:"max_wall_seconds,omitempty"`
	MaxWritesBytes *int `yaml:"max_writes_bytes,omitempty"`
}

// Command is commands.<key>. The YAML value is either a bare string
// (shorthand for {cmd: <string>}) or an object; Shorthand records the
// former. Encode picks the form per SPEC §3.3: shorthand when nothing beyond
// cmd is set, the object form otherwise (MarshalYAML below).
type Command struct {
	Shorthand      string            `yaml:"-"`
	Cmd            string            `yaml:"cmd"`
	Cwd            string            `yaml:"cwd,omitempty"`
	TimeoutS       *int              `yaml:"timeout_s,omitempty"`
	Env            map[string]string `yaml:"env,omitempty"`
	StdinMode      string            `yaml:"stdin_mode,omitempty"`
	MaxOutputBytes *int              `yaml:"max_output_bytes,omitempty"`
	RequireTools   []string          `yaml:"require_tools,omitempty"`
}

// Service is one entry of services[].
type Service struct {
	Name      string            `yaml:"name"`
	Cmd       string            `yaml:"cmd"`
	Cwd       string            `yaml:"cwd,omitempty"`
	Env       map[string]string `yaml:"env,omitempty"`
	Readiness Readiness         `yaml:"readiness"`
	Stop      *Stop             `yaml:"stop,omitempty"`
	// CheckInput enables the output-liveness gate (T44/S11, improvement 5
	// from L26 — RECEIPT arXiv:2611.01930: 11.5% of CLI invocations return
	// status 0 without performing the requested action). When true, jai_faust
	// verifies the service ACTED (produced at least 1 byte on stdout or
	// stderr since spawn) before reporting ready. The concrete mechanism:
	// require the service's stdout/stderr log files to have received at
	// least 1 byte within the readiness window. Absent or false → behavior
	// byte-identical to today (no output-liveness check). Default: false.
	CheckInput bool `yaml:"check_input,omitempty"`
}

// Readiness carries exactly one of port, http or log (enforced by validate).
type Readiness struct {
	Port *int       `yaml:"port,omitempty"`
	HTTP *HTTPProbe `yaml:"http,omitempty"`
	Log  *LogProbe  `yaml:"log,omitempty"`
}

type HTTPProbe struct {
	URL          string `yaml:"url"`
	ExpectStatus []any  `yaml:"expect_status,omitempty"`
}

type LogProbe struct {
	Pattern string `yaml:"pattern"`
	Stream  string `yaml:"stream,omitempty"`
}

type Stop struct {
	Signal   string `yaml:"signal,omitempty"`
	TimeoutS *int   `yaml:"timeout_s,omitempty"`
}

// Boundaries is the boundaries section. DenyPaths and DenyCommands keep
// the bare-pattern form every consumer reads (validate, mutate, ls, guard);
// the optional why documentation of an entry — the object form
// {pattern, why}, T1 — lives in the parallel maps below, keyed by pattern,
// so the []string fields stay byte-compatible for every existing reader and
// a manifest without why decodes and encodes exactly as before.
type Boundaries struct {
	DenyPaths    []string `yaml:"deny_paths,omitempty"`
	DenyCommands []string `yaml:"deny_commands,omitempty"`
	// DenyPathWhys and DenyCommandWhys carry the optional why documentation
	// keyed by pattern; an entry without why has no map entry. The maps are
	// keyed by pattern, not by index: a pattern declared twice shares one
	// why, and removing an entry never desynchronises them. Filled by
	// decodeBoundaries; never set by hand.
	DenyPathWhys    map[string]string `yaml:"-"`
	DenyCommandWhys map[string]string `yaml:"-"`
	// DenyClasses lists boundary class ids (T5, S1): each resolves to a
	// documented set of repo-relative globs (BoundaryClassGlobs); a path
	// that matches one of a denied class's globs is denied exactly like a
	// hand-written deny_paths glob, with the class as the named boundary.
	// Validated at decode time: an unknown class id is unknown_class.
	DenyClasses []string `yaml:"-"`
	// ProtectedPaths declares protected/generated paths (T5, S1): the same
	// entry union as deny_paths (bare string or {pattern, why}), repo-relative
	// globs that must not change in the working-tree diff — `jai_faust diff check`
	// reports every changed path matching them. Like DenyClasses it is
	// additive: a manifest without it decodes and encodes exactly as before.
	ProtectedPaths    []string          `yaml:"-"`
	ProtectedPathWhys map[string]string `yaml:"-"`
}

type Tooling struct {
	MCP       []MCPServer `yaml:"mcp,omitempty"`
	Skills    []string    `yaml:"skills,omitempty"`
	Subagents []Subagent  `yaml:"subagents,omitempty"`
	// Agents is the additive S1 surface (faust-agent-contract-ergonomics):
	// declarative knowledge of the agents the project works with, like
	// tools.allowed. It never creates a grant, never activates an agent,
	// never spawns a process and never writes another harness's
	// configuration — jai_faust renders it and nothing more.
	Agents      []AgentDecl  `yaml:"agents,omitempty"`
	Permissions *Permissions `yaml:"permissions,omitempty"`
	Model       *Model       `yaml:"model,omitempty"`
}

type MCPServer struct {
	Name      string   `yaml:"name"`
	Transport string   `yaml:"transport"`
	Command   string   `yaml:"command,omitempty"`
	Args      []string `yaml:"args,omitempty"`
	URL       string   `yaml:"url,omitempty"`
	EnvAllow  []string `yaml:"env_allow,omitempty"`
	// Tools is the additive S3 declaration of tool identity under the mcp
	// capability: names, descriptions and input schemas declared here are
	// committed data, never fetched from a running server (invariant 9).
	Tools []MCPTool `yaml:"tools,omitempty"`
}

// MCPTool is one optional tool declaration of an MCP server (S3). Its
// canonical sha256 digest over name, description and input schema enters the
// MCP capability fingerprint document; jai_faust never contacts the server to
// verify runtime tool drift.
type MCPTool struct {
	Name        string         `yaml:"name"`
	Description string         `yaml:"description,omitempty"`
	InputSchema map[string]any `yaml:"input_schema,omitempty"`
}

type Subagent struct {
	Name        string `yaml:"name"`
	Path        string `yaml:"path"`
	Description string `yaml:"description"`
}

// AgentDecl is one optional tooling.agents entry (S1 of
// faust-agent-contract-ergonomics, extended by v5 provisioning and by the
// Faust Agent Spec surface, S1 of faust-external-review-consolidation):
// declarative knowledge of an agent the project works with — name required
// and unique within the section, why and when optional documentation. The
// optional cmd/cwd/env fields (v5 W1b) declare how `jai_faust launch` (a
// later unit) spawns the agent: cmd is run via sh -c (invariant 11), cwd is
// repo-relative under the jobs containment rule, and env is subject to the
// ${VAR} whitelist. A declared agent is the agents/<name> capability (W2):
// the declaration itself never spawns and never writes another harness's
// configuration — launch does, only under a matching machine grant. cmd
// stays optional at decode so existing declarations remain valid; the launch
// runtime rejects an agent that declares none. The CLI `show` face (text and
// --json) renders the declaration's name/why/when only; the Agent Spec
// fields below are not rendered by any CLI face — full Agent Spec resolution
// (identity, capabilities, references, constraints, inheritance) is served by
// the pkg/faust facade (ResolveAgentSpecs).
//
// The Faust Agent Spec surface (id, version, description, capabilities,
// references, constraints, inherits) is the additive agent-definition
// surface of S1 of faust-external-review-consolidation: identity, declared
// tool/capability references, links to other Faust documents or agents, the
// agent_profile deny model reused as per-agent constraints, and a parent
// agent reference whose fields the child inherits/overrides. Every member is
// optional and omitempty: an agent without them decodes and encodes exactly
// as before. The section is decoded strictly by hand (decodeAgentEntry):
// an unknown member is unknown_field, a non-string member is decode_error,
// and an inheritance cycle, an over-deep chain or an unknown parent fail
// closed at decode (agent_inherit_cycle / agent_inherit_depth /
// agent_inherit_unknown). ResolveAgentSpecs resolves the inheritance
// deterministically; the surface never grants, never activates.
type AgentDecl struct {
	Name string `yaml:"name"`
	Why  string `yaml:"why,omitempty"`
	When string `yaml:"when,omitempty"`
	// Cmd is the command string jai_faust spawns via sh -c when the agent is
	// launched (invariant 11: sh runs the manifest's own cmd string, verbatim,
	// once). Subject to the ${VAR} whitelist like every other manifest string.
	Cmd string `yaml:"cmd,omitempty"`
	// Cwd is the repo-relative working directory of the launched agent; the
	// same lexical containment rule jobs use (an absolute path or a .. escape
	// is containment_violation). Subject to the ${VAR} whitelist.
	Cwd string `yaml:"cwd,omitempty"`
	// Env is the environment passed to the launched agent, subject to the
	// ${VAR} whitelist like every other manifest string.
	Env map[string]string `yaml:"env,omitempty"`
	// ID is the agent's identity id (Faust Agent Spec, S1): a stable
	// machine-readable identifier distinct from the section-unique name.
	// Declarative knowledge: never a grant, never an activation.
	ID string `yaml:"id,omitempty"`
	// Version is the agent definition's version string (Faust Agent Spec).
	Version string `yaml:"version,omitempty"`
	// Description is the agent's human-readable description (Faust Agent
	// Spec): what the agent is for; declarative knowledge, never executed.
	// The CLI `show` face renders name/why/when only — see the type doc.
	Description string `yaml:"description,omitempty"`
	// Capabilities declares the tool/capability references the agent works
	// with (Faust Agent Spec): declared knowledge, like tools.allowed — never
	// a grant, never resolved to a binary path, never an activation surface.
	Capabilities []string `yaml:"capabilities,omitempty"`
	// References links the agent to other Faust documents or agents (Faust
	// Agent Spec): repo-relative paths in the composition.refs grammar or the
	// name of an agent declared in this section. Declarative knowledge: jai_faust
	// never resolves it (unlike composition.refs, which the resolver consumes).
	References []string `yaml:"references,omitempty"`
	// Constraints is the agent's restrict-only constraint profile (Faust
	// Agent Spec): the agent_profile deny model REUSED, never duplicated —
	// the same members, the same strict decode and the same unknown_class rule
	// as the top-level agent_profile. It can only ADD restrictions on top of
	// the manifest's own boundaries, never remove or widen one (invariants
	// 6-7), and inheritance composes them monotonically: a child can add
	// restrictions, never lift one its parent declared.
	Constraints *AgentProfile `yaml:"constraints,omitempty"`
	// Inherits names the parent agent (Faust Agent Spec) whose fields this
	// declaration inherits and overrides: ResolveAgentSpecs resolves the
	// chain deterministically (the parent's effective declaration first, the
	// child's declared fields winning, lists replaced, constraints composed
	// monotonically). A cycle is agent_inherit_cycle, a chain beyond
	// AgentInheritMaxDepth is agent_inherit_depth and an unknown parent is
	// agent_inherit_unknown — all fail closed at decode (exit 2), reusing the
	// composition cycle conventions.
	Inherits string `yaml:"inherits,omitempty"`
}

type Permissions struct {
	Allow []string `yaml:"allow"`
	Deny  []string `yaml:"deny"`
}

type Model struct {
	Hint   string `yaml:"hint"`
	Reason string `yaml:"reason"`
}

type Context struct {
	Links []Link   `yaml:"links,omitempty"`
	Docs  []string `yaml:"docs,omitempty"`
	// Tasks is the additive T6 routing surface: each entry maps task triggers
	// to the contract sections `jai_faust show --task` must render for them, under
	// a measured token budget. Optional: a context without tasks behaves
	// byte-identically everywhere.
	Tasks []ContextTask `yaml:"tasks,omitempty"`
}

// ContextTask is one routing declaration of context.tasks (T6, S4): the
// agent's window is its scarcest resource, so the read surface can return a
// small task-relevant slice instead of the whole contract. Triggers are
// lowercase substrings matched against the task string (both sides lowercased
// at match time); sections name contract sections validated at decode time
// (an unknown section is unknown_section, exit 2, fail-closed); BudgetTokens
// is the measured budget — nil means ContextTaskBudgetDefault, and any
// declared value must respect ContextTaskBudgetFloor.
type ContextTask struct {
	ID       string   `yaml:"id"`
	Triggers []string `yaml:"triggers"`
	Sections []string `yaml:"sections"`
	// Hints is the additive S2 surface (faust-agent-contract-ergonomics):
	// task→hint routing. The entries are text for the harness to read —
	// never an injected prompt, never executed, never interactive. They
	// render after the route's sections (and its composed rules) and
	// participate in the route's budget_tokens and truncation like any
	// other rendered text.
	Hints []string `yaml:"hints,omitempty"`
	// Rules is the additive S3 surface: each entry is an existing
	// deny_classes id whose matching declared why text composes into the
	// rendered slice. An id outside the documented set is unknown_class
	// (the existing validation error, exit 2). Read-only: guard verdicts
	// and the always-blocked tier are unchanged — composition renders text,
	// it never enforces, overrides or lifts anything.
	Rules        []string `yaml:"rules,omitempty"`
	BudgetTokens *int     `yaml:"budget_tokens,omitempty"`
}

type Link struct {
	Title string `yaml:"title"`
	URL   string `yaml:"url"`
}

// rawManifest mirrors Manifest but keeps commands values as nodes so the
// string-or-object union can be decoded strictly per entry.
type rawManifest struct {
	Version  int                  `yaml:"version"`
	Name     string               `yaml:"name"`
	Short    string               `yaml:"short"`
	Purpose  string               `yaml:"purpose"`
	Path     string               `yaml:"path"`
	Stack    []string             `yaml:"stack"`
	Commands map[string]yaml.Node `yaml:"commands"`
	Services []Service            `yaml:"services"`
	// Boundaries is kept as a raw node: the section accepts the bare string
	// entry form and the optional {pattern, why} object form (T1), which a
	// plain struct decode cannot express; decodeBoundaries decodes it with
	// the same strict unknown-field semantics as the rest of the document.
	Boundaries yaml.Node `yaml:"boundaries"`
	// Tooling is kept as a raw node (S1 of faust-external-review-consolidation):
	// its agents section is the Faust Agent Spec surface, decoded by hand
	// (decodeTooling) because the strict member typing the lenient struct
	// decode cannot express (and the constraints member reusing the
	// agent_profile deny model) needs the node tags as the authority. The
	// remaining members keep the struct-decode semantics through the
	// node→bytes→struct pattern.
	Tooling yaml.Node `yaml:"tooling"`
	// Tools and Handoff mirror Manifest for the strict top-level decode.
	Tools   *Tools   `yaml:"tools,omitempty"`
	Handoff *Handoff `yaml:"handoff,omitempty"`
	Context *Context `yaml:"context"`
	// Prompts and Jobs mirror Manifest for the strict top-level decode
	// (v5 provisioning, W1): the closed Prompt/Job structs give strict
	// unknown-field rejection at every level for free.
	Prompts []Prompt `yaml:"prompts,omitempty"`
	Jobs    []Job    `yaml:"jobs,omitempty"`
	// Procedures mirrors Manifest.Procedures for the strict top-level decode
	// (harness-major T1): the closed Procedure struct gives unknown-field
	// rejection at every level for free.
	Procedures []Procedure `yaml:"procedures,omitempty"`
	// Hooks is kept as a raw node (harness-major T2): the section accepts the
	// bare-string script-path form and the {cmd} object form, which a plain
	// struct decode cannot express; decodeHooks decodes it with the same
	// strict unknown-field semantics as the rest of the document.
	Hooks yaml.Node `yaml:"hooks"`
	// Harness mirrors Manifest.Harness for the strict top-level decode
	// (harness-major T3): the closed HarnessStage struct gives unknown-member
	// rejection at every level for free.
	Harness []HarnessStage `yaml:"harness,omitempty"`
	// ACP is kept as a raw node (harness-major T5): the section is decoded by
	// hand (decodeACP) because yaml.v3's struct decode is lenient where the
	// contract is strict (scalars coerce into strings, "yes" parses as a
	// bool); decodeACP enforces the member types with the same strict
	// unknown-field semantics as the rest of the document.
	//
	// Memory is kept as a raw node (harness-major T6) for the same reason:
	// decodeMemory enforces the member types (backend: 5 must not coerce to
	// "5") with the same strict unknown-field semantics as the rest of the
	// document.
	Memory       yaml.Node     `yaml:"memory"`
	ACP          yaml.Node     `yaml:"acp"`
	Setup        *Setup        `yaml:"setup,omitempty"`
	Verification *Verification `yaml:"verification,omitempty"`
	// Budgets mirrors Manifest.Budgets for strict decode: the closed Budgets
	// struct gives unknown-member rejection (unknown_field) and type
	// rejection (decode_error) at every member for free.
	Budgets *Budgets `yaml:"budgets,omitempty"`
	// AgentProfile is kept as a raw node (U4): the section is decoded by hand
	// (decodeAgentProfile) because yaml.v3's struct decode is lenient where
	// the contract is strict (scalars coerce into strings); decodeAgentProfile
	// enforces the member types with the same strict unknown-field semantics
	// as the rest of the document.
	AgentProfile yaml.Node `yaml:"agent_profile"`
	// Audit mirrors Manifest.Audit for the strict top-level decode: the
	// closed Audit struct gives unknown-member rejection (unknown_field) at
	// every level for free.
	Audit *Audit `yaml:"audit,omitempty"`
	// Guard mirrors Manifest.Guard for the strict top-level decode: the
	// closed Guard struct gives unknown-member rejection (unknown_field) at
	// every level for free.
	Guard *Guard `yaml:"guard,omitempty"`
	// Composition mirrors Manifest.Composition for the strict top-level
	// decode (faust-composition-resolver T1/S1): the closed Composition
	// struct gives unknown-member rejection (unknown_field) and type
	// rejection (decode_error for a non-list refs) at every level for free.
	Composition *Composition `yaml:"composition,omitempty"`
	// Profiles mirrors Manifest.Profiles for the strict top-level decode
	// (faust-profiles T1/S2): each entry is a rawProfile — the closed member
	// set (unknown_field) and the member types (decode_error) come from the
	// struct decode for free, and the hand-decoded sections (boundaries,
	// tooling, hooks, memory, acp, agent_profile) and the commands union go
	// through the same decoders the root uses, so a profile is a full
	// faust-yaml fragment with the root's strictness.
	Profiles []rawProfile `yaml:"profiles,omitempty"`
	// RegistrySignature mirrors Manifest.RegistrySignature for strict decode.
	RegistrySignature string `yaml:"registry_signature,omitempty"`
}

// Parse strictly decodes jai_faust.yml. It never panics: every problem is
// returned as an Issue. Decode problems use the stable codes unknown_field
// (strict decode) and decode_error (syntax/type); version != 1 is
// unsupported_version. A nil *Manifest is returned only when the document
// could not be decoded at all; partial results after unknown_field errors
// are still usable so validate can report every violation it found.
func Parse(data []byte) (*Manifest, []Issue) {
	var raw rawManifest
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var issues []Issue
	if err := dec.Decode(&raw); err != nil {
		var te *yaml.TypeError
		if errors.As(err, &te) {
			// yaml.v3 accumulates strict-decode and type errors; report all.
			for _, e := range te.Errors {
				if strings.Contains(e, "not found in type") {
					issues = append(issues, Issue{Code: "unknown_field", Message: e})
				} else {
					issues = append(issues, Issue{Code: "decode_error", Message: e})
				}
			}
		} else if errors.Is(err, io.EOF) {
			issues = append(issues, Issue{Code: "decode_error", Message: "manifest is empty"})
			return nil, issues
		} else {
			issues = append(issues, Issue{Code: "decode_error", Message: err.Error()})
			return nil, issues
		}
	}
	if raw.Version != 1 {
		issues = append(issues, Issue{
			Code:    "unsupported_version",
			Message: fmt.Sprintf("version must be 1, got %d", raw.Version),
			Field:   "version",
		})
	}

	m := &Manifest{
		Version:           raw.Version,
		Name:              raw.Name,
		Short:             raw.Short,
		Purpose:           raw.Purpose,
		Path:              raw.Path,
		Stack:             raw.Stack,
		Services:          raw.Services,
		Tools:             raw.Tools,
		Handoff:           raw.Handoff,
		Context:           raw.Context,
		Prompts:           raw.Prompts,
		Jobs:              raw.Jobs,
		Procedures:        raw.Procedures,
		Harness:           raw.Harness,
		Setup:             raw.Setup,
		Verification:      raw.Verification,
		Budgets:           raw.Budgets,
		Audit:             raw.Audit,
		Guard:             raw.Guard,
		Composition:       raw.Composition,
		RegistrySignature: raw.RegistrySignature,
		Commands:          map[string]*Command{},
	}

	// boundaries is decoded by hand (T1): bare string entries and the
	// optional {pattern, why} object form, strict unknown-field checking at
	// every level, every problem reported as an Issue like the rest of Parse.
	if raw.Boundaries.Kind != 0 {
		b, iss := decodeBoundaries(&raw.Boundaries)
		issues = append(issues, iss...)
		m.Boundaries = b
	}

	// hooks is decoded by hand (harness-major T2): the bare-string script-path
	// form and the {cmd} object form, strict unknown-field checking at every
	// level, every problem reported as an Issue like the rest of Parse.
	if raw.Hooks.Kind != 0 {
		h, iss := decodeHooks(&raw.Hooks)
		issues = append(issues, iss...)
		m.Hooks = h
	}

	// acp is decoded by hand (harness-major T5): strict member typing the
	// lenient struct decode cannot express, strict unknown-field checking at
	// every level, every problem reported as an Issue like the rest of Parse.
	if raw.ACP.Kind != 0 {
		a, iss := decodeACP(&raw.ACP)
		issues = append(issues, iss...)
		m.ACP = a
	}

	// memory is decoded by hand (harness-major T6): strict member typing the
	// lenient struct decode cannot express, strict unknown-field checking at
	// every level, every problem reported as an Issue like the rest of Parse.
	if raw.Memory.Kind != 0 {
		mem, iss := decodeMemory(&raw.Memory)
		issues = append(issues, iss...)
		m.Memory = mem
	}

	// agent_profile is decoded by hand (U4): restrict-only by construction,
	// strict member typing the lenient struct decode cannot express, strict
	// unknown-field checking at every level, every problem reported as an
	// Issue like the rest of Parse. A profile never grants (invariants 6-7):
	// nothing here is executed, spawned or granted.
	if raw.AgentProfile.Kind != 0 {
		ap, iss := decodeAgentProfile(&raw.AgentProfile)
		issues = append(issues, iss...)
		m.AgentProfile = ap
	}

	// tooling is decoded by hand (S1 of faust-external-review-consolidation):
	// its agents section is the Faust Agent Spec surface, decoded strictly by
	// hand like boundaries and agent_profile; the remaining members keep the
	// struct-decode semantics through the node→bytes→struct pattern. The
	// surface never grants, never activates — declarative knowledge only.
	if raw.Tooling.Kind != 0 {
		tooling, iss := decodeTooling(&raw.Tooling)
		issues = append(issues, iss...)
		m.Tooling = tooling
	}

	// profiles is decoded from the raw mirror (faust-profiles T1/S2): each
	// profile is a full faust-yaml fragment — every base field inline plus
	// inherits — strict-decoded with the same semantics as the rest of the
	// document (the closed member set by the struct decode, the hand-decoded
	// sections and the commands union by the same decoders the root uses).
	// Declarative knowledge: never granted, never activated.
	if raw.Profiles != nil {
		profiles, iss := decodeProfiles(raw.Profiles)
		issues = append(issues, iss...)
		m.Profiles = profiles
	}

	// The commands map is decoded through the shared strict decoder (the
	// string-or-object union of SPEC §3.3), reused by the profiles member so
	// a profile's commands get the root's exact semantics.
	cmds, cmdIss := decodeCommandMap(raw.Commands, "commands")
	m.Commands = cmds
	issues = append(issues, cmdIss...)

	// ── context.tasks validation (T6) ────────────────────────────────────
	// Routing declarations fail closed at decode time: an unknown section,
	// a duplicate id, a missing trigger or a budget under the floor are
	// reported as Issues like the rest of Parse, so every manifest reader
	// (validate, show, guard, …) exits 2 on them.
	if m.Context != nil && len(m.Context.Tasks) > 0 {
		issues = append(issues, validateContextTasks(m)...)
	}

	// ── tools / handoff validation (T7) ────────────────────────────────────
	// Declarative sections fail closed at decode time like the rest of the
	// document: a duplicate tool name, a cost outside the enum or a handoff
	// item outside the vocabulary are reported as Issues, so every manifest
	// reader (validate, show, guard, …) exits 2 on them.
	if m.Tools != nil {
		issues = append(issues, validateTools(m.Tools)...)
	}
	if m.Handoff != nil {
		issues = append(issues, validateHandoff(m.Handoff)...)
	}
	if m.Tooling != nil && len(m.Tooling.MCP) > 0 {
		issues = append(issues, validateMCPTools(m.Tooling.MCP)...)
	}
	// S1 (agent contract ergonomics): the declarative agents section fails
	// closed at decode time like the rest of the document — a duplicate
	// agent name is agent_name_dup, reported as an Issue so every manifest
	// reader (validate, show, guard, …) exits 2 on it. The Faust Agent Spec
	// inheritance (S1 of faust-external-review-consolidation) fails closed
	// with it: an unknown parent, a cycle and an over-deep chain are
	// agent_inherit_unknown / agent_inherit_cycle / agent_inherit_depth.
	if m.Tooling != nil && len(m.Tooling.Agents) > 0 {
		issues = append(issues, validateAgents(m.Tooling.Agents)...)
		issues = append(issues, validateAgentInheritance(m.Tooling.Agents)...)
	}

	// ── prompts / jobs validation (v5 provisioning, W1) ────────────────────
	// The provisioning sections fail closed at decode time like the rest of
	// the document: a duplicate id, a missing required field, an out-of-enum
	// when, an escaping cwd, an unknown or cyclic dependency and a ${VAR}
	// whitelist violation are reported as Issues, so every manifest reader
	// (validate, show, guard, …) exits 2 on them. checkProvisioningVars runs
	// only when a section is declared, so a manifest without either behaves
	// byte-identically everywhere.
	if len(m.Prompts) > 0 {
		issues = append(issues, validatePrompts(m.Prompts)...)
	}
	if len(m.Jobs) > 0 {
		issues = append(issues, validateJobs(m.Jobs)...)
	}
	// harness-major T1: the procedures section fails closed at decode time
	// like the rest of the document — a duplicate id, a missing required
	// field, an out-of-enum when or match, an invalid regex/glob trigger and
	// an escaping path are reported as Issues, so every manifest reader
	// (validate, show, guard, …) exits 2 on them. The existence half of the
	// path containment rule is judged by the validate machinery (it has the
	// repository root); the lexical half (absolute, .. escape) is judged
	// here, like the jobs cwd rule.
	if len(m.Procedures) > 0 {
		issues = append(issues, validateProcedures(m.Procedures)...)
	}
	// harness-major T2: the hooks surface fails closed at decode time like
	// the rest of the document — an entry with neither a script path nor a
	// cmd and a path that is absolute or escapes the repo are reported as
	// Issues, so every manifest reader (validate, show, guard, …) exits 2 on
	// them. The existence half of the path containment rule is judged by the
	// validate machinery (it has the repository root); the lexical half
	// (absolute, .. escape) is judged here, like the jobs cwd rule. The cmd
	// form is judged by the ${VAR} whitelist in checkProvisioningVars.
	if m.Hooks != nil {
		issues = append(issues, validateHooks(m.Hooks)...)
	}
	// harness-major T3: the harness surface fails closed at decode time like
	// the rest of the document — an unknown stage kind, a missing or
	// out-of-enum kind-specific reference (gate for a deterministic stage,
	// stage for a probabilistic one), a member that does not belong to its
	// kind and an out-of-enum when are reported as Issues, so every manifest
	// reader (validate, show, guard, …) exits 2 on them. Nothing executes:
	// the surface is config/knowledge, never an activation surface.
	if len(m.Harness) > 0 {
		issues = append(issues, validateHarness(m.Harness)...)
	}
	issues = append(issues, checkProvisioningVars(m)...)
	// audit priority 3: the audit policy member fails closed at decode time
	// like the rest of the document — a policy outside AuditPolicyOrder is
	// invalid_enum, reported as an Issue so every manifest reader exits 2 on
	// it. An absent section is the default (fail_open) and reports nothing.
	issues = append(issues, validateAudit(m.Audit)...)
	// faust-open-loops T3/S3: the guard mode member fails closed at decode
	// time like the rest of the document — a mode outside GuardModeOrder is
	// invalid_enum, reported as an Issue so every manifest reader exits 2 on
	// it. An absent section is the default (enforce) and reports nothing.
	issues = append(issues, validateGuard(m.Guard)...)
	// faust-composition-resolver T1/S1: the composition member fails closed
	// at decode time like the rest of the document — an empty ref is
	// decode_error, reported as an Issue so every manifest reader exits 2 on
	// it. An absent section is the default (no composition) and reports
	// nothing; the member types and the closed member set are enforced by
	// the strict decoder itself.
	issues = append(issues, validateComposition(m.Composition)...)
	// faust-profiles T1/S2: the profiles member fails closed at decode time
	// like the rest of the document — a missing or duplicate name, a version
	// other than the base "1" and an inherits entry that is empty or names
	// an undeclared profile are reported as Issues, so every manifest reader
	// (validate, show, guard, …) exits 2 on them. Cycle detection and the
	// depth bound are the resolver's (composition_cycle/composition_depth).
	// An absent section is the default (no profiles) and reports nothing.
	if len(m.Profiles) > 0 {
		issues = append(issues, validateProfiles(m.Profiles)...)
	}

	// ── registry_signature verification (T43/S11) ────────────────────────
	// Optional field, fail-closed when present: verify against the raw
	// document bytes. An empty value decodes as absent (no behavior change).
	if m.RegistrySignature != "" {
		if iss := VerifyRegistrySignature(data, m.RegistrySignature); iss != nil {
			issues = append(issues, *iss)
		}
	}
	return m, issues
}

// decodeCommandMap strictly decodes a commands map: each value is a bare
// string (the shorthand form, SPEC §3.3) or an object {cmd, ...} with the
// closed member set (unknown members are unknown_field, type errors are
// decode_error). fieldPrefix names the member for the issue field paths
// ("commands" at the root, "profiles[i].commands" under a profile). A key
// whose value cannot be decoded still gets an entry (the empty Command),
// exactly like the root decode always did.
func decodeCommandMap(raw map[string]yaml.Node, fieldPrefix string) (map[string]*Command, []Issue) {
	cmds := map[string]*Command{}
	var issues []Issue
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		node := raw[key]
		field := key
		if fieldPrefix != "" {
			field = fieldPrefix + "." + key
		}
		cmd := &Command{}
		switch node.Kind {
		case yaml.ScalarNode:
			switch node.Tag {
			case "!!str", "!!null":
				cmd.Shorthand = node.Value
			default:
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: fmt.Sprintf("%s must be a string or an object", field),
					Field:   field,
				})
			}
		case yaml.MappingNode:
			b, merr := yaml.Marshal(node)
			if merr != nil {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: fmt.Sprintf("%s: %v", field, merr),
					Field:   field,
				})
				break
			}
			sub := yaml.NewDecoder(bytes.NewReader(b))
			sub.KnownFields(true)
			if serr := sub.Decode(cmd); serr != nil {
				var ste *yaml.TypeError
				if errors.As(serr, &ste) {
					for _, e := range ste.Errors {
						code := "decode_error"
						if strings.Contains(e, "not found in type") {
							code = "unknown_field"
						}
						issues = append(issues, Issue{
							Code:    code,
							Message: e,
							Field:   field,
						})
					}
				} else {
					issues = append(issues, Issue{
						Code:    "decode_error",
						Message: serr.Error(),
						Field:   field,
					})
				}
			}
		default:
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: fmt.Sprintf("%s must be a string or an object", field),
				Field:   field,
			})
		}
		cmds[key] = cmd
	}
	return cmds, issues
}

// ── boundaries (T1: optional why per entry) ───────────────────────────────
//
// The boundaries section accepts two entry forms, and only these:
//
//	boundaries:
//	  deny_paths:
//	    - "secrets/**"                      # bare string: the pattern
//	    - pattern: "ops/prod/**"            # object form: pattern + why
//	      why: "production deploys are owned by the release pipeline"
//
// The bare string is the existing form and decodes to the pattern alone;
// the object form adds the optional why documentation. Strict decoding is
// preserved at every level: an unknown key inside boundaries or inside an
// entry is unknown_field, a malformed entry is decode_error — the same
// codes the strict top-level decode produces for the rest of the document.

// decodeBoundaries strictly decodes the boundaries node: the only keys are
// deny_paths, deny_commands, deny_classes (T5) and protected_paths (T5);
// each list entry of deny_paths/deny_commands/protected_paths is a bare
// string or an object {pattern, why}, and each deny_classes entry is a bare
// class id. A null or absent node yields a nil *Boundaries; an empty mapping
// yields an empty non-nil one, as the struct decode did.
func decodeBoundaries(node *yaml.Node) (*Boundaries, []Issue) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: "boundaries must be a mapping",
			Field:   "boundaries",
		}}
	}
	b := &Boundaries{}
	var issues []Issue
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		switch key {
		case "deny_paths":
			patterns, whys, iss := decodeBoundaryList(val, "boundaries.deny_paths")
			issues = append(issues, iss...)
			b.DenyPaths = patterns
			b.DenyPathWhys = whys
		case "deny_commands":
			patterns, whys, iss := decodeBoundaryList(val, "boundaries.deny_commands")
			issues = append(issues, iss...)
			b.DenyCommands = patterns
			b.DenyCommandWhys = whys
		case "deny_classes":
			classes, iss := decodeClassList(val, "boundaries.deny_classes")
			issues = append(issues, iss...)
			b.DenyClasses = classes
		case "protected_paths":
			patterns, whys, iss := decodeBoundaryList(val, "boundaries.protected_paths")
			issues = append(issues, iss...)
			b.ProtectedPaths = patterns
			b.ProtectedPathWhys = whys
		default:
			issues = append(issues, Issue{
				Code:    "unknown_field",
				Message: fmt.Sprintf("field %s not found in type manifest.Boundaries", key),
				Field:   "boundaries." + key,
			})
		}
	}
	return b, issues
}

// decodeBoundaryList decodes one boundary list: every entry is a bare
// string (the pattern, the existing form) or an object {pattern, why}
// (T1). The patterns come back in declaration order; whys maps a pattern
// to its why and is nil when no entry declares one.
func decodeBoundaryList(node *yaml.Node, field string) ([]string, map[string]string, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return nil, nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, nil, []Issue{{
			Code:    "decode_error",
			Message: field + " must be a list",
			Field:   field,
		}}
	}
	var patterns []string
	whys := map[string]string{}
	var issues []Issue
	for i, item := range node.Content {
		itemField := fmt.Sprintf("%s[%d]", field, i)
		switch item.Kind {
		case yaml.ScalarNode:
			if item.Tag != "!!str" && item.Tag != "!!null" {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: fmt.Sprintf("%s must be a string or an object", itemField),
					Field:   itemField,
				})
				continue
			}
			patterns = append(patterns, item.Value)
		case yaml.MappingNode:
			pattern, why, ok, iss := decodeBoundaryEntry(item, itemField)
			issues = append(issues, iss...)
			if ok {
				patterns = append(patterns, pattern)
				if why != "" {
					whys[pattern] = why
				}
			}
		default:
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: fmt.Sprintf("%s must be a string or an object", itemField),
				Field:   itemField,
			})
		}
	}
	if len(whys) == 0 {
		whys = nil
	}
	return patterns, whys, issues
}

// decodeClassList decodes one boundaries.deny_classes list (T5): every entry
// is a bare string naming a documented boundary class. An id outside the
// documented set is unknown_class — the class table lives in code and a
// manifest can use a class, never invent one; a non-string entry is
// decode_error like every other boundary list.
func decodeClassList(node *yaml.Node, field string) ([]string, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: field + " must be a list",
			Field:   field,
		}}
	}
	var classes []string
	var issues []Issue
	for i, item := range node.Content {
		itemField := fmt.Sprintf("%s[%d]", field, i)
		if item.Kind != yaml.ScalarNode || (item.Tag != "!!str" && item.Tag != "!!null") {
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: itemField + " must be a string",
				Field:   itemField,
			})
			continue
		}
		if !IsBoundaryClass(item.Value) {
			issues = append(issues, Issue{
				Code: "unknown_class",
				Message: fmt.Sprintf("boundary class %q is not a documented class (known classes: %s)",
					item.Value, strings.Join(BoundaryClassOrder, ", ")),
				Field: itemField,
			})
			continue
		}
		classes = append(classes, item.Value)
	}
	return classes, issues
}

// decodeBoundaryEntry decodes one {pattern, why} entry object. The keys are
// closed: pattern (required, string) and why (optional, string); anything
// else is unknown_field. ok reports that a usable pattern was decoded.
func decodeBoundaryEntry(item *yaml.Node, itemField string) (pattern, why string, ok bool, issues []Issue) {
	for j := 0; j+1 < len(item.Content); j += 2 {
		k := item.Content[j].Value
		v := item.Content[j+1]
		switch k {
		case "pattern":
			if v.Kind != yaml.ScalarNode || (v.Tag != "!!str" && v.Tag != "!!null") {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: itemField + ".pattern must be a string",
					Field:   itemField + ".pattern",
				})
				continue
			}
			pattern = v.Value
			ok = true
		case "why":
			if v.Kind != yaml.ScalarNode || (v.Tag != "!!str" && v.Tag != "!!null") {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: itemField + ".why must be a string",
					Field:   itemField + ".why",
				})
				continue
			}
			why = v.Value
		default:
			issues = append(issues, Issue{
				Code:    "unknown_field",
				Message: fmt.Sprintf("field %s not found in type manifest.boundaryEntry", k),
				Field:   itemField + "." + k,
			})
		}
	}
	if !ok {
		issues = append(issues, Issue{
			Code:    "decode_error",
			Message: itemField + " requires a pattern",
			Field:   itemField,
		})
	}
	return pattern, why, ok, issues
}

// MarshalYAML emits the boundaries section: bare strings for entries
// without why (the existing form, byte-identical to the struct decode)
// and {pattern, why} objects for entries that carry one (T1). Key order is
// stable: deny_paths then deny_commands, entries in declaration order.
func (b *Boundaries) MarshalYAML() (any, error) {
	if b == nil {
		return nil, nil
	}
	out := &yaml.Node{Kind: yaml.MappingNode}
	if len(b.DenyPaths) > 0 {
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "deny_paths"},
			boundaryListNodes(b.DenyPaths, b.DenyPathWhys))
	}
	if len(b.DenyCommands) > 0 {
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "deny_commands"},
			boundaryListNodes(b.DenyCommands, b.DenyCommandWhys))
	}
	// T5 additions, after the existing keys so a manifest without them
	// encodes byte-identically to what it encoded before (S3).
	if len(b.DenyClasses) > 0 {
		seq := &yaml.Node{Kind: yaml.SequenceNode}
		for _, c := range b.DenyClasses {
			seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: c})
		}
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "deny_classes"}, seq)
	}
	if len(b.ProtectedPaths) > 0 {
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "protected_paths"},
			boundaryListNodes(b.ProtectedPaths, b.ProtectedPathWhys))
	}
	return out, nil
}

// boundaryListNodes renders one boundary list: a bare string node per
// pattern without why, a {pattern, why} mapping node per pattern with one.
func boundaryListNodes(patterns []string, whys map[string]string) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, p := range patterns {
		if why, ok := whys[p]; ok && why != "" {
			seq.Content = append(seq.Content, &yaml.Node{
				Kind: yaml.MappingNode,
				Content: []*yaml.Node{
					{Kind: yaml.ScalarNode, Tag: "!!str", Value: "pattern"},
					{Kind: yaml.ScalarNode, Tag: "!!str", Value: p},
					{Kind: yaml.ScalarNode, Tag: "!!str", Value: "why"},
					{Kind: yaml.ScalarNode, Tag: "!!str", Value: why},
				},
			})
			continue
		}
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: p})
	}
	return seq
}

// ── registry_signature (T43/S11) ─────────────────────────────────────────
//
// CONTRACT (this comment and the JSON Schema description are the spec):
// registry_signature is an optional top-level string of the form
// "sha256:<64 lowercase hex>". The hex is the SHA-256 of the CANONICAL form
// of the manifest: the manifest file bytes with every top-level
// registry_signature line removed. Canonicalization, precisely:
//   1. split the document bytes on "\n";
//   2. drop every line whose first bytes are exactly "registry_signature:"
//      (column-0 anchored: indented/nested keys never match);
//   3. rejoin the remaining lines with "\n" (trailing-newline structure of
//      the remainder preserved byte-for-byte);
//   4. expected value = "sha256:" + lowercase hex of sha256(result).
// Verification recomputes from the raw document and compares in constant
// time. The pin is byte-exact: any reformatting invalidates it (jai_faust's own
// Encode canonicalizes, so canonical-form manifests — the ones jai_faust writes
// — survive tool rewrites byte-identically; hand-formatted files must be
// re-signed after their first rewrite). This is a keyless integrity pin (no PKI, no key management — L26
// scope boundary): it detects any content drift that does not update the
// signature (tampering, stale edits, tool mutations); an attacker with full
// write access can recompute it, exactly like jai_faust's own grant
// fingerprints. Enforcement is fail-closed at parse time, so every consumer
// (validate, grant, mcp, and every other manifest reader) refuses a bad
// signature with exit 2 config_invalid; an absent field changes nothing.

var registrySignatureRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

const registrySignaturePrefix = "registry_signature:"

// RegistryCanonicalBytes returns the canonical form of a manifest document:
// its bytes with every top-level registry_signature line removed (see the
// CONTRACT comment above).
func RegistryCanonicalBytes(data []byte) []byte {
	lines := bytes.Split(data, []byte("\n"))
	kept := make([][]byte, 0, len(lines))
	for _, l := range lines {
		if bytes.HasPrefix(l, []byte(registrySignaturePrefix)) {
			continue
		}
		kept = append(kept, l)
	}
	return bytes.Join(kept, []byte("\n"))
}

// RegistrySignatureDigest returns the expected registry_signature value for
// a manifest document: "sha256:" + lowercase hex of the SHA-256 of its
// canonical form. External tools can reproduce it from the documented
// canonicalization alone (no jai_faust import needed).
func RegistrySignatureDigest(data []byte) string {
	sum := sha256.Sum256(RegistryCanonicalBytes(data))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// VerifyRegistrySignature checks a declared signature against the raw
// document. It returns nil when the field is absent or correct; otherwise a
// stable Issue: registry_signature_invalid for a value outside the
// "sha256:<64 lowercase hex>" form, registry_signature_mismatch when the
// form is right but the hash does not match. Comparison is constant-time.
func VerifyRegistrySignature(data []byte, sig string) *Issue {
	if sig == "" {
		return nil
	}
	if !registrySignatureRe.MatchString(sig) {
		return &Issue{
			Code:    "registry_signature_invalid",
			Message: fmt.Sprintf("registry_signature %q does not match sha256:<64 lowercase hex>", sig),
			Field:   "registry_signature",
		}
	}
	want := RegistrySignatureDigest(data)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(want)) != 1 {
		return &Issue{
			Code:    "registry_signature_mismatch",
			Message: fmt.Sprintf("registry_signature does not match the manifest content: expected %s, got %s", want, sig),
			Field:   "registry_signature",
		}
	}
	return nil
}

var varNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// CheckVars reports SPEC §3.4 grammar and whitelist violations in s: only
// ${NAME} is a substitution, NAME must match the identifier grammar and be
// in allowed (REPO_ROOT is always allowed by the caller's map). A bare
// $NAME or $(...) is literal data, not an error: the manifest is data, not
// an expression, and nothing in it is ever executed by a read command.
func CheckVars(s string, allowed map[string]bool) []Issue {
	var issues []Issue
	rest := s
	for {
		i := strings.Index(rest, "${")
		if i < 0 {
			break
		}
		rest = rest[i+2:]
		j := strings.Index(rest, "}")
		if j < 0 {
			issues = append(issues, Issue{
				Code:    "env_var_invalid",
				Message: fmt.Sprintf("unterminated ${ in %q", s),
			})
			return issues
		}
		name := rest[:j]
		rest = rest[j+1:]
		if !varNameRe.MatchString(name) {
			issues = append(issues, Issue{
				Code:    "env_var_invalid",
				Message: fmt.Sprintf("unsupported ${%s} form in %q: only ${NAME} is allowed", name, s),
			})
			continue
		}
		if !allowed[name] {
			issues = append(issues, Issue{
				Code:    "env_var_invalid",
				Message: fmt.Sprintf("${%s} in %q is not in the machine whitelist (env_allowed)", name, s),
			})
		}
	}
	return issues
}

// ResolveVars expands ${NAME} in s using vars. Names that are not in vars
// (including malformed forms) are left literal and reported in the returned
// unresolved slice. Values are never re-parsed after interpolation.
func ResolveVars(s string, vars map[string]string) (string, []string) {
	var unresolved []string
	var b strings.Builder
	rest := s
	for {
		i := strings.Index(rest, "${")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		rest = rest[i+2:]
		j := strings.Index(rest, "}")
		if j < 0 {
			b.WriteString("${")
			b.WriteString(rest)
			rest = ""
			break
		}
		name := rest[:j]
		rest = rest[j+1:]
		if v, ok := vars[name]; ok && varNameRe.MatchString(name) {
			b.WriteString(v)
			continue
		}
		unresolved = append(unresolved, name)
		b.WriteString("${")
		b.WriteString(name)
		b.WriteString("}")
	}
	return b.String(), unresolved
}

// DefaultWhitelist is the SPEC §3.4 default env_allowed.
var DefaultWhitelist = []string{"HOME", "USER", "REPO_ROOT", "FAUST_STATE"}

type config struct {
	EnvAllowed []string `yaml:"env_allowed"`
	Roots      []string `yaml:"roots"`
}

// ConfigDir returns the machine config directory: $FAUST_CONFIG_DIR when
// set, else $HOME/.config/jai_faust. Tests always override it so they never
// touch the real home dir.
func ConfigDir() string {
	if d := os.Getenv("FAUST_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "jai_faust")
}

// LoadWhitelist reads env_allowed from configPath when given, else from
// <ConfigDir()>/config.yml. A missing file yields the SPEC defaults;
// REPO_ROOT is always allowed. An unreadable or malformed file is an error
// (machine config problems are config_invalid, exit 2).
func LoadWhitelist(configPath string) (map[string]bool, error) {
	path := configPath
	if path == "" {
		path = filepath.Join(ConfigDir(), "config.yml")
	}
	allowed := map[string]bool{}
	for _, n := range DefaultWhitelist {
		allowed[n] = true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			allowed["REPO_ROOT"] = true
			return allowed, nil
		}
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	var cfg config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("cannot parse %s: %w", path, err)
	}
	if len(cfg.EnvAllowed) > 0 {
		allowed = map[string]bool{}
		for _, n := range cfg.EnvAllowed {
			allowed[n] = true
		}
	}
	allowed["REPO_ROOT"] = true
	return allowed, nil
}

// LoadRoots reads the optional scan roots from the machine config.
// When the config file is absent, the caller falls back to $HOME.
func LoadRoots(configPath string) ([]string, error) {
	path := configPath
	if path == "" {
		path = filepath.Join(ConfigDir(), "config.yml")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot read %s: %w", path, err)
	}
	var cfg config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("cannot parse %s: %w", path, err)
	}
	if len(cfg.Roots) == 0 {
		return nil, nil
	}
	return cfg.Roots, nil
}

// ── encode path ─────────────────────────────────────────────────────────

// manifestOut mirrors Manifest for encoding with the SPEC §3.2 field order
// (version, name, short, purpose, path, stack, commands, services,
// boundaries, tooling, context, setup, verification) and omitempty on every
// optional field, so Encode is deterministic: stable key order, no timestamps
// (SPEC §4.3 init idempotency). Map keys are sorted by yaml.v3, struct fields
// marshal in declaration order.
type manifestOut struct {
	Version    int                 `yaml:"version"`
	Name       string              `yaml:"name"`
	Short      string              `yaml:"short"`
	Purpose    string              `yaml:"purpose"`
	Path       string              `yaml:"path"`
	Stack      []string            `yaml:"stack,omitempty"`
	Commands   map[string]*Command `yaml:"commands,omitempty"`
	Services   []Service           `yaml:"services,omitempty"`
	Boundaries *Boundaries         `yaml:"boundaries,omitempty"`
	Tooling    *Tooling            `yaml:"tooling,omitempty"`
	// Tools and Handoff are emitted after tooling and before context (the
	// canonical T7 field order), omitempty: a manifest without them encodes
	// byte-identically to what it encoded before (S3).
	Tools   *Tools   `yaml:"tools,omitempty"`
	Handoff *Handoff `yaml:"handoff,omitempty"`
	Context *Context `yaml:"context,omitempty"`
	// Prompts and Jobs are emitted after context and before setup — the
	// canonical v5 field order of SPEC §3.2 (the order W0 fixed and W2
	// fingerprints the canonical JSON against): the order is part of the
	// contract, so reordering the YAML keys or sections produces the same
	// canonical bytes (struct field order + sorted map keys, pinned by
	// TestProvisioningCanonicalOrder). omitempty: a manifest without either
	// section encodes byte-identically to what it encoded before.
	Prompts []Prompt `yaml:"prompts,omitempty"`
	Jobs    []Job    `yaml:"jobs,omitempty"`
	// Procedures is emitted after jobs (the canonical field order of SPEC
	// §3.2), omitempty: a manifest without the section encodes
	// byte-identically to what it encoded before.
	Procedures []Procedure `yaml:"procedures,omitempty"`
	// Hooks is emitted after procedures (the canonical field order of SPEC
	// §3.2), omitempty: a manifest without the surface encodes
	// byte-identically to what it encoded before.
	Hooks *Hooks `yaml:"hooks,omitempty"`
	// Harness is emitted after hooks (the canonical field order of SPEC
	// §3.2), omitempty: a manifest without the surface encodes
	// byte-identically to what it encoded before.
	Harness []HarnessStage `yaml:"harness,omitempty"`
	// ACP is emitted after harness (the canonical field order of SPEC
	// §3.2), omitempty: a manifest without the surface encodes
	// byte-identically to what it encoded before.
	//
	// Memory is emitted after acp (the canonical field order of SPEC
	// §3.2), omitempty: a manifest without the surface encodes
	// byte-identically to what it encoded before.
	Memory       *Memory       `yaml:"memory,omitempty"`
	ACP          *ACP          `yaml:"acp,omitempty"`
	Setup        *Setup        `yaml:"setup,omitempty"`
	Verification *Verification `yaml:"verification,omitempty"`
	// Budgets is emitted after verification and before registry_signature
	// (the canonical field order of SPEC §3.2), omitempty: a manifest without
	// the group encodes byte-identically to what it encoded before.
	Budgets *Budgets `yaml:"budgets,omitempty"`
	// AgentProfile is emitted after budgets and before registry_signature
	// (the canonical field order of SPEC §3.2), omitempty: a manifest without
	// the surface encodes byte-identically to what it encoded before.
	AgentProfile *AgentProfile `yaml:"agent_profile,omitempty"`
	// Audit is emitted after agent_profile and before registry_signature
	// (the canonical field order of SPEC §3.2), omitempty: a manifest without
	// the section encodes byte-identically to what it encoded before.
	Audit *Audit `yaml:"audit,omitempty"`
	// Guard is emitted after audit and before registry_signature (the
	// canonical field order of SPEC §3.2), omitempty: a manifest without the
	// section encodes byte-identically to what it encoded before
	// (faust-open-loops T3/S3).
	Guard *Guard `yaml:"guard,omitempty"`
	// Composition is emitted after guard and before registry_signature (the
	// canonical field order of SPEC §3.2), omitempty: a manifest without the
	// section encodes byte-identically to what it encoded before
	// (faust-composition-resolver T1/S1).
	Composition *Composition `yaml:"composition,omitempty"`
	// Profiles is emitted after composition and before registry_signature
	// (the canonical field order of SPEC §3.2), omitempty: a manifest without
	// the section encodes byte-identically to what it encoded before
	// (faust-profiles T1/S2).
	Profiles []Profile `yaml:"profiles,omitempty"`
	// RegistrySignature is emitted last (after guard) so the canonical
	// field order of SPEC §3.2 stays stable and the field is additive.
	RegistrySignature string `yaml:"registry_signature,omitempty"`
}

// MarshalYAML emits the manifest in the canonical SPEC field order.
func (m *Manifest) MarshalYAML() (any, error) {
	return &manifestOut{
		Version:      m.Version,
		Name:         m.Name,
		Short:        m.Short,
		Purpose:      m.Purpose,
		Path:         m.Path,
		Stack:        m.Stack,
		Commands:     m.Commands,
		Services:     m.Services,
		Boundaries:   m.Boundaries,
		Tooling:      m.Tooling,
		Tools:        m.Tools,
		Handoff:      m.Handoff,
		Context:      m.Context,
		Prompts:      m.Prompts,
		Jobs:         m.Jobs,
		Procedures:   m.Procedures,
		Hooks:        m.Hooks,
		Harness:      m.Harness,
		ACP:          m.ACP,
		Memory:       m.Memory,
		Setup:        m.Setup,
		Verification: m.Verification,
		Budgets:      m.Budgets,
		AgentProfile: m.AgentProfile,
		Audit:        m.Audit,
		Guard:        m.Guard,
		Composition:  m.Composition,
		Profiles:     m.Profiles,

		RegistrySignature: m.RegistrySignature,
	}, nil
}

// MarshalYAML encodes commands.<key> per SPEC §3.3: the bare-string
// shorthand when nothing beyond cmd is set, the object form otherwise.
// Field order in the object form is cmd, cwd, timeout_s, env, stdin_mode,
// max_output_bytes, require_tools — the struct order of SPEC §3.3.
func (c *Command) MarshalYAML() (any, error) {
	if c.Shorthand != "" && c.Cwd == "" && c.TimeoutS == nil && len(c.Env) == 0 &&
		c.StdinMode == "" && c.MaxOutputBytes == nil && len(c.RequireTools) == 0 {
		return c.Shorthand, nil
	}
	out := &yaml.Node{Kind: yaml.MappingNode}
	addStr := func(k, v string) {
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	addInt := func(k string, v int) {
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprintf("%d", v)})
	}
	addStr("cmd", c.Cmd)
	if c.Cwd != "" {
		addStr("cwd", c.Cwd)
	}
	if c.TimeoutS != nil {
		addInt("timeout_s", *c.TimeoutS)
	}
	if len(c.Env) > 0 {
		env := &yaml.Node{Kind: yaml.MappingNode}
		keys := make([]string, 0, len(c.Env))
		for k := range c.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			env.Content = append(env.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: c.Env[k]})
		}
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "env"}, env)
	}
	if c.StdinMode != "" {
		addStr("stdin_mode", c.StdinMode)
	}
	if c.MaxOutputBytes != nil {
		addInt("max_output_bytes", *c.MaxOutputBytes)
	}
	if len(c.RequireTools) > 0 {
		seq := &yaml.Node{Kind: yaml.SequenceNode}
		for _, tool := range c.RequireTools {
			seq.Content = append(seq.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: tool})
		}
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "require_tools"}, seq)
	}
	return out, nil
}

// Encode marshals m to jai_faust.yml bytes: stable key order, no timestamps,
// 2-space indent, trailing newline. Repeated encodes of equal manifests are
// byte-identical (SPEC §4.3 init idempotency).
func Encode(m *Manifest) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
