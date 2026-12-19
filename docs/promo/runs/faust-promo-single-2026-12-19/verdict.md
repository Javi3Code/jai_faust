# Verdict — faust promo, definitive single cut (from ZERO)

Run: `docs/promo/runs/faust-promo-single-2026-12-19/`
Delivered: `docs/promo/faust-promo-single-2026-12-19.mp4` (1620 frames, 54.0 s, 1920×1080, 30 fps,
H.264/AAC) and `docs/promo/faust-promo-single-2026-12-19-poster.png` (frame 1619).
First line, per the contract: **gate 4 is `gate_unavailable`, and the gateway stack check refuses
the deliverable axis** (both observed below, never folded into a pass).

## 1. Numbers first

### Front gates

| Gate | Command | Exit | Status | Measured vs threshold |
| --- | --- | --- | --- | --- |
| 1 contract | `npx -y @google/design.md@0.4.0 lint <run>/DESIGN.md` | 0 | pass | `summary.errors` 0 vs 0; warnings 0; infos 1 (`token-summary`: 9 colors, 7 type scales, 1 rounding, 6 spacing) |
| 2 spec/timing | `node design/video/scripts/studio-spec.mjs <run>/video-spec.json --json` | 0 | pass | `ok: true`, 0 errors; 10/10 checks true (schema, ids, coverage 13 shots = 1620 f, safe area, text floor 29 px, colours, motion ≤ 24 px/f, transitions, contrast) |
| 3 media/runtime | `python3 design/video/scripts/studio-gates.py --spec <run>/video-spec.json --run <run> --json` | 0 | pass | mp4-duration 54.0 s (±1 frame of 54.0); size 1920×1080; video track avc1; fps 30.0 (±0.5); audio track mp4a; frame-count 1620 == 1620; frame-content: 16 sampled frames, min non-background ratio 0.00381 (≥ 0.002), max border occupancy 0.0 (≤ 0.005); audio-format 48000 Hz / 2 ch; peak −3.1 dBFS (≤ −1); RMS −22.91 dBFS (≥ −40); audio-cue-onset 37/37 cues |
| 4 live/headless | keyframe contrast, bounds and console checks through the pinned browser MCP | null | **gate_unavailable** | no pinned browser MCP registered for this front (verified 2026-12-19); the Playwright-cache `chromium_headless_shell-1255` used for capture is not the pinned MCP. Record: `gates/gate-4.json` |

Raw outputs: `gates/gate-1.json` … `gates/gate-4.json` (unedited tool output / fixed-shape record).

### Gateway gates (design-full), records in `gateway-run/gates/`

| Gate | Status | Observed |
| --- | --- | --- |
| 1 capability index current | pass | `refresh_capability_index.py --check`: ok, 7 capabilities, 8 suite capabilities |
| 2 installer regression | pass | `installer_regression.sh` exit 0 |
| 3 headless dispatch probe | pass | `compose_stack.py --check` + `emit_agent.py --check` on a generated trivial stack, both exit 0; blind spot `no-live-agent-model-dispatch` |
| 4 human judgement observation | gate_unavailable | not recorded; judgement never blocks |

Overall gateway status: pass; blocking failures: none.

### Stack declaration check — observed refusal (recorded, not folded)

`compose_stack.py --check --declaration <run>/stack-declaration.json`:

- relative path `docs/promo/faust-promo-single-2026-12-19.mp4` → `E_UNRESOLVED_AXIS: declared path
  does not exist` (the checker resolves relative to the design root; the human's delivery surface
  is the faust repository).
- absolute path → `E_UNRESOLVED_AXIS: declared path must be relative`.

The deliverable axis is therefore unresolvable in the gateway's path space for a deliverable that
lives outside the design workspace. The human brief explicitly declares `docs/promo/` as the
delivery surface and the allowed edit surface; the build proceeded under that explicit instruction
and the refusal is recorded here and in the delivery report. `compose_stack.py --self-check` also
fails 2 of its 3 canonical cases on a stale fixture (`design/video/runs/2026-12-15-studio-proof/
verdict.md` no longer exists) — observed, not caused by this declaration.

### Encoder deviation — observed, recorded

The declared engine path was Blender's in-process FFmpeg. Observed 2026-12-19 on this host:
Blender 5.3.0 refuses `scene.render.image_settings.file_format = 'FFMPEG'` in `--background` **and**
GUI contexts (`TypeError: enum "FFMPEG" not found`, while `bpy.app.build_options.codec_ffmpeg` is
True). `render/encode.py` keeps that declared path and its failure; the delivered MP4 was encoded
by `render/encode.swift` (AVFoundation, preinstalled host tool: no install, no network, no
payment). Test encode probe: `avc1` + `mp4a`, 1920×1080, 30 fps.

## 2. Observations (never results)

- Frame inspection (visual): frames 0, 276, 558, 778, 1619 inspected as images. The Act I claim,
  the orientation lockup, the refusal verdict and the coda wordmark read as declared. Frame 778
  initially showed **no** DENY: the `stamp` reveal had alpha 0 at its entry frame, so the verdict
  landed on 779. Fixed (stamp is opaque at entry, scale settles), affected frames re-captured;
  frame 778 now carries DENY / exit 5 with the hit.
- Audio was **measured but never heard**: no external decoder exists on this host (no ffmpeg /
  ffprobe) and no listening step is possible for the build agent. Listening stays outside every
  gate; the audio claims here are the gate 3 numbers and `render/audio-receipt.json` only.
- The refusal silence is real in the samples: RMS over frames 768–777 measures 0.0
  (`render/audio-receipt.json`), and gate 3's hit-deny pre-window check passes on it.
- Three voice lines opened on a soft `f` and measured onset ratios 0.077 / 0.081 / 0.068 (below
  the 0.2 onset floor); they were rewritten to open on a stop or voiced `th` (measured 1.217 /
  1.14 / 0.935), per the v4 lesson recorded in the allowed DESIGN.md. `vo-4` was re-timed to
  frame 694 so it ends at 767, before the silence; `vo-4b` ("Exit five.") lands with DENY at 778.
- The six orientation question lines are the envelope's declared parts as the brief names them,
  not a verbatim prompt transcript (the prompt file was not an allowed input this run); the
  fingerprint is a grid-colour lattice shape, never a fabricated hex string.

## 3. Blind spots named

- Gate 4 absent: no live-browser measurement of this render exists at all.
- Gate 3 samples 16 frames; motion between samples, transition fidelity and motion feel are
  unmeasured.
- Contrast is measured from declared token pairs only; an undeclared pair is unmeasured.
- Audio: measured, never heard; no external decoder on the host.
- Gateway gate 3 blind spot `no-live-agent-model-dispatch`: no live agent or model was dispatched
  and the probe's rendered output is a trivial stack, not this piece.
- The stack check cannot express this deliverable's path space (above); the gateway's own
  self-check fixture is stale (above).

## 4. Triage decisions

- Stamp alpha defect: fixed at the renderer (opaque at entry), frames re-captured; closed by the
  re-captured frame 778, not by prose. Correction round 1 of the build, before the first gate run.
- Soft-`f` voice onsets: rewritten and re-measured (ratios above); closed by the audio receipt and
  gate 3's 37/37 onset pass. Round 1.
- `vo-4` spanning the silence gap: re-timed to 694–767; closed by the 0.0 gap RMS and the
  hit-deny pre-window pass. Round 1.
- Blender FFMPEG refusal: recorded as an observed host fact; encoder pivoted to AVFoundation. Not
  a gate correction: a declared-engine deviation, reported above.
- No gate needed a correction round: gates 1–3 passed on their first run after the build fixes.

## 5. Copy provenance and forbidden words

Every on-screen word is named by `docs/promo/brief.md` or `docs/promo/DESIGN.md` (see
`storyboard.md`, "Copy provenance"). The `12/12` vs `0/12` pair appears only under the label
`on the declared route`; the manifest excerpt carries its label; "one trust dialog" replaces any
"no prompt" claim; "No agent orchestrator" replaces any "No LLM in the loop" claim. No conformance
claim and no self-scored quality claim appears in this record or in the delivery report.

## 6. Files of this run

`brief.md`, `DESIGN.md`, `storyboard.md`, `video-spec.json`, `stack-declaration.json`,
`render/make_spec.py`, `render/make_scene.py`, `render/capture.mjs`, `render/make_audio.py`,
`render/encode.swift`, `render/encode.py` (declared Blender path, observed failure),
`render/scene.html`, `render/audio.wav`, `render/poster.png`, `render/audio-receipt.json`,
`render/capture-receipt.json`, `render/vo-metrics.json`, `gates/gate-1..4.json`,
`gateway-run/` (gateway gate records + summary).

The run also produced bulky intermediates — `render/frames/` (the 1620 captured PNG frames),
`render/vo/` (the voice stems) and the duplicate `render/piece.mp4` — which the parent pruned
from the committed run; the reproducibility sources listed above were kept (see
`docs/promo/faust-promo-single-2026-12-19-record.md`).