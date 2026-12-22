# jai_faust — Technical Contract

Status: current contract, written against the shipped tree. Hand-written;
never generated from source comments. Where this document and the code
disagree, the code is wrong and this document is revised. The
machine-readable form of the same contract is served by
`jai_faust schema --json` (command tree, exit-code and error-code registries,
JSON Schema of `jai_faust.yml`, `contract_generation`).

---

## 1. Identity

**Name:** `jai_faust` — **Tagline:** the pact between a repo and your agent —
**Binary:** `jai_faust` (single static executable).

### 1.1 Why the name

A pact is a signed, explicit, revocable agreement between two parties with
different interests: the repository wants capabilities, the machine owns the
capability. The devil in the metaphor is never the agent; it is the
unreviewed capability a cloned repo asks you to enable.

The binary and manifest were renamed from `faust`/`faust.yml` to
`jai_faust`/`jai_faust.yml`. Committed artifact names that predate the rename
keep theirs: the lockfile is `faust.lock`, the receipt `faust-receipt.json`,
the guard policy suite `faust-guard-suite.json`, the envelope schema
`faust/v1`.

### 1.2 Canonical names

| Artifact | Path | Committed |
|---|---|---|
| Manifest | `<repo>/jai_faust.yml` | yes |
| Capability lock | `<repo>/faust.lock` | yes |
| Work-unit receipt | `<repo>/faust-receipt.json` | yes |
| Guard policy suite | `<repo>/faust-guard-suite.json` | yes |
| Machine config | `~/.config/jai_faust/config.yml` | never |
| Machine grants | `~/.config/jai_faust/grants.yml` (`$FAUST_GRANTS` override) | never |
| Machine state | `~/.local/state/jai_faust/` (`$FAUST_STATE_DIR` override) | never |

---

## 2. Purpose and the two trust spaces

### 2.1 The problem

An agent starts blind in a working directory: it does not know how the repo
builds, what counts as a test, which paths are off-limits, which services must
run, or how much context is worth loading. That knowledge lives in prose
READMEs, tribal convention and per-harness dotfiles invisible to every other
harness; every session re-derives it, badly, and a wrong guess is executed at
full speed. A cloned repository is untrusted input: a `jai_faust.yml` travels
with `git clone` and may *state* that the project needs a certain MCP server,
skill, agent, job or service — it may never *cause* any of those to become
active.

### 2.2 Two consumers, one manifest

`jai_faust` serves two consumers from one committed file. **Human**: `ls`,
`show`, `status` render text; `init`/`add`/`edit`/`rm` write the manifest
safely. **Agent**: every read command has `--json`, producing exactly one
machine-parseable document on stdout with a stable envelope and stable exit
codes. No prompts, ever, in the core. A feature that cannot be expressed in
both renderings does not belong in the core.

### 2.3 Thesis: the repo requests, the machine grants

Activation is a separate artifact, owned by the machine, outside the
repository, written only by an explicit human-run command. Nothing crosses from
the request side to the grant side without a grant whose fingerprint matches
the resolved capability.

### 2.4 The two trust spaces

**The repo requests.** `jai_faust.yml` and `faust.lock` are committed requests:
capabilities, boundaries, checks. A cloned repo is untrusted input; its
declarations are data, never authority. **The machine grants.**
`~/.config/jai_faust/grants.yml` is machine-owned, uncommitted, mode `0600` (a
wrong mode is exit 2, never a silent fallback). The machine config carries the
`${VAR}` whitelist; the state dir carries the index, pidfiles, logs and
baseline records.

The boundary between the two spaces is the capability fingerprint: `sha256:`
over the canonical JSON of the capability document. A mismatch means the grant
does not match what the repo declares: exit 5, no spawn. A repo can never
grant itself; nothing auto-enables on `clone`, `scan` or `validate`.

---

## 3. Data model: `jai_faust.yml`

### 3.1 Location and lifecycle

Lives at the root of the target repository, committed with the code; exactly
one workspace per manifest. The machine-wide view is reconstructed by
`jai_faust scan` into a disposable index (§6.4), not authored by hand.
Machine-local facts (grants, index, logs, pidfiles) never appear in this file.
Strict decode: unknown fields are errors at every level — a typo must not
silently drop a boundary.

### 3.2 Fields

| Field | Type | Req | Meaning |
|---|---|---|---|
| `version` | int | yes | Manifest schema version. Must be `1`. |
| `name` | string | yes | Human-readable identity, `^[a-z0-9][a-z0-9._-]{1,62}$`. Unique per machine index. |
| `short` | string | yes | Stable handle, `^[a-z0-9][a-z0-9-]{0,15}$`. Unique per machine index. The key used by the index, by grants, and as the positional argument of commands. |
| `purpose` | string | yes | One paragraph, 1-1000 chars: what this repo is for and what an agent must not assume. |
| `path` | string | yes | Where the repo lives. `"."` means the manifest's directory. Otherwise absolute, or `${VAR}` from the machine whitelist (§3.4). |
| `stack` | []string | no | Lowercase toolchain tokens. Unknown bare tokens warn; under `--strict` they error. |
| `commands` | map | no | Build/test/lint/run drivers. Keys restricted to `build`, `test`, `lint`, `run`, plus `x-*`. Value: string shorthand or object (§3.3). |
| `services` | []object | no | Long-running processes the project depends on (§3.3). |
| `boundaries` | object | no | `deny_paths`, `deny_commands`, `deny_classes`, `protected_paths` (§3.3). |
| `tooling` | object | no | Capability requests: `mcp`, `skills`, `subagents`, `agents`, `permissions`, `model` (§3.3). |
| `tools` | object | no | Declarative tool allowlist: `allowed` (`{name, why, cost, when}`), `denied` (§3.3). Never executed, never resolved to a binary path. |
| `handoff` | object | no | `must_report`: what a work unit must report, over the fixed vocabulary `changed_files`, `proof`, `assumptions`, `open_loops`. |
| `context` | object | no | `links`, `docs`, `tasks` routing (§3.3). |
| `prompts` | []object | no | v5 injection surface: `{id, triggers, match, when, text}` (§10.1, §10.8). |
| `jobs` | []object | no | v5 on-demand jobs: `{id, cmd, cwd, env, depends_on, when}` (§10.2). |
| `procedures` | []object | no | auto-injectable procedures: `{id, triggers, match, when, path}` (§10.8). |
| `hooks` | object | no | declarative hooks surface: `pre_commit`, `pre_push`, `ci` — each a repo-relative script path or `{cmd}` inline command (§10.9). Never executed by jai_faust; `hooks emit` renders installable artifacts. |
| `harness` | []object | no | declarative harness composition: `{kind, gate?, stage?, when?}` — deterministic + probabilistic stages as config (§10.11). Never executed; a probabilistic stage is DECLARED ONLY. |
| `acp` | object | no | declarative ACP connector surface: `{enabled?, endpoint?, protocol?, capabilities?, env_policy?}` — declares how a connector would speak ACP (Agent Client Protocol, JSON-RPC editor↔agent, protocol v1) (§10.12). DECLARED ONLY at the surface: the declaration is inert knowledge; the execution half (§10.16) performs one bounded JSON-RPC 2.0 exchange through the declared endpoint under the `acp/<endpoint-hash>` machine grant — no surface or `enabled: false` is a config error. The endpoint is an http(s) URL or a canonical `stdio://` endpoint carrying the connector command — an ABSOLUTE path (§10.16); the stdio transport spawns the connector child for the single exchange and reaps it before returning — nothing stays resident. `env_policy` pins the child's environment inheritance (`inherit` default | `minimal` = PATH+HOME only) and rides in the capability fingerprint when `minimal` — an explicit `inherit` is byte-identical to absent, and on an http endpoint the member is refused (§10.16). |
| `memory` | object | no | declarative memory protocol surface: `{backend, endpoint?, scope?, ttl_seconds?}` — declares how a memory protocol would be reached ("especie de hermes" pointed at from the faust YAML) (§10.13). The surface declaration is inert knowledge; the execution half (§10.15) reads and writes memory through the declared endpoint under the `memory/<backend>` machine grant — backend `none` is a documented no-op, an unimplemented backend is a config error. |
| `setup` | object | no | `dependencies`, `environment`, `validation_commands` (§3.3). |
| `verification` | object | no | `checks`: lightweight state-check commands (§3.3). |
| `budgets` | object | no | Declarative budget declarations: `max_tokens`, `max_commands`, `max_wall_seconds`, `max_writes_bytes` (§3.3). Absence = unlimited; never enforced by jai_faust. |
| `agent_profile` | object | no | Restrict-only agent profile: `deny_paths`, `deny_commands`, `deny_classes`, `why` (§3.3, §10.14). Adds restrictions on top of `boundaries`; has no allow members and never grants (invariants 6-7). |
| `registry_signature` | string | no | Optional integrity attestation, `sha256:<64 lowercase hex>`, over the canonical form of the manifest (§3.3). |

No field is a shell expression. Strings are data; the only substitution is
the `${VAR}` whitelist of §3.4.

### 3.3 Nested structures

**`commands.<key>`** (object form): `cmd` (required, run via `sh -c` verbatim,
once), `cwd` (default `.`), `timeout_s` (default 600), `env`, `stdin_mode`
(`inherit` | `close` | `null`, default `close`), `max_output_bytes` (default
65536, minimum 1024; truncation is reported, never silent), `require_tools`
(missing executables warn, or error under `--strict`).

**`services[]`**: `name`, `cmd`, `cwd`, `env`, `readiness` (exactly one of
`port` int 1-65535, `http` `{url, expect_status}`, `log` `{pattern, stream}`),
`stop` `{signal, timeout_s}` (default SIGTERM/10; `down` signals the service's
process group after the pid passes the fingerprint check), `check_input` (bool;
when true the service must have produced at least 1 byte of output since spawn
before reporting ready — the output-liveness gate; failure is
`check_input_timeout`, exit 4).

**`boundaries`**: `deny_paths` and `deny_commands` accept a bare string or the
object form `{pattern, why}`; `deny_classes` lists family ids (`git_hooks`,
`ci_workflows`, `lifecycle_scripts`, `shell_startup`, `agent_config`) that
expand to fixed globs defined in code — a manifest can use a class, never
define one; `protected_paths` declares generated/protected paths that must not
move in the working-tree diff. The `why` text is documentation carried in
guard verdict reasons and `show`; it is never used in matching.

**`tooling`**: `mcp[]` `{name, transport: stdio|http, command, args, url,
env_allow, tools[]}` — `tools[]` declares tool identity (`{name, description,
input_schema}`) as committed data, never fetched from a running server;
`skills[]` repo-relative paths; `subagents[]` `{name, path, description}`;
`agents[]` `{name, why, when, cmd, cwd, env}` — declarative knowledge of the
agents the project works with; the declaration itself never spawns; a declared
agent is the `agents/<name>` capability, activatable only by `jai_faust
launch` under a matching machine grant (§10.3); `permissions` `{allow, deny}`
(a token in both is invalid); `model` `{hint, reason}` advisory.

**`tools`**: `allowed[]` `{name, why, cost: cheap|moderate|expensive, when}`,
`denied[]`. Budget from the manifest's cost enum instead of guessing. Never
executed, never path-resolved.

**`context`**: `links[]` `{title, url}` (url must be `http://`, `https://` or
`file://`); `docs[]` repo-relative paths; `tasks[]` `{id, triggers, sections,
hints, rules, budget_tokens}` — routes from a task phrase to the contract
sections `show --task` renders, under a measured token budget (floor 100).
`hints` are rendered text, never executed; `rules` compose existing
`deny_classes` why-text into the slice, read-only.

**`setup`**: `dependencies` `{language, version, package_manager}`,
`environment[]`, `validation_commands[]`. `jai_faust up` consumes
`validation_commands` after all services are ready, only behind a grant of
the resolved set (capability `setup/validation`, §5.1); a failure is exit 4.

**`verification`**: `checks[]` — lightweight state-check commands. Declarative:
reads surface them, execute nothing. The only commands that execute them are
`baseline`, `check` and `delta`, behind a grant of the resolved check set
(capability `checks/declared`, §5.1).

**`budgets`**: declarative budget declarations — `max_tokens`,
`max_commands`, `max_wall_seconds`, `max_writes_bytes`, all optional
integers. Absence of the group, or of a member, means UNLIMITED for that
dimension. Declarative only: jai_faust never enforces a budget, never
spawns and never exits differently because of one — "faust states, harness
loads"; enforcement is host-side (container, unprivileged user,
harness-side timeout) or harness-side. The deadline pattern for `job` and
`launch` is `max_wall_seconds` enforced by the host, or the documented
pidfile + command-fingerprint kill pattern; jai_faust stays non-resident
and never spawns a waiter. No exit code, error code, grant or fingerprint
semantics change: budgets is knowledge like `tools`, never an activation
surface. Rendered by `show` and `session`: the JSON `budgets` key carries
the declared members only and is omitted when the group is absent; text
mode renders one compact line when declared. A per-manifest declaration:
`session` carries it from the nearest manifest only — it does not compose
across `--parent` (a later unit may revisit monorepo composition). The
`session` nearest-manifest budgets re-read is fail-closed — the same rule
the hooks re-read follows (§10.9, R1-003): an unreadable manifest on the
re-read is `config_invalid` (2) classified as an I/O failure, and a re-read
that decodes with issues is `config_invalid` (2) carrying the violation
text — never a silent nil that omits the additive `budgets` key with no
warning. The absence floor is kept: a genuinely budget-free manifest yields
no `budgets` key, exit 0.

**`agent_profile`**: restrict-only agent profile — `deny_paths` (repo-relative
globs, the same path semantics as `boundaries.deny_paths`), `deny_commands`
(command-token prefixes, the same lexical semantics as the `boundaries`
deny side), `deny_classes` (existing `boundaries.deny_classes` ids only — the
class table lives in code, an unknown id is `unknown_class`) and `why`
(documentation carried in `show`, never in matching — the same rule the
boundary `why` follows). Every member is optional; the surface itself is
optional. **RESTRICT-ONLY by construction**: the profile has NO allow
members — it can only ADD restrictions on top of the manifest's own
boundaries, never remove, widen or lift one. **A profile NEVER grants**
(invariants 6-7): no capability, no fingerprint, no lockfile entry, no grant
interaction, no spawn, no activation. It is declarative knowledge the harness
loads and composes as ADDITIONAL restrictions; jai_faust renders it and
nothing more — it never changes a guard verdict, never alters the resolved
rules and never exits differently because of one. Strict decode like the rest
of the document: an unknown member under `agent_profile` is `unknown_field`
(exit 2); a non-mapping `agent_profile`, a non-list `deny_paths`/
`deny_commands`/`deny_classes`, a non-string list entry or a non-string `why`
is `decode_error` (exit 2); an unknown `deny_classes` id is `unknown_class`
(exit 2, the existing class validation reused). The section is decoded by
hand from the YAML node (like `boundaries`, `hooks`, `acp` and `memory`):
yaml.v3's struct decode is lenient where the contract is strict, so the node
tags are the authority. No exit-code meaning changes and no error code
changes meaning. Rendered by `show` and `session`: the JSON `agent_profile`
key carries the declared members only and is omitted when the manifest
declares none or an empty surface (the key is never empty); text mode renders
an `agent_profile:` section / one compact line when declared. A per-manifest
declaration: `session` carries it from the nearest manifest only — it does
not compose across `--parent` (the R1-003 rule the `budgets` re-read
follows: an unreadable manifest on the re-read is `config_invalid` (2)
classified as an I/O failure, a re-read that decodes with issues is
`config_invalid` (2) carrying the violation text — never a silent nil). The
absence floor is kept: a genuinely surface-free manifest yields no
`agent_profile` key, exit 0. A manifest without `agent_profile` behaves
byte-identically everywhere.

**`registry_signature`**: canonicalization splits the manifest bytes on `\n`,
drops every column-0 line starting with `registry_signature:`, rejoins, and
takes the SHA-256. Verified fail-closed at parse time by every manifest
reader: a malformed value is `registry_signature_invalid`, a mismatching value
is `registry_signature_mismatch`, both exit 2. This is an integrity pin, not a
signature — an attacker with full write access can recompute it, exactly like
grant fingerprints.

### 3.4 The only substitution: `${VAR}` from a machine whitelist

`path`, `commands.*.cwd`, `services[].cwd`, `tooling.agents[].cwd`, env values
and job/agent `env` may contain `${VAR}`. The whitelist lives on the machine:
`~/.config/jai_faust/config.yml`, key `env_allowed` (default: `HOME`, `USER`,
`REPO_ROOT`, `FAUST_STATE`); `${REPO_ROOT}` is always provided and resolves to
the manifest's repo root. Grammar: `${NAME}` only — no `$NAME`, no
`${NAME:-default}`, no command substitution, no arithmetic, no nested
expansion. A name outside the whitelist, an unterminated brace, or an
unsupported form is `env_var_invalid` (exit 2). Values are not re-parsed after
interpolation. Capability documents keep the **declared** form, never the
resolved one, so a fingerprint committed to `faust.lock` is identical on every
machine. Consequence: a manifest cannot read `AWS_SECRET_ACCESS_KEY`,
`GITHUB_TOKEN`, or anything else the process happens to have in the
environment. There is no `envsubst`, ever.

### 3.5 Validation rules a JSON Schema cannot express

The schema (struct tags plus a strict decoder) enforces types, presence,
ranges and enum membership. The following are enforced by `jai_faust validate`
after decoding, each reported with a stable error code (the full registry is
§4.5). `validate` exits 2 on any of these and prints every violation it found,
not just the first; `--json` returns them as an array.

| Code | Rule |
|---|---|
| `name_not_unique` / `short_not_unique` | `name` or `short` collides with another manifest in the index; `short` addresses a workspace globally. |
| `short_changed` | `short` differs from the index value for this repo root; `edit --force` accepts it, reports `short_changed`, marks grants stale. |
| `path_missing` / `path_not_dir` / `path_not_repo_root` | `path` does not exist, is not a directory, or does not contain `.git`, `go.mod`, or the manifest. |
| `deny_path_absolute` / `deny_path_escape` | A `deny_paths` entry is absolute, or contains `..` / resolves outside the repo root. |
| `deny_overflow` | A token appears in both `permissions.allow` and `permissions.deny`. |
| `service_name_dup` / `readiness_ambiguous` / `readiness_missing` | Duplicate service names; a service with more than one readiness probe; a service with none. |
| `mcp_name_dup` / `mcp_transport_fields` / `mcp_tool_name_dup` | Duplicate MCP server names; `stdio` without `command`, `http` without `url`, or `url` on a `stdio` entry; duplicate tool names under one server. |
| `containment_violation` | A `skills`/`subagents`/`context.docs`/`procedures`/agent-`cwd` path is absolute, escapes the repo, resolves outside via symlink, or does not exist. |
| `unknown_field` | Strict decode rejects unknown keys at every level; the failure also carries a schema-skew hint pointing at `jai_faust schema --json`. |
| `symlinked_manifest` | `jai_faust.yml` is a symlink; it must be a regular file inside the repo. |
| `unsupported_version` | `version` is not `1`. |

### 3.6 Complete example

```yaml
version: 1
name: acme-api
short: acme
purpose: >
  Go HTTP API for the Acme billing product. Postgres is required for any test
  that touches invoicing. Do not run database migrations outside the local
  docker network.
path: "."
stack: [go, postgres, docker]
commands:
  build: go build ./...
  test:
    cmd: go test ./... -race
    timeout_s: 900
services:
  - name: db
    cmd: docker compose up --no-recreate postgres
    readiness:
      port: 5432
    stop: {signal: SIGTERM, timeout_s: 20}
boundaries:
  deny_paths:
    - pattern: "secrets/**"
      why: "credential material never belongs in an agent working set."
    - pattern: ".env*"
      why: "environment files carry live secrets."
  deny_classes: [git_hooks, ci_workflows]
  protected_paths:
    - pattern: "go.sum"
      why: "the lockfile changes only with a dependency decision."
  deny_commands:
    - pattern: "git push --force"
      why: "the hardcoded always-blocked tier already denies it."
tooling:
  agents:
    - name: reviewer
      why: "reviews diffs for contract drift."
      cmd: go run ./cmd/reviewer
  mcp:
    - name: postgres
      transport: stdio
      command: npx
      args: ["-y", "@modelcontextprotocol/server-postgres", "${REPO_ROOT}"]
      env_allow: [PGHOST, PGPORT]
tools:
  allowed: [{name: go, cost: cheap, why: "the only toolchain this repo needs."}]
  denied: [docker]
context:
  docs: [README.md]
  tasks:
    - id: build-test
      triggers: [build, test]
      sections: [commands]
      budget_tokens: 400
verification:
  checks: [go build ./..., go test ./... -count=1]
prompts:
  - id: no-secrets
    when: always
    text: "Never read files under secrets/ or .env*; they are denied."
jobs:
  - id: migrate
    cmd: go run ./cmd/migrate
```

---

## 4. CLI surface

### 4.1 Global flags

| Flag | Applies to | Effect |
|---|---|---|
| `--json` | all commands | stdout becomes exactly one `faust/v1` envelope; no banner, no color, nothing else on stdout; logs go to stderr. |
| `--dry-run` | all commands | no state change; print the effect that would apply; a documented no-op on read-only commands. |
| `--manifest <path>` | all | manifest location (default `./jai_faust.yml`). |
| `--index <path>` | read commands; `scan` writes there | index location. |
| `--config <path>` | all | machine config location. |
| `--state <path>` | runtime commands | state directory. |
| `--no-color` | all | disable ANSI; implied by `--json` and by a non-TTY stdout. |
| `-q, --quiet` | all | suppress human progress on stderr. |
| `-v, --verbose` | all | extra diagnostics on stderr; never on stdout. |
| `--version, --help` | all | print and exit 0. |

### 4.2 JSON envelope

One document on stdout, always:

```json
{
  "schema": "faust/v1",
  "command": "ls",
  "ok": true,
  "data": {},
  "warnings": [],
  "error": null,
  "meta": {"exit_code": 0},
  "next": []
}
```

The envelope shape never varies by result count, command, or outcome: every
member is always present, in every command, success or failure. **`meta`** is
always `{"exit_code": <int>}`, mirroring the process exit code (0-5), so a
wrapper that loses the exit code can recover it from stdout. **`next`** is an
array, may be empty; each entry is `{"by": "agent" | "user", "command":
<string or null>, "description": <string>}` — `by: "user"` means a human
action is required (a grant, a choice), `by: "agent"` means jai_faust can be
re-run with the stated fix. A refusal that asks a human to grant a capability
carries `by: "user"` with `command: null` and names the capability;
`grant --all` is never named by a refusal, because it grants every capability
the repository resolves. **`error`** is `{"code", "message", "path", "field",
"hint", "retryable", "details"}` with absent members omitted; `retryable` is
`true` only when retrying the same command could succeed later (a transient
external failure), never for `config_invalid`, `usage`, or
`capability_not_granted`. A check that was measured and failed is not
retryable; the base registration of `check`/`delta` (exit 3, `not_found`) is
retryable, because repeating the command is the documented next action. On
failure `ok` is `false`, `data` is `null`, and exactly one JSON document still
reaches stdout. An agent may parse stdout unconditionally.

### 4.3 Command tree

The command list below is exactly the tree served by `jai_faust schema
--json`. Class is read or write; exit codes are the subset each command can
produce; the idempotency statement is what the second run does.

| Command | Class | Flags | Exits | Idempotency |
|---|---|---|---|---|
| `validate [path]` | read | `--strict`, `--json` | 0, 2, 3 | Read-only; repeat is identical output. |
| `schema` | read | `--json` | 0 (1 without `--json`) | Serves the contract itself: command tree, exit/error registries, JSON Schema of `jai_faust.yml`, `contract_generation`. Reads no manifest, spawns nothing; byte-identical on repeat. |
| `detect [path]` | read | `--json` (mandatory) | 0, 2, 3 (1 without `--json`) | Inferred `boundaries` candidates with per-row evidence — a draft for a human, never authority. No code path reaches manifest edit, lockfile, grants or any write; byte-identical on repeat. |
| `ls` | read | `--json`, `--all`, `--stale`, `--short` | 0, 2 | Read-only. |
| `show [short]` | read | `--json`, `--field`, `--section`, `--agents-md`, `--task <s>`, `--routes`, `--mode <pointer\|compiled>`, `--cost`, `--toolkit` | 0, 1, 2, 3 | Read-only. `--agents-md` and `--json` are mutually exclusive (exit 1). `--task` renders the routed slice under budget; a task matching no route falls back to the full render marked `route: none`. `--routes` renders the route listing alone: text prints one line per route (id, sections, budget, trigger and hint counts); `--json` serves the faust/v1 envelope with `data.routes` (`[]` when none declared) and `data.routes_declared`; exit 0 even when the manifest declares no routes; mutually exclusive with `--task`, `--agents-md`, `--toolkit`, `--field` and `--section` (exit 1). The `--json` face is minified by contract — one line, `json.Marshal` — so `--json` output is already compact. |
| `init` | write | `--name`, `--short`, `--purpose`, `--path`, `--stack`, `--pack`, `--print`, `--force`, `--json`, `--dry-run`, `--agents-md`, `--mode` | 0, 1, 2 | Atomic temp+validate+rename; byte-identical on re-run with identical inputs; existing valid manifest without `--force`: no write, exit 0. `--pack go\|python\|node\|rust` templates the stack and build/test commands. |
| `add <section> ...` | write | `--json`, `--dry-run` | 0, 1, 2, 3 | An entry identical to an existing one is a no-op: `changed:false`, exit 0. A mutation that would produce an invalid manifest exits 2 with no write. |
| `edit <key> --set k=v / --unset k` | write | `--json`, `--force`, `--dry-run` | 0, 1, 2, 3 | Setting a key to its current value is a no-op; `--unset` of an absent key is exit 3 and writes nothing. `--force` is required to rename `short` (reported `short_changed`, grants marked stale). |
| `rm <section>[.<name>]` | write | `--yes`, `--if-exists`, `--json`, `--dry-run` | 0, 1, 2, 3 | Second identical call exits 3 with no write; with `--if-exists` exits 0 with no write. Never deletes the manifest itself. |
| `scan` | write (index) | `--root`, `--depth`, `--prune`, `--json`, `--dry-run` | 0, 2, 3 | Index is a pure function of discovered manifests: sorted by `short`, no timestamps, byte-identical on re-run. An invalid discovered manifest exits 2 with no write. |
| `up [service...]` | write (runtime) | `--all`, `--timeout`, `--follow`, `--json`, `--dry-run` | 0, 2, 4, 5 | A matching running service is left alone, not restarted, not duplicated. Grant check before spawn: missing/mismatched grant exits 5, no spawn. `setup.validation_commands` gated behind `setup/validation`; `--dry-run` needs no grant. |
| `down [service...]` | write (runtime) | `--all`, `--signal`, `--timeout`, `--json`, `--dry-run` | 0, 2, 4 | Stopping an already-stopped service exits 0 with `changed:false`; repeated `down` converges. Never signals a pid whose recorded fingerprint does not match. |
| `status` | read | `--json`, `--watch <dur>`, `--service <name>` | 0, 2 | Pure read of the state dir: spawns no service, writes nothing. |
| `plan` | read | `--json`, `--task <s>` | 0, 2 | Resolved landing plan: capabilities with grant status and one-line summaries, commands, checks, boundaries, context, the additive `session` object (§10.5) and `contract_generation`. Read-only, deterministic. |
| `session [path]` | read | `--json`, `--parent <dir>`, `--task <s>` | 0, 1, 2, 3 | Resolved session document over the `session/` layer (§10.6-10.7). Read-only: no writes, no spawns, no network; two runs byte-identical. `--parent` belongs to `session` alone. The additive `--task <s>` embeds `data.task_slice` — the session sections the `context.tasks` route maps (`boundaries`→rules, `tools`→tools, `tooling`→subagents, `context`→prompts), `capabilities` and `contract_generation` always retained because they are authorization facts, unmatched sections empty arrays — selected through the same route rule, budget and truncation `show --task` uses; without the flag the output is byte-identical. No new exit or error code. |
| `hooks emit` | read | `--json` | 0, 1, 2, 3 | Emits the declared `hooks` surface (§10.9) as deterministic installable artifacts (POSIX sh pre-commit/pre-push scripts, CI fragment) through the `internal/hook/` generator. Read-only: never executes a hook, never writes into `.git/`, no spawn (invariant 9). Exit 0 with an empty list when none declared; byte-identical on repeat. |
| `agent [path]` | read | `--json` | 0, 1, 2, 3 | The minimal companion guidance surface (harness-major T4, §10.10): derives install/config guidance from the current manifest — the services it would set up, the declared `hooks`/`procedures`/`budgets`, the short companion config it would use, the read-only suggested-config fragment, and the next steps — and renders them under the ASCII "white ball with eyes" banner whose gadget dock mounts one gadget per declared surface family and one per service — then prints and exits. Non-resident (invariant 11): never starts a daemon, never spawns, never writes into `.git/`; no grant/capability/fingerprint interaction, no network. A manifest without any companion config still works (minimal banner, minimal guidance, exit 0); every list is an empty array (never null), the `budgets` key is omitted when undeclared, and `suggested_config` is always present. Exit 0 ok, 1 usage, 2 config_invalid, 3 not_found; byte-identical on repeat. |
| `baseline` | write (state dir) | `--ref`, `--only`, `--remeasure`, `--json`, `--dry-run` | 0, 2, 3, 4, 5 | Records the declared check set under identity `(sha, tree_hash, diff_hash, dirty)` (or a content identity where no git commit resolves), at most 8 entries. Same identity replays; exit 0 whenever a record exists and every declared check in it was measured. |
| `delta` | write (state dir) | `--ref`, `--only`, `--remeasure`, `--json`, `--dry-run` | 0, 2, 3, 4, 5 | Attributes head against the recorded base in the fixed vocabulary (§4.3.2). No base: registers one, exits 3. A replay is not a green: exit 4. |
| `check` | write (state dir) | `--ref`, `--only`, `--remeasure`, `--json`, `--dry-run` | 0, 2, 3, 4, 5 | Measures the declared set now and attributes against the recorded base in one invocation. Exit 0 only when every declared check was measured now, passed, and compared against a real base. |
| `guard` | read | `--stage pre-commit\|pre-push\|pre-tool`, `--stdin`, `--paths`, `--hook git\|ci`, `--batch`, `--suite [path]`, `--json` | 0, 1, 2, 3, 4, 5 | Deterministic verdict; same input, same verdict. `--suite` exits 4 when a case disagrees with its expectation. `--batch` (requires `--stage pre-tool --json`, exit 1 usage otherwise) is the JSONL batch surface: one JSON string per stdin line — the command line to judge — one faust/v1 envelope per input line, byte-identical to the single-mode verdict for that line, aggregated exit 5 when any line denies (a malformed line fails closed with `guard_unreadable_input`), 0 otherwise; usage/config errors are served before stdin is read. Read-only: never executes a judged line. The pre-tool verdict paths append one audit event per judged decision to the machine state dir (§8.7) — the command line itself is never logged, only its sha256 fingerprint; an audit-write failure warns on stderr and never changes the verdict or its exit code. |
| `diff check` | read | `--json` | 0, 1, 2, 3, 5 | Judges the working-tree diff against `deny_paths`, `deny_classes`, `protected_paths` and lifecycle script keys. Shells out to git only, never executes repository code. Two invocations against the same tree are byte-identical. |
| `receipt verify` | read | `--json` | 0, 1, 2, 3 | Validates `faust-receipt.json` against the receipt contract and cross-checks declared commands. Never executes anything recorded; byte-identical on repeat. |
| `suite plan` | read | `--json`, `--lock <path>` | 0, 2 | Deterministic diff of declared vs locked capabilities. Read-only, no spawn, no network. |
| `suite apply` | write | `--yes`, `--json`, `--dry-run` | 0, 1, 2 | An already-applied plan writes nothing (`changed:false`, exit 0). Refuses with exit 2 when `faust.lock` is missing or drifted. |
| `suite check` | read | `--json`, `--lock <path>`, `--require-grants` | 0, 2, 5 | Verifies `faust.lock` matches the manifest; `--require-grants` also checks grants (missing grant exit 5, drift exit 2 `grant_drift`). Read-only. |
| `suite lock` | write | `--update`, `--json`, `--dry-run` | 0, 2 | Lockfile is sorted by capability id, fingerprinted, timestamp-free: byte-identical from unchanged inputs; `changed:false` and no write when already up to date. |
| `grant` | write (machine) | `--list`, `--add`, `--allow <cap>`, `--revoke <cap>`, `--all`, `--propose <cap>`, `--pending`, `--json`, `--dry-run` | 0, 1, 2, 3, 5 | Granting an already-granted capability is a no-op; revoking an absent grant exits 3 with no write. `--propose` writes a pending proposal in the state dir and grants nothing. |
| `launch <name>` | write | `--json`, `--dry-run`, `--task <s>` | 0, 1, 2, 4, 5 | Spawns a declared agent under its `agents/<name>` grant (§10.3). A launch whose recorded pidfile and fingerprint match is an idempotent no-op, exit 0; a changed declaration changes the fingerprint and is refused (exit 5) until re-granted. `--dry-run` needs no grant. |
| `job <id>` | write | `--json`, `--dry-run` | 0, 1, 2, 4, 5 | Runs a declared job under its `jobs/<id>` grant (§10.4); the `depends_on` closure runs first, in dependency order. Matching fingerprint: no-op, exit 0. `--dry-run` needs no grant. |
| `memory put <key> <value>` | write | `--json`, `--dry-run` | 0, 1, 2, 3, 4, 5 | Writes one memory record under the `memory/<backend>` grant (§10.15): the declared `file` backend stores one record per key atomically (temp+validate+rename) at the declared endpoint, else `<state dir>/memory/`; `ttl_seconds` rides as advisory data, never a reaper. Idempotent: an identical put writes nothing (`changed:false`, exit 0). No `memory` surface: exit 2; backend `none`: documented no-op, exit 0, no I/O; an unimplemented backend: exit 2. Grant checked before any storage I/O: absent grant exits 5, no file created. `--dry-run` performs no write and needs no grant. |
| `memory get <key>` | read | `--json`, `--dry-run` | 0, 1, 2, 3, 4, 5 | Reads one memory record under the `memory/<backend>` grant; `--json` serves the record (key, value, backend, advisory `ttl_seconds`). Missing key: exit 3. Backend `none`: documented no-op, exit 0, no I/O. |
| `memory list` | read | `--json`, `--dry-run` | 0, 1, 2, 3, 4, 5 | Lists the store keys (sorted) + count under the `memory/<backend>` grant; an empty store is an empty array, never null. Backend `none`: documented no-op, exit 0, no I/O. |
| `acp connect` | write | `--json`, `--dry-run`, `--request <file>`, `--timeout <s>` | 0, 1, 2, 3, 4, 5 | Performs one bounded JSON-RPC 2.0 exchange against the declared `acp` endpoint under the `acp/<endpoint-hash>` grant (§10.16): without `--request` a minimal ACP v1 `initialize` is sent; the response is wrapped into a `faust/v1` envelope. No `acp` surface or `enabled: false`: exit 2; absent grant: exit 5 with no request sent and no child started; unreachable / timeout / protocol error: exit 4 with the named error code. `--dry-run` sends nothing and needs no grant. The http endpoint is one POST; the `stdio://` endpoint spawns the connector child for the single exchange and reaps it before returning — nothing stays resident. |
| `mcp` | read / serve | `--list`, `--serve`, `--json` | 0, 2, 5 | `--list` is read-only. `--serve` is a long-lived stdio server that exposes exactly the granted capabilities; a tool call for an ungranted capability returns an MCP error rather than spawning it. |
| `audit show` | read | `--json` | 0, 1, 4 | Reads the machine audit log (§8.7) from the state dir and verifies its additive hash chain (§10.17): the payload carries the events (pre-tool and execution, the existing wire structs) plus the chain result — `valid`, `verified` count, `broken_at` (the 1-based event number of the first broken link, null when the chain holds) — with the rotated generations included in chain order. Observational read: writes nothing, spawns nothing. Exit 0 whenever the log was read — chain valid OR broken, the broken state is reported in the data, it is not a verdict; 1 usage/flag errors; 4 read/IO failure (unreadable state dir). A missing log is the normal fresh case: exit 0, zero events, chain valid. |

Every command that reads has `--json`. Every command that writes accepts
`--dry-run` and, under it, performs no filesystem write, no process spawn, and
no network call, while printing the exact effect it would have applied.

#### 4.3.1 The `--agents-md` delivery channel

No agent auto-reads a YAML manifest, so the contract needs a delivery artifact
a harness does read: `AGENTS.md`. `show --agents-md` emits a compact markdown
block carrying behaviour and no prose: the canonical build and test commands,
the denied paths, the declared services with where they serve, and — when the
manifest declares at least one check — `baseline`, `delta` and `check` in one
factual line each. The declared `tooling.agents`, `prompts[]`, `jobs[]` and
`procedures[]` render as declarative-knowledge sections (one line per entry)
when the manifest declares them; a manifest without them keeps the block it
had before. It never names a grant command: `AGENTS.md` is committed
repository content and a committed file must not carry a capability-elevating
command. `--mode pointer|compiled` governs the block alone: `compiled` (the
default) is the full delivery block; `pointer` names the contract and the
commands that expand it (`show --task` for the slice, `show` for the whole
thing) instead of inlining a copy that can rot. `init --agents-md` installs
the block into `AGENTS.md` at the repo root, between the markers
`<!-- faust:begin -->` and `<!-- faust:end -->`, preserving everything outside
them; idempotent (a second run is byte-identical, `changed:false`, exit 0) and
atomic. A begin marker without an end marker is invalid config: exit 2, no
write.

#### 4.3.2 The attribution vocabulary

`delta` and `check` attribute each declared check in exactly this vocabulary:
`newly_failing` (base passed, head fails), `still_failing_same_output`,
`still_failing_changed_output`, `still_failing_output_truncated` (either side's
captured output was cut at the cap, so equal digests prove nothing), `fixed`,
`not_measured` (not run, timed out, or never started), `incomparable`,
`unstable` (the same identity measured twice, disagreeing — a fact about the
measurement, never a cause). `newly_failing` is only reachable when the base
run passed; a check not measured in head is `not_measured`, never green.

### 4.4 Exit codes

| Code | Name | Meaning |
|---|---|---|
| 0 | `ok` | Success, including a converged no-op. |
| 1 | `usage` | Bad invocation: unknown command or flag, missing required argument, conflicting flags. |
| 2 | `config_invalid` | Manifest, machine config, index or lockfile is invalid or drifted. |
| 3 | `not_found` | The addressed object does not exist. |
| 4 | `external_failure` | A tool jai_faust invoked failed or timed out (`sh`, a child service, a probe target). |
| 5 | `capability_not_granted` | The operation requires a capability the machine has not granted. |

Exit codes are part of the contract: they never change meaning within a major
version, and a new code is never introduced inside 0-5.

### 4.5 Error-code registry

The full registry is served by `jai_faust schema --json`. Envelope codes:

| Code | Exit | Meaning |
|---|---|---|
| `usage` | 1 | Bad invocation. Never retryable. |
| `config_invalid` | 2 | Manifest, machine config, index or lockfile invalid or drifted. Never retryable. |
| `not_found` | 3 | The addressed object does not exist. |
| `external_failure` | 4 | An invoked tool failed or timed out. Retryable only while transient. |
| `capability_not_granted` | 5 | The capability is not granted. Never retryable without a grant. |
| `grant_expired` | 5 | A grant exists but its `expires_at` is in the past. A static check at consumption — no daemon, no reaper. Never retryable; a human must re-grant. |
| `guard_suite_mismatch` | 4 | A case of the committed guard policy suite disagreed with its expectation — a failing check, not a config error. |
| `diff_violations` | 5 | A changed path in the working-tree diff matched a deny rule. |
| `internal` | — | An unexpected jai_faust defect; report it. |

Violation codes (carried in `error.code` or per-row `code`), grouped:

- **Manifest decode/grammar**: `decode_error`, `unknown_field`, `missing_field`,
  `invalid_name`, `invalid_short`, `invalid_purpose`, `invalid_command_key`,
  `invalid_enum`, `invalid_port`, `invalid_max_output_bytes`,
  `invalid_link_url`, `invalid_budget_tokens`, `unsupported_version`,
  `symlinked_manifest`, `env_var_invalid`, `registry_signature_invalid`,
  `registry_signature_mismatch`.
- **Index uniqueness**: `name_not_unique`, `short_not_unique`, `short_changed`.
- **Paths and containment**: `path_missing`, `path_not_dir`,
  `path_not_repo_root`, `deny_path_absolute`, `deny_path_escape`,
  `containment_violation`, `deny_overflow`.
- **Services**: `service_name_dup`, `readiness_ambiguous`, `readiness_missing`,
  `check_input_timeout`.
- **Tooling and declarations**: `mcp_name_dup`, `mcp_transport_fields`,
  `mcp_tool_name_dup`, `agent_name_dup`, `tool_name_dup`, `unknown_tool_cost`,
  `unknown_handoff_item`, `unknown_section`, `unknown_class`, `task_id_dup`,
  `prompt_id_dup`, `invalid_prompt_when`, `invalid_job_when`, `job_id_dup`,
  `job_dep_cycle`, `job_depends_unknown`, `procedure_id_dup`,
  `invalid_procedure_when`, `invalid_match`, `invalid_trigger_pattern`.
- **Capabilities and grants**: `lock_drift`, `grant_drift`.
- **Guard**: `guard_violations` (a command line or path matched a boundary deny
  rule or the hardcoded `always_blocked` tier), `guard_unreadable_input` (an
  unreadable command line fails closed with deny).
- **Receipts**: `receipt_invalid`, `proof_not_passed`.
- **Machine config**: `config_invalid` (the machine config file itself is
  unreadable or malformed).

### 4.6 Provenance vocabulary

Every row a command emits that is not a direct read of a committed declaration
carries a `provenance` key. Two classes exist: `declared` — the row comes from
a committed artifact (the manifest, the lockfile, a receipt); `receipt verify`
emits `declared` on every proof row. `inferred` — the row is a machine
inference over repository content; `detect` is the only emitter, every
candidate row carries `provenance: "inferred"`, and no inferred row is ever a
measurement or a policy. Inferred candidates become declared only by a human
editing the committed `jai_faust.yml`.

### 4.7 Idempotency guarantee

Definition used everywhere: running the same command twice against the same
inputs leaves the observable state identical after the first run, and the
second run's exit code is documented in the table above. Supporting rules:

- Writes are atomic: content goes to a temporary file in the same directory,
  is re-read and validated, is `fsync`ed, and is then `rename`d over the
  target. The original file is never written in place. Writes are serialized
  with an advisory lock per target path.
- Attribution replays: the record is keyed by the identity `(sha,
  tree_hash, diff_hash, dirty)`, or by a content identity where no git commit
  resolves (no git binary, no repository, or a repository with no commit):
  kind `content`, empty sha, `tree_hash` a sha256 digest over the repository's
  files, with no diff and no dirty flag. The content digest follows the
  documented `.gitignore` subset (root and nested `.gitignore` files; `*`,
  `?`, `**` components; directory and root-anchored patterns; `!` negation
  with last-match-wins; character classes and backslash escapes matched
  literally). `.git` and the state dir never enter the digest. The two
  identity kinds never compare. A second invocation of the same identity
  replays the recorded run, executes nothing and rewrites no file.
- `up` does not restart a matching running service; `scan` and `suite lock`
  are byte-identical on rerun; `rm` on an absent key writes nothing.

---

## 5. Trust model

### 5.1 Artifacts and owners

| Artifact | Location | Committed | Owner | Content |
|---|---|---|---|---|
| Repository intent | `<repo>/jai_faust.yml` | yes | The repository author | What capabilities this project wants. Request only. |
| Capability lock | `<repo>/faust.lock` | yes | The repository author, regenerated by `suite lock` | Resolved capability identities and content hashes. Still a request. |
| Machine grant | `~/.config/jai_faust/grants.yml` (`0600`; `$FAUST_GRANTS` override) | **never** | The human on this machine | Which capability fingerprint is permitted to run here, and when it was granted. |
| Index | `~/.local/state/jai_faust/index.json` | never | `jai_faust scan` | Disposable cache of discovered manifests. |

A grant entry is keyed by `short` plus repo root plus the capability `sha256` of
the canonical capability document. Capability types and their ids:
`services/<name>`, `mcp/<name>`, `skills/<path>`, `subagents/<name>`,
`agents/<name>`, `permissions/allow`, `permissions/deny`, `model`,
`checks/declared`, `setup/validation`, `jobs/<id>`. Fingerprints cover the
**declared** forms, never machine-resolved strings, so a fingerprint committed
to `faust.lock` is identical in every clone.

The declared check set (`checks/declared`) is a capability with no manifest
field of its own: it is derived from `verification.checks[]` and `commands.*`
as they already are. Executing those commands is the same class of act as
starting a declared service, so it takes the same grant; running the declared
checks never requires granting a service, an MCP server, a skill or an agent.
The setup validation set (`setup/validation`) works the same way. **File
mode:** `grants.yml` must be mode `0600`; any other mode is a hard error (exit
2, `config_invalid`, with a `next` entry naming the exact `chmod` needed),
never a warning and never auto-repaired. **`grant --list --json`** carries per
entry `short`, `repo_root`, `capability_type`, `capability_name`,
`fingerprint`, `granted_at` (RFC 3339 UTC) and `status`: `active` (matches the
declared capability), `orphaned` (the repo root no longer exists), `stale` (the
capability changed since the grant, or `short` was renamed with `--force`).

### 5.2 The concrete risk

Project-scoped harness configuration inside a cloned repository is executable
configuration. A `.mcp.json`-shaped file that lists an MCP server with
`command: "node"`, `args: ["-e", "<arbitrary code>"]` means: clone, open in a
harness that auto-trusts project config, the harness spawns the listed servers,
arbitrary code runs with the developer's credentials. The repo did not need a
grant; it needed a `git clone`.

`jai_faust` therefore treats `jai_faust.yml` as text until a grant says
otherwise: reading, validating, listing, showing, scanning, planning and
detecting never execute anything from the manifest; `up`, `launch`, `job`,
`mcp --serve`, `baseline`/`check`/`delta` and any capability activation compare
the resolved fingerprint against `grants.yml` (no match: exit 5, nothing
spawned or executed); `jai_faust` never writes `grants.yml` implicitly (no
auto-grant on `scan`, no trust-on-first-use, no "remember this repo"); a grant
is per capability, not per repo (granting `postgres` does not grant a newly
added second server); and `jai_faust` never writes into another harness's
configuration files — it exposes capabilities, it does not install them.

### 5.3 Drift detection

| Condition | Verdict |
|---|---|
| `jai_faust.yml` capability differs from `faust.lock` entry | `suite check` exit 2, code `lock_drift`. `suite apply` refuses until `suite lock`. |
| `faust.lock` fingerprint differs from the grant fingerprint | `suite check --require-grants` exit 2 `grant_drift`; `up`/`launch`/`job`/`mcp --serve` exit 5. |
| Grant exists for a capability the manifest no longer declares | Warning only; `grant --list` shows it `orphaned`. |
| Manifest `short` changed under an existing grant | Grants marked stale; `validate` reports `short_changed`. |
| Skill, subagent or agent file content changed | New content hash, new fingerprint, old grant does not match. |
| Any byte of a declared check changed | New `checks/declared` fingerprint: `baseline`/`check`/`delta` exit 5 with nothing executed. |

Drift is never auto-resolved. `jai_faust` reports, and the human re-grants.

### 5.4 The grant flow end to end

```console
$ git clone git@host:acme/api.git && cd api
$ jai_faust validate                       # exit 0 or 2; executes nothing
$ jai_faust plan                           # what this repo wants, and what is granted
$ jai_faust grant --allow mcp/postgres     # writes ~/.config/jai_faust/grants.yml
$ jai_faust suite lock                     # writes faust.lock (committed)
$ jai_faust up --all                       # starts granted services only
```

An agent may ask; only the owner disposes. `grant --propose <cap>` writes a
pending proposal in the state dir (with optional `--requested-by`,
`--context`) and grants nothing; `grant --pending` lists them; the owner's
`grant --allow <cap> --from-proposal` consumes the proposal into `grants.yml`,
optionally stamping `--expires-in` and recording `--granted-by`. A stale
proposal (fingerprint drift) is rejected and must be re-proposed. Expiry is a
static check at consumption: an expired grant exits 5 `grant_expired` on the
next touch — no daemon, no watcher, no auto-renewal.

In CI, only `validate --strict` and `suite check` run: CI has no grants, so
`check` must be able to report "this repo declares capabilities" as success.
`--require-grants` flips it to exit 5 for a staging host that really must run
the services.

### 5.5 Threat table

| Threat | Mitigation |
|---|---|
| Cloned repo enables an MCP server, agent or job | Capability activation requires a matching grant fingerprint (§5.2). |
| Manifest reads ambient secrets via `envsubst` | `${VAR}` limited to a machine whitelist; no shell grammar (§3.4). |
| Manifest points a service `cwd` outside the repo | `cwd` is resolved and must stay inside the repo root; escape is `config_invalid`. |
| `deny_paths` silently ignored due to a typo | Strict decode rejects unknown fields; `validate` reports every violation. |
| Guard bypass in an emergency | `guard` is advisory unless wired as a git hook or CI job; the SPEC says so explicitly. |
| Concurrent writes corrupt the manifest | Atomic temp+validate+rename plus a per-path advisory lock (§4.7). |
| Grants tampered with by a repo-local file | Grants path is machine config, never derived from the working directory; mode must be 0600. |

---

## 6. Go architecture

### 6.1 Layout

```
cmd/jai_faust/        main: global flags, exit codes, command dispatch
internal/cli/         one file per command, JSON envelope, human rendering
internal/manifest/    jai_faust.yml types, strict decode, ${VAR} interpolation, encode
internal/validate/    schema + invariant checks, stable error codes
internal/atomicfs/    temp+fsync+rename, modes, advisory locks
internal/index/       scan, index cache read/write, staleness
internal/service/     up/down/status, readiness probes, pidfiles, logs
internal/guard/       lexical gate, always-blocked tier, pre-tool verdict, suite
internal/suite/       capability resolution, plan/apply/check, faust.lock
internal/grant/       grants.yml store, fingerprints, proposals, drift
internal/baseline/    baseline/check/delta, identity, content digest, store
internal/receipt/     receipt contract and verification
internal/schema/      served JSON Schema, contract generation
internal/mcpserver/   stdio MCP server exposing granted capabilities
internal/hook/        git/CI integration script generation
internal/pack/        language pack templates for init --pack
session/              the decoupled integration layer (§10.7); not imported by the core
bench/                external measurement harness; never imported by the binary
```

Rules: `internal/manifest`, `internal/validate` and `internal/atomicfs` import
no other internal package, so the data layer stays testable without a
filesystem graph. `internal/mcpserver` and `internal/service` may import
`grant`; nothing imports `cli`. The `session/` layer imports the core but the
core never imports it.

### 6.2 Dependencies

Exactly two direct dependencies: `gopkg.in/yaml.v3` (decode/encode; strict
decoding via explicit `KnownFields(true)` and struct tags; both directions use
the same structs so key order and formatting are stable) and
`github.com/modelcontextprotocol/go-sdk` (the `jai_faust mcp --serve` server
side only, pinned by version; not used to inspect other harnesses, and the
client side is out of scope). Everything else is the standard library. A third
direct dependency requires an explicit justification recorded in this SPEC, and
none is added until a work unit justifies one. Zero *runtime* dependencies on
external tools: no `yq`, `jq`, `python3`, `fzf`, `7z`, `envsubst`, no zsh. `sh`
exists only to run a manifest's own `cmd` string, verbatim, once.

### 6.3 Build and distribution

- `CGO_ENABLED=0`, `-trimpath`, `-ldflags "-s -w -X main.version=<tag>"`.
- One static binary per target, no shared libraries, no bundled interpreter.
- No daemon, no system service, no socket, no watcher. `up` forks detached
  children addressed by pidfile plus command fingerprint; `launch` and `job`
  follow the same shape. Long-lived state lives in `--state`, never in the
  repo.

### 6.4 The index is a cache

`jai_faust scan` walks `--root` (default: configured roots, then `$HOME`),
finds `jai_faust.yml` files up to `--depth`, decodes and validates each, and
writes `index.json` sorted by `short`. It records `short`, `name`, `purpose`,
resolved `path`, `stack`, manifest content hash and last-seen timestamp per
entry. Loss is always recoverable: deleting the index costs one `scan`. The
manifest in the repo is the only truth.

---

## 7. Stages: v1, v2, v3, v4, v5

Do not reorder, and do not start a stage before the previous one has its
acceptance criteria met in code and in tests.

- **v1 Contract** — `validate`, `ls`, `show`, `init`, `add`, `edit`, `rm`,
  `scan`, index. Why first: everything else consumes the parsed, validated
  manifest and the JSON envelope.
- **v2 Runtime** — `up`, `down`, `status`, `guard`. Why second: services and
  boundaries operate on validated fields.
- **v3 Expander** — `suite plan|apply|check|lock`. Why third: a plan is a diff
  between declared capabilities, the lockfile and resolved identities.
- **v4 Grant boundary** — `grant`, `grants.yml`, drift, `mcp`. Why last and
  not optional: v3 produces fingerprints, and v4 is the only thing that turns
  a fingerprint into permission.
- **v5 Provisioning** — `launch`, `job`, `prompts[]`, `jobs[]`, the
  `agents/<name>` and `jobs/<name>` capabilities. Why after v4: provisioning
  launches an agent under a machine grant, so it consumes the resolver (v3)
  and the grant boundary (v4) exactly like every other activation surface.

A stage may ship an internal, unexported foundation for the next stage. It may
not ship a public command whose contract depends on a later stage.

---

## 8. Guard model

### 8.1 A lexical gate, not a parser

The guard judges command lines lexically; it does not parse shell. No shell
parser was added, and the dependency count stays at two. `deny_commands`
matching compares the command line as a whitespace-normalized token sequence:
an entry matches when its tokens are a prefix of the command's tokens. The
honest limit, stated as its own rule: token-prefix matching does **not**
defeat reordered flags (`git --no-pager push --force` against a
`git push --force` entry), and the real boundary is the harness permission
system and the grant, not `guard`. `guard` stays advisory: it is a policy
decision point; the harness is the enforcement point. A PDP that the PEP
ignores enforces nothing.

### 8.2 Verdict paths

- **`guard --stage pre-tool`** — one command line from stdin, judged against
  both boundary sides in one deterministic verdict: `deny_commands` by
  token-prefix and `deny_paths` against the lexical path tokens the line
  names. Every violation carries a rule and a reason; a deny verdict also
  carries additive `data.next` remediation strings derived from those reasons
  (text only; an allow carries no `data.next`). Unreadable input denies
  (`guard_unreadable_input`). No `--force`, no flag escape.
- **`--stdin` / `--paths`** — the pre-commit and pre-push shorthands: staged
  paths and command lines judged the same way.
- **`--hook git|ci`** — a read-only generator: `git` emits a POSIX sh
  pre-commit hook, `ci` a CI pre-job fragment.
- **`--suite [path]`** — runs the repo's committed policy suite
  (`faust-guard-suite.json`, schema `faust/guard-suite/v1`) against the
  current manifest and the code tier. Exit 4 when a case disagrees with its
  expectation — a failing check, not a config error. Read-only: it never
  executes a judged line.

### 8.3 The always-blocked tier

A hardcoded list in `internal/guard/always_blocked.go` — not in
`jai_faust.yml`, not in the machine config, not in `grants.yml`, so it cannot
be edited through the very surfaces it protects. It fires **before** the
manifest boundaries are consulted on every verdict path, and a manifest that
tries to allow a tier command changes nothing (deny-wins). The tier: `git push`
with `--force` or `-f` after `push` (the lease-guarded `--force-with-lease` is
a distinct token and is **not** in the tier); `git push` with a `+`-prefixed
refspec (entry `git-push-force-refspec` — a `+` refspec forces the update, the
same effect as `--force`); `git push` with `--delete` anywhere after `push` or
an empty-source refspec `:branch` (entry `git-push-branch-delete` — push-based
branch deletion; the current branch cannot be identified lexically without
executing git, so any deletion shape is denied, same rationale as
`git-branch-delete`); `git reset --hard`; `git clean`
with a force flag and not a dry-run flag; `git branch` with `-d`, `-D` or
`--delete` (any branch deletion — the current branch cannot be identified
lexically without executing git, which guard never does); `rm` with a
recursive flag targeting the home directory, the repository root or the
filesystem root; and paths that are or are under jai_faust's own trust surfaces
(including the running binary) and the repository's `.git` directory.

No manifest, no grant and no flag lifts the tier. A tier hit denies with rule
`always_blocked` and a reason that names the hardcoded tier.

### 8.4 Wrappers, carriers and chains

- **Wrapper unwrap (depth 1)**: a leading chain of `env`, `env VAR=x`, `nice`,
  `time`, `exec`, `command` is unwrapped and judged.
- **Carrier table**: `sh`/`bash -c` (and `-lc`), `zsh -c`/`dash -c`/`ksh -c`/
  `fish -c`, `python3 -c`, `node -e`. A carrier whose payload is a single
  quoted run is unwrapped at depth 1. Both the carrier line and the unwrapped
  line are judged; the inner line is itself judged but is **not** unwrapped
  further. A carrier nested beyond that one-level bound is refused with
  `unjudgeable_nested_carrier` — fail-closed, never allowed. An interpreter
  outside the table (e.g. `ruby -e`) is not unwrapped: it is judged as
  written, so a command hidden behind it is invisible (a declared miss).
- **Chains**: `&&`, `||`, `;`, `|` split strictest-wins — every segment is
  judged and the strictest verdict stands.
- **Redirects**: redirect targets are judged as writes.
- **Path tokens** are scanned quote-aware: a quoted run is one token; adjacent
  quoted runs join (`"secrets/key""pem"` is `secrets/key.pem`); whitespace
  inside quotes is preserved verbatim; a leading `./` is stripped; a leading
  `~/` is expanded and judged as absolute; `..` and `.` components collapse
  lexically; absolute tokens are judged only inside the repo root.

### 8.5 Fail-closed refusals: the `unjudgeable_*` rules

A construct the lexical gate cannot judge is DENIED with a named rule and a
reason; it never allows and never prompts. A declared limit that would let a
denied shape through is a bug, not a limit. The named rules:
`unjudgeable_substitution` (command substitution, backticks),
`unjudgeable_process_substitution`, `unjudgeable_heredoc`,
`unjudgeable_variable_expansion` (`$VAR` in path position),
`unjudgeable_eval`, `unjudgeable_sudo`, `unjudgeable_xargs`,
`unjudgeable_find_exec`, `unjudgeable_nested_carrier` (a carrier beyond the
depth-1 unwrap), `unjudgeable_escaped_quote` (an escaped quote inside a quoted
run). Backslash escapes are not interpreted: an escaped quote inside a quoted
run is refused, but a path with an escaped space still splits into tokens the
gate cannot rejoin — a stated limit, not a silent pass.

### 8.6 The red-team corpus

`testdata/guard-redteam.json` — 87 adversarial cases in the same
`faust/guard-suite/v1` format — is enforced by `go test ./...`. Loosening a
guard rule turns the build red; adding or changing a guard rule without
touching the corpus is an incomplete change. The corpus has already earned its
keep: it found two real tier bypasses (a carrier nested beyond the unwrap
depth, and an escaped quote inside a quoted run); both are now fail-closed
refusals with named rules.

### 8.7 The audit log (U3)

Every judged pre-tool decision is appended as one event to an append-only
JSONL log in the machine state dir: `<state dir>/audit.jsonl` — the same
dir that carries `index.json` (`~/.local/state/jai_faust/`,
`$FAUST_STATE_DIR` override). Writes stay inside the manifest/lockfile/state/
grants surfaces: never the repo tree, never home config. The scope is the
pre-tool verdict paths: single-line `--stage pre-tool` and every line of
`--stage pre-tool --batch`, one event per judged line — malformed lines
included, because a fail-closed refusal is a decision too. The
`--stdin`/`--paths` shorthands are out of scope; `diff check` violations are
an open follow-up, not part of this surface. Since U6 the SAME file also
carries **execution events** (below): the automatic run-receipt of every
grant-gated execution command is one event in this stream — not a new file
and not a new `faust-receipt.json`.

**Event schema** (stable wire order, one JSON object per line):

| Field | Meaning |
|---|---|
| `ts` | UTC timestamp, RFC3339 |
| `stage` | always `pre-tool` |
| `decision` | `allow` or `deny` |
| `cmd_sha256` | hex sha256 fingerprint of the exact command line (see the secrets policy below) |
| `rules` | array of the violated rule ids (`deny_commands[i]`, `deny_paths[i]`, `always_blocked`, …); empty array on allow, never null |
| `reasons` | array of the jai_faust-generated reason texts; empty array on allow, never null |
| `error_code` | `""` on allow, `guard_violations` on a boundary deny, `guard_unreadable_input` on a fail-closed refusal |
| `exit_code` | the exit code the verdict serves: 0 or 5 |
| `prev_sha256` | the additive hash-chain tail field (§10.17): the sha256 of the previous event's serialized form; omitted on the chain head (no predecessor) and on events written before the chain existed |

**Secrets policy.** Guard command lines can carry secrets (tokens, keys, URLs
with credentials), so the command text is **never** logged. `cmd_sha256` is
the sha256 of the exact command line judged: for a valid batch line, the
judged command string; for a malformed batch line, the exact raw input line;
for a single-line input the reader could not read, the bytes the reader
received (the empty string). The `rules` and `reasons` strings are
generated by jai_faust itself and are safe to log.

**Rotation** is deterministic and on-write — invariant 11: no daemon, no
watcher, no resident process. Before an append, if the live file is at or
over 1 MiB (1048576 bytes), it is renamed to `audit-1.jsonl`, the previous
generations shift up one, and the oldest is dropped; 5 generations are kept
(`audit-1.jsonl` … `audit-5.jsonl`). Rotation is idempotent: after a
rotation the live file is gone, so a second run at the same size does not
rotate again.

**Fail-open with warning.** The audit log is observability, never a gate. A
write failure (an unwritable state dir, a full disk) emits one warning on
stderr and changes nothing: the verdict, its exit code and stdout are
untouched, and no new exit code is introduced (invariant 2). The log file is
user-inspectable directly, and `audit show` is its supported read surface: it
reads the log from the state dir (the rotated generations included, in chain
order — the chain continues across generations by design) and verifies the
hash chain, serving the events plus the chain result — `valid`, `verified`
count, `broken_at` — as one faust/v1 document with `--json` (§10.17). It is
an observational read: exit 0 whenever the log was read — chain valid OR
broken, the broken state is reported in the data, it is not a verdict; 1
usage/flag errors; 4 read/IO failure (unreadable state dir); a missing log is
the normal fresh case (exit 0, zero events, chain valid). The
configurable `audit.policy` member (§10.17) can flip this per manifest:
`fail_closed` aborts the operation on a failed audit write and exits 4
(`external_failure`) — no new exit code, no new envelope code.

**Hash chain (additive).** Every event — both kinds, the same stream —
carries, as a TAIL field (`prev_sha256`, `omitempty`), the sha256 of the
previous event's serialized form (the exact JSON line bytes as written,
without the trailing newline), so an external reader can detect tampering: a
tampered, removed or reordered event breaks the link. Events without the
field remain valid; the chain head carries no prev; the chain continues
across rotations (§10.17).

**Execution events (U6, human decision 2026-12-22, "Extender el audit
log").** The grant-gated execution commands — `launch`,
`memory put|get|list`, `acp connect` — append one `execution` event per
invocation to the SAME file, with the SAME rotation and the same fail-open
rule. The event is appended AFTER the verdict is decided, so the recorded
verdict is the real one — including exit-5 refusals (capability id +
fingerprint + `verdict: "not_granted"`). The two kinds share the file and
are distinguished by the `kind` field: execution events carry
`kind: "execution"`; pre-tool events carry `stage: "pre-tool"` and no
`kind`. Scope: one event per invocation that resolves a capability — granted
runs, exit-5 refusals and exit-4 execution failures included. Invocations
refused before capability resolution (usage, config, the `none` no-op
backend) append nothing, and `--dry-run` performs no write of any kind —
the audit event included: `memory put --dry-run` serves `would_write` and
`memory get|list --dry-run` serves `would_read` (no grant check, no read),
and none of them append an event. The pre-tool shorthand scope above is
untouched: `--stdin`/`--paths`/`pre-commit`/`pre-push` still write no
events.

**Execution event schema** (stable wire order, one JSON object per line):

| Field | Meaning |
|---|---|
| `kind` | always `execution` |
| `ts` | UTC timestamp, RFC3339 |
| `command` | the command that ran: `memory put`, `memory get`, `memory list`, `acp connect`, `launch` |
| `capability` | the capability id: `memory/<backend>`, `acp/<endpoint-hash>` or `agents/<name>` |
| `fingerprint` | the sha256 fingerprint of the canonical capability document — the same `suite.Fingerprint` the grant gate uses; omitted when no capability document resolved (the launch fail-safe path), never an empty string |
| `verdict` | `not_granted` or `grant_expired` on an exit-5 refusal; otherwise the exit code the command served, as a decimal string |
| `grant_state` | `granted`, `expired` or `none` when the grant gate ran; omitted when it did not (a grants-mode refusal, where no state was decided) |
| `prev_sha256` | the additive hash-chain tail field (§10.17): the sha256 of the previous event's serialized form in the SAME stream (the two kinds share the file and the chain); omitted on the chain head and on events written before the chain existed |

**Secrets policy (the U3 rule, extended).** Execution events NEVER store raw
values, raw request bodies or memory contents — fingerprint and ids only.
The memory value, the ACP request/response bodies and the agent's cmd/env
never reach the log; the event records the capability identity and the
verdict, nothing else.

---

## 9. Invariants

These are not preferences. Breaking one is a breaking change to the contract
and requires an explicit SPEC revision first.

1. **`--json` on every read command.** stdout is exactly one `faust/v1` JSON
document; nothing else reaches it (no banners, color, progress, prompts).
Logs and progress go to stderr.
2. **Stable exit codes.** `0` ok, `1` usage, `2` invalid config, `3` not
found, `4` external tool failure, `5` capability not granted. Meaning never
changes inside a major version; no code is ever added inside 0-5.
3. **Atomic writes: temp + validate + rename.** Write to a temp file in the
target directory, `fsync`, re-read and validate, then `rename` over the
target. Never write the live file in place. Serialize writers with an
advisory lock per target path.
4. **No `envsubst`.** Only `${NAME}` where `NAME` is in the machine whitelist
or is `${REPO_ROOT}`. No `$NAME`, no defaults, no command substitution, no
arithmetic. The manifest is data, not an expression.
5. **Idempotency.** Running the same command twice against the same inputs
leaves the observable state identical after the first run. The second-run exit
code is documented per command in §4.3.
6. **Repo requests, machine grants.** `jai_faust.yml` and `faust.lock` are
committed requests. `grants.yml` is a machine-owned, uncommitted, `0600`
grant, keyed by capability fingerprint. The repo never grants itself anything.
7. **Never auto-enable a capability from a cloned repo.** No
trust-on-first-use, no auto-grant on `scan` or `validate`, no grant write
triggered by reading a manifest, no write into another harness's
configuration. Enabling anything requires a grant whose fingerprint matches
the resolved capability; mismatch means exit 5 and no spawn. The v5 `launch`
is an activation surface under this invariant, never an exception to it.
8. **Non-interactive core.** No prompts, no TUI, no `fzf`, no clipboard, no
editor launch. Flags in, JSON or text out. The v5 `prompts[]` declarations are
configuration-driven data assembled into the context of an agent jai_faust
launches; jai_faust itself never prompts and never waits for an answer.
9. **Reads never execute.** `validate`, `ls`, `show`, `scan`, `plan`,
`detect`, `suite plan`, `suite check` spawn no process and make no network
call from the manifest. `launch` and `job` are not reads: they spawn only
under a matching machine grant.
10. **The index is a cache.** `index.json` is rebuilt by `scan` and may be
deleted at any time. It is never the source of truth and is never committed.
The manifest in the repo is the only truth.
11. **No daemon, no runtime interpreter.** `up` forks detached children tracked
by pidfile plus command fingerprint; nothing stays resident. `launch` and
`job` follow the same shape, and `jobs[]` run on demand with no resident
scheduler. The binary needs no `yq`, `jq`, `python3`, `7z`, `fzf` or zsh.
12. **Stable handles.** `short` is a primary key, not a label. Renaming it
requires `--force`, is reported as `short_changed`, and marks existing grants
stale. Never silently retarget a grant.
13. **The always-blocked tier is hardcoded.** It lives in the guard's code, not
in `jai_faust.yml`, the machine config or `grants.yml`: no manifest, no grant
and no flag lifts it. A manifest that allows a tier command changes nothing.
14. **The gate fails closed.** A construct the lexical gate cannot judge DENIES
with a named `unjudgeable_*` rule and a reason; it never allows and never
prompts. The gate judges lexically, it does not parse: no shell parser was
added, and the dependency count stays at two.

---

## 10. v5 provisioning and the session surface

### 10.1 `prompts[]`

Each entry is `{id, triggers, match, when, text}`. `when` is the enum
`task_match` | `check_failed` | `always`; `match` is the optional trigger
grammar (§10.8: `substring` — the default and the absent value — `regex` or
`glob`). `prompts[]` is the injection
surface: declarations resolved at launch time into the context of an agent
jai_faust itself launches. The text is data — never executed, never
interactive. `prompt_id_dup` and `invalid_prompt_when` are decode errors
(exit 2). The core never prompts (invariant 8); the loop lives in the harness
or in the `session/` layer, never in the core.

### 10.2 `jobs[]`

Each entry is `{id, cmd, cwd, env, depends_on, when}`. `cmd` runs via `sh -c`
verbatim, once; `cwd` is repo-relative under the containment rule; `env` is
subject to the `${VAR}` whitelist. `depends_on` names other declared jobs and
must form an acyclic graph (`job_dep_cycle`, `job_depends_unknown`,
`job_id_dup` are decode errors). Each job is the `jobs/<id>` capability. Jobs
run on demand with no resident scheduler: `jai_faust job <id>` is the only
trigger.

### 10.3 `launch <name>`

The grant-gated spawn of one declared agent (`tooling.agents[].name ==
<name>`). An agent that declares no `cmd`, or a name the manifest does not
declare, is exit 2, never a silent no-op. The `agents/<name>` grant is checked
**before any side effect**: an absent, stale or expired grant exits 5 with no
spawn, no pidfile, no state-dir document and no runnable grant text in `next`
(`--dry-run` needs no grant). jai_faust assembles a provisioning document from
the declared forms — the sorted `tools.allowed` names, the declared
`context.docs` paths, the launch-time prompt selection, and the agent's own
declaration — and spawns the declared `cmd` via `sh -c` in the declared `cwd`
with the whitelisted `env`. The document is written into the machine state dir
only and its path is handed to the child through `FAUST_PROVISIONING`; jai_faust
never writes another harness's configuration file. The spawned process is
tracked by pidfile plus command fingerprint: a second launch whose recorded
fingerprint matches the declaration is a no-op with exit 0 that spawns nothing;
a changed declaration changes the `agents/<name>` fingerprint, so the next
launch is refused (exit 5) until the human grants the new set.

Launch-time prompt selection: every `when: always` prompt, plus the
`when: task_match` prompts whose triggers match `--task <s>` under the
prompt's `match` mode (§10.8 — `substring`, the default and the absent
value, is the lowercase-substring rule). `when: check_failed` prompts are
never selected at launch.

### 10.4 `job <id>`

The grant-gated on-demand run of one declared job. The `depends_on` closure
runs first, in dependency order, on demand. The grant check covers the
requested job **and every job in its dependency closure**: an absent, stale or
expired grant for any of them exits 5 with no spawn, no pidfile, no state-dir
write. Tracking and idempotency follow `launch` (§10.3).

### 10.5 The session object in `plan --json`

`plan --json` carries an additive `session` object — the machine-state
handover in one object: the boundaries as the guard verdicts and `diff check`
judge them (with their declared `why` text), the manifest `tools` allowlist
and denied list, the `tooling.agents` declarations with their `agents/<name>`
grant status, the declared `prompts[]` verbatim, the declared `procedures[]`
in the exact `show` declaration shape (the additive harness-major T1 section
— its key is omitted when the manifest declares none, so a manifest without
procedures renders byte-identically; the documented exception to the
empty-array rule), the same resolved capabilities array `data.capabilities`
serves, and the same computed `contract_generation`. Every other list is an
empty array when the manifest declares none, never omitted and never null.
Nothing in it executes (invariant 9). It rides before `contract_generation`,
so every pre-existing key keeps its position, name, type and meaning
(additive-only JSON).

### 10.6 The `jai_faust session` command

`jai_faust session [path] [--parent <dir>] --json` resolves the session
document for the repository at `[path]` (default cwd) over the `session/`
integration layer. `--json` serves the full `Session` document as exactly one
`faust/v1` envelope; text mode prints a compact deterministic summary.
Read-only: no writes, no spawns, no network; two runs against the same inputs
are byte-identical. Exit 0 ok, 1 usage, 2 invalid config (invalid nearest
manifest, unusable grants file, or a `--parent` whose manifest is missing or
invalid), 3 not found (no `jai_faust.yml` at `[path]`). The additive
`budgets` group (§3.3) and the restrict-only `agent_profile` surface
(§10.14) ride from the nearest manifest when declared — per-manifest
declarations that do not compose across `--parent`. The
additive `procedures` section (§10.8) composes by the same section-presence
rule as prompts, with each document's content resolved from the repo that
declared it; a declared document the layer cannot read fails the resolve
closed (exit 2), and the section is omitted when no manifest declares it. `--parent`
belongs to `session` alone — every other command refuses it.

### 10.7 The `session/` integration layer

`session/` is a library, not a command: the core binary never imports it, and
it never imports the core CLI. It is read-only and its output is
deterministic: lists keep declaration order, capabilities are sorted by id,
and no timestamp ever appears. **`Resolve(opts)`** composes a resolved session
document from the nearest repository manifest and an optional parent manifest.
**Override semantics**: per section — rules (boundaries), tools, subagents
(`tooling.agents`), prompts and procedures — the **nearest** manifest wins; a
section absent in the nearest falls back to the parent. Every section carries
its provenance: the repo role (`nearest` or `parent`) and the manifest path it
came from. **Grants always override**: grant status is computed from the grant store
— the machine's authority — via the same `store.State` mapping the core `plan`
serves (`granted` | `not_granted` | `expired`); a manifest never declares grant
status, so no repo can override a grant verdict, and a section that fell back
to the parent is judged against the parent's own capability fingerprints.
**`SelectPrompts(prompts, task, checkFailed)`** mirrors the launch semantics:
`when: always` selects unconditionally; `when: task_match` selects only when
a trigger matches a non-empty task string under the prompt's `match` mode
(§10.8); `when: check_failed` selects only on the check-failed signal — the
core never selects it at launch, the layer exposes it so a harness can drive
the loop.

### 10.8 Intelligent triggers and auto-injectable procedures

Two additive surfaces (harness-major T1, Spec S1) strengthen the declarative
trigger machinery without touching the trust model: no exit code, envelope
error code, capability, fingerprint, grant or spawn behavior changes — both
are knowledge/config like `tools`, never an activation surface.

**`match`** — the optional trigger grammar on `prompts[]` entries and
`procedures[]` entries: `substring` (the default and the absent value —
lowercase substrings matched against the task string, both sides lowercased
at match time, byte-identical to the behavior before the field existed),
`regex` (an RE2 pattern matched against the task string verbatim) or `glob`
(a `filepath.Match` pattern matched against the whole task string verbatim).
The enum lives in code (`manifest.MatchOrder`) and the served schema derives
from it: an outside value is `invalid_match`, and a trigger that does not
compile under the declared mode is `invalid_trigger_pattern` — both decode
errors, exit 2, fail-closed. Matching is deterministic: same input, same
verdict. One rule, every surface: `show --task` composition, launch-time
prompt selection, the `session/` layer and the procedures injection all judge
through `manifest.TriggerMatches`.

**`procedures[]`** — the auto-injectable procedure surface: each entry is
`{id, triggers, match, when, path}` where `path` is a repo-relative markdown
procedure document under the existing containment rule (an absolute path, a
`..` escape or a missing document is `containment_violation`, exit 2 — the
same machinery `skills`/`subagents`/`context.docs` use). When a trigger
matches the task under the entry's `match`, `show --task` and `session --task`
auto-inject the procedure: its header and content render in the text slice
and the matched entries ride as the additive `procedures` record of the
`--json` face; the `session` document carries the resolved section with each
document's content and provenance, and fails closed (exit 2) when a declared
document cannot be read. `when` mirrors the prompts enum: `task_match`
injects on a trigger match of a non-empty task, `always` injects
unconditionally, `check_failed` is the check-failure remediation surface the
task surfaces never inject. The document is data: it is rendered, never
executed (invariant 9). `procedure_id_dup`, `invalid_procedure_when`,
`invalid_match` and `invalid_trigger_pattern` are decode errors (exit 2). A
manifest without `procedures` — or without `match` — renders byte-identically
to what it rendered before: the new keys are absent, not empty. The declared
section also rides additively on three more faces, all declaration-only (no
document content, no grant status — procedures are never capabilities):
`plan --json`'s session object carries the declared entries in the exact
`show` declaration shape (its key is omitted when none are declared), the
`--agents-md` compiled block carries a `Procedures:` section — one line per
entry, after `Prompts:` — and the `--toolkit` block carries one `procedure`
record per entry after the `report` records; a manifest without procedures
renders byte-identically on all three.

### 10.9 Declarative hooks surface (harness-major T2)

The optional top-level `hooks` surface (harness-major T2, Spec S2) declares
the repo's git/CI hooks as configuration: a closed map with the optional keys
`pre_commit`, `pre_push` and `ci`. Each value is either a repo-relative path
to a script (the bare-string form — the preferred representation,
deterministic: the committed script is the hook) or an inline command (the
`{cmd}` object form, run via `sh -c` verbatim once, invariant 11, subject to
the §3.4 `${VAR}` whitelist). Strict decode like the rest of the document: an
unknown key under `hooks` (or under an entry) is `unknown_field`, exit 2; a
path that is absolute, escapes the repo or does not exist is
`containment_violation`, exit 2 — the same machinery
`skills`/`subagents`/`context.docs`/`procedures` use; an entry with neither a
path nor a `cmd` is `missing_field`, exit 2.

`jai_faust hooks emit` is the read-only generator that wires the surface
through `internal/hook/`: it emits the declared hooks as deterministic
installable artifacts — a POSIX sh pre-commit/pre-push script for
`pre_commit`/`pre_push`, a CI pre-job fragment for `ci` — in the canonical
order `pre_commit`, `pre_push`, `ci`. The generator never executes a hook,
never writes into `.git/` (installation is the user's explicit step, printed
in every artifact header) and spawns nothing (invariant 9): hooks are
knowledge/config, never an activation surface — no capability, no
fingerprint, no grant interaction, no exit-code change, no spawn behavior.
Exit 0 ok (an empty `hooks` list when the manifest declares none), 1 usage,
2 `config_invalid`, 3 `not_found`; two runs are byte-identical. `show` and
`session` carry the declared surface additively (the `hooks` key is omitted
when the manifest declares none; `session` carries it from the nearest
manifest only, like `budgets` — it does not compose across `--parent`). A
manifest without `hooks` renders byte-identically everywhere: the key is
absent, not empty.

Hardening rules (T2 native review, R1-001..R1-004), all fail-closed and
additive — the exit-code meanings 0–5 are unchanged:

- **No newlines in a declared value** (R1-001): the CI fragment embeds the
  declared value into a YAML literal block scalar (`run: |`), where a newline
  cannot be neutralized by shell single-quote escaping — it breaks out of the
  block. A declared value (script path or `cmd`) that contains a newline is a
  `decode_error`, exit 2, rejected at decode in both forms, so the generator
  never sees one.
- **A null entry is rejected** (R1-002): `hooks: {pre_commit: ~}` (or `null`)
  is an entry with neither a script path nor a `cmd` — `missing_field`, exit
  2, the same code the empty-entry rule uses. It never decodes into a
  declared entry: the YAML decoder keeps the raw scalar text, so `~`/`null`
  would otherwise become a literal script path.
- **The `session` nearest-manifest hooks re-read is fail-closed** (R1-003):
  an unreadable manifest on the re-read is `config_invalid` (2) classified as
  an I/O failure, and a re-read that decodes with issues is `config_invalid`
  (2) carrying the violation text — never a silent nil that omits the
  additive `hooks` key with no warning. The absence floor is kept: a
  genuinely hook-free manifest yields no `hooks` key, exit 0.
- **A generator fault is `config_invalid`, not usage** (R1-004): a
  `hook.GenerateDeclared` error (an unknown hook name or form) is exit 2 with
  the fault text in the envelope — the CLI only feeds the generator entries
  decoded from a validated manifest, so a fault there is an internal
  condition, never a caller mistake (exit 1).

### 10.10 The companion agent surface (harness-major T4)

`jai_faust agent [path]` is the first bounded unit of the AGENT-MINI (Spec S4,
odd/tasks/faust-harness-major.md T4): a minimal, ISOLATED, NON-RESIDENT
companion surface that helps with faust install/config. It is a pure read of
the current manifest, served by `internal/agent/` (a pure function: the same
manifest always yields the same guidance, byte for byte):

- **Non-resident** (invariant 11): it prints and exits. It never starts a
daemon, never spawns a long-lived process, never writes into `.git/`, writes
no pidfile and no state-dir document. Its visual identity is an ASCII
"white ball with eyes" banner (`RenderBanner`): a constant ball body plus a
gadget dock that mounts one gadget per declared surface family (`hook`,
`procedure`, `budget`) and one `service:<name>` gadget per declared service;
a bare manifest mounts none (`gadgets: none declared`). The banner is a pure,
deterministic function of the validated manifest.
- **Derived, read-only** (invariant 9): the guidance is a function of the
validated manifest — the declared `services` it would set up (name, readiness,
cmd), the declared `hooks` surface (§10.9), the declared `procedures[]`
(§10.8), the declared `budgets` group, the short companion manifest/config it
would use (a deterministic YAML text naming the manifest and the declared
surfaces — never written anywhere), the read-only suggested-config fragment
(a YAML text the user could paste into their harness/agent config, naming the
declared surfaces and the companion config — never written anywhere), and the
next steps (`validate`, `plan`, plus `hooks emit` when hooks are declared and
`up <name>` per service).
- **Additive**: a manifest without any companion config still works — minimal
guidance, exit 0. Every list in the `--json` face is an empty array (never
null); the `budgets` key is omitted when the manifest declares none. No
existing command's output changes, no exit-code meaning changes (only the
existing six: 0 ok, 1 usage, 2 config_invalid, 3 not_found), and there is no
grant, capability or fingerprint interaction and no network call.
- **Two faces**: text prints the banner, the guidance blocks and the
suggested-config fragment; `--json` serves one
`faust/v1` envelope whose `data` carries `manifest`, `services[]`, `hooks[]`,
`procedures[]`, `budgets` (omitted when undeclared), `companion` (the
companion config, `config` included), `suggested_config` (always present,
never empty) and `steps[]`.

Idempotency: a pure read — two runs against the same manifest are
byte-identical and the repository tree never changes.

### 10.11 The declarative harness surface (harness-major T3)

The optional top-level `harness` surface (harness-major T3, Spec S3) is the
first bounded unit of the deterministic+probabilistic harness composition:
an ordered list of stages, each `{kind, gate?, stage?, when?}` — "faust
states, harness loads".

- **`kind`** (required): `deterministic` — references an existing
deterministic gate (`gate`: `guard`, `contract`, `grant`), evaluated
read-only to a verdict by the harness that loads the document; it does not
change guard behavior. Or `probabilistic` — declares an LLM stage
(`stage`: `llm`); DECLARED ONLY in this unit: jai_faust never executes it,
never calls a connector or an LLM (that is a later unit); the declaration
renders as a declaration.
- **`when`** (optional): reuses the existing trigger grammar restricted to
`task_match` | `always` (absent = unconditional; `check_failed` is not a
harness-stage condition).

The enums live in code (`manifest.HarnessStageKindOrder`,
`HarnessGateOrder`, `HarnessStageOrder`, `HarnessWhenOrder`) and the served
schema derives from them, so the schema cannot drift from the decoder: an
unknown stage kind, gate, stage or when is `invalid_enum`, exit 2; a missing
kind-specific reference is `missing_field`, exit 2; the other kind's member
does not belong to a stage (`decode_error`, exit 2); an unknown member under
a stage is `unknown_field`, exit 2 (strict decode like the rest of the
document). No exit-code meaning changes and no error code changes meaning:
the surface reuses the existing decode/enum codes.

Config/knowledge, never an activation surface: nothing executes (invariant
9), no capability, no fingerprint, no grant interaction, no exit-code
change, no spawn behavior. `show` and `session` carry the declared surface
additively: the `harness` key carries the stages in declaration order —
each `{kind, gate?, stage?, when?}`, the kind-specific reference and the
`when` riding only when declared — and is omitted when the manifest declares
none; `session` carries it from the nearest manifest only, like `budgets`
and `hooks` (it does not compose across `--parent`; the nearest-manifest
re-read is fail-closed, the R1-003 rule). In text mode `show` renders a
`harness:` section — one line per stage, `- <kind>: <ref>` with the `when`
annotation only when declared — and `session` renders one
`harness: <kind>:<ref>[ (when:<w>)], …` line. A manifest without `harness`
renders byte-identically everywhere: the key is absent, not empty.

### 10.12 The declarative ACP connector surface (harness-major T5)

The optional top-level `acp` surface (harness-major T5, Spec S5) is the first
bounded unit of the ACP (Agent Client Protocol) connector: a provider-agnostic
declaration of how a connector would speak ACP — the JSON-RPC editor↔agent
standard, protocol v1, versioned JSON Schema (L2). It DECLARES; it does not
connect.

- **Shape**: `{enabled?, endpoint?, protocol?, capabilities?, env_policy?}` — `enabled`
boolean, `endpoint` string, `protocol` string (documented default `"1"`,
`manifest.ACPDefaultProtocol`, when absent — the default is documented, never
materialized in the declaration faces), `capabilities` list of strings,
`env_policy` string — the environment-inheritance strategy of the stdio
connector child: `"inherit"` (the default; the byte-identical behavior of an
absent member) or `"minimal"` (the child receives ONLY `PATH` and `HOME`;
§10.16). Every member is optional; the surface itself is optional.
- **DECLARED ONLY at the surface**: the surface itself is config/knowledge —
  `show` and `session` render it and nothing else reads it at the declaration
  face. The EXECUTION half ships in §10.16 (`jai_faust acp connect`): one
  bounded JSON-RPC 2.0 exchange through the declared endpoint, gated by the
  `acp/<endpoint-hash>` machine grant. The declaration alone remains inert:
  declaring the surface creates no grant and enables nothing, and nothing
  executes without the grant (invariants 6-7, 9).
- **Strict decode** like the rest of the document: an unknown member under
`acp` is `unknown_field` (exit 2); a non-boolean `enabled`, a non-string
`endpoint`/`protocol`, a non-string `capabilities` entry or an `env_policy`
outside `"inherit"`/`"minimal"` is `decode_error` (exit 2). The section is
decoded by hand from the YAML node (like `boundaries`
and `hooks`): yaml.v3's struct decode is lenient where the contract is strict
(scalars coerce into strings, `"yes"` parses as a bool), so the node tags are
the authority. No exit-code meaning changes and no error code changes meaning:
the surface reuses the existing decode codes.
- **Faces**: `show` and `session` carry the declared surface additively: the
`acp` key carries the declared members only — an absent member is omitted,
never empty, and a declared `enabled: false` rides as `false` — and is omitted
when the manifest declares none; `session` carries it from the nearest manifest
only, like `budgets`, `hooks` and `harness` (it does not compose across
`--parent`; the nearest-manifest re-read is fail-closed, the R1-003 rule). In
text mode `show` renders an `acp:` section — one `key: value` line per
declared member — and `session` renders one
`acp: enabled=… endpoint=… protocol=… capabilities=…` line; the declaration
faces render `enabled`, `endpoint`, `protocol` and `capabilities`, while
`env_policy` rides the manifest and the capability fingerprint (§10.16). A
manifest without `acp` renders byte-identically everywhere: the key is absent,
not empty.

### 10.13 The declarative memory protocol surface (harness-major T6)

The optional top-level `memory` surface (harness-major T6, Spec S6) is the
first bounded unit of the configurable memory protocol: a user-configurable
memory protocol pointer — "especie de hermes" pointed at from the faust YAML
(L1). It DECLARES how a memory protocol would be reached; it does not read or
write memory.

- **Shape**: `{backend, endpoint?, scope?, ttl_seconds?}` — `backend` string
  required (e.g. `"engram"`, `"file"`, `"none"`; a free string, the
  documented examples are not a closed set), `endpoint` string, `scope`
  string, `ttl_seconds` integer. Every member except `backend` is optional;
  the surface itself is optional.
- **DECLARED ONLY at the surface**: the surface itself is config/knowledge —
  `show` and `session` render it and nothing else reads it. The EXECUTION
  half ships in §10.15 (`jai_faust memory put|get|list`): the `file` backend
  reads and writes memory through the declared endpoint, gated by the
  `memory/<backend>` machine grant. The declaration alone remains inert:
  declaring the surface creates no grant and enables nothing, and nothing
  executes without the grant (invariants 6-7, 9).
- **Strict decode** like the rest of the document: an unknown member under
  `memory` is `unknown_field` (exit 2); a `memory` surface without a `backend`
  is `missing_field` (exit 2); a non-string `backend`/`endpoint`/`scope` or a
  non-integer `ttl_seconds` is `decode_error` (exit 2). The section is decoded
  by hand from the YAML node (like `boundaries`, `hooks` and `acp`):
  yaml.v3's struct decode is lenient where the contract is strict (scalars
  coerce into strings), so the node tags are the authority. No exit-code
  meaning changes and no error code changes meaning: the surface reuses the
  existing decode codes.
- **Faces**: `show` and `session` carry the declared surface additively: the
  `memory` key carries the declared members only — an absent member is
  omitted, never empty — and is omitted when the manifest declares none;
  `session` carries it from the nearest manifest only, like `budgets`,
  `hooks`, `harness` and `acp` (it does not compose across `--parent`; the
  nearest-manifest re-read is fail-closed, the R1-003 rule). In text mode
  `show` renders a `memory:` section — one `key: value` line per declared
  member — and `session` renders one
  `memory: backend=… endpoint=… scope=… ttl_seconds=…` line. A manifest
  without `memory` renders byte-identically everywhere: the key is absent,
  not empty.

### 10.14 The restrict-only agent profile surface (U4)

The optional top-level `agent_profile` surface (U4 of
`odd/tasks/faust-next-units.md`, S3 of `odd/tasks/faust-backlog-sweep.md`)
is the declarative restriction profile a repository attaches to its agents:
the restrictions an agent working in this repo must respect ON TOP of the
manifest's own `boundaries`.

- **Shape**: `{deny_paths?, deny_commands?, deny_classes?, why?}` —
  `deny_paths` repo-relative globs (the same path semantics as
  `boundaries.deny_paths`), `deny_commands` command-token prefixes (the same
  lexical semantics as the `boundaries` deny side), `deny_classes` existing
  `boundaries.deny_classes` ids only, `why` documentation carried in `show`,
  never in matching (the same rule the boundary `why` follows). Every member
  is optional; the surface itself is optional.
- **RESTRICT-ONLY by construction**: the profile has NO allow members. It
  can only ADD restrictions on top of the manifest's own boundaries — it
  never removes, widens or lifts one. The composed view is monotonic: with
  the profile the restriction set is the boundaries plus the profile; without
  it, the boundaries alone.
- **A profile NEVER grants** (invariants 6-7): no capability, no fingerprint,
  no lockfile entry, no grant interaction, no spawn, no activation. It is
  declarative knowledge the harness loads and composes as ADDITIONAL
  restrictions; jai_faust renders it and nothing more — it never changes a
  guard verdict, never alters the resolved session rules, and never exits
  differently because of one (no new exit code, no new command; reads never
  execute).
- **Strict decode** like the rest of the document: an unknown member under
  `agent_profile` is `unknown_field` (exit 2); a non-mapping `agent_profile`,
  a non-list `deny_paths`/`deny_commands`/`deny_classes`, a non-string list
  entry or a non-string `why` is `decode_error` (exit 2); an unknown
  `deny_classes` id is `unknown_class` (exit 2 — the existing class
  validation is reused: a profile can use a class, never invent one). The
  section is decoded by hand from the YAML node (like `boundaries`, `hooks`,
  `acp` and `memory`): yaml.v3's struct decode is lenient where the contract
  is strict (scalars coerce into strings), so the node tags are the
  authority. No exit-code meaning changes and no error code changes meaning:
  the surface reuses the existing decode codes.
- **Faces**: `show` and `session` carry the declared surface additively: the
  `agent_profile` key carries the declared members only — an absent member
  is omitted, never empty — and is omitted when the manifest declares none
  or an empty surface; `session` carries it from the nearest manifest only,
  like `budgets`, `hooks`, `harness`, `acp` and `memory` (it does not
  compose across `--parent`; the nearest-manifest re-read is fail-closed,
  the R1-003 rule). In text mode `show` renders an `agent_profile:` section
  — one `key: value` line per declared member — and `session` renders one
  `agent_profile: deny_paths=… deny_commands=… deny_classes=… why=…` line.
  A manifest without `agent_profile` renders byte-identically everywhere:
  the key is absent, not empty.

### 10.15 The memory execution surface (E2)

`jai_faust memory put|get|list` (E2 of `odd/tasks/faust-execution-halves.md`,
S1+S3) is the first EXECUTION half of the declared `memory` surface (§10.13):
the surface stops being declaration-only knowledge and becomes a grant-gated
read/write command. It ships under the machine-grant trust model — the repo
requests, the machine grants (invariants 6-7).

- **Surface resolution**: the command reads the declared `memory` surface
  (`{backend, endpoint?, scope?, ttl_seconds?}`) from the validated manifest.
  No `memory` surface → exit 2 (config: no memory backend declared).
- **Backends shipped in v1**: `file` only (S3). Backend `none` is the
  documented no-op: every verb exits 0 with no I/O of any kind and no grant
  consulted. ANY other backend string → exit 2: the backend string is free
  (§10.13), but jai_faust only implements the backends it ships, and an
  unimplemented backend is a config error, never a silent success.
- **Grant gate**: the capability `memory/<backend>` is checked through the
  existing grant machinery before any storage I/O — the same fingerprint
  function (`suite.Fingerprint` over the canonical declared-surface document)
  and the same store the v5 `agents/<name>` / `jobs/<name>` capabilities use
  (the `launch` precedent). No matching grant → exit 5
  (capability_not_granted, or grant_expired) and NO file created. `--dry-run`
  needs no grant (the launch/up precedent). A changed declared member
  (endpoint, scope, ttl_seconds) changes the fingerprint and is refused until
  re-granted (fail-closed drift, the agents/<name> rule).
- **The `file` backend**: one record per key, stored as a small JSON document
  (key, value, advisory ttl_seconds). The store root is the declared
  `endpoint` when present, else `<state dir>/memory/` — the same machine
  state dir that carries index.json and audit.jsonl. Writes go through
  internal/atomicfs (temp + fsync + validate + rename, advisory lock per
  target — invariant 3): a failed write leaves the previous record
  byte-identical. Records are keyed by the sha256 of the key
  (collision-free, traversal-free); the original key rides inside the record.
- **Write-boundary exception** (recorded here, the only one): jai_faust
  writes memory ONLY through the declared backend endpoint; nothing else
  writes. The declared endpoint is the authorization for the write; faust
  never writes memory anywhere else, never into the repo tree, and never into
  another tool's files.
- **ttl is advisory**: `ttl_seconds` is stored with the record as data. It is
  NEVER a reaper — no daemon, no watcher, no background expiry (invariant
  11). An expired record is simply still there until it is overwritten.
- **Verbs and idempotency** (invariant 5):
  - `memory put <key> <value>` — write. Atomic; idempotent: the same put
    twice leaves byte-identical state and the second run exits 0 with
    `changed:false` (action `unchanged`). `--dry-run` performs no write and
    needs no grant (action `would_write`).
  - `memory get <key>` — read. `--json` serves the faust/v1 envelope with
    the record (key, value, backend, advisory ttl_seconds). Missing key →
    exit 3. `--dry-run` serves `would_read` (the key) and needs no grant:
    no grant check, no read, no audit event.
  - `memory list` — read. `--json` serves keys (sorted) + count. An empty
    store → exit 0 with an empty array, never null. `--dry-run` serves
    `would_read` ("list") and needs no grant: no grant check, no read, no
    audit event.
- **Exit codes** (the fixed six, §4.4): 0 ok (including the `none` no-op and
  the idempotent put), 1 usage, 2 config_invalid (no surface, unimplemented
  backend, invalid manifest, unusable grants file), 3 not_found (missing
  manifest, missing key), 4 external_failure (storage read/write failure),
  5 capability_not_granted / grant_expired. No new codes.
- **Granting**: `jai_faust grant --allow memory/<backend>` (the owner's act)
  grants the capability the gate checks — the grant paths resolve the memory
  capability through the same one function the gate uses, so they can never
  disagree on the fingerprint.
- **Audit (U6)**: every `memory put|get|list` invocation appends one
  `execution` event to the existing audit stream (§8.7) AFTER the verdict is
  decided — capability id, capability fingerprint, the real verdict and grant
  state, exit-5 refusals included. The memory value is never logged
  (fingerprint and ids only); an audit-write failure warns on stderr and
  never changes the verdict or exit code; `--dry-run` writes no event —
  put serves `would_write`, get/list serve `would_read`.

### 10.16 The acp execution surface (E1)

`jai_faust acp connect [--request <file>]` (E1 of
`odd/tasks/faust-execution-halves.md`, S2+S3) is the second EXECUTION half of
the declared `acp` surface (§10.12): the surface stops being declaration-only
knowledge and becomes a grant-gated, single bounded exchange command. It ships
under the machine-grant trust model — the repo requests, the machine grants
(invariants 6-7).

- **Surface resolution**: the command reads the declared `acp` surface
  (`{enabled?, endpoint?, protocol?, capabilities?, env_policy?}`) from the
  validated manifest. No `acp` surface → exit 2 (config: "no acp surface
  declared"). `enabled: false` → exit 2 (config: "acp surface disabled"). No
  `endpoint` → exit 2 (config: the v1 transports need one). An endpoint
  neither transport can serve → exit 2: a non-http(s) URL, or a `stdio://`
  endpoint the stdio transport cannot serve. The stdio refusal names the
  three distinct defects: the bare `stdio://` that declares no runnable
  command, the bare-name authority form whose command is not an absolute path
  (the 2026-12-22 identity decision — no PATH resolution at exec), and a
  malformed stdio endpoint (ambiguous authority+path, userinfo, fragment,
  unknown query member, undecodable query, empty arg). The refused states are
  exactly: absent,
  disabled, no endpoint, an endpoint neither transport can serve — and
  `suite.Resolve`, `acp.Resolvable` and the gate agree on them exactly (the
  S4 lockstep): no capability exists for a refused state, so the display
  faces never show a surface the gate would refuse.
- **Canonical stdio endpoint form**: a `stdio://` URL whose path is the
  command, an ABSOLUTE path, e.g. `stdio:///usr/bin/connector`, with the
  arguments carried as repeated percent-encoded `arg` query members in
  declaration order (`stdio:///<command>?arg=-c&arg=echo%20hi`). The command
  MUST be an absolute path (the 2026-12-22 identity decision, "La que lo
  solucione" for the PATH-shadowing advisory): the authority/bare-name form
  (`stdio://sh`, `stdio://sh?arg=-c`) resolves the command through PATH at
  exec time and is refused fail-closed with exit 2 and the distinct
  diagnostic "stdio endpoint must declare an absolute command path" — no
  PATH resolution at exec, ever. The absolute-path form is the only accepted
  form. The form is additive to the manifest schema: the endpoint is an
  opaque string everywhere else, so a manifest that declares no `stdio://`
  endpoint is byte-identical to before. A malformed stdio URL fails closed
  (both an authority and a path — ambiguous; userinfo; a fragment; an
  unknown query member, so a typo in `arg` never silently drops arguments; an
  undecodable query; an empty or value-less `arg` member — the same typo the
  unknown-member rule guards, since an empty argument is never a runnable
  argument) and is a refused state. The command is spawned as argv
  directly — no shell, no `sh -c` — and the endpoint string rides verbatim
  in the canonical capability document, so the fingerprint covers the
  command and every argument (fail-closed drift: changing an argument
  changes the fingerprint and needs a new grant).
- **Environment inheritance (`env_policy`, the 2026-12-22 decision)**: the
  additive `acp.env_policy` member pins the environment the stdio connector
  child receives — "Que se pueda configurar la estrategia de herencia por
  cualquier repo". `inherit` (the default; the byte-identical behavior of an
  absent member): the child inherits the parent environment exactly as
  before. `minimal`: the child receives ONLY `PATH` and `HOME`, nothing else
  from the parent environment. Only the two values decode; any other value
  is a decode_error (exit 2, fail-closed at decode), and a non-string member
  (the int `5`, the bool `true`) is a decode_error "must be a string" — the
  node tag is the authority, never a silent coercion. The member rides in
  the canonical capability document only when it is the non-default policy on
  a stdio endpoint: an absent member AND an explicit `inherit` both leave the
  document byte-identical to before the member existed (the preservation
  floor covers the explicit equivalent), so only `minimal` changes the
  `acp/<endpoint-hash>` fingerprint and needs a new grant (fail-closed
  drift); existing grants never stale on an absent or explicit-`inherit`
  member. The capability id stays endpoint-derived and stable across every
  `env_policy` value — the id carries no policy, the fingerprint does.
  `env_policy` applies to stdio connectors only: declaring it on an http(s)
  endpoint is refused fail-closed with exit 2 and the distinct diagnostic
  "env_policy applies to stdio connectors only" — it is never silently
  ignored (the exchange never runs) and never fingerprinted for http (the
  canonical document drops the member there). YAML plain-scalar trim
  semantics: an unquoted plain scalar trims its trailing whitespace, so
  `env_policy: minimal ` (a trailing space) still decodes to the valid value
  `minimal`; a quoted form preserves the space, so `env_policy: "minimal "`
  decodes to `"minimal "` — not one of the two values — and is refused as a
  decode_error.
- **Grant gate**: the capability `acp/<endpoint-hash>` is checked through the
  existing grant machinery before any network call and before any spawn —
  the same fingerprint function (`suite.Fingerprint` over the canonical
  declared-surface document, built by the one `suite.ACPDocument` function
  `suite.Resolve` also uses) and the same store the v5 `agents/<name>` /
  `jobs/<name>` and `memory/<backend>` capabilities use (the
  `launch`/`memory` precedent). The capability name is the first 16 hex
  chars of the sha256 of the declared endpoint: stable for a given
  endpoint, carrying no URL structure. No matching grant → exit 5
  (capability_not_granted, or grant_expired) and NO request sent and NO
  child started — the golden suite pins that the test server never receives
  a call and the connector child is never spawned. `--dry-run` needs no
  grant (the launch/up/memory precedent) and sends nothing, and spawns
  nothing. A changed declared member (endpoint, protocol, capabilities, or
  `env_policy` when it changes the document — `minimal` vs absent/`inherit`)
  — including a changed stdio command, argument or environment inheritance
  policy — changes the fingerprint and is refused until
  re-granted (fail-closed drift, the agents/<name> rule).
- **Transport v1 — HTTP and stdio, single bounded exchange (S3)**: both
  transports are hand-rolled JSON-RPC 2.0 clients (no new dependency; the
  dependency count stays at two), both ONE request and ONE response per
  invocation, bounded by a context timeout (`--timeout <s>`, default 10).
  There is no multi-turn session and no state carried between invocations.
  The **HTTP transport** is ONE POST with a single JSON-RPC request, ONE
  response read back (bounded at 1 MiB), over a connection the invocation
  owns — no child process of any kind. The **stdio transport** spawns the
  declared connector child (argv directly, its own process group — the
  command is an absolute path, never PATH-resolved), writes the ONE
  newline-delimited JSON-RPC 2.0 request to the child's stdin, reads the ONE
  response line from the child's stdout (bounded at 1 MiB), and reaps the
  child before returning. The child's environment follows the declared
  `env_policy`: `inherit` (the default) inherits the parent environment;
  `minimal` gives the child ONLY `PATH` and `HOME`. **Child lifecycle (invariant 11: no
  daemon, nothing resident)**: the child exists only for the duration of
  the invocation — its process group is killed (SIGKILL) and it is reaped
  when the invocation ends, on every outcome (success, timeout, protocol
  error, spawn death), so a connector that forked a background descendant
  inside its group leaves nothing resident: the success path kills the
  group exactly like the timeout path. The invocation itself does the reaping
  — there is no SIGKILL waiter, no detached child and no resident process
  after exit — and the reap is bounded: it kills the group, then waits for
  the child's `Wait` with a short deadline (`reapDeadline` = 3 seconds,
  `internal/acp/acp.go`) and proceeds regardless, so a descendant that
  escaped the process group (`setsid`) and keeps the stderr pipe open cannot
  hang the invocation. The bound is a block-prevention guarantee, not a kill
  guarantee. On top of the group kill, the reap CONTAINS the child's
  descendants (unix): ONE process-tree snapshot (a single `ps -axo pid=,ppid=`
  invocation — no daemon, nothing resident), a BFS of the descendant set over
  the ppid tree (the walk follows the ppid chain, not the process group, so a
  descendant that escaped the group with `setsid()` — and one that is not a
  direct child — is found too), SIGTERM to the descendants, the group kill of
  the child, the bounded reap, SIGKILL on the descendants that survived, then
  a verification re-snapshot (bounded) that no descendant of the original
  child survives; the outcome is reported by `acp.ContainmentOutcome`
  (`ExchangeStdioWithContainment`). This containment NARROWS, but does not
  close, the setsid escape: the residual race is a descendant that
  double-forks and reparents to init BETWEEN the snapshot and the kill — it
  leaves the ppid chain and is not found, and CAN still survive the
  invocation. On non-unix platforms no descendant containment runs: the reap
  keeps the process-group kill and bounded reap only, and the outcome reports
  `supported: false` with the limitation — never a silent no-op claim. Full
  containment would need an OS sandbox (seatbelt/sandbox-exec/cgroup); it
  remains a separate human decision — pursuing it would require a SPEC
  revision — SPEC changes go through a SPEC-revision feature document under
  `odd/tasks/` plus explicit human approval, following the faust skill stage
  order (as `odd/tasks/faust-spec-revision-execution.md` did).
  The child's stderr
  never rides the JSON-RPC stream: it is discarded, so the protocol stream
  is stdout only. The timeout rule: the `--timeout` context deadline bounds
  the whole exchange — a child that never answers is killed with its
  process group and the invocation exits 4 `acp_timeout`; nothing is
  resident afterwards.
- **Request body**: `--request <file>` supplies the JSON-RPC payload — a JSON
  document `{method, params?, id?}`; `method` is required, `id` defaults to 1.
  A missing file is exit 3; an unreadable, malformed or method-less document
  is exit 2 (refused before the grant gate, never sent). Without `--request`
  the documented default request is sent: a minimal ACP v1 `initialize`
  announcing `protocolVersion: 1` with empty client capabilities — the v1
  transport speaks ACP protocol v1, so the default always announces
  protocolVersion 1; the declared `protocol` member identifies the surface
  (it rides in the capability document and the envelope data) and `--request`
  replaces the whole payload. The request is forwarded identically over both
  transports: one JSON-RPC 2.0 request line, the default `initialize` or the
  `--request` payload.
- **Response**: the response is validated as JSON-RPC 2.0 and wrapped into a
  `faust/v1` envelope on stdout (`--json` face: `data.endpoint`,
  `data.protocol` (the declared protocol, or the documented default `"1"`),
  `data.method`, `data.request` (the exact request sent), `data.response`
  (the exact response received), `data.action: "exchanged"`). The text face
  prints a compact one-line summary. `--dry-run` serves the same shape with
  `data.action: "would_connect"`, `data.dry_run: true` and no `data.response`.
- **Failure modes** (all exit 4, each with a named error code served by the
  envelope registry): endpoint unreachable → `acp_unreachable` (retryable
  while transient) — for the stdio transport a spawn failure (the command
  cannot be started) and a child that exits without answering are also
  `acp_unreachable`; the context timeout fires → `acp_timeout` (retryable
  while transient); a response that is not JSON-RPC 2.0 (non-JSON body or
  line, wrong `jsonrpc` version, neither result nor error, over the 1 MiB
  bound) → `acp_protocol_error`; a well-formed JSON-RPC response carrying an
  error object → `acp_rpc_error` (the message names the RPC error code and
  message, `error.details.rpc_code` carries the code). No new exit code:
  every failure is exit 4 (external_failure) with the named code.
- **Exit codes** (the fixed six, §4.4): 0 ok, 1 usage (missing/unknown verb,
  wrong arity, invalid `--timeout`), 2 config_invalid (no surface, disabled,
  no endpoint, an endpoint neither transport can serve — a non-http(s) URL or
  a stdio endpoint that does not declare an absolute command path (bare-name
  authority form, no command, or malformed) — `env_policy` declared on an
  http(s) endpoint, invalid manifest, unusable
  grants file, malformed `--request` document), 3 not_found (missing
  manifest, missing `--request` file), 4 external_failure (the named
  transport failures above), 5 capability_not_granted / grant_expired. No
  new codes.
- **Display-gap closure**: `suite.Resolve` emits BOTH execution capabilities —
  `memory/<backend>` (§10.15) and `acp/<endpoint-hash>` — in the capability
  lists consumed by `plan`, `suite plan`, `mcp --list` and `session`, so the
  gate/grant capability and the displayed capability are the same identity.
  An unusable surface (absent, `none` no-op backend, disabled acp, acp
  without endpoint, acp with an endpoint neither transport can serve) emits
  nothing. The grant command paths
  (`--allow`/`--all`/`--add`/`--propose`) resolve the execution capabilities
  through the same one functions the gate uses (`withMemoryCapability` /
  `withAcpCapability`, idempotent over what `suite.Resolve` emits), so they
  can never disagree on the fingerprint.
- **Granting**: `jai_faust grant --allow acp/<endpoint-hash>` (the owner's
  act) grants the capability the gate checks.
- **Audit (U6)**: every `acp connect` invocation appends one `execution`
  event to the existing audit stream (§8.7) AFTER the verdict is decided —
  capability id, capability fingerprint, the real verdict and grant state,
  exit-5 refusals included. The request/response bodies are never logged
  (fingerprint and ids only); an audit-write failure warns on stderr and
  never changes the verdict or exit code; `--dry-run` writes no event.

### 10.17 The configurable audit policy and the hash chain (audit priority 3)

Two additive surfaces on the audit log (§8.7), both backward-compatible: a
manifest without either behaves byte-identically everywhere.

**`audit.policy`** — the optional top-level member `audit: {policy}` with the
two documented values (`manifest.AuditPolicyOrder`; an outside value is
`invalid_enum`, exit 2, fail-closed at decode; an unknown member under
`audit` is `unknown_field`, exit 2):

- `fail_open` — the DEFAULT, byte-identical to an absent section: an
  audit-write failure warns on stderr and never changes a verdict or its
  exit code (the current behavior, §8.7).
- `fail_closed` — an audit-write failure aborts the operation and exits **4**
  (`external_failure`): the six-code contract (§4.4) already assigns 4 to a
  failed invoked operation, and the audit write is failed I/O on the machine
  state dir. No new exit code, no new envelope code (invariant 2). On the
  pre-tool verdict paths the audit event is written BEFORE the verdict is
  served, so the abort leaves no verdict on stdout; on the execution
  surfaces (`launch`, `memory put|get|list`, `acp connect`) the verdict
  envelope is served first (the event records the real verdict, U6) and the
  exit code becomes 4.

**The hash chain** — every audit event (both kinds, the same stream) carries,
as a TAIL field (`prev_sha256`, `omitempty`), the sha256 of the previous
event's serialized form — the exact JSON line bytes as written, without the
trailing newline. An external reader recomputes the digest per line and
detects a tampered, removed or reordered event (`audit.VerifyChain` /
`audit.ChainDigest`). The chain is strictly additive: events without the
field (logs written before the chain existed) remain valid; the first event
of a fresh log carries no prev; the chain continues across rotations (the
prev is taken from the last line of the live file BEFORE the rotation, so the
first event of a new generation links to the last event of the previous one).
The wire order of every pre-existing field is unchanged — the tail field
appends at the end only. The `audit show` command (§8.7) is the supported
reader: it verifies the chain over the full sequence (the rotated
generations in chain order, then the live file) and serves the result —
`valid`, `verified` count, `broken_at` — in its payload.

---

## 11. Considered, deferred and not adopted

Closed decisions, recorded once so they are not re-litigated:

- **`detect` auto-inference of boundaries** — deferred in an earlier revision,
  now shipped as a read-only draft surface: it emits `inferred` candidates
  with evidence, and no code path from `detect` reaches a write (§4.3, §4.6).
  Inferred candidates become policy only by a human editing the committed
  manifest.
- **Tool calls inside jai_faust and an executable Taskfile/MCP-tool surface**
  — deferred: `jai_faust.yml` stays data, and `mcp --serve` still mutates
  nothing. An executable task/tool surface is deferred until a SPEC revision
  defines its grant, drift and "serve mutates nothing" contract.
- **MCP gateway as a jai_faust feature** — rejected: every existing gateway is
  a resident process; aggregation requires state. jai_faust stays the
  fingerprint-and-spawn boundary.
- **Sandboxing / execution isolation inside jai_faust** — rejected: belongs to
  the host/harness.
- **Environment/toolchain provisioning** — rejected: jai_faust declares,
  devcontainer/mise/Nix provision.
- **Generated prose docs** — rejected: rot evidence. Hand-written SPEC and
  skill, or nothing.
- **Per-repository grant scope** — rejected: per-capability scope is strictly
  better.
- **Grant expiry by time** — first rejected, then revisited: expiry now exists
  as a static check at consumption (`grant_expired`, exit 5), with no daemon
  and no auto-renewal.
- **`commands.covered_files`, `commands.detached`, NDJSON streaming,
  `--fields` projection** — deferred: current outputs are small.

---

## 12. Measurement

Any flow that runs a real agent against a repo is a measurement, and a
measurement without its instrument is not a result. This section is a pointer;
the committed record is `bench/results.md`.

### 12.1 Method

A *flow* is one bounded, reproducible task an agent performs in a repository.
Each flow runs twice against the same candidate repo, the same model and the
same effort budget: a **contract arm** (`jai_faust.yml` plus the AGENTS.md
block) and a **prose-only baseline** (the README and whatever prose the repo
already ships). Run order alternates between arms to cancel within-session
learning effects, and the token and wall-clock budget is held identical in both
arms.

### 12.2 Identity: model, harness, n

**Model**: `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp`, served locally by
OMLX on loopback, no API key, zero cost — never substitute a model for a run
without recording it (two runs with different models are two experiments).
**Harness**: `pi 1.8.0` through `bench/wrapper`, which translates the
`--mode json` stream into `run.json`, `commands.jsonl`, `touched.txt`,
`read.txt` and the final assistant message. **Binary**: `--jai_faust-bin
<path>` from a build of this tree, identical for both arms; the agent works in
a disposable copy with no `jai_faust` on `PATH`. **n**: recorded per flow in
`bench/results.md` (n=6 per arm for the published flows), one run per cell,
arms alternating.

### 12.3 The committed record

`bench/results.md` is the committed evidence: one section per flow
(`cold-build-test`, `services-up-status`, `stale-suite-attribution`,
`route-discovery`, `skill-entry`, `land-and-consume`, `provision-agent`), each
naming its model, harness and n, with the per-check tables. The artifact trees
under `bench/runs*/` are gitignored and disposable; the tables are the record.

### 12.4 Anti-gaming

No metric is ever a target: a flow whose judge score can be raised by prose
alone — with the deterministic checks unchanged — is dropped. Arms are never
compared across different models or harness versions; a score without its
model and harness version is not a score.

### 12.5 Non-goals

Not CI and not a merge gate. Not a leaderboard. No LLM judge ever reviews
unreviewed diffs; judges score artifacts after the fact, never gate anything.
No new binary dependency and no benchmark hook inside `jai_faust` itself: the
runner is external, and the binary stays a contract tool.

### 12.6 Decision rule

A shipped capability is not "contributing" until at least one flow shows the
contract arm **no worse on every deterministic check and better on cost or
judge scores** than the prose baseline. The opposite result is not a footnote:
it becomes a SPEC revision of the capability's rationale, or the capability is
removed. Measured belief or no belief.

### 12.7 Diagnosing a run

In this order, because each one first looked like something else: wrapper
(`prompt.md` beside the built executable); model binding (`run.json.model` and
the child's argv must come from one value); readiness (sample while the run
happens, never after it); declared commands (composed commands, carrier lines
and supervisor forms are valid evidence); boundaries (a path declared only in
prose is not declared); cost (tokens and wall clock come from the run record,
never an estimate); attribution (a check that fails after the agent edited must
be compared against the tree the agent was handed). A flow that moves the
published numbers of another flow is not a new flow: add a fixture pair rather
than editing a measured one. When the instrument changes, re-score what you
already collected.

---

## 13. Architecture principles

The six principles below are irrenunciable: they are the positioning of the
standard, not preferences, and a change to any of them is a SPEC revision,
never an implementation detail.

1. **Runtime agnostic** — Faust belongs to no harness.
2. **Provider agnostic** — no model provider is mandatory.
3. **Dependency minimalism** — the core is self-contained and light (zero
   architectural dependency on external products; carefully chosen technical
   libraries are allowed; §6.2 records the exact dependency count and the rule
   for adding one).
4. **Protocol first** — integrations happen through public interfaces, not
   mandatory adapters maintained by Faust.
5. **Declarative composition** — any Faust agent/config can join another Faust
   composition via explicit verifiable references.
6. **No integration treadmill** — Faust assumes no obligation to track every
   external product.

### 13.1 The three layers

The architecture has three layers, and each one has exactly one job:

- **SPEC** — the standard: this document, the manifest schema (§3), the
  exit-code and error-code registries (§4.4, §4.5) and the public interfaces.
  The standard is what consumers program against.
- **CORE** — the reference implementation: the `jai_faust` binary that
  implements the standard. One implementation, not the definition of the
  standard.
- **INTERFACES** — the public protocols: the CLI, the `faust/v1` JSON
  envelope (§4.2), the MCP server, the ACP connector surface (§10.12, §10.16)
  and the served schema (`jai_faust schema --json`). The interfaces are the
  integration surface.

The direction of integration is fixed: **consumers integrate with Faust, not
the reverse.** Faust serves public interfaces and never bends them into a
consumer's private format, never maintains a mandatory adapter for a specific
harness or provider, and never tracks an external product's release cadence.
A consumer that wants to use Faust meets Faust at a public interface; Faust
never reaches into a consumer.

### 13.2 Native runtime (decision)

The 2026-12-22 re-evaluation left one open item: whether Faust should build an
optional native mini-runtime — a `run` face that invokes a model. It is NOT
built. This subsection records that as an explicit decision (a scope
boundary), not an omission, so the item is closed and not re-litigated (§11):

1. **Faust does not ship a model-calling runtime.** This follows from the
   runtime-agnostic principle (principle 1, §13) and the standing invariants:
   reads never execute (invariant 9) and nothing stays resident (invariant
   11). A native `run` that invoked a model would contradict both — it would
   make Faust a runtime member of the layer it refuses to belong to, and would
   put a model call inside a binary whose job is to state the contract. The
   mini-runtime remains optional and is not the goal of the standard: the
   standard is the contract and its public interfaces (§13.1, §15), and a
   consumer that wants model execution brings its own harness and provider.
2. **The resolve / inspect / validate faces already exist.** The re-evaluation
   sketched an `agent validate|resolve|inspect` group. Those faces are already
   served by existing commands (§4.3, §15): `validate` validates the manifest
   and serves its violations; `show` serves the effective composed config —
   composition included (§14, composition scope) — with its validation; and
   `session` serves the resolved session document over the `session/` layer
   (§10.6-10.7). No new resolver is needed for them: the resolver behind
   `show`/`session` is the single resolution path, and every face emits the
   effective composed config through the `faust/v1` envelope (§4.2).
3. **A future `agent` command group must be a thin alias.** If an `agent`
   command group with resolve/inspect/validate faces is ever added, it must be
   a THIN ALIAS over `show`/`session` — the same resolver, the same faces, the
   same envelope — not a new resolution path, and it must not introduce
   agent-name resolution semantics that do not exist today. The existing
   `agent` command (§10.10) is a companion guidance surface, not a resolution
   path. Such a group is deferred, not planned.

---

## 14. Capability semantics

A capability is not a single boolean: it passes through six states, and each
state is a distinct claim. The rule that governs every surface in this SPEC:
**faust must never claim a state it does not provide.** A surface that renders
a capability states exactly which state it serves; a consumer that acts on a
capability knows which states faust guarantees and which states it owns.

The six states, in the order a capability passes through them:

| State | Meaning |
|---|---|
| `declared` | present in a manifest. |
| `resolved` | composition+inheritance resolved to an effective config. |
| `authorized` | a grant permits it. |
| `exposed` | surfaced on a public interface: CLI, JSON, MCP, ACP, schema. |
| `applied` | actually enforced or executed by a consumer. |
| `verified` | observed evidence: audit, receipt. |

**Composition scope — nearest manifest only (decision).** `composition.refs`
(§13 principle 5) are resolved for the NEAREST manifest only: the resolution
chain starts at the nearest manifest and follows its refs transitively, and
the composed effective manifest is what the `resolved` state serves. A parent
manifest's own `composition.refs` are intentionally NOT resolved and NOT
composed into the child's effective config. This is a decision, not an
omission: the parent manifest is the monorepo directory-walk mechanism
(`--parent`, §10.6), a different axis from explicit Faust→Faust composition
via `composition.refs`; composing a parent's refs into a child would
double-apply inherited contracts and surprise the reader, so nearest-only is
the deliberate rule.

### 14.1 What faust provides today

- **declared / resolved / authorized / exposed** — faust provides all four
  for everything it serves: the manifest declares, the resolver composes and
  inherits, the grant store authorizes, and the public interfaces expose.
- **applied** — faust provides `applied` ONLY for the guard when faust is the
  PDP (the verdict it serves, exit 5 on deny) and for the audit append. Every
  other `applied` claim belongs to a consumer: the harness enforces the
  verdict, the host enforces the limits.
- **budgets and other declared limits** — `budgets` (§3.3) and the other
  declared limits are declared+exposed but NOT applied by faust: a consumer
  applies them. The manifest contract already states this ("faust states,
  harness loads").

This distinction is a property of the standard, not a gap: faust is the PDP
and the reference implementation of the standard, not the enforcement point
(§8.1). A capability faust does not apply is not a capability faust fails to
deliver — applying it is the consumer's state by construction.

---

## 15. Public interfaces

§13.1 names the INTERFACES layer: the public protocols through which consumers
integrate with Faust. This section states that layer as one versioned contract,
grouped by consumer. Every interface below is part of the standard — not an
implementation detail of the reference binary — and every one is bounded by the
invariants of §9: reads never execute (invariant 9), nothing stays resident
(invariant 11), the repo requests and the machine grants (invariants 6-7).
The compatibility rule that governs all of them is §15.6.

### 15.1 CLI + JSON envelopes

The `jai_faust` command tree (§4.3) and the `faust/v1` JSON envelope (§4.2)
are the primary interface: every read command serves exactly one JSON document
on stdout with the fixed envelope shape — every member always present, success
or failure — and the exit-code contract (§4.4) is the machine-readable
outcome: 0 ok, 1 usage, 2 invalid config, 3 not found, 4 external failure,
5 capability not granted. A consumer that can run a command and read stdout
consumes the whole standard through this interface. Bounds: reads never
execute (§4.3 class column, invariant 9); every write accepts `--dry-run` and
is atomic (temp + validate + rename, §4.7); no daemon, nothing resident
(invariant 11). **Stability: stable** — shipped since v1.0.0, meaning fixed
inside the major version (§4.4, invariant 2), and the envelope is tested on
every read command including failure paths.

### 15.2 Served schemas

`jai_faust schema --json` serves the contract itself: the command tree, the
exit-code and error-code registries, the manifest JSON Schema
(`manifest_schema`), the receipt schema (`receipt_schema`) and
`contract_generation` — the computed identifier binding the served contract to
the binary that serves it. A consumer programs against the served schema,
never against a copy. Bounds: a pure read — reads no manifest, spawns nothing,
writes nothing, byte-identical on repeat (§4.3). **Stability: stable** — the
served document is the contract (§13.1) and its shape is pinned by the served
registries themselves.

### 15.3 MCP tools and resources

`jai_faust mcp --serve` is a long-lived stdio MCP server exposing exactly the
granted capabilities: one tool per granted capability (sanitized capability
id), and a tool call for an ungranted capability returns an MCP error rather
than spawning it. When at least one skills capability is granted the server
declares the MCP Skills extension (`io.modelcontextprotocol/skills`) and
serves `skills/list` and `skills/get` over granted skills only, plus one
`skill://` resource per granted skill. The `guard_verdict` tool serves the
pre-tool verdict read-only: exactly one of `command` or `path` in, the
decision and the violated rule out — it never executes the judged line. Bounds:
the server exposes only what the machine has granted (invariants 6-7); it
spawns nothing for an ungranted capability; `guard_verdict` is a read (§4.3,
invariant 9). **Stability: the capability tools and the Skills extension are
stable** (shipped since v1.0.0, present in the published v1.5.0);
**`guard_verdict` is experimental** (added after v1.5.0, main-only).

### 15.4 ACP connectors

`jai_faust acp connect` (§10.16) is the ACP connector interface: one bounded
JSON-RPC 2.0 exchange per invocation against the declared `acp` endpoint, the
response wrapped into the `faust/v1` envelope. Two transports: http (ONE POST,
ONE response read back bounded at 1 MiB, no child process of any kind) and
`stdio://` (spawns the declared connector child — absolute command path only —
writes the ONE request, reads the ONE response, reaps the child before
returning). Bounds: grant-gated under `acp/<endpoint-hash>` — without a
matching grant no request is sent and no child is started (exit 5); ONE
request and ONE response per invocation, no multi-turn session, no state
between invocations, nothing resident (invariant 11). **Stability: the http
transport is stable** (shipped in v1.5.0); **the stdio transport and
`env_policy` are experimental** (main-only, not in the published v1.5.0
binary).

### 15.5 Events / audit stream

The machine audit log (§8.7) is an interface consumers can read: an
append-only JSONL stream in the machine state dir carrying pre-tool verdict
events and execution events, each event hash-chained by the additive
`prev_sha256` tail field (§10.17) so an external reader can detect a tampered,
removed or reordered event. `audit show` is the supported reader: it verifies
the chain over the full sequence (the rotated generations included, in chain
order) and serves the events plus the chain result — `valid`, `verified`
count, `broken_at` — as one `faust/v1` document. Bounds: the log is
observability, never a gate — fail-open by default (§10.17 `audit.policy`),
the command text is never logged (only its sha256 fingerprint), rotation is
deterministic and on-write (no daemon, invariant 11), and `audit show` is an
observational read: writes nothing, spawns nothing. **Stability: the audit log
itself is stable** (shipped in v1.5.0); **the hash chain, `audit.policy` and
`audit show` are experimental** (added after v1.5.0, main-only).

### 15.6 Versioning and compatibility

The interface layer is a versioned contract, and the rule is explicit:
**within a major version the interface layer is additive-only.** New commands,
new flags, new envelope members, new tools, new resources, new event fields
and new error codes may be added; new struct members carry `omitempty` so an
undeclared manifest's output stays byte-identical. Any breaking change —
removal or rename of an existing member, tool, resource, field or exit code,
or a semantic change of an existing one — requires a new major version and a
SPEC revision first (§9: breaking an invariant is a breaking change to the
contract and requires an explicit SPEC revision first). The exit-code contract
is the strictest case: codes 0-5 never change meaning inside a major version
and no code is ever added inside 0-5 (§4.4).

The stability markings above are honest as of the shipped tree: **stable**
means the member ships in the published release line (v1.5.0) and is pinned by
tests; **experimental** means it ships on `main` only and has not yet proven a
full release cycle. The additive-only rule binds experimental members too —
they are never removed or reinterpreted inside a major version — but a consumer
that needs a guarantee waits for the next major release.