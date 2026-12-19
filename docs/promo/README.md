# faust promo video

**This is the only promo version in the repository.** The definitive single cut
`faust-promo-single-2026-12-19` supersedes every earlier dated cut; the previous versions and
their posters have been deleted and no stale reference to them remains in this directory. One
main 16:9 cut and one poster, built from zero for this version name.

## The surviving version

| File | What | Measured (gate 3, 2026-12-19) | sha256 |
| --- | --- | --- | --- |
| `faust-promo-single-2026-12-19.mp4` | main cut, 16:9, 13 shots | 54.0 s, 1920×1080, `avc1` + `mp4a`, 1620 frames @ 30 fps, 48000 Hz stereo audio, 5,406,107 B | `7439fbda4a7b641a0a4deeec422265f0e34871ffba0a57658a7dcc150c339b28` |
| `faust-promo-single-2026-12-19-poster.png` | poster — last frame (1619) of the main cut | PNG 1920×1080, 71,387 B | `e5d17bf815585ce7a04ebb501350c4111cfc5d1ee9bdea48d5feba9bd05f76d5` |

The sha256 values above are the record's (`faust-promo-single-2026-12-19-record.md`); the media
measurements are the run's gate-3 record
(`runs/faust-promo-single-2026-12-19/gates/gate-3.json`): duration 54.0 s (±1 frame), size
1920×1080, video track `avc1`, fps 30.0 (±0.5), audio track `mp4a`, frame count 1620 == 1620,
16 sampled frames (min non-background ratio 0.00381 ≥ 0.002, max border occupancy 0.0 ≤ 0.005),
audio peak −3.1 dBFS (≤ −1), RMS −22.91 dBFS (≥ −40), 37/37 cue onsets.

## Gate results (raw records in `runs/faust-promo-single-2026-12-19/gates/`)

- **Gate 1 contract** (script): pass — 0 errors, 0 warnings, 1 info.
- **Gate 2 spec/timing** (script): pass — `ok: true`, 0 errors, 10/10 checks (schema, unique
  shot ids, gapless coverage 13 shots = 1620 frames, 37 audio cues, safe area, text floor,
  colours, motion ≤ 24 px/frame, transitions, contrast).
- **Gate 3 media/runtime** (script): pass — 13 checks, as measured above.
- **Gate 4 live/headless**: **`gate_unavailable`** — no pinned browser MCP on this host; never
  folded into a pass.
- **Gateway gates (design-full)**: 1–3 pass, 4 judgement observation `gate_unavailable`; overall
  pass (`runs/faust-promo-single-2026-12-19/gateway-run/summary.json`).
- **Stack declaration check**: **refused** — `E_UNRESOLVED_AXIS` on the deliverable path: the
  gateway resolves relative paths against the design root, and this deliverable lives in the
  faust repository, the human-declared delivery surface. Recorded, not folded into a pass.

## What the cut claims, and the guardrails

Every on-screen claim was re-checked against the repository before publication. The standing
guardrails, all honoured in the cut:

- `12/12` vs `0/12` appears **only** under the label `on the declared route` (declared-route
  columns of the n=12 batches; never a general conformance claim);
- the `faust.yml` manifest card carries its **EXCERPT** label;
- **"one trust dialog"** — never "no prompt";
- **"No agent orchestrator"** — never "No LLM in the loop";
- the six orientation question lines are the envelope's declared parts as the brief names them,
  not a verbatim prompt transcript; the `envelope_fingerprint` is a lattice shape, never a
  fabricated hex string.

The row-by-row provenance and the honest verdict are in `verdict.md`.

## Honest limits (from `verdict.md`)

- Audio was measured (format, peak, RMS, cue onsets), **never heard**; no external decoder on
  this host (no ffmpeg/ffprobe). Listening is outside every gate.
- Gate 4 was `gate_unavailable`: no live-browser measurement of this render exists.
- Gate 3 samples 16 of 1,620 frames; motion feel and transition fidelity are unmeasured.
- The five recipe cards are `documented` (cited by the brief and the stack declaration), not
  `verified` — they were not re-read in this run.
- Claim verification is traceability, not re-measurement: the benchmarks and the faust CLI were
  not re-run.

## Index

- `faust-promo-single-2026-12-19-record.md` — the delivery record: artifacts, sha256, route and
  front, gates, limits.
- `DESIGN.md` — the design rationale actually used for this cut.
- `storyboard.md` — the shot and timing plan, from the run's `video-spec.json`.
- `verdict.md` — the honest verdict: gates, refusals, observations, blind spots.
- `brief.md` — the design input (kept as-is; it makes no claim about this version).
- `runs/faust-promo-single-2026-12-19/` — the run record: `video-spec.json`, `DESIGN.md`,
  `storyboard.md`, `verdict.md`, `stack-declaration.json`, `gates/`, `gateway-run/`, and the
  reproducibility sources (`render/scene.html`, `render/audio.wav`, the `render/` scripts and
  the gate records). The bulky intermediates (`render/frames`, `render/vo`, the duplicate
  `render/piece.mp4`) were pruned from the committed run by the parent; see the record.