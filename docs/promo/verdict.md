# Verdict — faust promo, definitive single cut (`faust-promo-single-2026-12-19`)

Run: `docs/promo/runs/faust-promo-single-2026-12-19/`
Delivered: `docs/promo/faust-promo-single-2026-12-19.mp4` (1620 frames, 54.0 s, 1920×1080,
30 fps, H.264/AAC) and `docs/promo/faust-promo-single-2026-12-19-poster.png` (frame 1619).
This is the only promo version in the repository; the earlier dated cuts were deleted.

First line, per the contract: **gate 4 is `gate_unavailable`, and the gateway stack check
refuses the deliverable axis** (both observed below, never folded into a pass).

## 1. Numbers first

### Front gates (raw records in `runs/faust-promo-single-2026-12-19/gates/`)

| Gate | Class | Status | Measured vs threshold |
| --- | --- | --- | --- |
| 1 contract | script | **pass** | 0 errors, 0 warnings, 1 info (`token-summary`: 9 colors, 7 typography scales, 1 rounding level, 6 spacing tokens) |
| 2 spec/timing | script | **pass** | `ok: true`, 0 errors; 10/10 checks true (schema, unique shot ids, gapless coverage 13 shots = 1620 frames, 37 audio cues, safe area, text floor, colours, motion ≤ 24 px/frame, transitions, contrast) |
| 3 media/runtime | script | **pass** | 13 checks: duration 54.0 s (±1 frame); size 1920×1080; video track `avc1`; fps 30.0 (±0.5); audio track `mp4a`; frame-count 1620 == 1620; frame-content: **16 sampled frames**, min non-background ratio 0.00381 (≥ 0.002), max border occupancy 0.0 (≤ 0.005); audio 48000 Hz / 2 ch; peak −3.1 dBFS (≤ −1); RMS −22.91 dBFS (≥ −40); audio-cue-onset 37/37 cues |
| 4 live/headless | headless | **gate_unavailable** | no pinned browser MCP is registered for this front (verified 2026-12-19); the Playwright-cache `chromium_headless_shell-1255` used for capture is not the pinned MCP. Record: `gates/gate-4.json`. Not a pass. |

### Gateway gates (design-full), records in `gateway-run/`

| Gate | Status | Observed |
| --- | --- | --- |
| 1 capability index current | pass | `refresh_capability_index.py --check`: exit 0 |
| 2 installer regression | pass | `installer_regression.sh`: exit 0 |
| 3 headless dispatch probe | pass | `compose_stack.py --check` + `emit_agent.py --check` on a generated trivial stack, both exit 0; blind spot `no-live-agent-model-dispatch` |
| 4 human judgement observation | gate_unavailable | not recorded; judgement never blocks |

Overall gateway status: pass; blocking failures: none.

### Stack declaration check — observed refusal (recorded, not folded)

`compose_stack.py --check --declaration <run>/stack-declaration.json`:

- relative path `docs/promo/faust-promo-single-2026-12-19.mp4` → `E_UNRESOLVED_AXIS: declared
  path does not exist` (the checker resolves relative paths against the design root; the
  human-declared delivery surface is the faust repository, a repo-internal deliverable);
- absolute path → `E_UNRESOLVED_AXIS: declared path must be relative`.

The deliverable axis is therefore unresolvable in the gateway's path space for a deliverable
that lives outside the design workspace. The build proceeded under the explicit human
instruction declaring `docs/promo/` as the delivery surface, and the refusal is recorded here
and in the delivery record — not folded into a pass.

### Encoder deviation — observed, recorded

The declared engine path was Blender's in-process FFmpeg. Observed 2026-12-19 on this host:
Blender 5.3.0 refuses `scene.render.image_settings.file_format = 'FFMPEG'` in `--background`
**and** GUI contexts. `render/encode.py` keeps that declared path and its failure; the delivered
MP4 was encoded by `render/encode.swift` (AVFoundation, preinstalled host tool: no install, no
network, no payment).

## 2. Observations (never results)

- Frame inspection (visual): frames 0, 276, 558, 778, 1619 inspected as images. The Act I
  claim, the orientation lockup, the refusal verdict and the coda wordmark read as declared.
  Frame 778 initially showed **no** DENY: the `stamp` reveal had alpha 0 at its entry frame, so
  the verdict landed on 779. Fixed (stamp is opaque at entry, scale settles), affected frames
  re-captured; frame 778 now carries DENY / exit 5 with the hit.
- Audio was **measured but never heard**: no external decoder exists on this host (no ffmpeg /
  ffprobe) and no listening step is possible for the build agent. Listening stays outside every
  gate; the audio claims here are the gate 3 numbers and `render/audio-receipt.json` only.
- The refusal silence is real in the samples: RMS over frames 768–777 measures 0.0
  (`render/audio-receipt.json`), and gate 3's hit-deny pre-window check passes on it.
- Three voice lines opened on a soft `f` and measured onset ratios below the 0.2 onset floor;
  they were rewritten to open on a stop or voiced `th` and re-measured. `vo-4` was re-timed to
  frame 694 so it ends at 767, before the silence; `vo-4b` ("Exit five.") lands with DENY at
  778. The final evidence is gate 3's 37/37 onset pass.
- The six orientation question lines are the envelope's declared parts as the brief names them,
  not a verbatim prompt transcript (the prompt file was not an allowed input this run); the
  fingerprint is a grid-colour lattice shape, never a fabricated hex string.

## 3. Blind spots named

- **Gate 4 absent**: no live-browser measurement of this render exists at all.
- **Gate 3 samples 16 frames** of 1,620; motion between samples, transition fidelity and motion
  feel are unmeasured.
- Contrast is measured from declared token pairs only; an undeclared pair is unmeasured.
- **Audio: measured, never heard; no external decoder on the host.**
- Gateway gate 3 blind spot `no-live-agent-model-dispatch`: no live agent or model was
  dispatched and the probe's rendered output is a trivial stack, not this piece.
- The stack check cannot express this deliverable's path space (above).
- **The five recipe cards are `documented`, not `verified`**: `type-mask-reveal`,
  `editorial-grid-lockup`, `chart-race-sweep`, `luminance-wipe` and `impact-timed-to-cut` are
  cited by the brief and the stack declaration, but they live in the design workspace outside
  this repository and were not re-read in this run. They are cited as the brief cites them; no
  claim is made that their contents were checked against the built piece.

## 4. Copy provenance and forbidden words

Every on-screen word is named by `docs/promo/brief.md` or the run's `DESIGN.md` (see
`storyboard.md`, "Copy provenance"). The standing guardrails, all honoured:

- `12/12` vs `0/12` appears **only** under the label `on the declared route` — declared-route
  columns of the n=12 batches, never a general conformance claim;
- the `faust.yml` manifest card carries its **EXCERPT** label;
- **"one trust dialog"** — never "no prompt";
- **"No agent orchestrator"** — never "No LLM in the loop".

No conformance claim and no self-scored quality claim appears in this record. Claim
verification is traceability, not re-measurement: the benchmarks and the faust CLI were not
re-run for this cut.

## 5. Limits

- Audio measured but never heard; no external decoder on this host (no ffmpeg/ffprobe). The MP4
  measurements come from the gate-3 stdlib box probe; no external decoder validated the files.
- Gate 4 absent: no live-browser measurement exists.
- 16 sampled frames only; motion feel and transition fidelity are unmeasured.
- Recipe cards `documented`, not `verified` (above).
- The copy was re-derived from `brief.md` and the run's `DESIGN.md` only; no old frames, audio,
  copy deck or render artifact was reused.

## 6. Files of this run

`brief.md`, `DESIGN.md`, `storyboard.md`, `video-spec.json`, `stack-declaration.json`,
`render/make_spec.py`, `render/make_scene.py`, `render/capture.mjs`, `render/make_audio.py`,
`render/encode.swift`, `render/encode.py` (declared Blender path, observed failure),
`render/audio.wav`, `render/poster.png`, `render/audio-receipt.json`,
`render/capture-receipt.json`, `render/vo-metrics.json`, `render/scene.html`,
`gates/gate-1..4.json`, `gateway-run/` (gateway gate records + summary).

The bulky intermediates the run produced — `render/frames/` (1620 PNG), `render/vo/` (voice
stems) and the duplicate `render/piece.mp4` — were pruned from the committed run by the parent;
the reproducibility sources above are kept (see
`docs/promo/faust-promo-single-2026-12-19-record.md`).