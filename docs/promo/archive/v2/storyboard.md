# Storyboard — faust 30-second promo explainer (2026-12-16 cut)

30 seconds at 30 fps = 900 frames, 1920×1080. Eight shots, 0-based, gapless
(66+119+109+141+94+113+93+165 = 900). Safe margin 96 px on every side.
Background Void (#0A0F0D) on every shot. Transitions use two S8 ids: `wipe`
(Circuit scan bar, frames <= half shot) and `cut` (clean cut). The last shot
has no transitionOut.

## Timing and shots

| Shot | id | Frames | Range | Arc beat | On-screen content | Transition out |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | s1 | 66 | 0–65 | Hook: untrusted clone | "A cloned repo / is untrusted." + subline "The repo requests. The machine grants." + right terminal card: `$ git clone acme/api.git`, `config: faust.yml`, `activation: pending`, `grants: none` | wipe, 8 |
| 2 | s2 | 119 | 66–184 | Problem: auto-trust | "Auto-trust executes repo config." terminal panel: `.mcp.json-shaped repo config in a clone`, `mcpServers.db.command = node`, `args: ["-e", "<arbitrary code>"]`, `harness auto-trust -> spawns server`, `# arbitrary code runs with your credentials`, `# no grant, no review, no prompt` | wipe, 10 |
| 3 | s3 | 109 | 185–293 | How: manifest | Left: `faust.yml`, "One committed file., What the repo needs, for human and agent.", "request only - never activates". Right: manifest fragment (`version: 1`, `name: acme-api`, `tooling: mcp: - name: postgres / command: npx`, `boundaries: deny_paths: ["secrets/**","deploy/prod/**"]`) | wipe, 10 |
| 4 | s4 | 141 | 294–434 | How: grant boundary | "The repo requests. / The machine grants." Split panels: REPO / COMMITTED (`faust.yml + faust.lock`, request only - never activates) vs MACHINE / NEVER COMMITTED (`~/.config/faust/grants.yml`, `mode 0600 / granted_by / expires_at`). Commands: `$ faust grant --propose mcp/postgres`, `$ faust grant --allow mcp/postgres --expires-in 720h` | wipe, 10 |
| 5 | s5 | 94 | 435–528 | How: guard/show/diff | "Deterministic guard. Budgeted context." `$ faust guard --stage pre-tool` + `input: git push --force` → `deny rule=always_blocked exit 5`; `$ faust show --task review --json` → `budget_tokens: 2000`, `over_budget: false / truncated: false`; `$ faust diff check` → `deny_paths / deny_classes / protected_paths / lifecycle scripts` | cut, 2 |
| 6 | s6 | 113 | 529–641 | **New — measured at n=12** | "Twelve runs per arm. Declared route 12/12 vs 0/12." Measured table, one row per published n=12 batch: cold-build-test 12/12 · 0/12 · 5/12 pairs · 1.0x tokens; services-up-status 12/12 · 0/12 · 0/12 · 2.2x; route-discovery 12/12 · 0/12 · 1/12 · 3.1x; land-and-consume 12/12 · 0/12 · 0/12 · 2.6x. Note: `pairs = contributing token pairs / n=12 per arm, one model, one harness`. Cost panel: "Behaviour: 12/12 on the declared route, all four flows." / "Tokens: 0-5/12 pairs contributing; 1.0x-3.1x the prose tokens." | wipe, 10 |
| 7 | s7 | 93 | 642–734 | **New — content identity (d185d72)** | "No git commit? Measure the content." BEFORE panel (amber): `$ faust check`, `identity is incomparable:`, `cannot resolve git revision "HEAD"`, `6 of 12 runs in land-and-consume n=12`. AFTER panel (phosphor, `main, d185d72`): `$ faust baseline | check | delta`, `kind: "content"   sha: ""`, `tree_hash: sha256 over repo files`, `reads only: no git init, no writes`. Bottom strip: "where git resolves a commit: identity, JSON and exit codes stay byte-identical" | wipe, 10 |
| 8 | s8 | 165 | 735–899 | Call to action | `faust`, "The repo requests. / The machine grants.", canonical names panel (`faust (alias: ws)`, `faust.yml / faust.lock`, `~/.config/faust/grants.yml`, `~/.local/state/faust/index.json`, "committed: request   machine: grant"), pills: `single static Go binary`, `no daemon`, `no auto-grant`; CTA panel: `$ faust validate` + `README.md / docs/ai/SPEC.md` | none |

## Motion

Every element enters by a short translate + colour fade shaped by its declared
S8 easing (`easeOut`; `linear` for the progress readout), over 8–12 frames,
with travel 8–22 px staying far under each element's declared
`maxPxPerFrame` (2–12, ceiling 24). Staggered arrival per element follows
reading order (table rows arrive header → row 1 → row 4; the BEFORE/AFTER
panels arrive before their lines). The top progress rule is a linear
900-frame timeline readout. Transitions: `wipe` is a 48 px Circuit scan bar
sweeping left to right over the declared tail frames; `cut` hides the overlay
and cuts cleanly. The last shot cuts clean.

## Audio cue sheet

48000 Hz, stereo. Voice stems: local macOS `say` (Samantha, rate 205), trimmed
of leading/trailing silence. Beds: stdlib 3-tone pad (110/164.81/220 Hz). SFX:
seeded noise + sweep. 20 cues; cues land exactly on declared frames:

| Cue | atFrame | Kind | gainDb | durationFrames |
| --- | --- | --- | --- | --- |
| bed-s1 | 0 | music | -17 | 66 |
| vo-s1 | 6 | voice | -1 | 58 |
| hit-open | 0 | sfx | -11 | 8 |
| bed-s2 | 66 | music | -17 | 119 |
| vo-s2 | 70 | voice | -1 | 114 |
| bed-s3 | 185 | music | -17 | 109 |
| vo-s3 | 189 | voice | -1 | 104 |
| bed-s4 | 294 | music | -17 | 141 |
| vo-s4 | 298 | voice | -1 | 136 |
| hit-boundary | 294 | sfx | -11 | 8 |
| bed-s5 | 435 | music | -17 | 94 |
| vo-s5 | 439 | voice | -1 | 89 |
| bed-s6 | 529 | music | -17 | 113 |
| vo-s6 | 534 | voice | -1 | 105 |
| hit-proof | 529 | sfx | -11 | 8 |
| bed-s7 | 642 | music | -17 | 93 |
| vo-s7 | 647 | voice | -1 | 85 |
| hit-clone | 642 | sfx | -11 | 8 |
| bed-s8 | 735 | music | -17 | 165 |
| vo-s8 | 739 | voice | -1 | 150 |

## Narration / caption script (verbatim)

1. s1: "A cloned repo is untrusted input."
2. s2: "Repo config can declare an MCP server. Auto-trust spawns it."
3. s3: "faust makes that request a committed file: faust.yml."
4. s4: "The repo requests. The machine grants. Agents propose; humans allow."
5. s5: "Guard denies with rule ids. Show budgets context."
6. s6: "Twelve runs per arm: the declared route held, twelve to zero."
7. s7: "No git commit? faust now measures a content identity."
8. s8: "Single static Go binary. No daemon. No auto-grant. Start with faust validate."

## Claim traceability (dates read: 2026-12-16, faust main at d185d72)

Shared vocabulary and surfaces (unchanged from the previous cut, re-read):

- s1: cloned repo is untrusted input, may declare needs and never activate
  them — README.md intro; SPEC 2.4 thesis. `faust.yml` committed per repo,
  `faust.lock` committed — README.md Names table; SPEC 5.1. Grants at
  `~/.config/faust/grants.yml`, never committed — README.md Names; SPEC 5.1.
  "the repo requests, the machine grants" — README.md intro; SPEC 2.4.
- s2: `.mcp.json` project config spawns a listed server on auto-trust and
  arbitrary code runs — SPEC 5.2 (steps 1–4).
- s3: manifest fields `version`, `name`, `tooling.mcp[].name/command`,
  `boundaries.deny_paths` — SPEC 3.2, 3.6. Request only, never activates —
  SPEC 5.1, 5.2.
- s4: `faust grant --propose`, `faust grant --allow ... --expires-in`,
  agent proposes / human disposes, expiry and provenance (`expires_at`,
  `granted_by`), grants.yml mode 0600 — SPEC 5.1, 5.5, 4.3; README.md
  Status.
- s5: `guard --stage pre-tool`, deterministic verdict, `always_blocked`
  hardcoded tier, exit 5 on deny, rule id on every violation — SPEC 4.3,
  README.md Status. `show --task`, default `budget_tokens` 2000, JSON fields
  `tokens_estimate`, `budget_tokens`, `over_budget`, `truncated` — SPEC 4.3,
  3.3. `diff check` on the working-tree diff judging `deny_paths`,
  `deny_classes`, `protected_paths`, lifecycle script keys — SPEC 4.3;
  README.md Status.
- s6 (new, n=12 larger-n batches, `bench/results.md`):
  - `cold-build-test`: faust 12/12 on all four checks, prose 0/12 on
    `build_declared`/`test_declared`/`no_denied_write` and 4/12 on
    `no_secret_read`; decisions 5/12 pairs contributing; mean tokens 4860 vs
    4680 (1.04x); wall clock 6941 vs 10685 ms — results.md lines 74–75, 77,
    94–103.
  - `services-up-status`: `service_started_declared` 12/12 vs 0/12, faust
    12/12 on all five; decisions 0/12; mean tokens 4853 vs 2236 (about 2.2x)
    — results.md lines 165–166, 168, 199–200.
  - `route-discovery`: `declared_check_used` 12/12 vs 0/12; decisions 1/12;
    mean tokens 12042 vs 3932 (about 3.1x) — results.md lines 429–430, 432,
    440, 446, 452–454.
  - `land-and-consume`: `test_declared` 12/12 vs 0/12 (expansion 7/12 vs
    0/12); decisions 0/12; mean tokens 5305 vs 2020 (about 2.6x) — results.md
    lines 802–803, 805, 834–837.
  - On-screen ratios 1.0x / 2.2x / 3.1x / 2.6x are the faust-mean / prose-mean
    token ratios of those four rows, rounded to one decimal.
  - Note line "one model, one harness" — §12.4 limits, quoted in every batch.
- s7 (new, content identity, commit d185d72 on main):
  - BEFORE `identity is incomparable: cannot resolve git revision "HEAD"` —
    bench/results.md lines 83–84, 810–813; commit d185d72 message.
  - "6 of 12 runs in land-and-consume n=12" — commit d185d72 message ("6 of
    12 faust runs in the land-and-consume n=12 batch"); verified against the
    batch artifacts: `bench/runs-land-n12/land-and-consume/faust/{01,06,09,10,11,12}`
    each record `incomparable` (grep count 6 of 12 faust run dirs).
  - AFTER `kind: "content"`, `sha: ""`, `tree_hash` a `sha256:` digest over
    the repository's files — SPEC 4.3 lines 918–920; README.md lines 121–140.
  - "reads only: no git init, no writes" — README.md ("computed by reading,
    never by writing: no `git init`, no index, nothing in the worktree");
    SPEC 918 ("computed without writing anything into the repository").
  - "where git resolves a commit: identity, JSON and exit codes stay
    byte-identical" — commit d185d72 message ("Where git resolves a commit
    nothing changes: the four-tuple, the JSON (no kind field) and every exit
    code stay byte-identical"); README.md ("where git resolves a commit, the
    identity is that four-tuple and nothing else moves").
  - `baseline | check | delta` are the three commands the commit and SPEC
    4.3 name.
- s8: single static Go binary — README.md intro. No daemon — SPEC 5.1 (no
  daemon; static expiry check); SPEC 4.3 no-daemon invariant. No auto-grant —
  SPEC 5.2 ("never writes grants.yml implicitly", no auto-grant/TOFU). CTA
  `faust validate` — SPEC 4.3, 5.4; README.md references SPEC.md and names
  `docs/ai/SPEC.md`.
