// Package cli owns the command tree and the exit-code contract (SPEC §4).
// The faust/v1 JSON envelope contract lives in internal/runtime (the runtime
// commands emit it); the CLI re-exports its types below so every command
// shares one shape. With --json, stdout is exactly one JSON document and
// nothing else; logs and progress go to stderr.
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/runtime"
	"github.com/Javi3Code/jai_faust/v2/internal/schema"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// The faust/v1 envelope contract lives in internal/runtime (the runtime
// commands emit it); the CLI re-exports the types so every command shares
// one shape (faust-external-review-consolidation T4/S5).

type Envelope = runtime.Envelope
type Meta = runtime.Meta
type EnvelopeError = runtime.EnvelopeError
type NextEntry = runtime.NextEntry

type validateData struct {
	Path  string `json:"path"`
	Short string `json:"short"`
	Name  string `json:"name"`
}

type flags struct {
	JSON     bool
	DryRun   bool
	NoColor  bool
	Quiet    bool
	Verbose  bool
	Strict   bool
	Help     bool
	Version  bool
	AgentsMD bool
	Manifest string
	Config   string
	Index    string
	State    string

	// show/plan/launch/session flag (rejected by every other command, SPEC §4.3)
	Task    string // --task <s>: render the contract slice context.tasks routes to the task
	HasTask bool
	Mode    string // --mode pointer|compiled: AGENTS.md delivery mode of show|init --agents-md (T7, S5)
	HasMode bool
	Cost    bool // --cost: show --agents-md reports the block's deterministic token cost on stderr (faust-context-budget S1)
	Toolkit bool // --toolkit: show renders the deterministic toolkit pseudo-language block (faust-toolkit-language S1)
	// ComposedYAML is --composed-yaml: show re-emits the composed effective
	// manifest as Faust YAML (faust-external-review-consolidation T2/S2).
	ComposedYAML bool
	Routes       bool // --routes: show lists the declared context.tasks routes deterministically (faust-audit-round2 S2)
	// Profiles is the --profile selection (faust-profiles T3, S5 + the CLI
	// surface of S2/S6): the ordered list of profile names selected via
	// --profile (repeatable, comma-separated) on the read commands that resolve
	// the effective manifest (show, session, validate). Combinatoria: later
	// selections override earlier ones (last wins). Empty = the base manifest
	// (the standard), byte-identical to before the flag existed.
	Profiles []string
	// Schema-tree flags declared for show but never implemented
	// (faust-audit-round2 S6, R3-001): the parser accepts them only in the
	// argv shapes where show --routes can pair with them, and the combination
	// is refused as an explicit mutual exclusion; every other shape keeps the
	// plain unknown-flag refusal it has always had. Only the presence flags
	// are state (faust-audit-round2 S6, R2-dead-fieldpath-sectionname): no
	// code consumes a parsed --field path or --section name, so the parser
	// records presence alone and drops the value.
	HasField   bool // --field <path> present (value parsed, never stored)
	HasSection bool // --section <name> present (same pairing rule as --field)

	// scan-only flags (rejected by every other command, SPEC §4.3)
	ScanRoots []string
	ScanDepth int
	ScanPrune bool

	// init-only flags (rejected by every other command, SPEC §4.3)
	InitName    string
	InitShort   string
	InitPurpose string
	InitPath    string
	InitStack   []string
	InitPack    string
	Print       bool
	Force       bool

	// edit-only flags (rejected by every other command, SPEC §4.3)
	EditSet   []string
	EditUnset []string

	// rm-only flags (rejected by every other command, SPEC §4.3)
	RmYes      bool
	RmIfExists bool

	// runtime-only flags (up/down/status; rejected by every other command)
	RtAll         bool
	RtTimeout     int
	RtTimeoutStr  string
	RtFollow      bool
	RtSignal      string
	RtWatch       string
	RtServiceName string

	// baseline/delta-only flags (rejected by every other command)
	BtOnly      string // --only <substr>: narrow the declared checks by name or command
	BtRef       string // --ref <rev>: identity is measured against this commit
	BtRemeasure bool   // --remeasure: execute instead of replaying the recorded identity

	// guard-only flags (rejected by every other command)
	GuardStage     string
	GuardStdin     bool
	GuardPaths     bool
	GuardHook      string // --hook <git|ci>: print an integration script (read-only)
	GuardSuite     bool   // --suite [path]: run a committed guard policy suite (read-only, T9)
	GuardSuitePath string // --suite value: suite file path ("" = faust-guard-suite.json at the repo root)
	GuardBatch     bool   // --batch: pre-tool JSONL batch mode (requires --stage pre-tool and --json, U2)

	// suite-only flags (rejected by every other command)
	SuiteLock          string // --lock <path> (plan/check/lock/apply)
	SuiteUpdate        bool   // --update (lock)
	SuiteYes           bool   // --yes (apply)
	SuiteRequireGrants bool   // --require-grants (check)

	// grant-only flags (rejected by every other command)
	GrantAllow   []string // --allow <cap> (repeatable)
	GrantRevoke  []string // --revoke <cap> (repeatable)
	GrantAdd     bool     // --add
	GrantConfirm bool     // --confirm
	GrantAll     bool     // --all (grant)
	GrantList    bool     // --list (grant)

	// migrate-only flag (rejected by every other command): --confirm on
	// `migrate apply` is the explicit human authorization act (SPEC §5/§8).
	MigrateConfirm bool

	// grant T8/S7 flags (proposal -> disposition split, expiry, provenance)
	GrantPropose      []string // --propose <cap> (repeatable): write a pending proposal (agent may write; grants nothing)
	GrantPending      bool     // --pending: list pending proposals (read)
	GrantFromProposal bool     // --from-proposal: consume the pending proposal for the allowed capability (owner's act)
	GrantExpiresIn    string   // --expires-in <dur>: stamp expires_at = now + dur on the granted entry
	GrantedBy         string   // --granted-by <actor>: record the granting actor on the grant entry
	RequestedBy       string   // --requested-by <actor>: who requested (proposal field)
	GrantContext      string   // --context <text>: proposing context (proposal field)

	// mcp-only flags (rejected by every other command)
	McpList  bool // --list (mcp)
	McpServe bool // --serve

	// session-only flag (rejected by every other command, SPEC §4.3)
	Parent string // --parent <dir>: optional parent repository root (session)

	// acp-only flags (rejected by every other command, SPEC §4.3)
	AcpRequest string // --request <file>: the JSON-RPC request document (acp connect)
	AcpTimeout string // --timeout <s>: the exchange timeout in seconds (acp connect)
}

// contractCommands is the SPEC §4.3 tree; commands not implemented in this
// build exit 1 (usage) rather than pretending to work. Every §4.3 row belongs
// here, so the map is the tree and not a subset of it.
var contractCommands = map[string]bool{
	"validate": true, "schema": true, "ls": true, "show": true, "init": true, "add": true,
	"edit": true, "rm": true, "scan": true, "up": true, "down": true,
	"status": true, "plan": true, "guard": true, "diff": true, "receipt": true, "suite": true,
	"grant": true, "mcp": true, "launch": true, "job": true,
	"baseline": true, "check": true, "delta": true,
	"detect":  true,
	"session": true,
	"hooks":   true,
	"agent":   true,
	"memory":  true,
	"acp":     true,
	"audit":   true,
	"migrate": true,
}

const helpText = `jai_faust — the pact between a repo and your agent

Usage:
  jai_faust <command> [flags] [path]

Commands:
  validate [path]              check jai_faust.yml against the contract (exit 0/2/3)
  schema                       serve the contract as JSON: command tree, exit/error codes, jai_faust.yml schema (--json mandatory)
  detect [path]                print an inferred boundaries candidate list with the evidence behind each row. A DRAFT for a human, never authority: every row carries provenance "inferred", nothing is written, granted or locked, and no code path reaches manifest edit/save, the lockfile or grants. Read-only, --json mandatory (as on schema), byte-identical on repeat; exit 0 ok, 1 usage, 2 config_invalid, 3 not_found. The manifest is never modified by this command.
  ls                           list the contract surfaces of jai_faust.yml
  show [path]                  render jai_faust.yml (text, --json, --agents-md, --composed-yaml, or the --toolkit block)
  init                         create jai_faust.yml (and the AGENTS.md block) in this repository
  add <section> ...            add an entry to the manifest
  edit <key> --set k=v         edit a manifest key
  rm <section>[.<name>]        remove an entry from the manifest
  scan                         rebuild the disposable machine-wide index (--root, --depth, --prune, --json, --dry-run)
  up [service...]              start declared services
  down [service...]            stop running services
  status                       show service status
  launch <name>                spawn a declared agent (tooling.agents[].name == <name>) under its agents/<name> grant: assembles the provisioning document (tools allowlist, context docs, launch-time prompt selection) and spawns the declared cmd via sh -c; --task <s> selects the task_match prompts, --dry-run renders the document without spawning (v5 provisioning)
  job <id>                     run a declared job (jobs[].id == <id>) under its jobs/<id> grant: runs the declared cmd via sh -c in the declared cwd with the whitelisted env, the depends_on closure first in dependency order, on demand with no resident scheduler; --dry-run renders the job commands without spawning (v5 provisioning)
  memory put|get|list          read/write the declared memory backend under its memory/<backend> grant (the execution half of the memory surface): put <key> <value> writes one record per key through the file backend (atomic temp+validate+rename, idempotent — an identical put is a no-op; --dry-run writes nothing and needs no grant); get <key> reads a record (missing key exit 3); list serves keys + count (an empty store is an empty array, never null); --dry-run on get or list serves would_read with no grant check, no read and no audit event; backend none is a documented no-op (exit 0, no I/O); an unimplemented backend is a config error (exit 2), never a silent success; ttl_seconds is advisory data stored with the record, never a reaper; --json on every read verb
  acp connect [--request <f>]  perform one bounded JSON-RPC 2.0 exchange against the declared acp endpoint under its acp/<endpoint-hash> grant (the execution half of the acp surface, SPEC §10.16): without --request a minimal ACP v1 initialize is sent; --request <file> supplies the {method, params?, id?} payload; the response is wrapped into a faust/v1 envelope (--json) or a compact summary (text); no acp surface or enabled: false is exit 2 (config), an absent grant is exit 5 with no request sent and no child started; an unreachable endpoint, a timeout or a protocol error is exit 4 with the named error code (acp_unreachable, acp_timeout, acp_protocol_error, acp_rpc_error); --timeout <s> bounds the exchange (default 10); --dry-run sends nothing, spawns nothing and needs no grant; the endpoint is an http(s) URL (one POST, no child process) or a canonical stdio:// endpoint carrying the connector command and arguments (stdio:///<absolute-command>?arg=<a>&arg=<b>; the command must be an absolute path — the bare-name PATH form is refused) — the child's environment follows acp.env_policy (inherit (default) | minimal; minimal keeps the child to PATH and HOME only and is the only value that rides in the acp/<endpoint-hash> fingerprint — an explicit inherit is equivalent to an absent member — and env_policy on an http(s) endpoint is refused exit 2); the stdio transport spawns the child for the single exchange and reaps it before returning, so nothing stays resident
  plan                         resolved environment plan an agent consumes on landing (capabilities with a one-line what-they-are summary + grant state + the owner-only grant path, commands, checks, boundaries, context docs/links, manifest version, the additive orientation object; --task <s> embeds the task-routed contract slice, compact digest included, under data.task_slice; read-only)
  session [path]               resolve the session document for the repo at [path] (default cwd) over the session/ integration layer: rules, tools, subagents and prompts composed with the optional --parent <dir> manifest (per section the nearest wins, absent sections fall back to the parent, every section carrying its provenance), capabilities with the store-computed grant status, the additive budgets group, hooks surface, harness surface, acp connector surface, memory protocol surface and restrict-only agent profile surface from the nearest manifest when declared (per-manifest declarations, never composed across --parent; the harness surface is the declarative composition of deterministic and probabilistic stages — config/knowledge that never executes, a probabilistic stage is DECLARED ONLY; the acp connector surface declares how a connector would speak ACP — DECLARED ONLY, never connects, no socket, no LLM call; the memory protocol surface declares how a memory protocol would be reached — DECLARED ONLY, never reads or writes memory, no socket, nothing started; the restrict-only agent profile surface adds restrictions on top of the manifest's own boundaries and never grants — no capability, no fingerprint, no grant interaction, no spawn), and contract_generation; --json serves the resolved document as one faust/v1 envelope (the additive budgets, hooks, harness, acp, memory and agent_profile keys ride when the nearest manifest declares them); text mode prints a compact deterministic summary (session/parent/rules/tools/budgets/hooks/harness/acp/memory/agent_profile/subagents/prompts/capabilities/contract_generation lines, "-" for an empty section, the budgets, hooks, harness, acp, memory and agent_profile lines only when the nearest manifest declares them); --task <s> embeds the additive data.task_slice: the session sections the context.tasks route maps (boundaries→rules, tools→tools, tooling→subagents, context→prompts), capabilities and contract_generation always retained because they are authorization facts, unmatched sections empty arrays, selected through the same route rule, budget and truncation show --task uses; without the flag the output is byte-identical; read-only: no writes, no spawns, no network, byte-identical on repeat; exit 0 ok, 1 usage, 2 config_invalid (invalid manifest, unusable grants file, or a --parent whose manifest is missing or invalid), 3 not_found (no jai_faust.yml at [path])
  guard                        check boundaries (advisory; --hook git|ci emits pre-commit/CI integration scripts)
  hooks emit                   emit the declared hooks surface (hooks.pre_commit/pre_push/ci) as installable scripts/fragments (read-only; never executes a hook, never writes into .git/; exit 0/1/2/3)
  agent [path]                 companion guidance for faust install/config (read-only, non-resident): prints and exits — the services it would set up, the hooks/procedures/budgets the manifest declares, the short companion config it would use, and the next steps; never starts a daemon, never spawns, never writes into .git/, no grant/fingerprint interaction (exit 0/1/2/3)
  diff check [path]            judge the working-tree diff (tracked modifications + untracked paths) against
                               deny_paths, deny_classes, protected_paths and lifecycle script keys (read-only)
  receipt verify [path]        validate a committed work-unit receipt (read-only; exit 0/2/3)
  baseline                     measure and record every check jai_faust.yml already declares
                               (identity: the base commit, or a content identity where none resolves)
  check                        measure the declared checks now and attribute them in one invocation
  delta                        attribute the current tree against the recorded baseline
                               (the recorded content identity where no commit resolves)
  suite plan|apply|check|lock  capability plan/apply/check/lock (v3 expander)
  migrate check|plan|apply     capability-fingerprint migration across canonicalization changes (SPEC §8): check reports drift (exit 0 clean / 2 drift, additive grant_drift/lock_drift naming old→new fingerprints), plan prints the re-key mapping and the writes, apply --confirm re-keys grants preserving granted_at/expires_at/granted_by, regenerates faust.lock, atomic 0600 writes with a grants.yml.bak backup; key collisions fail closed (exit 2, never overwrite); --dry-run writes nothing (no backup either); apply never grants a new capability, so exit 5 is unreachable
  grant --list|--add|--allow|--revoke|--all  manage machine grants (v4 grant boundary)
  mcp --list|--serve                 list or serve capabilities over MCP (v4)
  audit show                         read the machine audit log and verify its hash chain (read-only: the events of the append-only JSONL log — pre-tool verdicts and execution events — plus the chain result: valid, verified count, broken_at; rotated generations included in chain order; --json; exit 0 log read — chain valid OR broken reported in the data, 1 usage, 4 read/IO failure)

Global flags:
  --json             stdout becomes one JSON envelope (faust/v1)
  --dry-run          no state change; print the effect that would apply
  --manifest <path>  manifest location (default ./jai_faust.yml)
  --index <path>     index location (read commands; scan writes the index there)
  --config <path>    machine config location
  --state <path>     state directory (runtime commands)
  --no-color         disable ANSI (implied by --json and non-TTY)
  -q, --quiet        suppress human progress on stderr
  -v, --verbose      extra diagnostics on stderr; never on stdout
  --version          print version and exit
  --help             print this help and exit

Init flags:
  --name <s>         manifest name (required)
  --short <s>        stable handle (required)
  --purpose <s>      what the repo is for (required)
  --path <s>         repo path recorded in the manifest (default ".")
  --stack <token>    stack token (repeatable)
  --pack <lang>      language pack template: go, python, node, rust (generates stack + build/test commands)
  --print            print the manifest init would write; write nothing
  --force            replace an existing manifest
  --agents-md        also install the AGENTS.md delivery block (atomic, idempotent);
                     --json adds the additive data.agents_md_tokens_estimate: the
                     deterministic token estimate of the block it installs
  --mode <pointer|compiled>  with --agents-md: install the block show --agents-md --mode <m> reads —
                     pointer names the contract and the commands that expand it, compiled (default)
                     inlines the delivery block; without --agents-md, or outside the pair, exit 1

Add/edit/rm flags:
  --set k=v          edit: set a field of the addressed key (repeatable)
  --unset k          edit: remove a field of the addressed key (repeatable)
  --force            edit: required to rename short (invariant 12: short_changed)
  --yes              rm: required to remove a whole section
  --if-exists        rm: exit 0 with no write when the key is absent

Show flags:
  --profile <name>   show|session|validate: select the named profile(s) composed over the base manifest (the standard, the bottom layer) — --profile a,b (or repeated) combines in order, last wins (combinatoria); each profile is first resolved against its inherits chain (multiple inheritance). The base is ALWAYS the bottom layer: members a selected profile does not declare fall through to it. No --profile = the base manifest, byte-identical. show also lists the available profiles + their inheritance (discovery: data.profiles on --json, a profiles section in text). Profile resolution failures (profile_not_found, composition_cycle, composition_depth, decode errors) exit 2 (fail-closed, reusing config_invalid — no new exit code). The flag belongs to show, session and validate alone — every other command refuses it.
  --task <s>         show: render only the contract sections that context.tasks routes to tasks like <s>, measured against a token budget, plus the additive compact digest (route, sections, commands, boundaries, capability/grant status) in data.digest and the additive matched_route_ids (every route id whose triggers match <s>, in declaration order; [] when none match); a task matching no route falls back to the full render, marked route: none; plan: embed the same slice, digest included, under data.task_slice for a one-call landing (read-only); launch: select the prompts[] whose when==task_match triggers match <s> (lowercase substring, the context.tasks rule) into the provisioning document — the when==always prompts are always selected and when==check_failed never is; without --task only the always prompts are selected
  --mode <pointer|compiled>  show|init --agents-md: pointer emits a short block naming the contract and the commands that expand it (no compiled copy to rot); compiled is the default and the full delivery block; show is read-only, init installs the chosen block atomically and idempotently
  --cost             show --agents-md: report the deterministic token cost of the rendered block on stderr —
                     one line tokens_estimate: N (mode: compiled|pointer) — stdout stays byte-identical;
                     text-only: --cost with --json, or without --agents-md, is exit 1 (usage)
  --toolkit          show: render the deterministic toolkit pseudo-language block — one record per line
                     (toolkit: v1 header, then tool/denied/mcp/skill/subagent/perm/model/report/procedure) derived
                     only from jai_faust.yml and computed grant state (granted|not_granted|expired); values
                     verbatim with newlines flattened, missing values as -, empty sections omitted;
                     text-only: --toolkit with --json, --agents-md or --task is exit 1 (usage);
                     no new exit code, error code, manifest field or JSON key
  --routes           show: list the manifest's declared context.tasks routes deterministically — one line
                     per route with id, sections, budget, trigger count and hint count; works in text and
                     --json (faust/v1 envelope carrying the additive data.routes array and
                     data.routes_declared); exit 0 even when the manifest declares no routes; two runs are
                     byte-identical; pure read: no spawn, no network, no write; mutually exclusive with
                     --task, --agents-md, --toolkit, --field and --section (exit 1 usage)

Detect flags:
  detect takes no flags of its own: --json is mandatory (as on schema; without it exit 1 usage).
  It prints data.manifest_path, data.root and data.boundaries[] — each row
  {field, value, evidence: [{kind, path, detail}], evidence_count, provenance} with
  provenance last and always "inferred" (SPEC §4.6). Exit 0 ok, 2 config_invalid,
  3 not_found; repeated invocations are byte-identical and write nothing.

Session flags:
  --profile <name>   session: select the named profile(s) composed over the nearest manifest (the base, the bottom layer) before section composition — --profile a,b (or repeated) combines in order, last wins (combinatoria). The base is ALWAYS the bottom layer: members a selected profile does not declare fall through to it. No --profile = the nearest manifest, byte-identical. Profile resolution failures exit 2 (fail-closed). See the Show flags section for the full contract.
  --parent <dir>   session: the optional parent repository root; sections absent
                   in the nearest manifest fall back to it (fail-closed: a
                   missing or invalid --parent manifest is exit 2). The flag
                   belongs to session alone — every other command refuses it.
  --task <s>       session: embed the additive data.task_slice — the session
                   sections the context.tasks route maps (boundaries→rules,
                   tools→tools, tooling→subagents, context→prompts),
                   capabilities and contract_generation always retained
                   because they are authorization facts, unmatched sections
                   empty arrays — selected through the same route rule, budget
                   and truncation show --task uses; text mode prints the
                   compact deterministic summary of the slice; without the
                   flag the output is byte-identical; read-only, no new exit
                   or error code

Acp flags:
  --request <file>  acp connect: the JSON-RPC request document to send —
                   {method, params?, id?}; without it a minimal ACP v1
                   initialize announcing protocolVersion 1 is sent. A missing
                   file is exit 3; a malformed or method-less document is
                   exit 2. The flag belongs to acp alone.
  --timeout <s>     acp connect: the exchange timeout in seconds (default 10);
                   a timeout is exit 4 acp_timeout. The flag belongs to acp
                   (and up/down/status, where it means something else).

Scan flags:
  --root <dir>       workspace root to scan (repeatable; default: configured roots, then $HOME)
  --depth <n>        directory levels below each root to descend (default 3, minimum 1)
  --prune            prune junk directories (.git, node_modules, vendor, ...); pruning is unconditional

Runtime flags (up/down/status/launch):
  --all              up/down: act on every declared service (the bare form acts on all too)
  --timeout <s>      up: readiness budget in seconds (default 30); down: stop timeout in seconds (default: the service's stop.timeout_s)
  --follow           up: stream the started services' logs to stdout until they exit (mutually exclusive with --json and --dry-run)
  --signal <name>    down: stop signal (default SIGTERM; TERM, KILL, INT, HUP, QUIT, USR1, USR2, with or without the SIG prefix)
  --watch <dur>      status: re-print the text status every <dur> until interrupted (mutually exclusive with --json)
  --service <name>   status: report only the named service

Guard flags:
  --stdin            read a command line from stdin, check against deny_commands
  --paths            read file paths from stdin (one per line), check against deny_paths
  --stage <stage>    shorthand: pre-commit auto-selects --paths, pre-push auto-selects --stdin,
                     pre-tool judges both boundary sides for one command line from stdin,
                     of the manifest discovered from the working directory only
                     (--manifest elsewhere is exit 1 usage; unreadable input fails closed)
  --batch            guard: pre-tool batch mode (requires --stage pre-tool and --json, else exit 1):
                     JSONL stdin in (one JSON string per line, the command line to judge),
                     JSONL stdout out (one faust/v1 envelope per input line — the same verdict
                     the single-line surface serves for that line). Aggregated exit: 5 when any
                     line denies (a malformed line — not a JSON string, empty, or over the reader
                     limit — fails closed with guard_unreadable_input), 0 otherwise; usage and
                     config errors (1/2/3) are served before stdin is read. Read-only: spawns
                     nothing, writes nothing.
  --hook <kind>      guard: print an integration script wiring jai_faust guard into git or CI
                     (kind: git = POSIX sh pre-commit hook, ci = CI pre-job fragment).
                     Read-only generator: the script is the entire stdout in text mode;
                     --json wraps it in the envelope (data.hook, data.kind, data.body).
                     Exit 0 ok, 1 usage (unknown kind), 2 config_invalid, 3 not_found.
  --suite [path]     guard: run a committed guard policy suite (faust/guard-suite/v1) of
                     expected-decision cases against the current manifest and the code tier;
                     default faust-guard-suite.json at the repo root. Read-only: it judges,
                     it never executes any case line. Exit 0 every case holds, 4 a case fails,
                     2 malformed suite or invalid manifest, 3 suite or manifest not found;
                     conflicts with --stdin/--paths/--stage/--hook (exit 1).

Suite flags (suite plan|apply|check|lock):
  --lock <path>      lockfile location (default faust.lock at the repository root)
  --update           lock: regenerate the lockfile (same semantics as plain lock: it is a pure function of the manifest)
  --yes              apply: required to record resolutions (or use --dry-run to preview)
  --require-grants   check: also verify grants; missing grant exits 5, drift exits 2

Grant flags:
  --list              list grants with status (expired grants show status expired)
  --add [--confirm]   present capabilities, --confirm writes or piped YAML must match
  --allow <cap>       grant one capability by id (repeatable)
                      [--expires-in <dur>] stamps expires_at (a positive duration,
                      e.g. 720h); [--from-proposal] consumes the agent's pending
                      proposal for that capability (the owner's disposition)
  --all               grant all capabilities
  --revoke <fp>       revoke a grant by fingerprint (repeatable)
  --propose <cap>     write a pending grant proposal in the state dir (agent may
                      write; it grants nothing; repeatable)
                      [--requested-by <actor>] [--context <text>]
  --pending           list pending proposals (read-only, --json)
  --granted-by <actor> record the granting actor on the granted entry

An expired grant (expires_at in the past) is not valid: every consuming
command exits 5 with error.code grant_expired naming the capability and the
expiry. Expiry is a static check at consumption time — no daemon, no
background reaper. A grant without expires_at stays valid indefinitely.

Baseline/check/delta flags:
  --ref <rev>        measure the identity against this commit instead of HEAD
                     (nothing is checked out; the base commit and tree of the
                     identity are the named revision). A named revision that does
                     not resolve stays incomparable; the content identity (a
                     sha256 digest over the repository's files, kind "content")
                     stands in only for the default HEAD, where no git commit
                     resolves at all — no git binary, no repository, or a
                     repository with no commit
  --only <substr>    narrow what this run measures to the declared checks whose
                     name or command contains <substr>; the checks it leaves out
                     are not_measured, which check and delta exit 4 on, and a
                     filter that matches nothing exits 2 naming the filter
  --remeasure        execute the declared checks even when this identity is
                     already recorded (check and delta replay a record by
                     default and exit 4, because nothing was measured now)

MCP flags:
  --list   list declared MCP capabilities with granted state (granted | not_granted | expired) (read-only)
  --serve  start an MCP server (stdio transport, resident; an expired grant exits 5 grant_expired)

Exit codes: 0 ok, 1 usage, 2 config_invalid, 3 not_found, 4 external_failure, 5 capability_not_granted.

validate, ls, show, schema, init, add, edit, rm and scan are implemented in this build; so are up, down and status (v2 runtime), guard (advisory boundary check, plus the --hook git|ci script generator), suite plan|check|lock|apply (v3 expander), and grant, mcp (v4 grant boundary), plus baseline and delta (failure attribution:
measure the declared checks, record them under (sha, tree_hash, diff_hash, dirty)
— or, where no git commit resolves, under a content identity (a sha256 digest
over the repository's files, kind "content", deterministic across clones) —
in the state dir, and attribute a later run against that record; check does both
in one invocation), and diff check (the working-tree diff judged against
deny_paths, deny_classes, protected_paths and lifecycle script keys, read-only),
and plan (the resolved environment plan an agent consumes on landing: declared
capabilities with grant status and a one-line summary of what each one is —
a granted one carries the one-line invocation
that exercises it, an ungranted or expired one states the owner-only grant path
in next — commands, checks, boundaries, context routes, the declared context
docs and links, the manifest version, tooling and the additive orientation
object (the machine facts an agent cites: prompt, exit codes, limits, envelope
fingerprint) — a pure read: loads nothing, executes nothing, writes nothing,
no network call), and detect (the inferred boundaries candidate list: a draft
for a human, never authority — every row carries provenance "inferred" plus the
evidence that produced it, --json is mandatory as on schema, and nothing is
written: the manifest, the lockfile and grants are out of its reach),
and session (the resolved session document over the session/ integration
layer: rules, tools, subagents and prompts with nearest-wins override
against the optional --parent manifest and provenance on every section,
capabilities with the store-computed grant status, contract_generation —
read-only, byte-identical on repeat),
and hooks emit (the declarative hooks surface — hooks.pre_commit/pre_push/ci —
emitted as installable scripts/fragments: read-only, never executes a hook,
never writes into .git/), and audit show (the read surface of the machine
audit log: the events plus the hash-chain verification result, read-only —
exit 0 when the log was read, chain valid or broken reported in the data,
1 usage, 4 read/IO failure).
Other commands
exit 1 (usage).
`

// Main runs the CLI and returns the process exit code. prog is the invoked
// binary name (jai_faust or ws — the alias is the same binary, SPEC §1.1).
func Main(args []string, prog string, stdout, stderr io.Writer, version string) int {
	cmdName := commandToken(args)
	f, positional, err := parseFlags(cmdName, args)
	if err != nil {
		return usageError(prog, f, err.Error(), cmdName, stdout, stderr)
	}
	if f.Help {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	if f.Version {
		fmt.Fprintf(stdout, "%s %s\n", prog, version)
		return 0
	}
	if len(positional) == 0 {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	// cmdName already holds positional[0] (commandToken); the switch below
	// dispatches on it.
	switch cmdName {
	case "validate":
		if len(positional) > 2 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		return runValidate(f, positional[1:], stdout)
	case "scan":
		if len(positional) > 1 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		return runScan(f, stdout)
	case "schema":
		if len(positional) > 1 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		if !f.JSON {
			return usageError(prog, f, "schema requires --json: the contract is served as one JSON document", cmdName, stdout, stderr)
		}
		return runSchema(stdout)
	case "detect":
		if len(positional) > 2 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		if !f.JSON {
			return usageError(prog, f, "detect requires --json: the inferred candidate list is served as one JSON document", cmdName, stdout, stderr)
		}
		return runDetect(f, positional[1:], stdout)
	case "ls":
		if len(positional) > 1 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		return runLs(f, positional[1:], stdout)
	case "show":
		if len(positional) > 2 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		// faust-context-budget S1: --cost is text-only. With --json it is a
		// usage error that emits no JSON document — the envelope would be the
		// document — so the refusal goes to stderr before the envelope-writing
		// usageError below can fire: exit 1, no new exit code, no new error code.
		if f.Cost && f.JSON {
			fmt.Fprintf(stderr, "jai_faust: --cost is text-only: --json is a usage error, no JSON document is emitted\n")
			return 1
		}
		// faust-toolkit-language S1.3: --toolkit is text-only and renders
		// exactly one block. With --json it is a usage error that emits no
		// JSON document — the envelope would be the document — so the refusal
		// goes to stderr like the --cost refusal above: exit 1, no new exit
		// code, no new error code. With --agents-md or --task it would put
		// more than the one block on stdout, so it is mutually exclusive with
		// both (the existing show-flag mutual-exclusion pattern).
		if f.Toolkit && f.JSON {
			fmt.Fprintf(stderr, "jai_faust: --toolkit is text-only: --json is a usage error, no JSON document is emitted\n")
			return 1
		}
		if f.Toolkit && f.AgentsMD {
			return usageError(prog, f, "flags --toolkit and --agents-md are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.Toolkit && f.HasTask {
			return usageError(prog, f, "flags --toolkit and --task are mutually exclusive", cmdName, stdout, stderr)
		}
		// faust-external-review-consolidation T2/S2: --composed-yaml re-emits the
		// composed effective manifest as Faust YAML — text-only and alone, so it is
		// a usage error with --json (no JSON document is emitted — the envelope
		// would be the document — the refusal goes to stderr like the --cost and
		// --toolkit refusals above) and mutually exclusive with the other show
		// output modes (the existing show-flag mutual-exclusion pattern).
		if f.ComposedYAML && f.JSON {
			fmt.Fprintf(stderr, "jai_faust: --composed-yaml is text-only: --json is a usage error, no JSON document is emitted\n")
			return 1
		}
		if f.ComposedYAML && f.AgentsMD {
			return usageError(prog, f, "flags --composed-yaml and --agents-md are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.ComposedYAML && f.Toolkit {
			return usageError(prog, f, "flags --composed-yaml and --toolkit are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.ComposedYAML && f.HasTask {
			return usageError(prog, f, "flags --composed-yaml and --task are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.ComposedYAML && f.Routes {
			return usageError(prog, f, "flags --composed-yaml and --routes are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.AgentsMD && f.JSON {
			return usageError(prog, f, "flags --agents-md and --json are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.AgentsMD && f.HasTask {
			return usageError(prog, f, "flags --agents-md and --task are mutually exclusive", cmdName, stdout, stderr)
		}
		// faust-audit-round2 S2: --routes renders the route listing alone —
		// with --task, --agents-md or --toolkit it would put more than the
		// listing on stdout, so it is mutually exclusive with all three (the
		// existing show-flag mutual-exclusion pattern).
		if f.Routes && f.HasTask {
			return usageError(prog, f, "flags --routes and --task are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.Routes && f.AgentsMD {
			return usageError(prog, f, "flags --routes and --agents-md are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.Routes && f.Toolkit {
			return usageError(prog, f, "flags --routes and --toolkit are mutually exclusive", cmdName, stdout, stderr)
		}
		// faust-audit-round2 S6 (R3-001): --routes lists the declared routes
		// instead of rendering a field or a section, so --field/--section — the
		// schema-tree flags the CLI never implements — are refused explicitly as
		// a mutual exclusion rather than silently dropped (the same show-flag
		// mutual-exclusion pattern, exit 1).
		if f.Routes && f.HasField {
			return usageError(prog, f, "flags --routes and --field are mutually exclusive", cmdName, stdout, stderr)
		}
		if f.Routes && f.HasSection {
			return usageError(prog, f, "flags --routes and --section are mutually exclusive", cmdName, stdout, stderr)
		}
		// PRESERVE: without --routes the parser never accepts the pair
		// (routesFlagPresent scopes the acceptance); the rare shape where a
		// value flag swallowed the --routes argument lands here and keeps the
		// plain unknown-flag refusal show has always given.
		if f.HasField {
			return usageError(prog, f, "unknown flag: --field", cmdName, stdout, stderr)
		}
		if f.HasSection {
			return usageError(prog, f, "unknown flag: --section", cmdName, stdout, stderr)
		}
		return runShow(f, positional[1:], stdout, stderr)
	case "init":
		if len(positional) > 1 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		return runInit(f, prog, stdout, stderr)
	case "add":
		return runAdd(f, prog, stdout, stderr, positional)
	case "edit":
		return runEdit(f, prog, stdout, stderr, positional)
	case "rm":
		return runRm(f, prog, stdout, stderr, positional)
	case "up":
		return runUp(f, prog, stdout, stderr, positional)
	case "down":
		return runDown(f, prog, stdout, stderr, positional)
	case "status":
		return runStatus(f, prog, stdout, stderr, positional)
	case "launch":
		return runLaunch(f, prog, stdout, stderr, positional)
	case "job":
		return runJob(f, prog, stdout, stderr, positional)
	case "plan":
		return runPlan(f, prog, stdout, stderr, positional)
	case "session":
		if len(positional) > 2 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		return runSession(f, prog, positional[1:], stdout, stderr)
	case "hooks":
		return runHooks(f, prog, positional, stdout, stderr)
	case "agent":
		if len(positional) > 2 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		return runAgent(f, prog, positional[1:], stdout, stderr)
	case "memory":
		return runMemory(f, prog, stdout, stderr, positional)
	case "acp":
		return runAcp(f, prog, stdout, stderr, positional)
	case "audit":
		return runAudit(f, prog, stdout, stderr, positional)
	case "baseline":
		return runBaseline(f, prog, stdout, stderr, positional)
	case "check":
		return runCheck(f, prog, stdout, stderr, positional)
	case "delta":
		return runDelta(f, prog, stdout, stderr, positional)
	case "guard":
		if len(positional) > 1 {
			return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), cmdName, stdout, stderr)
		}
		return runGuard(f, prog, stdout, stderr)
	case "diff":
		return runDiff(f, prog, stdout, stderr, positional)
	case "receipt":
		return runReceipt(f, prog, stdout, stderr, positional)
	case "suite":
		return runSuite(f, prog, stdout, stderr, positional)
	case "migrate":
		return runMigrate(f, prog, stdout, stderr, positional)
	case "grant":
		return runGrant(f, prog, stdout, stderr, positional)
	case "mcp":
		return runMcp(f, prog, stdout, stderr, positional)
	case "help":
		fmt.Fprint(stdout, helpText)
		return 0
	}
	if contractCommands[cmdName] {
		return usageError(prog, f, fmt.Sprintf("command %q is not implemented in this build", cmdName), cmdName, stdout, stderr)
	}
	if msg, ok := declaredCommandCorrection(f, cmdName); ok {
		return usageError(prog, f, msg, cmdName, stdout, stderr)
	}
	return usageError(prog, f, fmt.Sprintf("unknown command %q", cmdName), cmdName, stdout, stderr)
}

// declaredCommandCorrection implements the corrective unknown-command message
// (SPEC §4.4, faust-agent-accessibility S3): when the unknown name is a key
// the reachable manifest declares under `commands`, the usage error names the
// real surface — the declared key and the contract-expanding commands —
// instead of leaving the agent to guess. Read-only (invariant 9: reads never
// execute): it runs the same validation path the CLI uses and spawns nothing,
// writes nothing. The correction requires the manifest to pass the FULL
// validation phase with zero violations, not only decode (R3-003): a missing,
// unreadable, symlinked, decode-failing or validation-failing manifest (such
// as unknown_class at decode or invalid_name at validation), or a name no
// manifest declares, falls back to the plain unknown-command message; exit 1
// and error.code `usage` are unchanged in every case.
func declaredCommandCorrection(f flags, cmdName string) (string, bool) {
	mp := f.Manifest
	if mp == "" {
		mp = "jai_faust.yml"
	}
	res := validate.Run(validate.Options{ManifestPath: mp, Strict: f.Strict, ConfigPath: f.Config})
	if res.NotFound || res.Manifest == nil || len(res.Violations) > 0 {
		return "", false
	}
	if _, ok := res.Manifest.Commands[cmdName]; !ok {
		return "", false
	}
	return fmt.Sprintf("unknown command %q: %s declares commands.%s; jai_faust expands contracts "+
		"(jai_faust show, jai_faust plan, jai_faust check) rather than exposing manifest commands as subcommands",
		cmdName, mp, cmdName), true
}

// valueFlagNames are the flags that consume the next argv token; commandToken
// must skip their values when locating the command name.
var valueFlagNames = map[string]bool{
	"--manifest": true, "--config": true, "--index": true, "--state": true,
	"--name": true, "--short": true, "--purpose": true, "--path": true, "--stack": true, "--pack": true,
	"--root": true, "--depth": true, "--set": true, "--unset": true,
	"--timeout": true, "--signal": true, "--watch": true, "--service": true,
	"--stage": true, "--lock": true, "--allow": true, "--revoke": true,
	"--hook": true, "--ref": true, "--only": true, "--task": true, "--mode": true,
	"--parent": true, "--request": true, "--profile": true,
}

// commandToken returns the first positional argument (the command name),
// skipping flags and their values. Flags may precede the command name
// (jai_faust --json init ...).
func commandToken(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			if i+1 < len(args) {
				return args[i+1]
			}
			return ""
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if valueFlagNames[a] {
				i++
			}
			continue
		}
		return a
	}
	return ""
}

// routesFlagPresent reports whether --routes appears as a flag in argv —
// before any "--" separator, since everything after it is positional. The
// parser uses it to scope the --field/--section acceptance (faust-audit-
// round2 S6, R3-001) to the argv shapes where show --routes can pair with
// them, so every other shape stays on the plain unknown-flag refusal it
// has always had.
func routesFlagPresent(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--routes" {
			return true
		}
	}
	return false
}

// suiteSubcommand returns the positional token right after "suite" (the
// subcommand), so subcommand-scoped flags (--update for lock, --yes for
// apply) can be accepted only by the command that owns them. Returns "" when
// there is no suite subcommand in argv.
func suiteSubcommand(args []string) string {
	return subcommandAfter(args, "suite")
}

// migrateSubcommand returns the positional token right after "migrate" (the
// subcommand), so the subcommand-scoped --confirm (apply only) can be accepted
// only by the command that owns it. Returns "" when there is no migrate
// subcommand in argv.
func migrateSubcommand(args []string) string {
	return subcommandAfter(args, "migrate")
}

// subcommandAfter returns the first positional token following the named
// command token, skipping flags and their values. Returns "" when the command
// token or a following positional is absent.
func subcommandAfter(args []string, cmd string) string {
	seen := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return ""
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if valueFlagNames[a] {
				i++
			}
			continue
		}
		if !seen {
			if a == cmd {
				seen = true
			}
			continue
		}
		return a
	}
	return ""
}

// splitProfileSelection splits one --profile value into its ordered selection:
// comma-separated names (`--profile a,b` selects a then b, last wins). The
// segments ride verbatim — no trimming, no empty filtering — so an unknown or
// empty name fails closed at resolution (profile_not_found, exit 2), never a
// silent normalization. The documented form is `a,b` without spaces.
func splitProfileSelection(value string) []string {
	return strings.Split(value, ",")
}

// parseFlags parses argv. Init-only flags (--name, --short, --purpose, --path,
// --stack, --print, --force) are accepted only when the command is init;
// every other command rejects them as unknown flags (usage, exit 1), so a
// flag never leaks into a command that does not own it.
func parseFlags(cmdName string, args []string) (flags, []string, error) {
	var f flags
	var positional []string
	initCmd := cmdName == "init"
	scanCmd := cmdName == "scan"
	editCmd := cmdName == "edit"
	rmCmd := cmdName == "rm"
	upCmd := cmdName == "up"
	downCmd := cmdName == "down"
	statusCmd := cmdName == "status"
	guardCmd := cmdName == "guard"
	suiteCmd := cmdName == "suite"
	grantCmd := cmdName == "grant"
	migrateCmd := cmdName == "migrate"
	mcpCmd := cmdName == "mcp"
	baselineCmd := cmdName == "baseline"
	checkCmd := cmdName == "check"
	deltaCmd := cmdName == "delta"
	showCmd := cmdName == "show"
	validateCmd := cmdName == "validate"
	planCmd := cmdName == "plan"
	launchCmd := cmdName == "launch"
	sessionCmd := cmdName == "session"
	acpCmd := cmdName == "acp"
	suiteSub := suiteSubcommand(args)
	migrateSub := migrateSubcommand(args)
	valueFlags := map[string]*string{
		"--manifest": &f.Manifest,
		"--config":   &f.Config,
		"--index":    &f.Index,
		"--state":    &f.State,
	}
	if guardCmd {
		valueFlags["--stage"] = &f.GuardStage
		valueFlags["--hook"] = &f.GuardHook
	}
	if suiteCmd {
		valueFlags["--lock"] = &f.SuiteLock
	}
	if grantCmd {
		// --allow and --revoke are repeatable; handled in the switch below
	}
	if upCmd || downCmd {
		valueFlags["--timeout"] = &f.RtTimeoutStr
	}
	if baselineCmd || checkCmd || deltaCmd {
		valueFlags["--ref"] = &f.BtRef
		valueFlags["--only"] = &f.BtOnly
	}
	if sessionCmd {
		valueFlags["--parent"] = &f.Parent
	}
	if acpCmd {
		valueFlags["--request"] = &f.AcpRequest
		valueFlags["--timeout"] = &f.AcpTimeout
	}
	if downCmd {
		valueFlags["--signal"] = &f.RtSignal
	}
	if statusCmd {
		valueFlags["--watch"] = &f.RtWatch
		valueFlags["--service"] = &f.RtServiceName
	}
	if initCmd {
		valueFlags["--name"] = &f.InitName
		valueFlags["--short"] = &f.InitShort
		valueFlags["--purpose"] = &f.InitPurpose
		valueFlags["--path"] = &f.InitPath
		valueFlags["--pack"] = &f.InitPack
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if dst, ok := valueFlags[a]; ok {
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				*dst = args[i]
				continue
			}
			switch a {
			case "--stack":
				if !initCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.InitStack = append(f.InitStack, args[i])
			case "--set":
				if !editCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.EditSet = append(f.EditSet, args[i])
			case "--unset":
				if !editCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.EditUnset = append(f.EditUnset, args[i])
			case "--yes":
				if rmCmd {
					f.RmYes = true
				} else if suiteCmd && suiteSub == "apply" {
					f.SuiteYes = true
				} else {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
			case "--update":
				if !(suiteCmd && suiteSub == "lock") {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.SuiteUpdate = true
			case "--lock":
				if !suiteCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				// handled via valueFlags above; unreachable
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.SuiteLock = args[i]
			case "--if-exists":
				if !rmCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.RmIfExists = true
			case "--all":
				if upCmd || downCmd {
					f.RtAll = true
				} else if grantCmd {
					f.GrantAll = true
				} else {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
			case "--follow":
				if !upCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.RtFollow = true
			case "--stdin":
				if !guardCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.GuardStdin = true
			case "--batch":
				if !guardCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.GuardBatch = true
			case "--suite":
				if !guardCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.GuardSuite = true
				// Optional value: the next token is the suite path unless it
				// is a flag (the default faust-guard-suite.json applies
				// otherwise), so `guard --suite --json` works.
				if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
					i++
					f.GuardSuitePath = args[i]
				}
			case "--paths":
				if !guardCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.GuardPaths = true
			case "--print", "--force":
				if !initCmd && !editCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if a == "--print" {
					f.Print = true
				} else {
					f.Force = true
				}
			case "--remeasure":
				if !baselineCmd && !checkCmd && !deltaCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.BtRemeasure = true
			case "--json":
				f.JSON = true
			case "--dry-run":
				f.DryRun = true
			case "--no-color":
				f.NoColor = true
			case "-q", "--quiet":
				f.Quiet = true
			case "-v", "--verbose":
				f.Verbose = true
			case "--agents-md":
				f.AgentsMD = true
			case "--task":
				if !showCmd && !planCmd && !launchCmd && !sessionCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.Task = args[i]
				f.HasTask = true
			case "--profile":
				// faust-profiles T3 (S5 + the CLI surface of S2/S6): --profile
				// belongs to the read commands that resolve the effective manifest
				// (show, session, validate) alone — it selects the named profile(s)
				// composed over the base manifest (the standard, the bottom layer).
				// Every other command keeps the plain unknown-flag refusal. The
				// flag is repeatable and comma-separated: `--profile a,b` (or
				// repeated) combines in order, last wins (combinatoria).
				if !showCmd && !sessionCmd && !validateCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.Profiles = append(f.Profiles, splitProfileSelection(args[i])...)
			case "--mode":
				if !showCmd && !initCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.Mode = args[i]
				f.HasMode = true
			case "--cost":
				// faust-context-budget S1: --cost belongs to show alone — it
				// governs the --agents-md block's reported cost, and every other
				// command keeps the plain unknown-flag refusal.
				if !showCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.Cost = true
			case "--toolkit":
				// faust-toolkit-language S1: --toolkit belongs to show alone —
				// it renders the toolkit pseudo-language block, and every other
				// command keeps the plain unknown-flag refusal.
				if !showCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.Toolkit = true
			case "--composed-yaml":
				// faust-external-review-consolidation T2/S2: --composed-yaml belongs to
				// show alone — it re-emits the composed effective manifest as Faust
				// YAML — and every other command keeps the plain unknown-flag refusal.
				if !showCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.ComposedYAML = true
			case "--routes":
				// faust-audit-round2 S2: --routes belongs to show alone — it lists
				// the declared context.tasks routes, and every other command keeps
				// the plain unknown-flag refusal.
				if !showCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.Routes = true
			case "--field", "--section":
				// faust-audit-round2 S6 (R3-001): the schema command tree declares
				// --field <path> and --section <name> for show, but the CLI has
				// never implemented them; --routes lists the declared routes
				// instead of rendering a field or a section, so the parser accepts
				// the pair only in the argv shapes where show --routes can pair
				// with it (routesFlagPresent), and Main refuses the combination as
				// an explicit mutual exclusion. Every other shape keeps the plain
				// unknown-flag refusal at the same argv position and with the same
				// parse state — byte-identical to before.
				if !showCmd || !routesFlagPresent(args) {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				// The value is parsed and dropped: nothing consumes a field path
				// or section name (R2-dead-fieldpath-sectionname) — the refusal
				// only needs the presence flags.
				if a == "--field" {
					f.HasField = true
				} else {
					f.HasSection = true
				}
			case "--strict":
				f.Strict = true
			case "--root":
				if !scanCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.ScanRoots = append(f.ScanRoots, args[i])
			case "--depth":
				if !scanCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				n, cerr := strconv.Atoi(args[i])
				if cerr != nil || n < 1 {
					return f, positional, fmt.Errorf("invalid value for --depth: %s (must be an integer >= 1)", args[i])
				}
				f.ScanDepth = n
			case "--prune":
				if !scanCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.ScanPrune = true
			case "--allow":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.GrantAllow = append(f.GrantAllow, args[i])
			case "--propose":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.GrantPropose = append(f.GrantPropose, args[i])
			case "--pending":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.GrantPending = true
			case "--from-proposal":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.GrantFromProposal = true
			case "--expires-in":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.GrantExpiresIn = args[i]
			case "--granted-by":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.GrantedBy = args[i]
			case "--requested-by":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.RequestedBy = args[i]
			case "--context":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.GrantContext = args[i]
			case "--revoke":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				if i+1 >= len(args) {
					return f, positional, fmt.Errorf("flag needs an argument: %s", a)
				}
				i++
				f.GrantRevoke = append(f.GrantRevoke, args[i])
			case "--add":
				if !grantCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.GrantAdd = true
			case "--confirm":
				if grantCmd {
					f.GrantConfirm = true
				} else if migrateCmd && migrateSub == "apply" {
					// SPEC §5/§8: --confirm on `migrate apply` is the explicit
					// human authorization act — the sole exception to never
					// writes grants implicitly.
					f.MigrateConfirm = true
				} else {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
			case "--require-grants":
				if !(suiteCmd && suiteSub == "check") {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.SuiteRequireGrants = true
			case "--serve":
				if !mcpCmd {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
				f.McpServe = true
			case "--list":
				if grantCmd {
					f.GrantList = true
				} else if mcpCmd {
					f.McpList = true
				} else {
					return f, positional, fmt.Errorf("unknown flag: %s", a)
				}
			case "--help", "-h":
				f.Help = true
			case "--version":
				f.Version = true
			default:
				return f, positional, fmt.Errorf("unknown flag: %s", a)
			}
			continue
		}
		positional = append(positional, a)
	}
	if f.RtTimeoutStr != "" {
		n, cerr := strconv.Atoi(f.RtTimeoutStr)
		if cerr != nil || n <= 0 {
			return f, positional, fmt.Errorf("invalid value for --timeout: %s (must be a positive integer number of seconds)", f.RtTimeoutStr)
		}
		f.RtTimeout = n
	}
	return f, positional, nil
}

func usageError(prog string, f flags, msg, cmdName string, stdout, stderr io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  cmdName,
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error:    &EnvelopeError{Code: "usage", Message: msg, Retryable: false},
			Meta:     Meta{ExitCode: 1},
			Next:     []NextEntry{},
		})
	} else {
		fmt.Fprintf(stderr, "%s: %s\n", prog, msg)
	}
	return 1
}

func resolveManifestPath(f flags, positional []string) string {
	if f.Manifest != "" {
		return f.Manifest
	}
	if len(positional) > 0 {
		p := positional[0]
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return filepath.Join(p, "jai_faust.yml")
		}
		return p
	}
	return "jai_faust.yml"
}

// manifestFailure returns the exit code for not_found (3) or config_invalid
// (2) and prints the appropriate envelope or text to stdout. Returns 0 if
// the manifest is valid (caller should proceed to render).
func manifestFailure(cmdName string, f flags, res *validate.Result, stdout io.Writer) int {
	switch {
	case res.NotFound:
		msg := fmt.Sprintf("jai_faust.yml not found at %s", res.ManifestPath)
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema:   "faust/v1",
				Command:  cmdName,
				OK:       false,
				Data:     nil,
				Warnings: []string{},
				Error: &EnvelopeError{
					Code:      "not_found",
					Message:   msg,
					Path:      res.ManifestPath,
					Retryable: false,
				},
				Meta: Meta{ExitCode: 3},
				Next: []NextEntry{{
					By:          "user",
					Command:     strPtr("jai_faust init"),
					Description: "create jai_faust.yml at the repository root",
				}},
			})
		} else {
			fmt.Fprintf(stdout, "%s\n", msg)
		}
		return 3

	case len(res.Violations) > 0:
		msg := fmt.Sprintf("%d violation(s) in %s", len(res.Violations), filepath.Base(res.ManifestPath))
		// S1.2: when strict decode rejected manifest fields this binary does
		// not know, name that cause distinctly from a wrong manifest with an
		// additive hint. The exit code, the error.code and the violation codes
		// are unchanged; genuine syntax/type errors carry no hint.
		skew := hasUnknownFieldViolation(res.Violations)
		if f.JSON {
			envelopeErr := &EnvelopeError{
				Code:       "config_invalid",
				Message:    msg,
				Path:       res.ManifestPath,
				Retryable:  false,
				Violations: res.Violations,
			}
			if skew {
				envelopeErr.Hint = schemaSkewHint()
			}
			writeJSON(stdout, Envelope{
				Schema:   "faust/v1",
				Command:  cmdName,
				OK:       false,
				Data:     nil,
				Warnings: nonNil(res.Warnings),
				Error:    envelopeErr,
				Meta:     Meta{ExitCode: 2},
				Next: []NextEntry{{
					By:          "user",
					Command:     nil,
					Description: "fix the violations in jai_faust.yml, then re-run jai_faust validate",
				}},
			})
		} else {
			fmt.Fprintln(stdout, "jai_faust.yml: INVALID")
			for _, v := range res.Violations {
				if v.Field != "" {
					fmt.Fprintf(stdout, "%s: %s (field: %s)\n", v.Code, v.Message, v.Field)
				} else {
					fmt.Fprintf(stdout, "%s: %s\n", v.Code, v.Message)
				}
			}
			if skew {
				fmt.Fprintf(stdout, "hint: %s\n", schemaSkewHint())
			}
			for _, w := range res.Warnings {
				fmt.Fprintf(stdout, "warning: %s\n", w)
			}
		}
		return 2
	}
	return 0
}

// hasUnknownFieldViolation reports whether strict decode rejected manifest
// fields this binary does not know (S1.2): the schema-skew cause, named
// distinctly from a wrong manifest. Only unknown_field triggers it — an
// unknown vocabulary entry (unknown_class, unknown_section, …) is a
// documented-vocabulary violation, not a binary-vs-manifest skew.
func hasUnknownFieldViolation(violations []manifest.Issue) bool {
	for _, v := range violations {
		if v.Code == "unknown_field" {
			return true
		}
	}
	return false
}

// schemaSkewHint is the additive hint (JSON `error.hint`, text `hint:` line)
// that names the schema-skew cause: the manifest declares fields this jai_faust
// build does not know and this binary may be older than the manifest. It
// points at `jai_faust schema --json`, which serves the contract generation this
// binary computes (contract_generation, S1).
func schemaSkewHint() string {
	return fmt.Sprintf("schema skew: the manifest declares fields this jai_faust build "+
		"does not know; this binary may be older than the manifest — run "+
		"`jai_faust schema --json` to see the contract this binary serves "+
		"(contract_generation %s)", schema.ContractGeneration())
}

func runValidate(f flags, positional []string, stdout io.Writer) int {
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, Strict: f.Strict, ConfigPath: f.Config})

	if code := manifestFailure("validate", f, res, stdout); code != 0 {
		return code
	}
	applyIndexUniqueness(f, res)
	if code := manifestFailure("validate", f, res, stdout); code != 0 {
		return code
	}
	// faust-profiles T3 (S5 + the CLI surface of S2/S6): --profile resolves the
	// effective manifest and validates the selection. The base manifest
	// (including the profiles section, validated at decode) already passed;
	// manifest.ResolveProfiles composes the selected profiles over the base (the
	// bottom layer) and fails closed on an unknown selection, an inherits cycle
	// or a chain beyond the depth bound (profile_not_found, composition_cycle,
	// composition_depth — exit 2, reusing the config_invalid class, no new exit
	// code). The composed effective manifest does not carry the profiles member;
	// the success face reports it (the active profile's name is the effective
	// manifest name). No --profile = the base manifest, byte-identical.
	if len(f.Profiles) > 0 {
		effective, iss := manifest.ResolveProfiles(res.Manifest, f.Profiles)
		if len(iss) > 0 {
			res.Violations = append(res.Violations, iss...)
			return manifestFailure("validate", f, res, stdout)
		}
		res.Manifest = effective
	}

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "validate",
			OK:       true,
			Data:     validateData{Path: res.ManifestPath, Short: res.Manifest.Short, Name: res.Manifest.Name},
			Warnings: nonNil(res.Warnings),
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
	} else {
		fmt.Fprintln(stdout, "jai_faust.yml: OK")
		for _, w := range res.Warnings {
			fmt.Fprintf(stdout, "warning: %s\n", w)
		}
	}
	return 0
}

func writeJSON(w io.Writer, env Envelope) { runtime.WriteJSON(w, env) }

func nonNil(s []string) []string { return runtime.NonNil(s) }

func strPtr(s string) *string { return runtime.StrPtr(s) }
