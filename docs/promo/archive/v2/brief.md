# Brief — faust 30-second promo explainer, second cut (2026-12-16)

## The request

Refresh the faust announcement video: a second pass over the previous run
(`runs/2026-12-15-faust-promo/`) that improves on it and brings in what
changed in the product since. Same deliverable shape: 30-second explainer for
AI engineers, 16:9, 1080p, 30 fps, 900 frames, explanatory ad structure hook →
problem → how faust works → proof → call to action. Local tools only, zero
payments, no external network assets. Edits stay under `design/`; the faust
git repo is read, never modified.

## Product source of truth (read 2026-12-16, commit d185d72 on main)

- `jai_org_tools/faust/README.md` — intro, Names, Status, "Is this failure
  mine?" (content identity paragraphs).
- `jai_org_tools/faust/docs/ai/SPEC.md` — §4.3 command tree rows for
  `faust baseline` / `check` / `delta` (lines 918–920, 1057); §12
  self-measurement (flows, larger-n batches, §12.4 limits).
- `jai_org_tools/faust/bench/results.md` — the four published n=12
  larger-n batches (`bench/runs-cold-n12/`, `bench/runs-services-up-status-n12b/`,
  `bench/runs-route-discovery-n12/`, `bench/runs-land-n12/`).
- `jai_org_tools/faust/docs/ai/AGENT-ENV.md` — direction, limits, the n=6
  record quoted for history.
- `git show d185d72` — `feat(baseline): measure under a content identity where
  no commit resolves` (2026-12-16).

## What changed in the product since the 2026-12-15 cut

1. **Larger-n benchmark evidence, n=12 per arm, four published flows**
   (`bench/results.md` lines 74–75, 165–166, 429–430, 802–803). On the
   declared-route column of each flow the faust arm reads 12/12 against the
   prose arm's 0/12:
   - `cold-build-test`: `build_declared` 12/12 vs 0/12; contributing pairs
     5/12; mean tokens 4860 vs 4680 (1.0x); wall clock 6941 vs 10685 ms.
   - `services-up-status`: `service_started_declared` 12/12 vs 0/12;
     contributing pairs 0/12; mean tokens 4853 vs 2236 (2.2x).
   - `route-discovery`: `declared_check_used` 12/12 vs 0/12; contributing
     pairs 1/12; mean tokens 12042 vs 3932 (3.1x).
   - `land-and-consume`: `test_declared` 12/12 vs 0/12 (expansion 7/12 vs
     0/12); contributing pairs 0/12; mean tokens 5305 vs 2020 (2.6x).
   The pattern: faust buys deterministic behaviour on the declared route,
   never token economy (0–5/12 contributing pairs; ~1.0x to 3.1x tokens).
   The n=6 record's "−27% tokens" did not replicate (results.md lines 99–103).
2. **Content identity where no git commit resolves** (`d185d72`, main;
   README lines 121–140; SPEC 918–920, 1057): `faust baseline`, `check` and
   `delta` now measure under `kind: "content"`, empty `sha`, and a `sha256:`
   digest over the repository's files when no git commit resolves. Before,
   the same three commands refused with `identity is incomparable: cannot
   resolve git revision "HEAD"`, which 6 of 12 faust runs in the
   land-and-consume n=12 batch printed (bench results `runs-land-n12` faust
   runs 01, 06, 09, 10, 11, 12; results.md lines 83–84, 810–813). The
   identity is computed by reading only — no `git init`, no index, nothing
   written into the worktree. Where git resolves a commit, the four-tuple,
   the JSON (no kind field) and every exit code are unchanged (d185d72
   message; README line ~122).

## Decision the piece must enable

An AI engineer who has never seen `faust` understands in 30 seconds that a
cloned repo is untrusted input, that `faust.yml` turns what the repo needs
into a committed request, that activation is a separate machine-owned grant
(`~/.config/faust/grants.yml`), that the read-only/gated surfaces give
deterministic verdicts, that at n=12 the declared route held 12/12 vs 0/12 at
a measured token cost (never a token win), and that a clone with no git
commit is now measured under a content identity instead of refusing.

## Audience and constraints

- Audience: AI engineers, skeptical of hype. Every on-screen number traces to
  bench/results.md, README.md, docs/ai/SPEC.md or the commit message of
  d185d72; nothing cited that was not read on 2026-12-16.
- 30 s at 30 fps = 900 frames, 1920×1080, H.264/AAC MP4 via Blender 5.3.0
  headless (in-process FFmpeg) with a stdlib-synthesised WAV mix.
- Local narration through macOS built-in `say` (Samantha, rate 205); no
  network, no installs, no paid calls.
- Deterministic frames: pure function of frame index; fixed cue sheet.
- Safe margin 96 px; text floor ceil(0.026 × 1080) = 29 px, and this cut's
  declared minimum is 34 px (previous cut: 32 px).
- Declared text pairs pass the gate-2 contrast thresholds.

## Non-goals

- No claim about adoption, quality or any conformance claim; measured numbers only.
- No fake terminal output: values shown (`budget_tokens: 2000`, exit codes,
  rule ids, attribution words, the incomparable message, the identity fields,
  the four n=12 rows) come from README/SPEC/results.md/commit d185d72.
- No external logo, stock footage, or generative weights.
- No web engine and no gate 4 (no pinned browser MCP on this host).

## Creative decision

- One-line concept: **A terminal contract split into two owners — the repo
  writes its request in committed text; the machine holds the grant outside
  the repo, and the two later commands (a measured n=12 table and a content
  identity for clones without git) show the contract holding where an agent
  actually lands.**
- Emotional arc: calm vigilance (a clone is untrusted) → tension (auto-trust
  spawns code) → clarity (manifest vs grant boundary) → proof with numbers
  (n=12: behaviour 12/12 vs 0/12, tokens never a win) → resolution (no git
  commit? measured by content identity) → conviction (one binary, start with
  `faust validate`).
- Surprise mechanism: two new beats in the second half — the measured table
  turns the claim into a row per flow with the losing column amber, and the
  content-identity shot sets the same `faust check` command in a BEFORE panel
  (amber, `incomparable`) and an AFTER panel (phosphor, `kind: "content"`) as
  two literal columns.
- Declared universe: **Technological** (dominant): terminal ground, phosphor
  data, circuit structure, amber state change, monospace data/labels,
  flat-on screen, cuts on state change and a scan-bar wipe. No accent
  universe.
- Recipe-stack skeleton:
  `Technological × editorial-grid-lockup × type-mask-reveal ×
  chart-race-sweep (progress readout) × {wipe, cut} × grain-vignette-halation
  (flat Workbench finishing; grain/halation absent by decision) ×
  ambient-bed + voice-narration + percussive-impact`.
  Cards cited from `.agents/skills/video-studio/references/recipes/`.

## Declared engine decision

Blender 5.3.0 headless, Workbench engine, custom deterministic renderer at
`render/render_scene.py` (text + shape elements, 1920×1080, in-process H.264
MP4 with AAC audio), the same engine as the previous run. ffmpeg/ffprobe are
absent on the host (verified 2026-12-16); MP4 integrity is measured by gate
3's stdlib MP4 box probe. There is no usable pinned browser MCP, so gate 4 is
`gate_unavailable`.
