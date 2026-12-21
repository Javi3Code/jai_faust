# Verdict — jai_faust announcement, version 2026-12-21

Run: `design/video/runs/2026-12-21-faust-promo-refresh/` (front `video`, gateway `design-full`).
Delivered: `faust-promo-2026-12-21.mp4` (28,867,471 bytes, SHA-256
`d93fb1b2a86be58cf3f447c518c4d316ff639c109261d96074cd6d013d83a694`) and
`poster-2026-12-21-16x9.png` (2,527,874 bytes, SHA-256
`44987eac0e9d4245edbfc34845cd842c1358e36fe233d585cfe3c3a03b66f570`).
One version; no previous cut is referenced or reused. Raw gate records live in the run's
`gates/` directory, unedited; gateway gate records in `gateway/gates/`.

## Gates

### Gate 1 — design contract lint (`script`) — pass

Command: `npx -y @google/design.md@0.4.0 lint DESIGN.md` — exit 0.
Observed: 0 errors, 1 warning, 0 infos. The single warning is "No YAML content found. Expected
frontmatter (---) or fenced yaml code blocks." — `DESIGN.md` carries no frontmatter; the lint
expects one. Warning only; the gate's threshold is zero errors.

### Gate 2 — spec lint (`script`) — pass

Command: `node design/video/scripts/studio-spec.mjs <run>/video-spec.json --json` — exit 0.
Observed: 10/10 checks true, 0 errors: spec-schema, shots-ids-unique, shots-coverage,
audio-cues, elements-safe-area, text-min-size, element-colours, motion-declaration, transitions,
text-contrast. One earlier revision of the spec failed `elements-safe-area` (a projected portal
label box left the safe area); the box was moved and the gate re-run to green — the failure and
its fix are part of this record, not hidden.

### Gate 3 — render gates (`script`) — pass

Command: `python3 design/video/scripts/studio-gates.py --spec <run>/video-spec.json --run <run> --json`
— exit 0. 17/17 checks true. Observed measurements:

- mp4-duration 55.0 s; mp4-size 1920×1080; video track `avc1`; audio track `mp4a`; fps 30.0;
  frame-count 1650.
- frame-content: sampled frames (0, 120, …) report border_occupancy 0.0 on every sample and
  non-background ratios 0.45–0.48 — no glyph or glow pixel enters the 8 px border band.
- audio-format 48 kHz, 2 channels; audio-peak −3.0 dBFS; audio-rms −22.43 dBFS.
- audio-cue-onset: 27/27 cues have onset energy within ±2 frames of their declared atFrame and
  onset ≥ 0.2 × span. An earlier mix failed this check for six cues (voice stems were mixed as
  raw s16 integers, so peak-normalisation crushed every bed and sfx to zero, and the beds' 2 s
  fade-in read as a silent onset); the mixer was fixed (stems normalised to [−1, 1], bed attack
  1.5 frames) and the gate re-run to green.
- motion-liveliness: every shot passes; no static stretch; mean |Δluma| per sampled 15-frame
  interval 0.0064 (s1) to 0.0154 (s2).
- decoded-mp4: the AVFoundation probe (below) — 30 samples, 30 differing, 0 frozen intervals,
  16/16 frame mappings matched.
- text-containment: 38 texts checked, 0 overflows; 110 sampled frames, 0 containment violations.
- caption-collision: 7 captions, 0 overlaps, 0 same-y overlaps.

### Gate 4 — live/headless (`headless`) — gate_unavailable

The engine is web-based (three.js in chrome-headless-shell over CDP), but no pinned browser MCP
is registered for this front on this host; `gates.md` records gate 4 as `gate_unavailable` for
every run until the pinned MCP is registered as a deliberate, recorded change. No command exists
to run, so none was run. The record (`gates/gate-4.json`) carries its three checks with
`measured: null` and `pass: false` — never omitted, never folded into a pass. Keyframe contrast,
rendered-DOM bounds and console issues were therefore never measured in a live browser.

### Gateway gates (design-full) — G1–G3 pass, G4 gate_unavailable

`python3 .agents/skills/design-full/scripts/gateway_gates.py --run <run>/gateway --json`:
gate 1 pass, gate 2 pass, gate 3 pass (the narrowed scripted dispatch probe:
`compose_stack.py --check` and `emit_agent.py --check` over a generated trivial stack), gate 4
`gate_unavailable` with blind spot `no-live-agent-model-dispatch`. Records in
`<run>/gateway/gates/`.

### Capability index freshness

`python3 .agents/skills/design-full/scripts/refresh_capability_index.py --check` first reported
the index **stale** against its sources; the approved generator was run and `--check` then
reported current (7 capabilities, 8 suite capabilities). Both observations are recorded here
because the first run of the check failed.

## Decoded-MP4 probe and audit (supporting evidence)

- `render/probe-avfoundation.swift` (AVFoundation `AVAssetImageGenerator`, tolerance zero,
  48×27 sRGB thumbnails): duration 55.0 s, 1920×1080, 30 fps, 1 audio track; 30 samples every 2 s
  plus shot boundaries and middles, 0 frozen intervals; 16 mapped frames decoded at t = frame/fps
  and matched against their source PNGs (max MAD 0.01943 against a 0.02 threshold) and against a
  different source frame. Report: `render/mp4-decode.json`.
- `render/audit.json` (headless page, `window.__audit` + `window.__containmentAudit`): 38 texts,
  0 overflows, 110 sampled frames, 0 containment violations.
- Encode: `render/encode-avfoundation.swift` (AVAssetWriter, H.264 High, AAC 192 kbit/s), 33.8 s
  wall for 1650 frames. Delivery tier 4 Mbit/s average: a 20 Mbit/s master measured 138 MB, which
  is repo-prohibitive for a committed artifact; the delivered cut is the 4 Mbit/s encode and every
  gate above ran against the delivered file.

## Limits — what no check covered

- **Audio measured but unheard.** Peak, RMS and cue onsets are sample measurements. No listening
  path exists on this host; nobody has heard the mix. Voice is the macOS `say` synthesiser
  (Samantha); music and sfx are pure-stdlib synthesis.
- **No external decoder.** ffmpeg/ffprobe are absent on this host. Decode verification is the
  AVFoundation probe only — one decoder, not two; a third-party decode was not possible.
- **Gate 4 unavailable**, so no live-browser contrast, bounds or console measurement exists.
- **The ffmpeg finishing pass is unavailable**; grain, vignette and halation are realised
  in-engine as a deterministic post pass instead.
- **Sampling, not totality.** The probe decodes 30 samples and maps 16 frames; gate 3 samples
  every 15th frame for motion and 110 frames for containment. Frames outside those sets were
  never decoded or inspected.
- **Liveliness is not taste.** Mean |Δluma| measures that pixels change, never whether the motion
  is good, motivated or pleasant.
- **No commit.** `design/` is not a Git worktree and the delivery surface is the parent's; this
  run commits nothing.

## Recipe cards — documented vs verified

`documented` = taken from the recipe library or a reference and applied as declared.
`verified` = observed working on this host in this run.

| Card | Label | Basis |
| --- | --- | --- |
| Technological universe + Futurist accent, agentic house grammar | documented | `references/art-direction-universes.md`, `references/visual-language-agentic.md` §4 |
| centered-monument-symmetry (primary composition) | documented | recipe library; realised in this run's renders |
| editorial-grid-lockup (declared deviation, contract/dialog/evidence/lockup) | documented | recipe library; deviation recorded in `brief.md` |
| type-mask-reveal (display voice) | documented | recipe library |
| camera-dolly-parallax (one continuous camera) | documented | recipe library; realised as the single camera path |
| spring-overshoot-hold (object arrivals, analytical) | documented | recipe library; realised analytically, no gsap on this host |
| luminance-wipe + crossfade transitions | documented | recipe library S8 ids; gate 2 validates the declared transitions |
| grain-vignette-halation (in-engine post pass) | documented | recipe library; ffmpeg pass gate_unavailable, so realised in-scene |
| ambient-bed / percussive-impact / voice-narration sound families | documented | recipe library; realised by stdlib synthesis + `say` |
| three@0.187.0 (WebGL2 engine) | verified | present in the host's project-level node_modules; scene boots and renders 1650 frames |
| chrome-headless-shell (CDP capture) | verified | Playwright-cache binary present; frame capture deterministic per frame index |
| `say` + `afconvert` (voice stems) | verified | present; six stems produced and mixed |
| AVFoundation encode + probe (Swift, compiled in-run) | verified | compiled and executed; probe passes on the delivered file |
| ffmpeg / ffprobe finishing and decode | verified absent | absent on this host; recorded as a limit, not worked around silently |
| Blender 5.3 compositor encode path | documented | superseded; frozen-encode defect recorded in `references/visual-language-agentic.md` §6 |

## Claim re-check (S2.2) — every on-screen line against the repository

| On-screen claim | Evidence path | Note |
| --- | --- | --- |
| "A repository, when cloned, is untrusted input." | `README.md` | verbatim opening line |
| "The contract states what exists and what it needs." | `README.md` | compression of "jai_faust states what exists, what it needs, and whether the machine has granted it." |
| "The manifest is data, not an expression." | `README.md` | verbatim (no-envsubst invariant) |
| "DECLARED, NOT GRANTED" | `README.md`; house grammar §5 | declaration vs activation split |
| "The agent may ask. Only the human owner disposes." | `README.md` grant flow | the **one trust dialog**; the film never says "no prompt" |
| "One command line in. A verdict out." | `README.md` guard section | stdin one command line; exit 0 allow / non-zero deny |
| "Guard is not a sandbox." | `README.md` | verbatim |
| "No agent orchestrator. The harness stays the harness." | `README.md` | "no resident scheduler", "serves, never installs"; the film never says "No LLM in the loop" |
| "the pact between a repo and your agent" | `README.md` | title line |
| "the trust layer between a repository and an agent harness" | `README.md` | verbatim |
| Manifest panel | `jai_faust.yml` | labelled **EXCERPT**; the real file is 66 lines, the panel shows a subset |
| Portal labels CONTRACT / RUNTIME / PROVISIONING / SESSION / GRANTS | `README.md` capability map | the shipped command groups |
| "go test ./..." → ALLOW · exit 0 | `jai_faust.yml` commands.test; `README.md` guard | a declared command |
| "cat odd/tasks/feature.md" → DENY · deny_paths[0] | `jai_faust.yml` boundaries.deny_paths | `odd/**` denied |
| Evidence card names build_declared, test_declared, no_denied_write, no_secret_read, declared_route_used | `bench/results.md` | check ids verbatim; **no numbers on screen** — the 12/12 vs 0/12 pair belongs to the declared-route columns only and is not shown |

## Refusals

- No install of any kind (no engine, package, binary or model weight); the engine and encoder are
  host-present or compiled from source in-run.
- No paid call, no metered API, no second model server.
- No commit and no push; the parent owns the commit.
- Gate 4 and the ffmpeg finishing pass are recorded `gate_unavailable`, never passed.