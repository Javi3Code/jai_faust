# faust — the agentic baseline: the resolved environment plan

Design record for T1 of `odd/tasks/faust-agent-baseline.md` (covers S1, S2, S7).
This is a design record, not a manual: it describes what faust already ships and
the one addition the task mandates. Nothing here promises loader behavior.
`faust plan --json` does not exist yet — `internal/cli/cli.go:164-172` lists no
`plan` entry — see §6 for the slice that ships it.

## 1. The ask

The mandate (S1, verbatim in the task doc): faust should become "el baseline, el
caparazon, el armador, el utils favorito de los LLM" — the baseline, shell,
assembler and favorite utility of tomorrow's LLM agents. Read from an agent's
point of view on landing, that means one thing faust does not emit today: a
single resolved description of the environment — what is declared, what is
fingerprinted, what the machine has granted, what may run, what is forbidden —
that any harness can consume without installing anything.

## 2. Three industry patterns and what each contributes

These are design analogies, documented by their own nature, not measurements.

- **Dockerfile** contributes the *recipe*: a committed, reproducible
  description of how an environment is built; *content-addressed layers*: each
  step identified by the hash of its content, so identity survives moves and
  rebuilds; *digest pinning*: a consumer can verify it holds exactly the
  content that was approved, not "something close".
- **Kubernetes charts** contribute *declarative desired state*: the consumer
  states what it wants, the platform reconciles; *validation*: the desired
  state is checked against the contract before it is applied; *drift between
  desired and observed*: every divergence (desired vs released, released vs
  running) gets one named verdict, never a silent average.
- **Taskfile** contributes *task ergonomics with one invocation*: the consumer
  asks for a task, not a toolchain; one command composes measure → attribute →
  report, and the contract sections relevant to a task are rendered within a
  token budget instead of dumping the whole file.

## 3. The translation to faust

| Pattern mechanism | faust mechanism | Evidence |
|---|---|---|
| Recipe (Dockerfile) | `faust.yml` — repository intent, request only | `docs/ai/SPEC.md:1072`; thesis `:85-90` |
| Content-addressed layers + digest (Dockerfile) | `faust.lock` — resolved capability identities and content hashes; "Still a request." (`docs/ai/SPEC.md:1073`); regenerated sorted and timestamp-free by `faust suite lock` (`:919`) |
| Capability gating (Dockerfile/K8s) | `grants.yml` — machine-owned, `0600`, never committed, keyed by capability fingerprint (sha256 of the canonical capability document) | `docs/ai/SPEC.md:1074`; invariant 6 `.agents/skills/faust/SKILL.md:65-68` |
| Desired state + validation (K8s) | manifest declares; `faust validate` enforces every rule a JSON Schema cannot express | `docs/ai/SPEC.md:599-633` |
| Drift desired-vs-observed (K8s) | `faust suite plan` (declared vs granted vs locked), `faust suite check` (exit 2 lock drift, 5 missing grant), `faust diff check` (working tree vs boundaries), drift table | `docs/ai/SPEC.md:916`, `:918`, `:914`, `:1180-1190` |
| Readback (K8s) | `faust show`, `faust status`, `faust receipt verify` — read-only, deterministic | `docs/ai/SPEC.md:901`, `:909`, `:915` |
| One-invocation task ergonomics (Taskfile) | `faust show --task <s>` (routes to contract sections within budget), `faust check` (composes baseline + delta in one invocation) | `docs/ai/SPEC.md:901`, `:910-912` |
| (faust-native) verdict layer | `faust guard` (boundaries, pre-tool, hooks) over stable exit codes 0-5 | `docs/ai/SPEC.md:913`, `:998-1010` |

**What does NOT transfer.** Every pattern above ends in materialization:
Dockerfile builds and installs images, charts apply and reconcile workloads,
Taskfile runs tasks. faust deliberately does none of that. The repo "may never
*cause*" a capability "to become active" (`docs/ai/SPEC.md:85-90`); invariant 7
forbids auto-enabling anything from a cloned repo — mismatch means exit 5 and
no spawn (`.agents/skills/faust/SKILL.md:69-75`); invariant 11 forbids a daemon
or runtime interpreter, and the binary needs no `yq`, `jq`, `python3` (`:83-86`).
The executable task/tool surface is recorded as deferred precisely because
shipping it "would contradict invariants 4, 7, 9 and 11 … not as new manifest
fields, a session broker or a loader" (`docs/ai/SPEC.md:1728-1730`).
Environment/toolchain provisioning is rejected outright: "faust declares,
devcontainer/mise/Nix provision" (`:1577-1578`); faust never fetches, publishes
or vendors third-party skills (`:1468-1469`), never starts an agent or picks a
model (`:1470-1472`), and the pre-tool gate is not a sandbox (`:1490-1500`).
So the recipe, digest and policy analogies transfer as *identity and verdict*
mechanisms; the materialization half does not transfer at all.

## 4. The agentic-era design: the resolved environment plan

What is missing for faust to be the baseline an agent consumes on landing is
one output. The pipeline:

```
 declared             fingerprinted          machine policy         verdicts            resolved plan
 faust.yml       →    faust.lock       →    grants.yml        →    exit 0-5       →    faust plan --json
 recipe               digest              capability             guard, suite        ONE faust/v1 doc:
 ("Still a             (content            fingerprint +          check, diff         capabilities+fingerprint
  request.",           hashes)             expiry)                check, receipt      +commands+checks+boundaries
  SPEC.md:1073)                                                          verify        +context routes+tooling
                                                                                           │
                                                                                           ▼
                                                                                    any harness consumes it;
                                                                                    it activates nothing
```

This is the baseline/shell/assembler role without becoming a loader, because
the output is **one read-only `faust/v1` document** (the envelope family faust
already serves, `docs/ai/SPEC.md:836`; `internal/schema/schema.go:54`) carrying:

- capabilities with id, type, name, fingerprint and grant status
  (`granted|not_granted|expired`, with `expires_at` when applicable);
- declared commands and verification checks;
- boundaries (`deny_paths`, `deny_commands`, `deny_classes`, `protected_paths`);
- context routes and tooling declarations (model/tools/mcp/skills/subagents/
  permissions, by count or short list).

It activates nothing: reads never execute (invariant 9,
`.agents/skills/faust/SKILL.md:78-79`), it writes nothing, makes no network
call, and faust "describes capabilities and enforces boundaries; the harness
decides" (`docs/ai/SPEC.md:1470-1472`). It is data a loader or an LLM reads and
acts on outside faust — the opposite of the loaders at
`docs/ai/AGENT-ENV.md:116` ("Loaders declare and install").

This is exactly the gap H2 of `docs/ai/AGENT-ENV.md` names (`:77-79`):

> "An additive `resolve`/`plan` JSON emission a harness can consume … must be
> defined in a SPEC revision and can never activate anything."

The plan document is that additive emission: a SPEC §4.3 row plus a §4.5
idempotency sentence (same input → byte-identical output, exit 0;
`docs/ai/SPEC.md:1019-1023`), no new manifest field, no new exit code
(`:1009-1010`), no new dependency, no daemon, no prompt.

**Invented vs reused.** Invented: the `plan` command itself and the merged
document shape. Reused, so the design adds no new machinery:

- capability resolution and fingerprints: `suite.Resolve`, `suite.Capability`,
  `suite.Fingerprint` (`internal/suite/suite.go:67`, `:41`, `:52`; also
  `CheckSet` `:176`, `SetupSet` `:222`, `Compute` `:402`);
- grant state: `grant.Store.load`/`Load`/`State`/`Expiry`/`IsGranted`/
  `GrantsPath` (`internal/grant/grant.go:111`, `:153`, `:272`, `:293`, `:303`,
  `:75`);
- the status vocabulary `granted|not_granted|expired` already computed for
  `mcp --list` (`internal/mcpserver/mcpserver.go:104-113`);
- the §5.1 grants-file refusal helpers `mcpGrantsLoadError`/`grantsModeError`
  (`internal/cli/mcp.go:27-49`): wrong mode or invalid `expires_at` → exit 2
  `config_invalid` with a `by:"user"` hint, no grant → every capability
  `not_granted`.

Consumers are open-ended by construction: "Each layer is adoptable without the
others — that is the agnosticism" (`docs/ai/AGENT-ENV.md:125`). pi — the
harness faust's own measured flows run through (`:58`) — and the loader side
(APM, OpenLune, Common Agent Spec descriptors, `:95-97`) or any future harness
can consume the same document; nothing about it is tied to a dialect.

## 5. Hyper-scalability and high ROI

Why it scales:

- **Zero onboarding.** `faust schema --json` serves the whole contract offline
  from the binary (`docs/ai/SPEC.md:899`); `show --task` renders only the
  routed contract sections within a token budget (`:901`); the pointer block
  (`:961-972`, §4.3.1) lets an agent land with one line per surface. The plan
  document joins these as the landing artifact, not a prerequisite.
- **Additive growth.** Every new capability type sits behind fingerprint +
  grant (invariant 6, `SKILL.md:65-68`); drift between declared, locked and
  granted is a named verdict, not a breaking change (`SPEC.md:1180-1190`). The
  plan document grows by listing capabilities, never by changing its contract.
- **No new surface area.** No new dependency, no new exit code (codes never
  change inside 0-5, `SPEC.md:1009-1010`), no daemon (`:1466-1467`), no prompt
  (`SKILL.md:76-77`), no new manifest field.
- **One document for any harness.** The same `faust/v1` JSON will serve pi and
  every future loader or contract tool; the consumer decides, faust verdicts
  (`SPEC.md:1470-1472`).

What it deliberately does not do: load, install, run, sandbox
(`SPEC.md:1466-1500`, `:1573-1574`, `:1577-1578`).

Two falsifiable checks that would change the design:

1. **A competing standard already delivers this.** If harnesses already obtain
   resolved-environment truth from a loader's own lockfile/policy compile (the
   APM threat recorded at `AGENT-ENV.md:95`), the plan document is redundant.
   Measure: the zero-onboarding probe (`AGENT-ENV.md` §5) — tokens an agent
   spends on landing with and without the plan document, against what the
   competing document already parses. If the competitor's artifact is a strict
   superset at zero extra cost, faust reduces the plan to a pointer to it.
2. **The document is too costly to consume.** If the full plan exceeds what an
   agent should read on landing, one document stops being the right shape.
   Measure: document size in tokens on a representative repo (capabilities +
   commands + checks + tooling) against the budget faust already enforces for
   task routes (default 2000, floor 100, `SPEC.md:901`). If it overruns by a
   wide margin, the fix is on-demand sections inside the same document — never
   a new command family or exit code.

## 6. From design to unit

The first implementation slice is `faust plan --json` (T2), **to be implemented
in T2** — the command does not exist today (`internal/cli/cli.go:164-172`). Its
acceptance shape, from the task doc: a pure read command emitting exactly one
`faust/v1` document with `ok: true` and `command: "plan"` (S3); exit 0 with a
valid manifest even when capabilities are ungranted — statuses travel in `data`
— while an invalid manifest is exit 2 and an unreadable grants file (mode ≠
`0600` or invalid `expires_at`) is exit 2 `config_invalid` with a `by:"user"`
chmod hint via the existing helpers, and no grants file means every capability
`not_granted` (S4). Prohibited: any runnable grant command in `next` (never
`faust grant --all`); `next` is `[]` or entries with `command: null` and a
description, `by:"user"` only (S4). Registration and docs land in the same
change: SPEC §4.3 row + §4.5 idempotency sentence, a `schema --json` entry
(additive), the CLI registry/help, the skill's invariant-1 list, README (S5) —
no new exit code, error family, manifest field, dependency, daemon, loader or
prompt. Tests are written first as goldens through the public interface,
including byte-identical second run and the grants 0644 / no-grants cases (S6).
Gates and independent verification are T3, owned by the parent.
