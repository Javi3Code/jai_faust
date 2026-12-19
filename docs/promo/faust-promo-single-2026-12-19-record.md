# Record — faust promo, definitive single cut — 2026-12-19

Version name: `faust-promo-single-2026-12-19`. One new version; no existing file was edited,
overwritten or deleted. Run record: `runs/faust-promo-single-2026-12-19/` (brief, DESIGN,
storyboard, spec, gates, verdict, render sources).

## Delivered artifacts

| Artifact | Path | sha256 |
| --- | --- | --- |
| Main 16:9 cut (1920×1080, 30 fps, 1620 frames, 54.0 s, H.264/AAC) | `faust-promo-single-2026-12-19.mp4` | `7439fbda4a7b641a0a4deeec422265f0e34871ffba0a57658a7dcc150c339b28` |
| Poster (last frame, 1619, PNG 1920×1080) | `faust-promo-single-2026-12-19-poster.png` | `e5d17bf815585ce7a04ebb501350c4111cfc5d1ee9bdea48d5feba9bd05f76d5` |

Reproducibility sources (run directory):

| Source | sha256 |
| --- | --- |
| `runs/faust-promo-single-2026-12-19/video-spec.json` | `3db245d1aff0ae8e988c98ef3044e5335cc93b3d8279634fe9c5d3bafa4eb6f5` |
| `runs/faust-promo-single-2026-12-19/render/audio.wav` | `08975fdca2b2aa802d9121711c4a667bd99d4665ddb211f3597c69c6fa1f4b6c` |
| `runs/faust-promo-single-2026-12-19/render/scene.html` | `b7c461143dad52644f05646f8b2f3d8fefe7443e6915b666223efb8d62d9e887` |

## Pruning of the committed run (parent)

The parent pruned the bulky intermediates from the committed run: `render/frames/` (the 1620
captured PNG frames), `render/vo/` (the voice stems) and the duplicate `render/piece.mp4` are
not committed. The reproducibility sources this record names are kept: `video-spec.json`,
`render/audio.wav`, `render/scene.html`, the `render/` scripts (`make_spec.py`,
`make_scene.py`, `capture.mjs`, `make_audio.py`, `encode.swift`, `encode.py`), the receipts
(`audio-receipt.json`, `capture-receipt.json`, `vo-metrics.json`, `poster.png`), `stack-declaration.json`
and the gate records (`gates/`, `gateway-run/`). The run's own `verdict.md` §6 still lists the
pruned intermediates as files the run produced; that listing is the run's history, the pruning
is this record's note.

## Route and front

Front `video` (contract `design/video/AGENTS.md`, skill `video-studio`), resolved through the
capability index. Engine: canvas scene → Playwright-cache `chrome-headless-shell 1255` CDP capture
(1620 frames, 80.0 s) → AVFoundation H.264/AAC encode (`render/encode.swift`; the declared Blender
in-process FFmpeg path is observed unavailable on this host — Blender 5.3.0 refuses
`file_format='FFMPEG'` in background and GUI contexts). Audio: pure-stdlib synthesis + local
`say` voice, mixed to peak −3.1 dBFS.

## Gates (raw records in `runs/faust-promo-single-2026-12-19/gates/`)

- Gate 1 contract (script): pass — 0 errors, 0 warnings, 1 info.
- Gate 2 spec/timing (script): pass — 0 errors, 10/10 checks.
- Gate 3 media/runtime (script): pass — 13 checks; MP4 54.0 s / 1920×1080 / avc1 / 30 fps / mp4a;
  1620 frames; 16 sampled frames min non-background 0.00381, max border occupancy 0.0; audio peak
  −3.1 dBFS, RMS −22.91 dBFS; 37/37 cue onsets.
- Gate 4 live/headless: **gate_unavailable** — no pinned browser MCP on this host.
- Gateway gates (design-full): 1–3 pass, 4 judgement observation gate_unavailable; overall pass.
- Stack declaration check: **refused** — `E_UNRESOLVED_AXIS` on the deliverable path (the gateway
  resolves relative paths against the design root; this deliverable lives in the faust repository,
  the human-declared delivery surface). Recorded, not folded into a pass.

## Limits

- Audio measured but never heard; no external decoder on this host (no ffmpeg/ffprobe). Listening
  is outside every gate.
- Gate 4 absent: no live-browser measurement exists.
- Gate 3 samples 16 frames; motion feel and transition fidelity are unmeasured.
- The six orientation question lines are the envelope's declared parts as the brief names them,
  not a verbatim prompt transcript; the fingerprint is a lattice shape, never a fabricated hex.
- Copy re-derived from `brief.md` and `DESIGN.md` only; no old frames, audio, copy deck or render
  artifact reused.

No commits: `design/` is not a Git worktree, and the faust working tree was left uncommitted by
design (the parent consolidates and deletes the old versions).