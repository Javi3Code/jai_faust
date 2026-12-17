# faust promo video

The current cut is v3, "the pact": a three-act promo that builds faust's refusal
as the hero. One generator emits three cuts and two posters:

| File | Cut | Measured (gate 3, round 3) | sha256 |
| --- | --- | --- | --- |
| `faust-promo-2026-12-16.mp4` | main, 16:9 | 54.016 s, 1920×1080, `avc1` + `mp4a`, 1620 frames @ 30 fps, 6,670,457 B | `a37896efbaee46e779d679ee3fcc32a5a5137bc9223553089e0aaa6e8cbfc54e` |
| `faust-promo-2026-12-16-short.mp4` | short, 16:9 | 15.019 s, 1920×1080, `avc1` + `mp4a`, 450 frames | `180562517b92b32960a591f6ac4be66f8171ba1816583ce8f08a6a2dca80bc89` |
| `faust-promo-2026-12-16-vertical.mp4` | vertical, 9:16 | 30.016 s, 1080×1920, `avc1` + `mp4a`, 900 frames | `87f07b44fb2f765675e383557d9a0c41e72b8a4a76539974dcb656af45e02723` |
| `poster-2026-12-16-16x9.png` | poster | PNG 1920×1080, last frame of the main cut | `4bff95d0150cdabcb94b9a585c3c503de5fb80004776c2923a37244ba17cee45` |
| `poster-2026-12-16-9x16.png` | poster | PNG 1080×1920, last frame of the vertical cut | `a40ebbd0589a6a7450f7122dbc6ad536b2e35cba0eb5b4f94748d5773714124f` |

The two cuts were measured outside the run's gate records with the same stdlib
probe (evidence, not gate records); the details are in `verdict.md`.

## What it claims, and what it was verified against

Every on-screen number and line was read against the repo at commit `55da691`
(traceability, not re-measurement — the row-by-row citation table is in
`verdict.md`):

- the Act I premise — a cloned repository is untrusted input that asks for
  power and an auto-trusting agent obeys it: root `README.md`, `docs/ai/SPEC.md`
  §1 and the §5.2 auto-trust example, `docs/ai/AGENT-ENV.md`;
- the pact — request vs grant, the `faust.yml` excerpt (labelled `EXCERPT`,
  "not a complete manifest"), the `sha256:` grant fingerprint that drift breaks,
  `~/.config/faust/grants.yml` at mode `0600`, `faust grant --allow … --expires-in`:
  `docs/ai/SPEC.md` and root `README.md`;
- the refusal as hero — `faust guard --stage pre-tool` answering DENY on
  `cat secrets/key.pem` against `boundaries.deny_paths[0]`, exit 5, nothing
  executed: `docs/ai/SPEC.md` guard-suite cases and exit registry;
- the honest proof — the four n=12 flows, labelled `declared-route check only ·
  per-check misses in bench/results.md`; `0–5 / 12` pairs contributing;
  `1.0× – 3.1×` the prose token ratio; `one model · one harness · three fixture
  pairs`; the quiet triad (no daemon, no agent orchestrator, one static Go
  binary, `exit codes 0–5 · fail-closed · reads never execute`):
  `bench/results.md` and `docs/ai/SPEC.md` non-goals.

The five copy findings the gates cannot see (the s8 numerals scoping, the
fixture-pair count, the "no prompt" line, the manifest pane shape, "No LLM in
the loop") were found by reading in round 2 and closed in round 3; each closure
and its source restatement is in `verdict.md`.

## How it was produced

The video front of the workspace design layer
(`design/video/runs/2026-12-16-faust-promo-v3/`): a DOM/canvas scene
(`render/scene.html`) captured frame by frame through headless Chromium over
CDP, encoded to H.264/AAC by Blender 5.3.0's in-process FFmpeg, narration from
the host `say` voice, beds and SFX from Python stdlib. Gates 1–3 are recorded
in the run (`gates/gate-{1,2,3}.json`): design lint, spec/timing, and measured
media/runtime; gate 4 (headless) was `gate_unavailable` — no pinned browser MCP
on this host, recorded as such and never folded into a pass.

Three correction rounds, all recorded in `verdict.md`: rounds 1–2 (2026-12-16)
closed the two gate-3 findings (an empty frame 0, four audio cue onsets below
the criterion) by minimum fixes inside the run's own generators; round 3
(2026-12-17) closed the five copy findings — the copy deck and one narration
line changed, frames recaptured, all three cuts, both posters and gates 1–3
re-made. No threshold was touched and no check was skipped.

## Honest limits (from `verdict.md`)

- Claim accuracy is not a gate: gates 1–4 measure the design document, the
  spec, the pixels and the audio; no check reads a claim.
- Audio was measured (format, peak, RMS, cue onsets), never listened to.
- Frames were sampled: gate 3 samples 14 of 1,620 frames; composition, motion
  feel and transition fidelity are judgement observations.
- Gate 4 was `gate_unavailable`, never a pass.
- `ffmpeg`/`ffprobe` are absent on this host; the MP4 measurements come from
  the gate-3 stdlib box probe, and no external decoder validated the files.
- Claim verification is traceability, not re-measurement — the benchmarks and
  the faust CLI were not re-run.

## Status of this copy

The canonical run lives in the workspace design layer; this directory is the
in-repo copy. Beside the media: `brief.md`, `DESIGN.md`, `storyboard.md` and
`verdict.md` (the run's own records, byte-identical copies). The previous cut
(v2: one 30 s 16:9 video, no posters) is archived at `archive/v2/`.