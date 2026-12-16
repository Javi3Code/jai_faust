# Verdict — 2026-12-16 faust 30-second promo explainer, second cut

Run: `design/video/runs/2026-12-16-faust-promo-v2/`
Deliverable: `render/piece.mp4` — 30.016 s container duration (900 frames at
30 fps = 30.000 s), 1920×1080, H.264 `avc1` + AAC `mp4a`, 4,171,962 bytes;
duration/size/tracks/codecs measured by the stdlib MP4 box probe in gate 3.
No commits: `design/` is not a Git worktree (`git rev-parse` fails: not a git
repository). Nothing inside `jai_org_tools/faust` was modified; the repo was
read only.

Engine: Blender 5.3.0 headless, Workbench engine, custom deterministic scene
renderer `render/render_scene.py` (1 scene unit = 1 pixel, orthographic camera,
text + shape elements, in-process H.264/AAC MP4 encode). Narration stems from
host `/usr/bin/say` (Samantha, rate 205), beds/SFX from Python stdlib `wave`.
No network assets, no installs, no paid calls, no model server touched
(`lsof -nP -iTCP -sTCP:LISTEN | grep omlx` showed one pre-existing listener,
`omlx-clie` on 127.0.0.1:8082, not started or changed by this run; the
workspace contract declares 8000 — reported as an observation, not acted on).

Gate 4 (`headless`, conditional) is `gate_unavailable`: the chosen engine is
Blender (not web-based) and no pinned browser MCP/browser binary exists on this
host. It is not folded into a pass.

## What this cut claims, and where each claim was verified (read 2026-12-16, faust main at d185d72)

On-screen claims and their sources:

| Shot | Claim on screen | Verified against | Label |
| --- | --- | --- | --- |
| s1 | `faust.yml` committed per repo, `faust.lock` committed, grants at `~/.config/faust/grants.yml` never committed; "the repo requests, the machine grants" | `README.md` intro + Names table; `docs/ai/SPEC.md` §2.4, §5.1 | verified |
| s2 | repo config can declare an MCP server; auto-trust spawns it; arbitrary code runs with credentials | `docs/ai/SPEC.md` §5.2 (steps 1–4) | verified |
| s3 | manifest fields `version`, `name`, `tooling.mcp[].name/command`, `boundaries.deny_paths`; request only, never activates | `docs/ai/SPEC.md` §3.2, §3.6, §5.1 | verified |
| s4 | `grant --propose`, `grant --allow --expires-in`, `expires_at` / `granted_by`, mode 0600 | `docs/ai/SPEC.md` §4.3, §5.1, §5.5; `README.md` Status | verified |
| s5 | `guard --stage pre-tool` → `deny rule=always_blocked exit 5`; `show --task` → `budget_tokens: 2000`, `over_budget`/`truncated`; `diff check` surfaces | `docs/ai/SPEC.md` §4.3, §3.2, §3.3; `README.md` Status | verified |
| s6 | n=12 table: per flow, faust 12/12 vs prose 0/12 on the declared-route column, contributing pairs 5/12, 0/12, 1/12, 0/12, mean token ratios 1.0x, 2.2x, 3.1x, 2.6x | `bench/results.md` lines 74–75, 77, 165–166, 168, 429–430, 432, 802–803, 805; §12.4 limits | verified |
| s7 | BEFORE `identity is incomparable: cannot resolve git revision "HEAD"`, 6 of 12 land-and-consume n=12 faust runs; AFTER `kind: "content"`, empty `sha`, `sha256:` digest over repo files; reads only, no `git init`, no writes; git-resolved path byte-identical | `bench/results.md` lines 83–84, 810–813; `git show d185d72` message; `README.md` lines 121–140; `docs/ai/SPEC.md` lines 918–920, 1057; `bench/runs-land-n12/land-and-consume/faust/{01,06,09,10,11,12}` each record `incomparable` (grep count 6 of 12 faust run dirs) | verified |
| s8 | single static Go binary; no daemon; no auto-grant; `faust validate` CTA; canonical names | `README.md` intro + Names; `docs/ai/SPEC.md` §4.3, §5.1, §5.2, §5.4 | verified |

Verification note on the brief that prompted this cut: it summarised the n=12
pattern as "about 2.2–3× tokens" across all four flows. Read against
`bench/results.md`, three flows are 2.2x–3.1x while `cold-build-test` is
4860 vs 4680 mean tokens (1.04x, i.e. ~4% more, with a wall-clock advantage
6941 vs 10685 ms). The video therefore prints the per-flow ratios (1.0x /
2.2x / 3.1x / 2.6x) and the exact contributing-pair range 0–5/12 instead of a
single blended multiplier. It also does not print "never a token win": `cold-build-test`
records 5/12 contributing pairs, so the honest on-screen line is
"Tokens: 0-5/12 pairs contributing; 1.0x-3.1x the prose tokens."

## Checks executed

### Gate 1 — contract (`script`)

- Command: `npx -y @google/design.md@0.4.0 lint design/video/runs/2026-12-16-faust-promo-v2/DESIGN.md`
- exit 0, status `pass`, `lint_summary`: `{errors: 0, warnings: 0, infos: 1}`
  (info `token-summary`: 9 colors, 7 typography scales, 1 rounding level,
  4 spacing tokens). Record: `gates/gate-1.json`.
- Check: `lint-errors` measured 0, threshold `== 0`, pass true.
- Blind spots: composition, hierarchy, motion, rendered result.

### Gate 2 — spec/timing (`script`)

- Command: `node design/video/scripts/studio-spec.mjs design/video/runs/2026-12-16-faust-promo-v2/video-spec.json --json`
- exit 0, status `pass`, `ok: true`, `errors: []`, 10 checks pass. Record:
  `gates/gate-2.json`.
- Checks: `spec-schema`, `shots-ids-unique`, `shots-coverage` (8 shots, 900
  frames, gapless), `audio-cues` (20 cues), `elements-safe-area`,
  `text-min-size`, `element-colours`, `motion-declaration`, `transitions`,
  `text-contrast` — all pass true.
- Static floor ceil(0.026 × 1080) = 29 px; minimum declared text px in the
  final spec is 34 px (previous cut: 32 px). All text/background pairs
  measured above the thresholds by the validator.
- Blind spots: rendered content, motion feel, transition fidelity, audio.

### Gate 3 — media/runtime (`script`)

- Command: `python3 design/video/scripts/studio-gates.py --spec design/video/runs/2026-12-16-faust-promo-v2/video-spec.json --run design/video/runs/2026-12-16-faust-promo-v2 --json`
- exit 0, status `pass`, 13 checks pass. Record: `gates/gate-3.json`.
- MP4 box probe (stdlib; `ffprobe` is absent on this host):
  - `mp4-duration`: 30.016 s, threshold ±1 frame of 30.000 s — pass.
  - `mp4-size`: 1920×1080, threshold 1920×1080 — pass.
  - `mp4-video-track`: true; `mp4-video-codec`: `avc1`; `mp4-fps`: 30.0 — pass.
  - `mp4-audio-track`: true; `mp4-audio-codec`: `mp4a` — pass.
- `frame-count`: 900 PNG frames on disk, threshold == 900 — pass.
- `frame-content` sampled frames (non-background ratio / 8 px border occupancy
  / luminance min–max; thresholds ratio >= 0.002, border <= 0.005):
  - frame 0: 0.18412 / 0.0 / 0.00399–0.92544
  - frame 33 (s1 mid): 0.19188 / 0.0 / 0.00399–0.92544
  - frame 125 (s2 mid): 0.56414 / 0.0 / 0.00399–0.92544
  - frame 239 (s3 mid): 0.41372 / 0.0 / 0.00399–0.92605
  - frame 364 (s4 mid): 0.28179 / 0.0 / 0.00399–0.92544
  - frame 450 (global mid): 0.38979 / 0.0 / 0.00399–0.92605
  - frame 482 (s5 mid): 0.39098 / 0.0 / 0.00399–0.92605
  - frame 585 (s6 mid): 0.41850 / 0.0 / 0.00399–0.92544
  - frame 688 (s7 mid): 0.43441 / 0.0 / 0.00399–0.92544
  - frame 817 (s8 mid): 0.35501 / 0.0 / 0.00399–0.92605
  - frame 899 (last): 0.35501 / 0.0 / 0.00399–0.92605
- Audio:
  - `audio-format`: 48000 Hz / 2 channels matching spec — pass.
  - `audio-peak`: -3.1 dBFS, threshold <= -1.0 dBFS — pass.
  - `audio-rms`: -17.88 dBFS, threshold >= -40.0 dBFS — pass.
  - `audio-cue-onset`: 20/20 cues pass onset energy within ±2 frames of
    declared `atFrame`. First cues measured: `bed-s1@0` 0.08998 / 0.132301 /
    0.0; `vo-s1@6` 0.148223 / 0.138899 / 0.072051; `bed-s2@66` 0.05268 /
    0.132256 / 0.050086; `vo-s2@70` 0.153557 / 0.134643 / 0.053547
    (onset RMS / span RMS / pre RMS); full table in `gates/gate-3.json`.
- Blind spots (gate 3 declared): audio-listening, captions, visual-quality,
  motion-feel, transition-fidelity, frames-outside-the-sampled-set.

### Gate 4 — live/headless (`headless`, conditional)

- Status `gate_unavailable`, exit_code null, checks []. Record:
  `gates/gate-4.json`.
- Failing command: pinned browser MCP headless keyframe contrast / bounds /
  console checks — unavailable: no pinned browser MCP or browser binary on
  this host, and the engine is Blender, not web-based.

### Render receipts and determinism

- Final render receipt `render/render-receipt.json` (copied to
  `render/receipts/cut2-receipt.json`): wall 93.73 s, 900 PNG frames,
  `mp4_sha256 = 5f4e181be48ee1d94c79ff1dbcb8dba4d96e3564854acafa63e15e4268dd93e9`,
  `audio_sha256 = 8857ba00af3ca739d11890e9e86f7b986037269f407627fe2621dadce3e0213c`,
  `spec_sha256 = 91edf83e4539f5abb34115078335492e49723e41ed4f093e91d46706c49e23f8`,
  `text_width_warnings = []`, seed `none (pure function of frame index)`.
- Determinism check: the 9 representative frames (0, 125, 239, 364, 482, 585,
  688, 817, 899) rendered in two independent Blender invocations into two
  fresh temp directories; decoded pixel arrays identical 9/9. Audio
  regenerated from the spec and cached stems produced the identical sha256
  `8857ba00…` as cut 1.
- Prior cut preserved under `render/history/` (`cut1-video-spec.json`,
  `cut1-gate-2.json`, `cut1-gate-3.json`, `cut1-DESIGN.md`, `render-v1.log`)
  and `render/receipts/` (`cut1-receipt.json`, `cut2-receipt.json`).

## What improved over the 2026-12-15 cut (`runs/2026-12-15-faust-promo/`)

Product-fact improvements (the reason for this cut):

1. **New shot s6 — measured at n=12.** The previous cut's proof shot listed
   five command rows with no measured numbers (and the earlier 2026-12-07
   teaser showed the n=6 "-27% tokens / -34% wall clock" claim). This cut
   replaces the claim with the four published n=12 batches as a readable
   table (flow / faust / prose / contributing pairs / token ratio) plus the
   honest summary lines and the `one model, one harness` limit. The n=6 token
   advantage is gone from the copy because it did not replicate.
2. **New shot s7 — content identity (commit d185d72).** `faust baseline`,
   `check` and `delta` now measure under a content identity where no git
   commit resolves, instead of refusing with `incomparable`. The BEFORE panel
   shows the exact refusal message and the measured cost (6 of 12 faust runs
   in the land-and-consume n=12 batch); the AFTER panel shows the identity
   fields and the read-only guarantee; the bottom strip states the
   git-resolved path stays byte-identical.
3. **Eight shots instead of seven** (66/119/109/141/94/113/93/165 frames),
   narration re-cut to eight lines with 20 audio cues (previous: 7 shots, 17
   cues, four SFX hits become four: hit-open, hit-boundary, hit-proof,
   hit-clone).

Craft improvements:

4. **Type floor raised.** Minimum declared text px 32 → 34 (static floor 29);
   captions 36 → 38 px; terminal code 34 → 36 px; body subline 44 → 46 px.
5. **Tighter caption strip geometry** (panel 118 px tall, text box 64 px) and
   a wider pill row in s8 (540 px pills, leaving margin inside each pill for
   its label).
6. **Zero text-width warnings** in the render receipt, as in the previous cut
   (a renderer-side warning, not a gate check).

Correction round (cut 1 → cut 2, one finding per fix, within the three-round
ceiling):

- **Honesty finding on s6 copy:** cut 1 printed "Tokens: never a win - 0-5/12
  contributing pairs, up to 3.1x." and "pairs = token win". Against
  `bench/results.md` line 77, `cold-build-test` has 5/12 contributing pairs
  (a token win in those pairs), so "never a win" overstated it. Fixed in
  cut 2 to "Tokens: 0-5/12 pairs contributing; 1.0x-3.1x the prose tokens."
  and "pairs = contributing token pairs / n=12 per arm, one model, one
  harness". Re-ran gate 2 (exit 0, 10/10 checks, `ok: true`) and gate 3
  (exit 0, 13/13 checks; frame 585 non-background ratio 0.41883 → 0.41850).
  Gate 1 unchanged (DESIGN.md untouched by the fix). All numbers in `##
  Checks executed` are from cut 2.

## Results (measured)

Gate 1 errors 0 (warnings 0, infos 1); gate 2 `ok: true` with 0 errors and 10
checks; gate 3 `pass` with 13 checks over measured media: MP4 30.016 s,
1920×1080, `avc1` + `mp4a`, 30.0 fps; 900 frames; sampled non-background
ratios 0.18412–0.56414 with 0.0 border occupancy; audio 48000 Hz stereo, peak
-3.1 dBFS, RMS -17.88 dBFS; 20/20 cue onsets within ±2 frames; determinism on
9/9 re-rendered frames (identical decoded pixels). Gate 4 `gate_unavailable`.
A gate number is not a claim about how the piece reads.

## Observations (judgement, never blocking)

- Composition: eight shots share one header rule, progress line, content area
  and caption strip; the split-screen boundary in s4 remains the visual centre;
  s6's table and s7's BEFORE/AFTER panels are the two new visual anchors, each
  inside one panel with a single accent rule; s8's canonical-names panel and
  three pills balance the wordmark.
- Motion: staggered translate + colour-fade arrivals follow reading order
  (table header → four rows → note → cost panel; BEFORE/AFTER panels → lines);
  the 48 px scan-bar wipe reads as a sweep; the cut at s5→s6 is clean; the
  progress rule gives continuous timeline feedback.
- Legibility: every text element sits at 34 px or above; the s6 table columns
  align to declared x positions and the 11-frame sample inspection showed no
  crowding; the s7 bottom strip fits the 1660 px box (renderer reported zero
  text-width warnings).
- Audio: not listened to; measurements are peak, RMS and cue onsets only.
- Coherence: palette and type stay inside the declared Technological tokens
  across all eight shots; no second universe is introduced.

## Blind spots

- Audio listening: the WAV/MP4 audio was measured (peak, RMS, cue onsets),
  never listened to; speech quality, pronunciation, and mix balance stay
  outside the gates.
- Captions: on-screen text is rendered in frames and observed, but no check
  verifies caption timing/transcription against narration audio.
- Visual quality, composition, motion feel and transition fidelity: judgement
  observations only; gate 3 samples eleven frames and declares transitions and
  between-sample motion out of scope.
- Frames outside the sampled set (0, 33, 125, 239, 364, 450, 482, 585, 688,
  817, 899) are unmeasured by gate 3; transition tails were inspected by eye
  only.
- Text glyph metrics: `text_width_warnings` reported none, but it is a
  renderer-side warning, not a gate check; rendered strings can still visually
  crowd a box edge.
- MP4 probe: `ffprobe` is absent; the gate-3 stdlib MP4 box probe measured
  duration, size, fps, tracks and codecs from the container boxes. External
  ffmpeg decode validation was not run.
- Claim verification is traceability, not measurement: the numbers on screen
  were read from `bench/results.md`, `docs/ai/SPEC.md` and `README.md` at
  commit d185d72; this run did not re-run the benchmarks or the faust CLI.
- Gate 4 (`headless`): `gate_unavailable`; no browser MCP, engine not web.
- Gateway observation (design-full): `refresh_capability_index.py --check` exits 1
  because the derived capability index is stale on the unrelated
  `image-deterministic` row (`design/imagegen/refs/INDEX.md` is missing from the
  projection). The `video` row is current; the index was not regenerated here
  (outside this run's write surface). `compose_stack.py --check` on this brief's
  declaration (front `video`, 1 deliverable, 6 refs, 8 roles, 4 gates) exited 0:
  "ok: stack resolves (1 fronts, 1 deliverables, 6 refs)".

## Files in this run

- `brief.md`, `DESIGN.md`, `storyboard.md`, `video-spec.json`
- `render/`: 900 PNG frames (`render/frames/`), `piece.mp4`, `audio.wav`,
  `render-receipt.json`, `render_scene.py`, `make_spec.py`, `make_audio.py`,
  `prep_voice.py`, `stems/voice-s*.wav` + `durations.json`,
  `receipts/cut{1,2}-receipt.json`, `history/cut1-video-spec.json`,
  `history/cut1-gate-{2,3}.json`, `history/cut1-DESIGN.md`,
  `history/render-v1.log`, `render-v2.log`
- `gates/gate-1.json`, `gates/gate-2.json`, `gates/gate-3.json`,
  `gates/gate-4.json`
- `verdict.md` (this file)

## References used

- `design/video/AGENTS.md`, `.agents/skills/video-studio/SKILL.md` and its
  references: roles, `art-direction-universes.md`, `engine-matrix.md`,
  `recipes/SCHEMA.md`, `recipes/INDEX.md`, `self-correction.md`, `gates.md`.
- Product source: `jai_org_tools/faust/README.md`,
  `jai_org_tools/faust/docs/ai/SPEC.md`, `jai_org_tools/faust/bench/results.md`,
  `jai_org_tools/faust/docs/ai/AGENT-ENV.md`, `git show d185d72`.
- Dates: run dated 2026-12-16; host facts re-checked 2026-12-16 (Blender 5.3.0,
  node v22.23.5, python 3.15.2, say present; ffmpeg/ffprobe absent; no pinned
  browser MCP).
