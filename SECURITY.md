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

- `testdata/guard-redteam.json` — 77 adversarial cases in a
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
preparation kit exists at `docs/ai/AUDIT-READINESS.md` — local scaffolding,
intentionally not committed: the `docs/` directory is gitignored, the same
convention as `docs/ai/SPEC.md`. It is preparation, not an audit and not a
certification.

### Internal self-audit (local)

An internal self-audit of the public claims that depend on external
documentation exists at `docs/ai/INTERNAL-AUDIT.md` — local scaffolding, same
gitignored convention as the kit above. Date: 2026-12-20. Scope: the PDP/PEP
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
   corpus `testdata/guard-redteam.json` (77 cases, `redteam_test.go`);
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
