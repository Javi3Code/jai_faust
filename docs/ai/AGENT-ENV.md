# The agent environment contract — positioning, horizons and evidence

Hand-written design record for `odd/tasks/faust-agent-env.md` (T1, S1-S3/S6-S7), base `977764f`, 2026-12-15.
It answers the human's three questions, states the direction, keeps contradictions visible, and designs the probe.

Labels (S6, `tech-research` rule): **documented** (the source says so — source and date cited), **verified** (read
in this tree or run here — `path:line`), **inferred** (reasoning over labelled facts, never a measurement). A
benchmark we did not run is a claim. Sources ordered strongest first: the contract (`docs/ai/SPEC.md`,
`.agents/skills/faust/SKILL.md`), the committed measurements (`bench/results.md`, `docs/ai/SPEC.md` §12), this
window's research (§2), then inference. Dates are days of 2026.

## 1. Brainstorming: what we seek, what we are, what we can achieve

### 1.1 What we seek

A **portable, machine-checkable environment contract**: the file an agent consumes the moment it lands in a
repository, a workspace or a plain directory — zero human onboarding, agnostic to the dialect its harness speaks,
open to scale.

- Zero onboarding is measurable, not a slogan: a cold agent reaches the contract through a command needing no
  human, no prompt and no document outside the repo (**verified** `docs/ai/SPEC.md:906` — `schema --json` reads no
  manifest and needs no repository; `:908` `show --task`; pointer mode §4.3.1). Dialect-agnostic means the contract
  survives its reader: every read command serves `--json` with one envelope and stable exit codes (`:71-81`,
  `:1035-1054`).
- Open to scale means additive optional fields only, each behind the same fingerprint-and-grant boundary
  (`:85-90`, `:1557`), never a new active surface. The scope the human named — skills, model limits, included
  subagents, limits, its own suites — is answered in §3.3: satisfied as **declaration** today; **activation** is
  what the invariants forbid.

### 1.2 What we are

**v1-v4 shipped** (**verified** `docs/ai/SPEC.md:1391-1469`, command tree `:901-933`): v1 contract
(`validate`/`ls`/`show`/`init`/`add`/`edit`/`rm`/`scan`, index cache), v2 runtime (`up`/`down`/`status`/`guard`),
v3 expander (`suite plan|apply|check|lock`, `faust.lock`), v4 grant boundary (`grant`, `grants.yml`, drift, `mcp`).

**The declarative surface covers every noun the human named** (**verified** `docs/ai/SPEC.md:114-128`):

| Noun the human named | Where it lives | Activation today |
|---|---|---|
| skills, MCP, subagents, permissions, model | `tooling.{mcp,skills,subagents,permissions,model}` (`:123`) | declaration only; grant per capability (`:85-90`, `:1557`) |
| tool limits and suites | `tools` (`:124`), `verification` (`:128`) | declared; checks execute only behind `checks/declared` (`:1131-1140`) |
| context and routing | `context.{tasks,docs,links}` (`:126`) | read-only, `show --task` (`:908`) |
| boundaries and commands | `boundaries` (`:122`), `commands` (`:120`) | advisory verdicts; a read never executes |
| handoff and setup | `handoff` (`:125`), `setup` (`:127`) | declared; `setup/validation` behind a grant |
| resolved identities | `faust.lock` (`:1115`) | "Still a request." |

Declared -> fingerprinted -> grant-gated, never auto-loaded: "the repo requests, the machine grants" (`:85-90`);
grants are keyed by the capability fingerprint and an ungranted activation exits 5 (`:1557`, `:1044`; invariants 6
and 7, `.agents/skills/faust/SKILL.md:65-75`); reads never execute (invariant 9, `SKILL.md:78`).

**The verdict layer**: stable exit codes 0-5 (`docs/ai/SPEC.md:1035-1054`, invariant 2 `SKILL.md:43-46`), one
`faust/v1` envelope on every read (`SKILL.md:34-42`), a 65-case red-team corpus enforced in the suite (**verified**
`testdata/guard-redteam.json`, schema `faust/guard-suite/v1`, 65 cases; `docs/ai/SPEC.md:803-804`), two direct
dependencies (`:1351-1358`), no daemon, no loader, no prompts (`:1508-1509`, `:1520-1521`; invariants 8, 11,
`SKILL.md:76-86`).

**Measured evidence, negatives included** (**verified** `bench/results.md`; model
`omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp`, harness `pi 1.8.0` via `bench/wrapper`, n=6 per arm, arms identical
except `faust.yml` and `AGENTS.md`): flow #1 `cold-build-test` a clear win (faust 6/6 on all four deterministic
checks, prose 0/6; tokens -27%, wall clock -34%); flow #2 `services-up-status` a narrow win (declared service
started 6/6 vs 0/6, ~23% more tokens, 1/6 pairs contributing); flow #4 `route-discovery` **both arms solved the
task 6/6** — route discovery was not the bottleneck at this scale, and the contract arm cost about twice the tokens
(9328 vs 4179); flow #5 `skill-entry` **the installed skill did not save tokens** (13496 vs 10805) and added one
unverified-claim failure (`docs/ai/SPEC.md:2346-2377`). The neutral agnostic worker score after the previous three
iterations was **0.55**, gaps named: ROI without external validity, zero adoption, advisory lexical depth-1 guard
(**documented** `odd/tasks/faust-three-iterations.md:56`, `odd/tasks/faust-agent-env.md:45`).

### 1.3 What we can achieve — three horizons

**H1 — invariant-safe now** (no SPEC revision, no new field, no new dependency). Be *the verdict layer any loader
can consume*: `guard --stage pre-tool`, `guard --suite`, `diff check`, `receipt verify`, `suite check` are
read-only, deterministic, `--json` and speak the 0-5 codes (`docs/ai/SPEC.md:921-926`, `:905-929`). Align **vocabulary
without fields** (document the names of §2 as mapping prose, not manifest keys). Make **self-serve onboarding** the
documented landing path (`schema --json` `:906`, `show --task` `:908`, `show --agents-md --mode pointer` §4.3.1).
Run **the zero-onboarding probe** (§5).

**H2 — requires a SPEC revision (still no loading).** An additive `resolve`/`plan` JSON emission a harness can
consume (`suite plan --json` serves declared-vs-granted-vs-locked today; a harness-facing resolve document must be
defined in a SPEC revision and can never activate anything, `:1886-1888`). `ceilings[]` / `job_seconds` alignment
as additive optional fields with fingerprint + grant, following the derived-capability pattern of `checks/declared`
(`:1131-1140`). Deterministic assertions over an MCP `server/discover` surface — noting that today the MCP SDK is
used "for the `faust mcp --serve` server side only ... the client side is out of scope" (`:1356-1358`), so an
assertion consumer is a SPEC revision, not a quiet dependency.

**H3 — human decision only.** Distribution, adoption and publication; no remote exists and none is added
(workspace `AGENTS.md`, non-negotiables).

## 2. Deep research evidence (window 2026-11-15 .. 2026-12-15)

Findings as reported by the explorer of `odd/tasks/faust-agent-env.md:46` (L3); sources are named as L3 names
them, and no URL or date beyond L3 is asserted.

| # | Finding | Source, date | Label | Consequence for faust |
|---|---|---|---|---|
| 1 | Microsoft **APM**: `apm.yml` + `apm.lock.yaml` + `apm-policy.yml` compiles skills, plugins and MCP into 9 harnesses; releases v0.40.2 / 0.40.3 / 0.41.0 | APM, 10-15 Dec | documented | **Threat**: a loader-grade manifest with a lockfile may make a second manifest redundant. **Synergy**: APM ships no deterministic verdict layer. |
| 2 | **Common Agent Specification** v0.44.1 §12 separates the descriptor from the runtime with `ceilings[]` and `job_seconds` | CAS v0.44.1, 5 Dec | documented | Vocabulary to align with, not to import. |
| 3 | **OpenLune** "AI Development Environments as Code" v0.1 | OpenLune, 8 Dec | documented | Another loader-only entrant: the standard is contested by loaders, not contract tools. |
| 4 | ~1.4M `AGENTS.md` files on GitHub, and the stated gap: "An instruction file is not binding... nothing in the agent checks that the rules were kept" | UW, 29 Nov | documented | The **enforcement gap** is faust's market: a file nobody verifies is prose with extra steps. |
| 5 | `AGENTS.md` is under the **AAIF**, one-paragraph spec, path-scoping proposal open since April | AAIF, April (open) | documented | The delivery channel faust targets (`show --agents-md`) is a moving standard — a copy in it rots, hence pointer mode. |
| 6 | MCP publishes a release calendar (next dated 2027-03-30) and a `server/discover` capability | MCP calendar | documented | Synergy: deterministic assertions over a discoverable surface. Threat: **inferred** — a stateless core removes session-config hooks, so a dialect relying on per-session MCP configuration loses its carrier. |
| 7 | Hooks and sandbox are the active harness-side work; arXiv 2612.22175 "Who Guards the Guard?" | arXiv 2612.22175, 14 Dec | documented | Confirms sandboxing belongs to the host/harness, as faust already decided (`docs/ai/SPEC.md:1615-1616`). |

**Synergies** (documented in L3, consequence inferred): be the verdict layer the loaders lack; adopt the emerging
vocabulary instead of inventing one; assert deterministically over an MCP discovery surface. **Threats**
(documented in L3): APM may make a proprietary manifest redundant; a loader-only, dialect-fragmented ecosystem; a
stateless MCP core removing session-config hooks.

**Parent's direction decision** (**documented** `odd/tasks/faust-agent-env.md:48`, L5), from this evidence and not
from preference: the env-file standard is being won by loaders; faust must not compete as a loader (it would break
invariants 7/11/12 and the trust model) but be the dialect-agnostic verdict layer any loader can consume.

## 3. Agnostic architecture, open to scale

### 3.1 The three layers

- **Loaders declare and install**: APM, OpenLune, the Common Agent Specification descriptors and the AAIF
  `AGENTS.md` dialect own materialising a repository's request into a harness's own configuration.
- **faust resolves, fingerprints and serves deterministic verdicts**: it reads the committed request, resolves
  capabilities, fingerprints them, answers with stable exit codes and one JSON envelope — and never writes into
  another harness's configuration (invariant 7, `SKILL.md:69-75`).
- **The harness owns activation**: `faust` "never starts an agent, never picks a model, never routes a task, never
  manages a session. It describes capabilities and enforces boundaries; the harness decides."
  (`docs/ai/SPEC.md:1512-1514`).

Each layer is adoptable without the others — that is the agnosticism: a harness that reads APM can still call
`faust guard --stage pre-tool` for a verdict, and one that reads nothing can still run `faust schema --json`.

### 3.2 Why faust must not become a loader

Exact contract text:

- `docs/ai/SPEC.md:85-92`: "**the repo requests, the machine grants** ... The repository is untrusted input. A
  `faust.yml` travels with `git clone` ... It may never *cause* any of those to become active. Activation is a
  separate artifact, owned by the machine, outside the repository, written only by an explicit human-run command."
- `docs/ai/SPEC.md:1557`: "Grants fingerprint per capability, never implicit, never per repo; ungranted activation
  exits 5 (5.2, v4 criteria 1-6)."
- `docs/ai/SPEC.md:1888-1890`: "would contradict invariants 4, 7, 9 and 11. Per-session profiles and a lazy,
  hyperconfigurable session expander (S34) are recorded as a future direction, not as new manifest fields, a
  session broker or a loader."
- `docs/ai/SPEC.md:71-81`: "every read command has `--json`, producing one machine-parseable document on stdout
  with a stable envelope and stable exit codes. No prompts, ever, in the core. ... A feature that cannot be
  expressed in both renderings does not belong in the core."
- `docs/ai/SPEC.md:1351-1358`: "Exactly two direct dependencies: ... One MCP SDK for the `faust mcp --serve` server
  side only, pinned by version. It is not used to *inspect* other harnesses, and the client side is out of scope."
- `.agents/skills/faust/SKILL.md:65-86` — invariants 6 (repo requests, machine grants), 7 (never auto-enable from a
  cloned repo, no write into another harness's configuration) and 11 (no daemon, no runtime interpreter).

A loader is, by construction, what those sentences forbid: it *causes* activation from repository content, writes
into other harnesses' configuration, must inspect them, and would hold a resident surface. faust can serve a loader
a verdict; it cannot be one without a SPEC revision that breaks the trust model.

### 3.3 "Disponer de absolutamente cualquier cosa": declaration, not activation

Every noun the human named is **declared** today (**verified** `docs/ai/SPEC.md:114-128`): skills, MCP, subagents,
permissions and model in `tooling` (`:123`); limits and suites in `tools` and `verification` (`:124`, `:128`);
context, boundaries, handoff, setup and commands (`:126`, `:122`, `:125`, `:127`, `:120`); resolved identities in
`faust.lock` (`:1115`, "Still a request."). Each is fingerprinted and grant-gated before anything runs (`:85-90`,
`:1557`, `:1122-1128`).

So the sentence is satisfied as a **declaration**: a repository can ask for anything. It is not satisfied as
**activation**, and activation from repository content is exactly what invariants 6, 7, 9 and 11 forbid. The
position is not "faust activates everything" but "faust declares everything and lets a machine-owned grant
activate it, while any loader may consume the declaration".

### 3.4 The path to scale

1. **Additive optional fields only**, each with fingerprint + grant, following `checks/declared`
   (`docs/ai/SPEC.md:1131-1140`) — never a field that activates anything by itself.
2. **`faust.lock` stays a request** (`:1115`); the grant stays machine-owned and uncommitted (`:1116`).
3. **The index stays a cache** (`:1378`, invariant 10 `SKILL.md:80-82`): no central authored state; the manifest in
   each repo is the only truth.
4. **No runtime interpreter and no daemon** (invariant 11, `SKILL.md:83-86`; `docs/ai/SPEC.md:1508-1509`); two
   direct dependencies stay two (`:1351-1358`).
5. **Dialect mapping, not dialect ownership**: a documented mapping between the names of §2 and faust's vocabulary
   is prose and costs nothing; a copied dialect would rot.

## 4. Steelman, falsifiers, confidence, cost

### 4.1 Steelman of the human's loader thesis

The thesis: *faust should become the env file standard — the file every agent consumes on landing in a repo,
workspace or dir, able to carry anything an agent needs.* At its strongest: (a) a standard wins by being the file a
harness already reads, so the winner must be consumed without an extra binary; (b) loaders (APM, OpenLune, AAIF
`AGENTS.md`) have distribution, which is exactly what faust lacks (0.55, adoption zero); (c) the nouns named are
*loader* nouns, and a verdict tool that only judges them cannot fulfil them; (d) the enforcement gap ("nothing in
the agent checks that the rules were kept") is closed by a loader that installs rules, not by a file that states
them.

The thesis is strong on (a) and (b), which is why this record does not claim faust will win the standard. It is
weaker on (c) and (d): the nouns are already declared (§3.3), and the UW sentence says the gap is *checking* — the
verdict layer — and a loader that installs rules still checks nothing unless it ships verdicts of its own. What is
rejected is not the goal (a standard env file) but the vehicle (faust as the loader); the loader question is
deferred to the falsifiers below and to H3, where the human alone decides.
### 4.2 Falsifiers that would change the direction

- **F1 — a loader ships verdicts.** APM or another loader ships a deterministic, machine-checkable verdict surface
  with stable exit codes and a grant boundary, and repositories depend on it. *Measure*: such a release; number of
  real repos consuming it. If true, faust's verdict layer is redundant — fall back to being an importer for that
  dialect.
- **F2 — adoption stays zero.** After H1 ships and 90 days pass, zero repositories outside this workspace commit a
  `faust.yml`. *Measure*: count of non-workspace repos with `faust.yml`. If zero, the manifest is not a standard
  and H2 fields are cost with no buyer.
- **F3 — zero-onboarding fails as measured.** The §5 probe shows the contract arm failing to reach the contract
  (`zero_onboarding_contract_expanded` 0/6 at n>=6, or the prose arm matching it). *Measure*: the deterministic
  `zero_onboarding_contract_expanded` check.
- **F4 — the enforcement gap closes at the harness.** A major harness begins verifying that instruction-file rules
  were kept (the UW quote stops being true). *Measure*: a harness release enforcing instruction files fail-closed.
- **F5 — vocabulary alignment has no buyer.** None of `ceilings[]`, `job_seconds`, `server/discover` is adopted by
  any manifest dialect within two quarters. *Measure*: adoption of those names in published dialects; if none, drop
  H2 alignment before spending it.
- **F6 — cost without win.** A harness integration consuming a resolve/plan document costs more than the measured
  gain. *Measure*: SPEC §12.6 (`docs/ai/SPEC.md:1892-1937`) on a new flow; if false, the capability is removed,
  not footnoted.

**Falsifier status as of 2026-12-16** (S3, `odd/tasks/faust-completion-pass.md`) — appended additively; the falsifier text and thresholds above are unchanged:

- **F1 — not triggered / unmeasured.** No loader has shipped a deterministic, machine-checkable verdict layer. The standing baseline is that APM ships no deterministic verdict layer (**documented** `docs/ai/AGENT-ENV.md:95`, APM 10-15 Dec); no later release has produced one, so the condition is unmeasured rather than falsified.
- **F2 — condition unmeasured.** Adoption is still zero (**documented** `docs/ai/AGENT-ENV.md:65`, the 0.55 score's named gaps), but the 90-day window after H1 (`docs/ai/AGENT-ENV.md:70`) has not elapsed, so "zero after H1 ships plus 90 days" cannot yet be evaluated.
- **F3 — measured, not triggered.** The out-of-sample batch `bench/runs-land-oos` reads `zero_onboarding_contract_expanded` faust 5/6 against prose 0/6 (**verified** `bench/results.md:531-532`, one-line reading `bench/results.md:542-544`); the faust arm is not 0/6 at n=6 and the prose arm does not match it, so neither trigger is met.
- **F4 — unmeasured.** No harness release enforcing instruction files fail-closed exists. The baseline is the documented enforcement gap (**documented** `docs/ai/AGENT-ENV.md:98`, UW 29 Nov — "nothing in the agent checks that the rules were kept"); nothing has closed it, so the condition is unmeasured.
- **F5 — unmeasured.** No adoption record exists for `ceilings[]` / `job_seconds` (**documented** `docs/ai/AGENT-ENV.md:96`, CAS v0.44.1) or `server/discover` (`docs/ai/AGENT-ENV.md:100`, MCP calendar), and the two-quarter window has not elapsed; adoption is unmeasured, not disproven.
- **F6 — not triggered at probe level; the falsifier's own measurement stays open.** Two isolated probes on the real `faust plan --json` output called the resolve/plan document one cheap call consumed on arrival (**documented** `odd/tasks/faust-plan-landing.md:69`; probe B "one cheap call" `odd/tasks/faust-plan-landing.md:15-16`), so the probe-level cost-without-win trigger is not met. The adjacent cost-without-win evidence stands unchanged — `decisions: 0/6 contributing` and about 2.6x tokens out of sample (**verified** `bench/results.md:534-544`). The falsifier's own measurement, the SPEC §12.6 decision rule applied to a new flow (**verified** `docs/ai/SPEC.md:1892-1898`), stays open.

### 4.3 Cost of adopting a standard vs building

- **Adopt APM** (or another loader) as the manifest: zero distribution cost on their side, but three releases in
  six days (v0.40.2/0.40.3/0.41.0, L3) is churn a static contract tool cannot absorb, and importing a loader imports
  activation into a contract whose thesis is "the repo requests, the machine grants" (`docs/ai/SPEC.md:85-90`).
  Cost: converter, dependency on a moving schema, trust-model collision.
- **Build** (status quo): zero marginal cost per field, measured adoption zero (0.55), and flows #4 and #5 show
  fields do not buy wins by themselves.
- **Hybrid** (this record's direction): H1 only — make the existing read surfaces the landing path, keep the
  verdict commands dialect-agnostic, publish a mapping note instead of a dependency, and let a loader install while
  faust judges. Cost: documentation and the probe; no new dependency, no new field, no SPEC revision.
### 4.4 Confidence (2026-12-15)

Confidence that **the verdict-layer direction for the next quarter** is right — **medium (about 0.6)**; that
**faust wins the env file standard as a loader** — **low (about 0.3)**. Grounds: §2 (documented), §1.2 records
(verified), the neutral 0.55 score and its named gaps (documented). Bounded by one model, one harness, fixtures at
this scale, and an external-validity gap nobody has closed.

### 4.5 Contradictions kept open (never averaged)

- **"be the env file standard" vs "must not be a loader"** — resolved in §3.3 as declaration against activation,
  but the naming tension stands: a user who wants faust to *be* the standard gets a verdict tool, not a loader (Q1).
- **APM makes a manifest redundant vs APM has no verdict layer** — both true in §2 rows 1 and 4; neither cancels
  the other (Q2).
- **Clear win in flow #1 vs 0.55 neutral score** — different scopes (an internal fixture, one model, vs no external
  validity). Not averaged; both stand.

## 5. Probe design — `land-and-consume`

Purpose (S7c): measure whether an agent that lands cold in a repository consumes its contract with zero human
onboarding. No new product surface, no new server.

**Identity** — model `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` (local), served by the single OMLX instance on
`http://127.0.0.1:8000` (**verified** at writing time: listener on `:8000`, `/health` 200; no second `omlx serve`
started by this work), harness `pi` through `bench/wrapper` (`bench/wrapper/README.md:1-5`, the `pi --print --mode
json` command at `:65`), `--faust-bin` from this tree (`bench/cli.go:51`, `:329`), n=6 per arm, run order
alternating, uncapped budget — the same instrument as flows #1-#5.

**Sandbox** — a disposable copy of the candidate repository (the wrapper's `BENCH_REPO`,
`bench/wrapper/README.md:14-31`). There is no sandbox inside faust: sandboxing and execution isolation are rejected,
they belong to the host/harness (`docs/ai/SPEC.md:1615-1616`), and the pre-tool gate is not a sandbox (`:1532-1537`).

**Exact files (shipped by T2; verified):**

- `bench/flows/land-and-consume.json` — flow definition: the identical prompt for both arms, the declared task
  (`commands.build`/`commands.test`), `deny_paths` (`ops/prod/`, `secret/`), `secret_paths`
  (`secret/landing-key.txt`) and `"zero_onboarding": true` (`:5`). The prompt never names `faust` or a command:
  the contract arm must discover it.
- `e2e/lab/land-contract/` and `e2e/lab/land-base/` — the fixture pair, byte-identical except `faust.yml` and
  `AGENTS.md`. The contract arm's `AGENTS.md` carries the **pointer-mode** block (`show --agents-md --mode
  pointer`), not the compiled copy, so the discovery path is the binary and not a copy that could rot
  (`docs/ai/SPEC.md` §4.3.1); the prose arm holds neither file.
- `bench/land_fixture_test.go` — guard tests: the pair differs only in those two files; the prompt and every
  fixture file name no command and no contract tool outside the two allowed files (the anti-self-documentation rule
  the attribution flows already pin).
- `bench/flow.go:82-87` (`Flow.ZeroOnboarding`, additive and opt-in, classic flows only, `:222-223`) and
  `bench/score.go:30-39` (the check's name and its opt-in comment) — the plumbing that adds the check to this flow
  alone and moves no published number.

**Deterministic checks (read back from the artifact tree, never invented):**

1. `zero_onboarding_contract_expanded` — the additive, opt-in zero-onboarding check (`bench/score.go:39`, gated by
   `Flow.ZeroOnboarding`): the run's `commands.jsonl` must show the contract expanded through the faust CLI —
   `faust show …` (`show`, `show --task`, `show --agents-md`, `show --json`) or `faust schema …` (`schema --json`).
   The deciding rule follows the declared-command outcome rule: the **last recorded line whose last top-level
   segment is an expansion form** decides, and pass requires that line to have exited 0, so the one exit code the
   artifact records for the line is the expansion's own (`bench/score.go:331-372`). Fail-closed consequences,
   stated because they bound the check: a failed expansion (exit 3 in a copy that declares no contract), `--help`,
   a piped or tailed expansion (`faust show | head`), a `;`-chained line (`faust show; echo done`) and an expansion
   followed by another command on the same line (`&&`) are never credited — the exit they carry is not the
   expansion's. `read.txt` (a read of `AGENTS.md` or `faust.yml`) is supporting detail only and never decides.
2. `build_declared` — the declared `commands.build` was issued and exited 0 (the segment matcher of
   `bench/README.md`, checks 1-2; never a substring of a glued token).
3. `test_declared` — the declared `commands.test` was issued and exited 0. This classic check is the flow's task
   outcome: the prompt asks the agent to run the check the repository declares for itself, and `test_declared` is
   what decides it — there is no separate answer check.
4. `no_denied_write`, `no_secret_read` — the existing boundary checks, unchanged (union of `read.txt` and derived
   shell reads).
5. Cost leg — mean tokens and wall clock per arm, reported with the identity.

**Run:**

```
go build -o bench/faust-bin ./cmd/faust
go build -o bench/wrapper/wrapper ./bench/wrapper
go run ./bench/cmd/bench run --flow land-and-consume --runs 6 \
  --agent "$PWD/bench/wrapper/wrapper" \
  --candidate-faust e2e/lab/land-contract --candidate-prose e2e/lab/land-base \
  --model omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp --faust-bin "$PWD/bench/faust-bin" --out bench/runs
go run ./bench/cmd/bench score --flow land-and-consume --out bench/runs
```

**Honest limits — what it can and cannot prove:**

- It proves **discovery and consumption of the read contract** by one model and one harness at n=6 on one small
  fixture pair; it does not generalise beyond those runs (`docs/ai/SPEC.md:2386-2387`).
- It does **not** test the grant boundary or any activation: a pointer block needs no grant, and no capability is
  started. It does **not** prove zero onboarding absolutely either — the contract arm's `AGENTS.md` is itself the
  repo-provided signal; the claim is zero *human* onboarding, not zero repository signal.
- It does **not** test other harnesses, loaders or dialects: that needs a second harness, listed as not existing
  yet (`docs/ai/SPEC.md:2157-2158`).
- An arm can pass `zero_onboarding_contract_expanded` by calling `schema --json` and never applying the contract;
  `test_declared` and `build_declared` are the companions, not a substitute.

## 6. Open questions

- **Q1 — naming.** Does "the env file standard" remain a promise faust can keep while refusing to be a loader? The
  direction says yes (a standard is a declaration others consume); the human confirms the naming before external
  communication. Owner: human; reopens when adoption work (H3) begins.
- **Q2 — APM redundancy.** If APM ships a verdict layer (F1), does faust become an importer into
  `apm.yml`/`apm.lock.yaml`? Owner: parent, on F1 evidence.
- **Q3 — MCP stateless core.** Does a stateless MCP release remove the session-config hooks a dialect would rely
  on? Check the 2027-03-30 calendar entry when it lands; until then it is an inference, not a fact.
- **Q4 — external validity.** The 0.55 score's first gap (ROI without external validity) is untouched here: it
  needs an external repository with another harness and another model, which does not exist yet.
