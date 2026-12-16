# faust promo video

`faust-promo-2026-12-16.mp4` — the 30-second promo explainer for faust.
Run `2026-12-16-faust-promo-v2`, dated 2026-12-16 (second cut). Measured by the
run's gate 3: 30.016 s, 1920×1080, H.264 `avc1` + AAC `mp4a`, 900 frames,
4,171,962 bytes; `sha256 5f4e181be48ee1d94c79ff1dbcb8dba4d96e3564854acafa63e15e4268dd93e9`
(matches the run's render receipt).

## What it claims, and what it was verified against

Every on-screen number and name was read from the repo at commit `d185d72`
(traceability, not re-measurement):

- the n=12 A/B table (shot s6) — `bench/results.md`: per flow, 12/12 against
  0/12 on the declared-route column, contributing pairs 5/12, 0/12, 1/12,
  0/12, token ratios 1.0x / 2.2x / 3.1x / 2.6x, and the `one model, one
  harness` limit (§12.4);
- the content-identity shot (s7, commit `d185d72`) — `docs/ai/SPEC.md` §4.3
  and the identity paragraph: `kind: "content"`, empty `sha`, `sha256:` digest
  over repo files, read-only, git-resolved path byte-identical; the measured
  cost shown (6 of 12 faust runs) is in `bench/results.md`;
- the contract, grant and guard shots (s1–s5, s8) — `docs/ai/SPEC.md` and the
  root `README.md` at `d185d72`.

## How it was produced

The video front of the workspace design layer
(`design/video/runs/2026-12-16-faust-promo-v2/`): Blender 5.3.0 headless with a
deterministic scene renderer, narration from the host `say` voice, stdlib audio.
Gates 1–3 are recorded in the run (`gates/gate-{1,2,3}.json`): design lint,
spec/timing, and measured media/runtime; gate 4 (headless) was
`gate_unavailable` — engine not web-based, no pinned browser. Determinism was
checked: 9/9 re-rendered frames pixel-identical.

## Honest limits (from `verdict.md`)

- Audio was measured (peak, RMS, cue onsets), never listened to.
- Captions were not cross-checked against the narration audio.
- Visual quality, composition and motion feel are judgement observations.
- Claim traceability is reading the sources, not re-measurement — the
  benchmarks and the CLI were not re-run.

## Status of this copy

The canonical run lives in the workspace design layer; this directory is the
in-repo copy. Beside the video: `brief.md`, `DESIGN.md`, `storyboard.md` and
`verdict.md` (the run's own records, byte-identical copies).
