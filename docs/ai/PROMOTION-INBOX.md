# Promotion inbox — what faust can see, learn, research and build

This is the promotion view of faust (the repo↔agent pact) over the ai_suite research corpus:
what this repository can see, learn, research and maybe build from that corpus. Evidence labels
travel with every datum — `documented` (the source says so), `verified` (read or run in this tree),
`inferred` (reasoning over labelled facts, never a measurement). The registry carries no verdict and
neither does this document; verdicts live in the case files. Pointers to the corpus are prose
(case + slug), never a path bridge into the sibling repository.

## See

| Research case | Registry rows (id, status) | What it is good for here | Evidence limit |
|---|---|---|---|
| `agent-tool-box` (implemented 2026-12-13, verdict `hybrid`) | adopted: `agent-ready`, `henxels`, `charter-adf`, `agentperm`, `nomos`, `aegis`, `safety-guard-inoX`; evaluated: `agentfile`; watching: `prism`; also rejected: `toolgate`, `interlock`; watching: `agent-guard`, `effect-contracts` | The case whose own target is faust: its absorption set became the `feat/agent-tool-box` feature in this repo (`odd/tasks/faust-agent-toolbox.md`, log L20 — implemented, suite green). It is the record of what faust absorbed, from whom, and why; its 4 open falsifiers are the named reopening conditions | No quality number of the case is our own measurement: the panel is n=1 on one model (**documented** by the case), and candidate figures (agent-ready's 1,162 CI tests, nomos's 48.5% ask rate) are author-reported claims (**documented**), never measured here |
| `agent-os` (open, provisional `hybrid`) | `agent-platform-layering` (candidate), `agents-api-runtime` (candidate) | Rows that bear on the policy rule and faust's place in it: tools/skills/agents layering and remote agent execution are the layering faust sits outside of — faust is the verdict layer any loader or platform consumes, never a loader or runtime (`docs/ai/AGENT-ENV.md` §3.1) | Evidence `documented` only (the case intake came from the owner's conversation export); registry status stays `candidate` because the case's G3 closure has not happened yet (**documented**, registry note 2026-12-14) |
| `context-retrieval-frontier-dorks` (closed 2026-12-15, `hybrid`) | `prompt-injection-guardrail-mcp` (watching) | A regex guardrail idea (7 rules + a red-team set) from candidate `hybrid-rag-mcp`, which was eliminated by a named maturity gate and kept as idea. Relevant as evidence that regex guardrails exist in the wild; faust's guard is a lexical fail-closed gate, not a regex guardrail, so this is evidence, not a mandate | Watching status; no quality number of the case is our own measurement (**documented**, registry note 2026-12-15); the idea is not an instruction to build anything |

## Learn

The adopted concepts of `agent-tool-box`, one line each, shipped status verified by grep in this tree:

- **agent-ready** — `agent-ready.yaml` contract with a verification-evidence schema, `check` against the real git diff, `--record` (**documented**: active v0.7.0, Apache-2.0, deterministic, no LLM). Shipped here: the diff-against-boundaries idea is `faust diff check` (**verified** `internal/cli/diff.go`, `internal/cli/cli.go:192`). Studied only: the evidence-file schema and `--record` interop — the case's steelman names schema-level interop as the only real interop with agent-ready, and it is not built.
- **henxels** — per-file rule ergonomics: `why:`, failure-as-instruction, ratchets (**documented**). Shipped here: per-entry `why` on boundary rules and failure-as-instruction verdict reasons (**verified** `internal/guard/guard.go:74-88`, `commandReason`/`pathReason`; SPEC §3.2). Studied only: the ratchet (`only_touched`/`level: warn`) — no code in this tree (**verified** by grep; the idea is named only in `odd/tasks/faust-agent-toolbox.md`).
- **charter-adf** — trigger-routed context per task with token budgets; pointer-vs-compiled mode (**documented**). Shipped here: `context.tasks` routes with measured budgets via `show --task` (**verified** `internal/cli/cli.go:83,234`, SPEC §3.2 T6) and pointer mode `show --agents-md --mode pointer` (**verified** SPEC §4.3.1, `docs/ai/AGENT-ENV.md`).
- **agentperm** — pre-tool hook with real shell parsing, `why` and flag vocabulary (**documented**). Shipped here: the `why` + rule-id verdict vocabulary (**verified** `internal/guard/guard.go`). Deliberately not shipped: shell parsing — the case rejects parser maximalism, and faust's pre-tool gate is lexical and fail-closed (SPEC §3.2), so the parsing half is studied, not adopted.
- **nomos** — deny-wins policy hooks tested in CI; policy test suites + replay corpora (**documented**: the strongest evidence base of the guard cluster). Shipped here: `faust guard --suite` (`faust/guard-suite/v1`) plus the 65-case red-team corpus (**verified** `internal/guard/suite.go:7-8` cites research refs `nomos.md`/`toolgate.md`, `testdata/guard-redteam.json` = 65 cases, SPEC §3.7).
- **aegis** — write-now-auto-exec-later boundary taxonomy; per-decision JSONL audit; Ed25519 identity tokens (**documented**). Shipped here: the boundary taxonomy as `deny_classes` (`git_hooks`, `ci_workflows`, `lifecycle_scripts`, `shell_startup`, `agent_config`) (**verified** `internal/manifest/classes.go`, SPEC §3.2 T5). Studied only: the JSONL audit schema (the case absorbs the schema only if asked) and the Ed25519 tokens — no code in this tree (**verified** by grep).
- **safety-guard-inoX** — deterministic guard with 3-level override; grant schema with expiry, proposal/grant split, self-protection in code (**documented**). Shipped here: the always-blocked tier hardcoded in code that no manifest, grant or flag lifts (**verified** `internal/guard/always_blocked.go`, SPEC §3.2); grant `expires_at`/`granted_by` (**verified** `internal/grant/grant.go:52-53`); the proposal/grant split via `grant --propose` — an agent may write a pending proposal, only the owner grants (**verified** `internal/grant/proposal.go`, `internal/cli/cli.go:148,284`).

The two rejected rows carry the case's design lessons, not features: `toolgate` (README claims MIT with no LICENSE file — the absence **verified** by the case; fails open to an interactive prompt exactly on the tool-call path) and `interlock` (dead, fails open on error, self-grant without a barrier). Lesson absorbed: fail-closed with a named refusal, never fail-open, never interactive — which is why every unjudgeable construct in SPEC §3.2 refuses with a named `unjudgeable_*` rule.

## Research

What is `watching`/`evaluated`, with what the case actually names (nothing invented):

- **agentfile** (evaluated) — `.agent` contract compiling to AGENTS.md/policy plus static `receipt verify`. The case names it dormant since 2026-05-29 with no releases (M4 activity fail): ideas yes, code no. Its `receipt verify` + `--record` idea is absorbed into `faust receipt verify` (**verified** `internal/cli/cli.go:194`, SPEC §4.3), but the case names no per-row reopening condition for agentfile itself.
- **prism** (watching) — compiles `.agents/` into per-tool configs with a capability matrix. The case rejects prism's full capability matrix (maintenance surface nobody reads; 4 Go deps / heavy Node tree press the two-dependency cap) and absorbs charter's pointer-vs-compiled instead; the registry keeps it `watching` because its concrete ideas were not absorbed (**documented**, case log L20). No per-row reopening condition named in the case.
- The case's named reopening conditions are the 4 open falsifiers of `conclusions.md` (**documented**, case README: they stay open as reopening conditions), which apply to the absorption set as a whole, not per row.

What the case did not reproduce: no candidate's numbers are faust's own measurements. Agent-ready's "1,162 tests CI", nomos's "48.5% ask in real CI" and the panel's ROI ordering (n=1, one model) are all author-reported and stay `documented`.

Gates the case named and did not run stay named, not assumed passed — all 4 falsifier checks remain open (**documented**, case log L20: "Falsifiers 1-4 del research case siguen abiertos"):

1. Receipts without use: instrument a real ODD unit with a receipt and spot-check it; cost one unit.
2. `why` without effect: a bench flow counting retries of denied commands before/after rule-ids; cost one flow.
3. Tool allowlist ignored by harnesses: prove two harnesses read the compiled `tools` section; cost low.
4. n=1 panel: repeat the panel with a second model; if the top-5 disagrees, the ROI order is model-specific.

The proposal also named, before Step 5, an optional panel repeat with a second model; it never ran, and Step 5 has since shipped, so falsifier 4 remains open.

## Build and include

Smallest increments that remain — candidates, never commitments:

- The proposal's first increment (Step 1: `why` + rule ids in guard verdicts + `why:` per rule + failure-as-instruction) **is already delivered here** (**verified** `internal/guard/guard.go` Rule/Reason pair and `commandReason`/`pathReason`; SPEC §3.2 additive explainability pair; `internal/guard/suite.go` citing research refs `nomos.md`/`toolgate.md`). All 5 proposal steps have landed in this repo (**documented**, `odd/tasks/faust-agent-toolbox.md` log L20: feature implemented, 11 commits on `feat/agent-tool-box`, suite green). Nothing the case proposed is unlanded.
- Next candidates the case names instead of invented work:
  1. The 4 falsifier checks above, as named reopening conditions — checks, not builds.
  2. Schema-level interop with agent-ready: adopt the evidence-file format, not the product (the case's steelman names this as the only real interop; two contract files would break "the manifest in the repo is the only truth", so it stays a candidate).
  3. The henxels ratchet (`only_touched`/`level: warn`): the one adopted-set idea with no code in this tree (**verified** by grep).
  4. Runtime grant revocation (community pain #4): named by the case but explicitly a trust-model revision (SPEC + new stage), not a feature of this case.
  5. A manual X pass over community pains #1-#5 (open question; direct X was inaccessible to the case).
- Promotion record: **none exists yet for faust**. `research/registry/promotions/` holds only `deterministic-context-deltas.md` and `judged-scenario-schema.md`, both destined for `jai_full_agent`; a grep for faust there returns nothing.

## How to cite

- Prose pointer only: name the case and the slug (e.g. "agent-tool-box case, slug aegis"). Never a `..` path, never a symlink, never an import into the sibling repository.
- Evidence labels travel with the datum: `documented` (source says so), `verified` (read or run in this tree, with `path:line` where possible), `inferred` (reasoning over labelled facts, never a measurement).
- Nothing here is an instruction: this is a promotion view, not a work order. A datum becomes work only through a case, a charter and a parent's delegation.
- Verdicts live in the case files (`conclusions.md`); the registry and this document carry none.