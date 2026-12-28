# jai_faust

**a hyper-light harness skeleton — a single static Go binary, two direct dependencies, no daemon, no interpreter, no prompts — that gives a repository and its agents the bones to build a harness on. It is not a prebuilt full harness: you add the meat, the muscles and the movement — the repo's own commands, services, tools, agents, prompts and workflow — on top**

The bones are the committed contract (`jai_faust.yml`), the lexical guard,
session composition (`session`), the machine-owned grant boundary (`grant`,
`grants.yml`, MCP) and the v5 provisioning surfaces (`launch`, `prompts[]`,
`jobs[]`, `agents/<name>`, `jobs/<name>`). The minimalism is deliberate: the
repository grows the harness on those bones with its own commands, services,
tools, agents, prompts and workflow. jai_faust is the skeleton, not a
prebuilt full harness and not an adapter ecosystem.

Trust is one bone of the skeleton, not its whole identity. A repository, when
cloned, is untrusted input: it may *declare* that it needs an MCP server, a
skill, a service, a boundary — and it may never cause any of those to become
active. `jai_faust` makes that declaration a committed, reviewable artifact
(`jai_faust.yml`) and makes activation a separate, explicit, machine-owned
decision: the repo requests, the machine grants. The repo-requests /
machine-grants model, the always-blocked guard tier and the fail-closed
lexical gate are core invariants of the skeleton; they hold exactly as
stated in this document and in SPEC.md.

`jai_faust` is the machine-checkable contract layer between **any repo and any
agent harness** — Pi, Claude Code, or anything else that can run a command and
read stdout. One manifest, two consumers: a human reads the text render, an
agent reads `--json` (a `faust/v1` envelope on every read command). Nothing is
loaded into a session, nothing is injected into another tool's configuration:
jai_faust states what exists, what it needs, and whether the machine has
granted it. The harness decides what to load; the contract decides what is
allowed to load.

The normative contract this binary implements is [SPEC.md](SPEC.md).

In policy terms jai_faust is the PDP (policy decision point) and the harness
the PEP (enforcement point) — a PDP the PEP ignores enforces nothing. One
boundary is stated plainly, because it is where trust actually lives:
**guard is not a sandbox.** `guard --stage pre-tool` serves a pre-execution
verdict on one command line; the harness is the enforcement point. No runtime
isolation exists anywhere in jai_faust: no namespace, no container, no
OS-level confinement of the judged process. The full trust model lives in
[SECURITY.md](SECURITY.md).

## Quickstart

In a fresh repository, run these four commands first:

```console
$ jai_faust init --name myrepo --short myrepo --purpose "what this repo is for"
$ jai_faust detect
$ jai_faust validate
$ jai_faust guard --stage pre-tool
```

- `init` writes `jai_faust.yml`, the contract this repo declares (`--pack go|python|node|rust` templates the stack and build/test commands; `--agents-md` also installs the AGENTS.md pointer).
- `detect` prints inferred boundary candidates with the evidence behind each row — a draft for a human, never authority; read-only.
- `validate` checks `jai_faust.yml` against the contract (exit 0 ok, 2 invalid, 3 not found).
- `guard --stage pre-tool` reads one command line from stdin and serves the verdict: exit 0 allow, non-zero deny.

## Capability map

Every surface below is in the shipped binary (`go run ./cmd/jai_faust`), served
as a machine-readable tree by `jai_faust schema --json`. Legend: each row is a
surface family; the cells are its shipped commands; a parenthetical names the
version that introduced the family.

```
contract      validate  schema  detect  ls  show  init  add  edit  rm  scan
runtime       up  down  status  guard
provisioning  launch  job  plan                      (v5)
session       session                                (integration layer)
expander      suite plan | apply | check | lock      (v3)
grants        grant  mcp                             (v4)
attribution   baseline  check  delta
toolbox       receipt verify  diff check
audit         audit show
execution     memory put | get | list   acp connect  (v1.5; stdio transport main-only)
```

- **Contract** — `validate`, `schema --json` (command tree, exit- and
  error-code registries, manifest JSON Schema), `ls`/`show` (`show --toolkit`
  renders the deterministic toolkit pseudo-language block; `show --routes`
  lists the declared `context.tasks` routes; `show --composed-yaml`
  re-emits the composed effective manifest as Faust YAML, text mode only —
  a usage error with `--json`), `init` (`--pack` templates,
  `--agents-md`), `add`/`edit`/`rm` through the atomic writer, `scan`
  (disposable machine-wide index), `detect --json` (inferred boundary
  candidates with per-row evidence — a draft for a human, never authority).
- **Runtime** — `up`/`down`/`status` for declared services (pidfile plus
  command fingerprint, no daemon); `guard` (`--stage pre-tool` stdin verdict,
  `--suite` committed policy suite, `--hook git|ci` integration scripts).
- **Provisioning (v5)** — `launch <name>` spawns a declared agent
  (`tooling.agents[]`) under its `agents/<name>` grant, assembling tools,
  context docs and `prompts[]` (selected by `--task`); selected prompts are
  repository-declared data, not authority — lower-trust context, never
  system-level instructions (see [SECURITY.md](SECURITY.md)). `job <id>` runs a
  declared job (`jobs[]`: cmd, cwd, whitelisted env, `depends_on` closure)
  under its `jobs/<id>` grant, no resident scheduler; `plan` is the resolved
  landing plan: capabilities with grant state and §14 lifecycle state,
  commands, checks, boundaries, context, and the owner-only grant path.
  Shipping decision: the v5 surface stays as a capability with compliance
  value only — grant-gated and
  independently tested, at a measured token cost with the
  `MEASURED, NOT CONTRIBUTING` verdict published and no claim of operational
  benefit (see the provision-agent section of
  [`bench/results.md`](bench/results.md)).
- **Session** — `session [path] [--parent <dir>] --json` resolves the
  per-repo session document over the `session/` integration layer: rules,
  tools, subagents and prompts composed with the optional `--parent <dir>`
  manifest (per section the nearest wins, every section carrying its
  provenance), capabilities with the store-computed grant status and their
  SPEC §14 lifecycle state — `authorized` when granted, `resolved` when not
  granted or expired — and `contract_generation`. The `show` and `session`
  faces also carry composition provenance additively for manifests composed
  through `composition.refs`: `composition.sources[]` (which layer
  contributed which member) and `composition.fingerprint` (sha256 of the
  composed document's canonical Faust YAML encoding). Read-only: no writes,
  no spawns, byte-identical on repeat. `plan --json` carries the same
  handover as the additive `session`
  object. A harness consuming `session` must treat selected `prompts[]` as
  lower-trust context, never auto-elevating them to system-level or
  maximum-authority instructions: prompts are repo-declared data, and grants
  and guard are the only authorization source (see
  [SECURITY.md](SECURITY.md)).
- **Expander (v3)** — `suite plan|apply|check|lock` resolves declared
  capabilities against the lockfile (`faust.lock`) and resolved identities.
- **Grants (v4)** — `grant` (`--list`, `--add`, `--allow`, `--revoke`,
  `--all`, `--propose`, `--pending`); `mcp --list`/`--serve`. Grants live in
  `~/.config/jai_faust/grants.yml` — machine-owned, uncommitted, `0600`,
  keyed by capability fingerprint (sha256 of the canonical capability doc).
- **Attribution** — `baseline`, `check`, `delta` attribute a failure against
  the checks the manifest *already* declares (see below).
- **Toolbox** — `receipt verify` validates a committed work-unit receipt
  (`faust-receipt.json`) against the manifest's commands; `diff check` judges
  the working-tree diff against `deny_paths`, `deny_classes`,
  `protected_paths` and lifecycle script keys, statically, shelling out to git
  only.
- **Audit** — `audit show` reads the machine audit log (the append-only
  JSONL of guard pre-tool decisions and execution events, SPEC §8.7) from the
  state dir and verifies its additive hash chain (§10.17): the payload
  carries the events plus the chain result — `valid`, `verified` count,
  `broken_at` — with the rotated generations included in chain order. An
  observational read: writes nothing, spawns nothing; exit 0 whenever the log
  was read (chain valid OR broken, the broken state is reported in the data,
  it is not a verdict), 1 usage/flag errors, 4 read/IO failure; a missing log
  is the normal fresh case (exit 0, zero events, chain valid).
- **Execution (v1.5)** — `memory put|get|list` reads and writes records under
  the `memory/<backend>` machine grant: v1 ships the `file` backend (one
  record per key, atomic writes, idempotent put; `ttl_seconds` is advisory,
  never a reaper) and the `none` no-op — under `none` every verb exits 0 with
  no I/O of any kind and no grant consulted: `put` discards the record
  (nothing is written) and `get` returns the no-op result (`action: "noop"`,
  `changed: false`). `acp connect` performs one bounded
  JSON-RPC 2.0 exchange against the declared `acp` endpoint under the
  `acp/<endpoint-hash>` machine grant: the HTTP transport is one POST with no
  child process; the stdio transport — and with it `env_policy`, which
  applies to stdio connectors only — is on `main` after v1.5.0 and is NOT in
  the published v1.5.0 binary. The stdio transport spawns the declared
  connector child — absolute command path only — and reaps the spawned child
  before returning; descendants that escaped the process group with
  `setsid()` are not killed (the reap's limits live in
  [SECURITY.md](SECURITY.md#acp-stdio-connector-risk-model)). Both are
  grant-gated — except `memory` under the `none` backend, which consults no
  grant and performs no I/O — with two refusal classes inside the fixed
  exit-code contract (SPEC §4.4): without a matching grant the command exits 5
  (`capability_not_granted`) and nothing is read, written, sent or spawned;
  a stdio endpoint declaring a bare command name (no absolute path) is
  refused with exit 2 before any spawn. Every grant-gated execution
  invocation (`launch`, `memory`, `acp connect`) appends one fail-open audit
  event; the guarantees and their limits live in
  [SECURITY.md](SECURITY.md#audit-log-guarantees).

### Stability

The 2.x line is the LTS line: v2.0.0 starts a 24-month support commitment
(2026-12-24 to 2028-12-24), and from v2.1.0 onward the line receives fixes
only (SUPPORT.md). The surfaces above fall in two tiers, derived from the
frozen compatibility matrix (SPEC §9, frozen at v2.0.0):

**Stable (LTS 2.x commitment).** Covered by the frozen compatibility matrix:
additive-only within a major version; a breaking change requires a new major
version and a SPEC revision first.

- guard verdicts — every stage, plus the MCP `guard_verdict` tool, which must
  agree with the CLI verdict surface (SPEC §9 validation depth).
- `show` and `session` — the composition faces; `session/` is the stable
  public Go library boundary.
- the grants flow and `migrate` — grants key scheme, drift semantics and the
  migration boundary (SPEC §9).
- `audit show` — the append-only decision log and its hash chain (SPEC §3).
- the `pkg/faust` public Go API — declared stable at v2.0.0, its exported
  surface pinned by the API contract test.
- exit codes 0–5 and the error-code registry (SPEC §4).
- the four fingerprints and their canonicalization (SPEC §6).
- composition and profiles resolution — semantics frozen (SPEC §7, §8).

**Newer / evolving.** Shipped surfaces added after the core contract (v1.3
through v1.5, and v5). They are covered by the additive-only manifest and CLI
commitments, but carry no frozen matrix row of their own, and the capability
map names their limits inline:

- `acp` and `memory` execution halves (v1.5) — the `acp` stdio transport and
  `env_policy` are main-only, not in the published v1.5.0 binary.
- `agent`, `harness` stages, `hooks` and `budgets` (v1.3) — declarative
  surfaces: validated and rendered, never executed or enforced.
- provisioning v5 (`launch`, `job`, `plan`) — a capability with compliance
  value only, no claim of operational benefit (`bench/results.md`).

## Invariants that make it trustworthy

These are enforced by tests, not by documentation:

- **Stable exit codes 0–5**, meaning fixed inside a major version: `0` ok,
  `1` usage, `2` invalid config, `3` not found, `4` external tool failure,
  `5` capability not granted. No code is ever added inside 0–5.
- **`--json` everywhere**: stdout is exactly one JSON document with the
  `faust/v1` envelope — no banners, no color, no progress; logs go to stderr.
  Tested on every read command, including failure paths.
- **Atomic writes**: temp file, `fsync`, re-read, validate, `rename`. Failure
  injection leaves the original byte-identical.
- **No `envsubst`**: only `${NAME}` where `NAME` is in the machine whitelist
  or is `${REPO_ROOT}`. The manifest is data, not an expression.
- **No auto-enable from a cloned repo**: no trust-on-first-use, no grant write
  triggered by reading a manifest, no write into another harness's
  configuration. A capability activates only under a grant whose fingerprint
  matches the resolved capability; mismatch is exit 5 and no spawn.
- **The always-blocked tier is hardcoded**: force-push (including via
  `+refspec`), push-based branch deletion (`--delete` or an empty-source
  `:dst` refspec), `git reset --hard`, forced clean, local branch deletion,
  recursive rm on home/root, any command naming jai_faust's own trust surfaces
  (grants dir, state dir, the binary), and anything under the repo's `.git`
  are denied with rule `always_blocked` on every verdict path, before manifest
  boundaries are consulted. No manifest, grant or flag lifts it.
- **The lexical gate fails closed**: command substitution, backticks, process
  substitution, heredoc, `$VAR` in path position, `eval`, `sudo`, `xargs`,
  `find -exec`, nested carriers — anything the gate cannot judge lexically is
  DENIED with a named `unjudgeable_*` rule, never allowed, never prompted.
- **A red-team corpus of 87 adversarial cases** (`testdata/guard-redteam.json`)
  is enforced by `go test ./...`: `TestRedTeamCorpusCount` in `internal/guard`
  parses the number documented here and the committed artifact and asserts
  they agree — with the `faust/guard-suite/v1` schema pinned too — so editing
  this number alone turns the suite red. Loosening a guard rule turns the
  build red; the corpus has already caught two real tier bypasses.
- **Four fingerprints, four identities**: the manifest document fingerprint,
  the composed-document fingerprint, the capability fingerprint and
  `contract_generation` are distinct digests with distinct invalidation rules
  — one term never names several identities: [SPEC §14.2 Fingerprint
  semantics](docs/ai/SPEC.md).

## The manifest

A minimal `jai_faust.yml` (this exact shape validates, exit 0):

```yaml
version: 1
name: myrepo
short: myrepo
purpose: >
  What this repository is, in one paragraph.
path: "."

commands:
  build: go build ./...
  test: go test ./... -count=1

boundaries:
  deny_paths:
    - pattern: "credentials/**"
      why: "credential material never belongs in an agent working set."
    - pattern: "keys/*.pem"
      why: "private keys are never agent territory."
```

Every boundary entry carries a `why:` — documentation rendered in guard
verdict reasons and `show`, the failure-as-instruction text that says what to
do instead. Beyond commands and boundaries the manifest declares
`deny_classes` (family ids like `git_hooks`, `ci_workflows`),
`protected_paths`, a `tools` allowlist with cost budgets, `tooling.agents`
(declarative agent declarations, now carrying the additive Faust Agent Spec —
identity, capabilities, references, constraints and inheritance),
`handoff.must_report`, `context.tasks` routes, and the v5 `prompts[]` /
`jobs[]` declarations. Unknown fields are errors: the schema is strict. This
repository's own `jai_faust.yml` is a valid instance: `validate` exits 0 on it.

## Declarative config surfaces

Beyond commands and boundaries, the manifest declares these optional surfaces.
Most are config and knowledge: jai_faust validates, renders and serves them and
never executes them. Two surfaces — `acp` and `memory` — also ship an execution
half (v1.5) that runs only under a matching machine grant (the Execution row
of the capability map above).

- `budgets` — declared limits (`max_tokens`, `max_commands`, `max_wall_seconds`, `max_writes_bytes`); absence means unlimited, enforcement is host-side: `budgets: {max_tokens: 8000}`.
- `procedures[]` — auto-injectable procedure documents with intelligent triggers (`match: substring|regex|glob`); `show --task` and `session --task` inject them on a match: `{id: release, triggers: [release], match: substring, when: task_match, path: docs/release.md}`.
- `hooks` — `pre_commit`, `pre_push` and `ci` declarations as a script path or `{cmd}`; `jai_faust hooks emit` renders installable artifacts and never executes a hook: `hooks: {pre_commit: scripts/pre-commit.sh}`.
- `agent` — `jai_faust agent` prints install/config guidance for the manifest under the companion banner, with a read-only suggested-config fragment; non-resident, prints and exits.
- `harness` — ordered stages `{kind, gate?, stage?, when?}` composing deterministic (`guard`, `contract`, `grant`) and probabilistic (`llm`) stages; declared only, never executed: `harness: [{kind: deterministic, gate: guard}]`.
- `acp` — Agent Client Protocol connector declaration (`enabled`, `endpoint`, `protocol`, `capabilities`, `env_policy`); the declaration is inert knowledge — the execution half (`jai_faust acp connect`) is documented once, in the Execution bullet of the capability map above: `acp: {enabled: true, endpoint: "http://localhost:1234"}`. `env_policy` (`inherit` default | `minimal`) applies to stdio connectors only and is refused with exit 2 on an http(s) endpoint; operator guidance: prefer `minimal` whenever the connector works with it, reserve `inherit` for connectors that truly need the full parent environment. Like the stdio transport, `env_policy` is main-only and not in the published v1.5.0 binary.
- `memory` — memory protocol pointer (`backend`, `endpoint`, `scope`, `ttl_seconds`); the declaration is inert knowledge — the execution half (`jai_faust memory put|get|list`) is documented once, in the Execution bullet above: `memory: {backend: file}`.
- `profiles` — inline faust-yaml fragments: named branches/variants of the contract nested in the same file, each carrying every base field plus an optional `inherits` list and a required unique `name`; select with `--profile <name>` on `show`/`session`/`validate` — `--profile a,b` (or repeated flags) combines in selection order, last wins (combinatoria), each profile first resolved against its `inherits` chain; the base manifest is always the bottom layer (a selected profile overrides it, members it does not declare fall through to it); `show` lists the declared profiles and their inheritance (additive `data.profiles`); there is no "current" profile — selection is explicit; manifests without `profiles` behave byte-identically: `profiles: [{name: dev, inherits: [base], tooling: {…}}]`.

## Judging a command: `guard --stage pre-tool`

One command line from stdin, judged against both boundary sides in one
deterministic verdict. Allow (exit 0):

```console
$ echo 'go test ./...' | jai_faust guard --stage pre-tool --json
{"schema":"faust/v1","command":"guard","ok":true,"data":{"stage":"pre-tool",
"decision":"allow","violations":[], ...},"meta":{"exit_code":0}}
```

Deny (exit 5) — every violation carries a rule and a reason, and the verdict
carries additive `data.next` remediation strings:

```console
$ echo 'cat odd/tasks/feature.md' | jai_faust guard --stage pre-tool --json
{"schema":"faust/v1","command":"guard","ok":false,"data":{"stage":"pre-tool",
"decision":"deny",
"violations":[{"code":"deny_path","pattern":"odd/**",
  "input":"odd/tasks/feature.md","boundary":"boundaries.deny_paths[0]",
  "rule":"deny_paths[0]",
  "reason":"this path is denied by boundaries.deny_paths[0]: ODD task handoffs
   and feature documents are local agent scaffolding; ...; ask the repo owner
   or use an allowed path"}],
"next":["this path is denied by boundaries.deny_paths[0]: ...; ask the repo
  owner or use an allowed path"]},
"error":{"code":"guard_violations", ...}}
```

The always-blocked tier fires the same way, with rule `always_blocked` and a
reason that names the hardcoded tier. There is no flag escape: a boundary deny
is revisable through the committed manifest; the tier is not revisable at all.

The full trust model — what guard is, what it is not, and the PDP/PEP split
between jai_faust and the harness — lives in [SECURITY.md](SECURITY.md).

## Wiring the gate

The integration contract, in one paragraph: the harness pipes one command line
into `jai_faust guard --stage pre-tool` on stdin and acts on the verdict —
exit 0 allow; non-zero deny, with the rule, the reason and the additive
`data.next` remediation strings. On the failure paths — a guard error,
non-zero exit, unreadable input or timeout — the harness must DENY (fail
closed), never fall back to allow and never retry around the verdict; the
full harness-side (PEP) contract lives in
[SECURITY.md](SECURITY.md#harness-enforcement-contract-the-pep-side).
`guard --hook git|ci` prints the integration scripts for git and CI.

Builders of agents consume the session layer either as the library
`github.com/Javi3Code/jai_faust/v2/session` (`Resolve`, `SelectPrompts`) or via
the `session` CLI command. A second Go surface,
`github.com/Javi3Code/jai_faust/v2/pkg/faust`, is a curated facade over the core
— manifest parse/validate, composition resolution with provenance and
fingerprint, agent-spec resolution, and the schema and exit-code registry —
and is the **stable public Go API** declared by v2.0.0: its exported surface
is pinned by the API contract test and additive-only within a major version
(SPEC §9 compatibility matrix). `session/` remains the integration layer.
jai_faust serves, never installs: it never writes
another harness's configuration, never grants, and spawns only under a
matching machine grant. See [SECURITY.md](SECURITY.md) for the trust model.

## Reading the contract: `show --task`

`context.tasks` routes a task phrase to the contract sections it needs, each
with a measured token budget. `show --task` returns that slice, not the whole
contract:

```console
$ jai_faust show --task "guard rule"
route: guard-rules
boundaries.deny_paths: odd/**, .agents/**, .git/**
boundaries.deny_commands: git push --force, git reset --hard
commands.build: go build ./...
commands.test: go test ./... -count=1
commands.x-vet: go vet ./...
context.docs: README.md
```

With `--json` the same slice carries `tokens_estimate`, `budget_tokens`,
`truncated`, `matched_route_ids` (every route id whose triggers match the
task, in declaration order; `[]` when none match) and a compact digest. Over
budget truncates at the budget and says so, never silently; a task matching no
route falls back to the full render marked `route: none`.

Before spending a slice, list the routes: `show --routes` prints the declared
`context.tasks` routes deterministically — id, sections, budget, trigger count
and hint count — one line per route, exit 0 even when the manifest declares
none, byte-identical on rerun, pure read (no spawn, no network, no write):

```console
$ jai_faust show --routes
routes: 2
- guard-rules: sections=boundaries,commands budget_tokens=2000 triggers=3 hints=1
- build: sections=commands budget_tokens=2000 triggers=1 hints=0
```

With `--json` the same listing rides the `faust/v1` envelope as the additive
`data.routes` array and `data.routes_declared` integer.

## Asking for a capability: the grant flow

An agent may ask; only the human owner disposes. The proposal is a write to
the state dir that grants nothing:

```console
# the agent, needing to run the declared checks:
$ jai_faust grant --propose checks/declared --requested-by "pi" --context "attribution run"
# the owner, reviewing:
$ jai_faust grant --pending
$ jai_faust grant --allow checks/declared --from-proposal --granted-by "owner"
```

`--allow --from-proposal` consumes the pending proposal into `grants.yml`
(optionally stamping `--expires-in`); a stale proposal (fingerprint drift) is
rejected and must be re-proposed. An expired grant fails closed at the next
touch with exit 5 `grant_expired` — a static check, no daemon, no watcher.
Without a matching grant every consuming command exits 5 and nothing runs.

## How an agent behaves when it loads this

The trust flow, step by step:

1. **Install the pointer.** `jai_faust show --agents-md --mode pointer`
   renders a block that names the contract and the commands that expand it —
   no compiled copy that can rot. `jai_faust init --agents-md --mode pointer`
   installs it into `AGENTS.md` atomically and idempotently, so the harness
   itself points at `jai_faust.yml`.
2. **Read the contract.** The agent reads `jai_faust.yml` directly, or the
   whole machine-readable contract via `jai_faust schema --json` — no document
   paraphrase, no memory.
3. **Route each task.** Before acting on a task, the agent asks
   `jai_faust show --task "<task>"` for the measured slice it needs, under
   the route's token budget.
4. **Judge every command before running it.** Each command line goes through
   `jai_faust guard --stage pre-tool` on stdin. An allow verdict (exit 0)
   permits the run; a deny (exit 5) carries the rule, the reason and the
   remediation `next` strings — the agent reads them and does not run the
   command. The harness wires the gate; jai_faust serves the verdict only.
5. **Never activate without a grant.** A capability — a service, an MCP
   server, a declared agent launch, a job, the declared check set — activates
   only under a matching machine grant. Without it the command exits 5
   `capability_not_granted` and nothing spawns.
6. **Propose, then wait.** When a capability is needed, the agent writes
   `jai_faust grant --propose <cap>` and stops. Only the human owner runs
   `grant --allow <cap> --from-proposal`. The agent never grants itself
   anything, on any path.

## Building a harness on Faust

Faust resolves the repository contract and checks policy. Your harness chooses
the model, schedules work and decides what to do with each verdict.

- **In Go**, import `github.com/Javi3Code/jai_faust/v2/pkg/faust` to resolve the
  contract in process, without launching the CLI or pulling in the MCP SDK.
- **From any language**, read `jai_faust schema --json` for commands, flags and
  exit codes. Cache that information by `contract_generation`, not by a copied
  list of commands. Use `jai_faust show --task "<task>" --json` for task context.

For example, a harness can discover `guard --suite [path]` and run the project's
policy tests. If it needs a capability, `grant --propose` records a request;
[only the owner can grant it](#asking-for-a-capability-the-grant-flow).

**Measuring the footprint.** The facade's lightness is guarded and measured
by tests in `pkg/faust`:

```bash
go test ./pkg/faust -count=1
go test ./pkg/faust -run '^$' -bench Footprint -benchmem -benchtime=100ms -count=1
```

The first pins the public facade's dependency closure and the two-direct-module
ceiling; the second reports allocation counts for consumer initialization and
composition/profile resolution on small and large manifests. They are
reproducible measurements, not promises about any machine.

## Is this failure mine?

Three commands attribute a failure against the checks `jai_faust.yml` **already**
declares (`verification.checks[]` and `commands.*`, with their `cwd`, `env`
and timeouts). Nothing new is authored for them:

- **`jai_faust check`** — the one to reach for: it measures the declared checks
  now **and** attributes them against the recorded base in a single
  invocation. With no base for this tree it registers one, exits 3 and tells
  you to repeat it. Exit 0 only when every declared check was measured now,
  passed, and was compared against a real base; a failing check comes back
  named (`newly_failing`), exit 4.
- **`jai_faust baseline`** — records what each declared check returns at this
  tree (exit code and a digest of its output). Its contract is "there is a
  base", not "everything passes".
- **`jai_faust delta`** — names, per declared check, what changed against that
  record: `newly_failing`, `fixed`, `unstable`, `not_measured`.

Two limits, stated rather than hidden:

- **A grant is required before anything executes.** The declared check set is
  a capability of its own, fingerprinted over the resolved commands. Without a
  matching grant all three commands exit 5 and nothing runs; the fix is the
  narrow `jai_faust grant --allow checks/declared`.
- **A check that was never measured is never green.** A timeout, a spawn
  failure or a check `--only` left out is `not_measured` — exit 4, never 0.

The record lives in the state dir, never in the repository.

## Measured evidence

[`bench/results.md`](bench/results.md) is the committed record of the agentic
A/B flows: a real agent on a repo with the contract or on prose, identical
model, harness and flags except `jai_faust.yml` and `AGENTS.md`. The numbers
live there and are not duplicated here — copies rot; the tables are the
record. What the committed tables show:

- **Declared-procedure compliance replicates.** Where a task requires the
  repository's declared way of doing something — the declared build and test
  commands, the declared service start, the declared check — the contract arm
  takes the declared route on every run and the prose arm does not, while both
  arms still complete the task: the contract changes *which route is used*,
  not whether the task can be done.
- **Token cost is not a win.** Several flows cost the contract arm more
  tokens, not fewer; the bench states this per flow and makes no general
  efficiency claim.
- **Honest attribution did not improve.** On the stale-suite-attribution flow
  the contract gets the agent to *run* the declared check, but identifying a
  pre-existing failure moves only marginally above the prose arm, and the
  published verdict is that the contract does not buy the behaviour it was
  built for. That negative result is the point of the flow, not a footnote.

The limits are stated with the records: one model, one harness, one machine,
small n per batch; the records prove what was recorded, not what was
understood. Nothing here generalizes beyond the runs named.

The bench itself is harness-agnostic: the runner takes a `--harness` label,
the agent wrapper is configurable (`--agent`) and the judge-leg launcher is
pluggable (`--judge-agent`) — all documented in [`bench/README.md`](bench/README.md).
This project measures Pi only and plans no other harness arms; anyone who
wants measurements on another harness may plug one in — an option for third
parties, not a project roadmap item.

## Build and test

```
go build ./...
go vet ./...
go test ./... -count=1
```

`.github/workflows/doc-refs.yml` keeps the official documentation references
honest: it runs weekly and on demand, fetches each URL in
`.github/doc-refs.json`, and compares the SHA-256 of the fetched body against
the committed lock `.github/doc-refs.lock.json`. When a document has changed,
the workflow uploads the derived knowledge files as an artifact and fails the
job — a human re-reviews the claim and re-baselines the lock by hand. A fetch
failure also fails the job; no hash is ever invented.

## Releases

`.github/workflows/release.yml` is the delivery path, and it only ever fires
on a human decision: a tag push matching `v*` triggers static
(`CGO_ENABLED=0`) binaries for linux/darwin × amd64/arm64, an SPDX JSON SBOM
(`sbom.spdx.json`), a `SHA256SUMS` file covering the binaries and the SBOM,
a keyless cosign signature bundle over `SHA256SUMS`, a SLSA build-provenance
attestation over the release subjects, and a GitHub Release carrying all of
those artifacts. The workflow never creates or pushes a tag — tag creation
and pushing `v*` stay a human decision — and it adds no dependency to the
tree.

`SHA256SUMS` proves transfer integrity only, not authenticity or provenance.
Authenticity and provenance come from the supply-chain artifacts that ship
with every release: the cosign signature bundle binds `SHA256SUMS` to this
repository's release workflow (keyless signing via GitHub OIDC — no secret to
store or rotate), and the build-provenance attestation records which workflow
run built each artifact. Verify both after downloading:

```console
# authenticity: the signature bundle must verify against this repo's
# release workflow identity (keyless certificate; no key to manage):
$ cosign verify-blob \
    --bundle SHA256SUMS.bundle \
    --certificate-identity-regexp 'https://github.com/Javi3Code/jai_faust/.github/workflows/release.yml@.*' \
    --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
    SHA256SUMS

# provenance: the attestation must name this repository and this workflow:
$ gh attestation verify jai_faust_v1.2.3_linux_amd64 --repo Javi3Code/jai_faust
```

A rerun of the publish step uses `--clobber`, which replaces assets already
uploaded for the same tag rather than failing or appending.

### Install from a release

One-line install — POSIX `sh`, no sudo, no build from source:

```
curl -fsSL https://raw.githubusercontent.com/Javi3Code/jai_faust/main/install.sh | sh
```

The script detects your OS (Darwin/Linux) and arch (amd64/arm64), downloads
the matching release asset and `SHA256SUMS`, verifies the sha256 before
installing, and writes exactly one file into the install directory (an
existing install is overwritten — that is the intended upgrade path). The
script verifies checksums only — transfer integrity, not authenticity or
provenance; the release additionally ships a signature bundle and a
provenance attestation, verified with the commands in [Releases](#releases).
The script fails loudly on an unsupported platform, a missing asset, or a
checksum mismatch, and it writes no telemetry and no extra files. Options,
both via environment:

- `JAI_FAUST_VERSION` — install a specific release (`v1.2.3` or `1.2.3`);
  when unset, the latest release tag is resolved from the GitHub API.
- `JAI_FAUST_INSTALL_DIR` — install directory (default `$HOME/.local/bin`).

### Homebrew

Every release attaches a `jai_faust.rb` formula, generated at release time
from `packaging/homebrew/jai_faust.rb.tmpl` with the tag version and the
per-platform sha256 of the built binaries. Installing via brew requires
publishing that formula to the `Javi3Code/homebrew-tap` tap repository
(tapped as `Javi3Code/tap`), which is a human step (create the repo and a
token); nothing here publishes to a tap automatically:

```
brew tap Javi3Code/tap && brew install jai_faust
```

## Next steps / open items

Recorded as pending human decisions, never as claims:

- An external security audit (command parser/evaluator, route resolution,
  fingerprints, grant persistence, process management, MCP, hooks, race
  conditions). Preparation kit:
  [docs/ai/AUDIT-READINESS.md](docs/ai/AUDIT-READINESS.md); internal
  self-audit: [docs/ai/INTERNAL-AUDIT.md](docs/ai/INTERNAL-AUDIT.md); see
  also the Audit readiness section of [SECURITY.md](SECURITY.md) — scope, the
  PDP/PEP trust boundary, the eight components the audit must cover, the
  evidence commands and the questions an auditor must answer; preparation,
  not an audit or a certification.
  Complexity and scaling reference: [docs/ai/SCALING.md](docs/ai/SCALING.md).
  Public interface contract: [docs/ai/SPEC.md](docs/ai/SPEC.md) §15 (Public interfaces).
- An optional real isolation/sandbox layer, should one ever be pursued: it
  would require a SPEC revision, and guard would remain the PDP either way —
  no isolation exists today.
- Centralized policy work for multi-repo policy management.

## License

Licensed under the [Apache 2.0-NC License](LICENSE.md): a source-available
license with Apache-2.0-style terms that withhold all rights from Anthropic,
PBC and its Excluded Parties (Section 10). It is not OSI-approved; its SPDX
identifier is `LicenseRef-Apache-2.0-NC`. The upstream license text lives at
https://github.com/try-works/apachenc.
