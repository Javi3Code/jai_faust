# jai_faust — Scaling and Complexity Reference

Status: current reference, written against the shipped tree after the
faust-scalability-pass (T1–T4, commits `5b3c37e`, `33f67c1`, `0e47580`,
`d1505ed`). Hand-written; never generated from source comments. Where this
document and the code disagree, the code is wrong and this document is
revised. The canonical contract is `docs/ai/SPEC.md`; this document covers
only complexity and the design patterns behind the hot paths.

---

## 1. Purpose and method

This document records the **structural** complexity of jai_faust's hot paths,
derived from code shape — not from profiling. Every claim is a statement
about what the code does per call, with a `path:line` citation into the
current tree; no benchmark number appears here, and none should be inferred
from here. "Before" citations point at the pre-refactor state (commit
`87fc00e`, the last commit before the scalability pass); "after" citations
point at the shipped tree.

Notation key:

| Symbol | Meaning |
|---|---|
| `L` | lines in one guard batch (JSONL input lines) |
| `R` | boundary rules (deny_commands + deny_paths entries) |
| `N` | audit events in the live audit log |
| `K` | memory records in the store |
| `P` | cost of one pattern (pattern/name length) |

---

## 2. Per-hot-path complexity

| Hot path | Complexity before | Complexity after | Evidence |
|---|---|---|---|
| Guard batch rule rebuild | Per line: `boundaryRules` rebuilt for both sides and `PreToolLimits` recaptured per line; every deny_commands entry re-tokenized per judged line — O(L·R·P) | Rules compiled once per invocation, shared by every batch line — O(R·P + L·R·P_match) | before: `internal/cli/guard.go:416-429`, `internal/guard/guard.go:99-110` (pre-refactor); after: `guard.Compile` once at `internal/cli/guard.go:233`, `internal/guard/compiled.go:68`; batch loop `internal/cli/guard.go:484`, per-line judge `:535` |
| deny_commands pattern normalization | Per line, per rule: `strings.Fields(normalizeCommand(rule.Pattern))` inside the match loop — O(R·P) per line | Tokens computed once at compile time — O(R·P) per invocation | before: `internal/guard/guard.go:104` (pre-refactor); after: `internal/guard/compiled.go:75` |
| deny_paths glob matching | Patterns containing `**`: split-point loop calling `path.Match` at every offset — worst case O(\|name\|·P) per rule, re-parsing the pattern at each split point | Single-pass DP matcher over atoms × name, atoms parsed once at compile; `path.Match` kept for patterns without `**` | before: `globMatchDoubleStar` at `internal/guard/guard.go:570-596` (loop at `:589`, pre-refactor); after: `internal/guard/compiled.go:420` (`compiledGlob.match`) and `:460` (`suffixExists`); strategy choice at `:395` (`compileGlob`) |
| Path-token syscalls | Per token: `EvalSymlinks` + deepest-ancestor walk + `filepath.Abs` — O(tokens·P) syscalls per batch | Per-`Compiled` memo: resolved repo roots and symlink-resolved path forms computed once per distinct path per invocation | before: per-token resolution inside the old `insideRepo`/`resolveExistingPath` (pre-refactor); after: `rootsFor` `internal/guard/compiled.go:286`, `insideRepo` `:312`, `resolveExistingPath` `:347` |
| Audit append (chain-head digest) | Whole-file `ReadFile` (up to 1 MiB) per append — O(N·L) per batch | Bounded 64 KiB trailing-chunk read with full-read fallback — O(1) per append in the common case | before: `internal/audit/audit.go:314-315` (pre-refactor); after: chunk constant `internal/audit/audit.go:315`, `prevDigest` `:329-376`, fallback `prevDigestFull` `:383-395` |
| Audit show decode | 2–3 decodes per line: a probe decode for `kind`, then a full struct decode | Single union decode per line, kind field dispatches the conversion; per-kind verbatim fallback only for lines the union rejects | before: `internal/cli/audit_show.go:147-164` (pre-refactor); after: union type `internal/cli/audit_show.go:147`, decode loop `:207-218`, fallback `:224-244` |
| Session parent resolve | `suite.Resolve(parent.m, parent.root)` run twice per session `Resolve` — skill/subagent files read and hashed twice | Resolved once and threaded into `composeCapabilities` | before: `session/session.go:267` and `:595` (pre-refactor); after: `session/session.go:272`, `composeCapabilities` `:593` |

### What did NOT change, and why it is fine

- **Audit show residency** stays bounded by the rotation caps, not by log
  age: `readAuditLog` (`internal/cli/audit_show.go:111`) holds at most
  `Keep + 1` = 6 files, each capped at `MaxBytes` = 1 MiB
  (`internal/audit/audit.go:61`, `:65`) — ≤ ~6 MiB resident regardless of how
  many events the log has ever held.
- **Chain verify** is a single walk over the lines, O(N)
  (`VerifyChainResult`, `internal/audit/audit.go:267`); it reads each line
  once and compares digests.
- **Memory put/get** are O(1): one record per key file, one read or one
  atomic write per call (`internal/memory/memory.go:123`, `:150`).
- **Memory list** is O(K): one `ReadDir` plus one `ReadFile` per record
  (`internal/memory/memory.go:168`). Fine at agent-memory scale (§5).
- **Manifest parse** is a single pass: one `yaml.NewDecoder` stream over the
  document (`internal/manifest/manifest.go:487`).

---

## 3. Patterns applied

- **Seek-based chain state, not a cached chain-head digest.** `prevDigest`
  (`internal/audit/audit.go:329`) opens the file and seeks to the end on
  every call; it never caches chain state. A cached "last digest" would go
  stale the moment a second process appends between calls — the stateless
  per-call read stays correct under concurrent appenders, and the trailing
  chunk bounds the read cost. Correctness under a second writer is the
  reason the cache was rejected, not an afterthought.
- **Flyweight / compiled matchers.** `guard.Compile`
  (`internal/guard/compiled.go:68`) builds one `Compiled` per invocation —
  pre-tokenized deny_commands entries, pre-parsed deny_paths patterns,
  limits captured once — and the batch surface builds it once before its
  JSONL loop (`internal/cli/guard.go:233`) and judges every line through
  it. One immutable rule set shared across all lines; no per-line rebuild.
- **Strategy for glob matching.** The matching strategy is chosen at compile
  time by pattern shape (`compileGlob`, `internal/guard/compiled.go:395`):
  patterns containing `**` get the single-pass DP matcher (`:460`); patterns
  without `**` keep `path.Match` (`:420-427`). The caller never picks — the
  pattern shape does.
- **Single-resolve pipeline.** Parent capabilities are resolved once per
  session `Resolve` (`session/session.go:272`) and threaded into
  `composeCapabilities` (`:593`) instead of being resolved a second time
  inside it. One resolve, one pass of file reads and hashing.
- **Union decode with verbatim fallback.** `audit show` decodes each line
  once into the union of the two event kinds (`internal/cli/audit_show.go:147`,
  `:207-218`); a line the union rejects falls back to the pre-refactor
  per-kind decode (`:224-244`), so a line that fails the union yet decodes
  into one kind keeps its exact old behavior, and an undecodable line still
  rides as the raw string. The fast path is one decode; the slow path is
  never worse than the old code.

---

## 4. Deliberately preserved semantics

- **Verdicts and envelopes are byte-identical everywhere.** The compiled
  rules, the single-pass matcher, the union decode and the single resolve
  all preserve the observable output exactly. The pins: the differential
  corpus of 233 patterns × 112 names against a `path.Match`-based reference
  (`internal/guard/glob_differential_test.go:179`), the 87-case red-team
  corpus (`testdata/guard-redteam.json`, `TestRedTeamCorpusHolds`,
  `internal/guard/redteam_test.go:71`), and the batch byte-identity pins
  (`TestCompiledBatchEqualsPerLineForCorpus` /
  `TestCompiledBatchEqualsPerLineForGeneratedLines`,
  `internal/guard/compiled_characterization_test.go:74`, `:159`). All pass
  unedited.
- **The old glob quirks are preserved on purpose.** Two behaviors of the
  pre-refactor matcher are kept exactly:
  - middle segments between 3+ `**` are ignored (the old matcher used only
    the prefix before the first `**` and the suffix after the last one —
    `internal/guard/guard.go:570-596` pre-refactor; the compiled matcher
    does the same, `internal/guard/compiled.go:395-418`);
  - `"*"` alone matches every name, including across separators (the old
    fast path returned true for both `"*"` and `"**"`; the compiled fast
    path keeps both, `internal/guard/compiled.go:397-400`).

  A "correct" `**` semantics would be a **verdict change** — patterns that
  deny today would stop denying — so the quirks are pinned behavior, not
  oversights to fix.

---

## 5. Rejected speculative items

Rejected with reasons, not silently dropped:

- **Memory `List` index.** The O(K) scan
  (`internal/memory/memory.go:168`) is fine at agent-memory scale. An index
  adds write-path cost (every put must update it) and a new consistency
  surface (index vs records) for a growth case nobody has. Revisit only if
  a profile says so (§6).
- **Command registry.** The command dispatch is a ~30-case switch
  (`internal/cli/cli.go:475`, 32 top-level cases). At this size a switch is
  clearer than a registry seam: one readable list, no registration order, no
  indirection. A registry pays off when commands multiply or plugins appear;
  neither is on the table.
- **Chain-of-responsibility guard tiers.** The tier order is hardcoded and
  stable: the always-blocked tier fires first and deny-wins
  (`internal/guard/compiled.go:148-150`). CoR pays off only if tiers
  multiply or become configurable; today they are a fixed two-step.
- **Process-global caches.** Rejected in favor of per-`Compiled` /
  per-invocation memos: the path memo is a field of `Compiled`
  (`internal/guard/compiled.go`, `pathResolver`), never process-global, so
  every invocation — and every test with a hermetic temp repo or HOME — gets
  a fresh one and a memo can never go stale across invocations. A global
  cache would trade that correctness property for a speedup the per-invocation
  memo already delivers.

---

## 6. If this ever needs to scale further

Two measurements before any change, in this order:

1. **Profile a guard batch over a large JSONL** (tens of thousands of lines
   against a real manifest) and **an audit append over a rotated log** (the
   live file near the 1 MiB rotation threshold, `internal/audit/audit.go:61`).
   These are the two paths whose complexity this document changed; a profile
   is the only honest way to know whether the remaining per-line costs
   (tokenization, matching) dominate.
2. **Add the memory `List` index only if a profile shows it.** The O(K) scan
   is the documented candidate (§5); the trigger is a profile, not a
   guess.

Anything beyond that — a shell parser for guard, runtime isolation, a
policy engine — is a SPEC revision, not a scaling pass.