# SECURITY

## Purpose

`jai_faust` states what exists in a repository and whether the machine has
granted it. It is a contract and a verdict server — not a loader, not a
sandbox, not an enforcement engine. The harness wires the gate
(`jai_faust guard --stage pre-tool` reads one command line from stdin and
serves a verdict); `jai_faust` serves the verdict only and never wraps,
spawns or kills the judged process.

In positioning terms, `jai_faust` is **contract-based capability governance
and pre-execution policy enforcement**: the trust layer between a repository
and an agent harness. The repo requests, the machine grants, and guard judges
every command line before it runs.

In policy terms, `jai_faust` is a **policy decision point (PDP)**: the harness
is the **enforcement point (PEP)**. A PDP that the PEP ignores enforces
nothing — see *What guard is NOT* below.

## Trust model

Two trust spaces, deliberately separated:

- **The repo requests.** `jai_faust.yml` (committed) and `faust.lock` declare
  capabilities, boundaries and checks. A cloned repo is untrusted input: its
  declarations are data, never authority.
- **The machine grants.** `~/.config/jai_faust/grants.yml` (or `$FAUST_GRANTS`)
  is machine-owned, uncommitted, and must be mode `0600` — a wrong mode is a
  hard error (exit 2), never a silent fallback.
- **Prompts are data, not authority.** `prompts[]` in `jai_faust.yml` is
  repository-declared content: untrusted input like every other repo
  declaration, never authority. A harness consuming `session`, or an agent
  launched by jai_faust, must treat selected prompts as lower-trust context
  and never auto-elevate them to system-level or maximum-authority
  instructions. Grants and guard remain the only authorization source. The
  core does not reinterpret, filter or sanitize prompt text — this separation
  is the integrator's responsibility.

Grants are keyed by capability **fingerprint**: `sha256:` over the canonical
JSON of the capability document (`internal/suite/suite.go`). A fingerprint
mismatch means the grant does not match what the repo declares: exit 5, no
spawn. A repo can never grant itself; nothing auto-enables on `clone`, `scan`
or `validate`.

Expiry is a static check at consumption: an expired grant exits 5 with
`grant_expired` on the next touch. There is no daemon and no auto-renewal.
Revocation is removing the grant. `short` is a primary key: renaming it marks
existing grants stale (`short_changed`, via `jai_faust edit --force`) — never
silent retargeting.

## Guard model

The guard is a **lexical gate**. It judges command lines lexically; it does
not parse shell. There is no shell parser in the dependency tree — the binary
carries at most two direct dependencies (`go.mod`).

**Fail-closed.** Constructs the gate cannot judge lexically are denied with a
named `unjudgeable_*` rule, never allowed: command substitution, backticks,
process substitution, heredocs, `$VAR` in path position, `eval`, `sudo`,
`xargs`, `find -exec`, an escaped quote inside a quoted run
(`unjudgeable_escaped_quote`), and a carrier nested beyond the depth-1 unwrap
(`unjudgeable_nested_carrier`). Unknown never looks clean.

**Carriers.** `sh`/`bash -c` (and `-lc`), `zsh -c`/`dash -c`/`ksh -c`/`fish -c`,
`python3 -c`, `node -e`, and wrapper prefixes (`env`, `env VAR=x`, `nice`,
`time`, `exec`, `command`) unwrap at depth 1 and are judged. Chained segments
(`&&`, `||`, `;`, `|`) split strictest-wins. Redirect targets are judged as
writes. An interpreter outside the carrier table is judged as written — a
declared miss, not a silent pass.

**Always-blocked tier.** A hardcoded list in `internal/guard/always_blocked.go`
— force-push, `git reset --hard`, forced `git clean`, branch deletion,
recursive `rm` on home/repo-root/fs-root targets, jai_faust trust surfaces
(including the running binary), and the repository `.git` directory — denies
with rule `always_blocked` before any manifest boundary is consulted. No
manifest, grant or flag lifts it; the tier is not in `jai_faust.yml`, not in
the machine config, and not in `grants.yml`, so it cannot be edited through
the very surfaces it protects.

## What guard is NOT

- Not a shell parser: it never executes the judged command, and it does not
  resolve what a shell would resolve.
- Not a sandbox: it confines nothing at runtime — no runtime isolation
  exists at any tier, and the harness is the only enforcement point.
- Not a runtime monitor: it judges one command line at a time.

Enforcement depends entirely on the harness actually routing commands through
the gate. A harness that ignores the verdict gets no protection.

## Harness enforcement contract (the PEP side)

The guard is the PDP; the harness is the PEP, and enforcement exists only
when the PEP acts on every verdict — including the failure paths. An
integration must therefore:

- treat a guard error, a non-zero exit, unreadable input or a timeout as
  **DENY** — fail closed;
- never fall back to allow when the verdict cannot be obtained or parsed;
- never retry around the verdict to fish for a different answer.

This documents the PEP half of the PDP/PEP split; it changes nothing in
guard's evaluator or exit codes. A harness that ignores the verdict, or that
treats a failure to reach it as permission, gets no protection.

## ACP stdio connector risk model

`jai_faust acp connect` performs one bounded JSON-RPC 2.0 exchange. Over the
HTTP transport it is one POST with no child process of any kind. Over the
stdio transport — on `main` after the v1.5.0 release, NOT in the published
v1.5.0 binary — it spawns the declared connector child for the single
exchange. The risk model of that spawn:

- **Absolute-path-only command.** The stdio endpoint must declare an absolute
  command path (`stdio:///<command>`); the bare-name authority form
  (`stdio://<command>`) is refused fail-closed with exit 2 — no PATH
  resolution at exec, ever. The command is spawned as argv directly: no
  shell, no `sh -c`. The endpoint string rides verbatim in the canonical
  capability document, so the grant fingerprint covers the command and every
  argument (changing either needs a new grant).
- **Environment exposure (`env_policy`).** `minimal` gives the child ONLY
  `PATH` and `HOME` — nothing else from the parent environment; `inherit`
  (the default) passes the parent environment through. `minimal` reduces
  environment exposure; it is not a sandbox. Operator guidance: prefer
  `minimal` whenever the connector works with it; reserve `inherit` for
  connectors that truly need the full parent environment. `env_policy`
  applies to stdio connectors only: declaring it on an http(s) endpoint is
  refused fail-closed with exit 2 ("env_policy applies to stdio connectors
  only — remove acp.env_policy or declare a stdio endpoint") — never
  silently ignored, and the exchange never runs. Like the stdio transport,
  `env_policy` is main-only and is not in the published v1.5.0 binary.
- **Process-group kill and bounded reap.** The child runs in its own process
  group. On every outcome — success, timeout, protocol error or spawn death —
  the invocation kills the group (SIGKILL) and reaps the child, with a
  bounded wait (`reapDeadline` = 3 seconds, `internal/acp/acp.go`) so the
  invocation never blocks indefinitely. Nothing started inside the child's
  own process group stays resident.
- **Descendant containment (narrows, does not close, the `setsid()` escape).**
  At the same reap point, on unix, the invocation takes ONE process-tree
  snapshot (a single `ps -axo pid=,ppid=` invocation — no daemon, nothing
  resident), BFS's the descendant set of the connector child over the ppid
  tree — the walk follows the ppid chain, not the process group, so a
  descendant that escaped the group with `setsid()`, and one that is not a
  direct child, are found too — terminates the descendants (SIGTERM, then
  SIGKILL on the survivors after the child's group kill and bounded reap),
  and re-snapshots (bounded) to verify that no descendant of the original
  child survives (`acp.ContainmentOutcome`, reported by
  `ExchangeStdioWithContainment`). This containment NARROWS the `setsid()`
  escape but does NOT close it. The residual race: a descendant that
  double-forks and reparents to init BETWEEN the snapshot and the kill leaves
  the ppid chain and is not found — it CAN still survive the invocation. On
  non-unix platforms no descendant containment runs: the reap keeps the
  process-group kill and bounded reap only, and the outcome reports
  `supported: false` with the limitation — never a silent no-op claim. Full
  containment would need an OS sandbox (seatbelt/sandbox-exec/cgroup); that
  remains a separate human decision, and no runtime isolation exists today
  (see *What guard is NOT*).
## Audit log guarantees

The audit log is observability, never a gate — but it is the run-receipt of
every grant-gated execution invocation, so its guarantees and its limits are
stated here once, for all of them.

- **One event per invocation, appended after the verdict.** Every
  grant-gated execution invocation (`launch`, `memory put|get|list`,
  `acp connect`) appends one event to the append-only JSONL audit log
  (`audit.jsonl`) in the machine state dir, after the verdict is decided —
  including exit-5 refusals (capability id + fingerprint + verdict).
- **Fail-open by default, configurable per manifest.** Under the default
  policy (`fail_open`) a failed audit write warns on stderr and never
  changes the verdict or exit code. The `audit.policy` manifest member can
  flip this: `fail_closed` aborts the operation on a failed audit write and
  exits 4 (`external_failure`) — no new exit code.
- **Additive hash chain, still not tamper-resistant.** Every event carries a
  tail field (`prev_sha256`) — the sha256 of the previous event's
  serialized line — so an external reader can detect tampering with existing
  lines (`VerifyChain`). The chain is strictly additive: events written
  before it existed remain valid. It is NOT tamper-resistant: it is a plain
  file with no signature — anyone who can write the state dir can rewrite or
  delete the whole log and recompute the chain.
- **Rotation and privacy.** The log rotates (1 MiB per generation, 5
  generations kept). It records capability ids and fingerprints, never raw
  values, request bodies or memory contents.

## Threat model

Defends against:

- a cloned repo granting itself capabilities (repo requests / machine grants
  split; nothing auto-enables);
- silent activation of services, agents, jobs or MCP servers without a
  matching grant (v5 `launch`/`jobs` and `up` gate on the capability grant
  before any side effect; missing or mismatched grant is exit 5, no spawn);
- destructive commands (the always-blocked tier plus `deny_commands`);
- path escapes via `boundaries.deny_paths`, `deny_classes` and
  `protected_paths` (guard verdicts and `diff check`);
- grant drift: a fingerprint mismatch is exit 5 and no spawn.

Does NOT defend against:

- a harness that bypasses the gate entirely;
- malicious binaries executed outside the gate;
- a stdio connector descendant that double-forks and reparents to init
  between the containment snapshot and the kill, and so survives the
  invocation despite descendant containment (see the ACP stdio connector
  risk model);
- OS/kernel-level attacks;
- side channels.

## External alignment

The design aligns with the OWASP cheat sheets:

- **AI Agent Security** —
  <https://cheatsheetseries.owasp.org/cheatsheets/AI_Agent_Security_Cheat_Sheet.html>
- **MCP Security** —
  <https://cheatsheetseries.owasp.org/cheatsheets/MCP_Security_Cheat_Sheet.html>

Mapping:

- *Least privilege per tool* — capabilities are typed and named
  (`agents/<name>`, `jobs/<id>`, services, checks); a grant covers one
  capability, not the repo.
- *Explicit authorization for sensitive operations* — activation is a separate
  machine-owned decision; the repo's declaration is never authorization.
- *Allowlists and auto-approval only through configuration the agent cannot
  write* — this is the repo-requests / machine-grants split: grants live
  outside the repo, uncommitted, `0600`, machine-owned.
- *Per-server scoped credentials* — MCP grants are scoped per server via the
  same capability fingerprint mechanism.

The PDP/PEP shape matches the industry policy-as-code gateway pattern (e.g.
Open Policy Agent tool-calling policy, Cedar-at-the-gateway agent policy
engines): a central verdict service, enforcement at the point where commands
are issued.

## Evidence

- `testdata/guard-redteam.json` — 87 adversarial cases in a
  `faust/guard-suite/v1` document, enforced by `go test ./...`
  (`internal/guard/redteam_test.go`). The corpus found two real tier bypasses
  (a carrier nested beyond the unwrap depth; an escaped quote inside a quoted
  run); both are now fail-closed refusals with named rules.
- `jai_faust guard --suite [path]` runs a committed `faust/guard-suite/v1`
  policy suite — default `faust-guard-suite.json` at the repository root, or a
  named path — read-only: it judges with the same guard checks as the verdict
  paths and never executes any judged line.
- `bench/results.md` — measured agentic flows (cold-build-test,
  services-up-status, stale-suite-attribution, route-discovery, skill-entry,
  land-and-consume and provision-agent), recording model, harness and n per
  batch. The provision-agent flow carries the honest verdict `MEASURED, NOT
  CONTRIBUTING`: the contract arm bought the declared checks at a higher token
  cost, and the shipping decision is left to the human. The committed record
  claims no general efficiency or understanding: the contract buys
  declared-procedure compliance and declared-route use, several flows cost
  more tokens than prose, and honest attribution did not improve. The honest
  reading lives in [README.md](README.md).

## Audit readiness

An external security audit is required but has not been performed. A concrete
preparation kit is published at
[docs/ai/AUDIT-READINESS.md](docs/ai/AUDIT-READINESS.md). It is preparation,
not an audit and not a certification.

### Internal self-audit

An internal self-audit of the public claims that depend on external
documentation is published at
[docs/ai/INTERNAL-AUDIT.md](docs/ai/INTERNAL-AUDIT.md). Date: 2026-12-20.
Scope: the PDP/PEP
split and the not-a-sandbox claim, the harness fail-closed contract, SBOM /
signature / attestation semantics, SHA-256 integrity versus authenticity, and
the license's section 10(c) third-party use — each with repo evidence
(`path:line`), the official reference used, and a verdict. It is an INTERNAL
self-audit, not an external audit and not a certification; no external auditor
was hired, and nothing here claims external validation.

The kit's core is a public summary for an external auditor: the eight
components an audit must cover, each with the exact command or test that
produces its reproducible evidence (run from the repository root; the binary
is `go build -o jai_faust ./cmd/jai_faust` or `go run ./cmd/jai_faust …`):

1. **Command evaluator** (the lexical gate) —
   `go test ./internal/guard/... -count=1`, including the committed red-team
   corpus `testdata/guard-redteam.json` (87 cases, `redteam_test.go`);
   `jai_faust guard --suite [path]` runs a committed `faust/guard-suite/v1`
   policy suite read-only and never executes a judged line.
2. **Route resolution** — `go test ./internal/cli/... ./session/... -count=1`
   (`show --task` / `plan --task` and the `session/` layer resolve declared
   sections under budget and fall back to `route: none`).
3. **Capability fingerprints** — `go test ./internal/suite/...
   ./internal/grant/... -count=1`; a fingerprint mismatch is exit 5, no spawn.
4. **Grant persistence** — `go test ./internal/grant/...
   ./internal/atomicfs/... -count=1` (machine-owned `grants.yml`, mode `0600`
   hard error, atomic-write failure-injection tests).
5. **Process management** — `go test ./internal/service/... -count=1` and
   `go test ./e2e/smoke -count=1` (`up`/`down`/`status`, `launch` and `job`
   spawn only under a matching grant).
6. **MCP** — `go test ./internal/mcpserver/... -count=1` (the server exposes
   exactly the granted capabilities; an ungranted call errors, never spawns).
7. **Hooks** — `go test ./e2e/smoke -run TestSmokeS11GuardHookGit -count=1
   -v` (`guard --hook git|ci` is a read-only generator applying the same
   fail-closed gate).
8. **Race conditions** — `go test -race ./... -count=1` over the whole tree,
   plus `go test ./internal/atomicfs/... -count=1 -v` (atomic-write failure
   injection at every step).

The whole tree reproduces with `go test ./... -count=1` (the full suite,
including the e2e and bench packages) and `go test -race ./... -count=1` (the
race detector). No audit has been performed and none of this is a
certification: the commands produce evidence; interpretation and any verdict
belong to the external audit when it happens.

## Limits and non-goals

- No daemon: `up` forks and returns; expiry is checked at consumption.
- Reads never execute repository code and make no network call.
- No `envsubst`: only whitelisted `${NAME}` and `${REPO_ROOT}` expand; the
  manifest is data, not an expression.
- At most two direct dependencies (`go.mod`).
- v5 `launch`/`jobs` spawn only under a matching machine grant
  (`agents/<name>`, `jobs/<id>` capabilities).
- The index (`jai_faust scan`) is a cache, never truth: it may be deleted at
  any time and the manifest is judged on its own.
