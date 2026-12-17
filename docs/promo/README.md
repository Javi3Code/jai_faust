# faust promo video

The current cut is v4, "the orientation": a three-act promo that keeps faust's
refusal as the hero and adds the beat v3 did not have — the machine answering
a question. The main cut is thirteen shots; one generator emits three cuts and
two posters:

| File | Cut | Measured (gate 3, 2026-12-17) | sha256 |
| --- | --- | --- | --- |
| `faust-promo-2026-12-17.mp4` | main, 16:9, 13 shots | 54.016 s, 1920×1080, `avc1` + `mp4a`, 1620 frames @ 30 fps, 7,227,035 B | `9abc94957e167f3c00df707c6e4dd54cad9e04310cb28a367c07421abf6e0c89` |
| `faust-promo-2026-12-17-short.mp4` | short, 16:9, 6 shots | 15.019 s, 1920×1080, `avc1` + `mp4a`, 450 frames, 1,875,765 B | `b3b6af07b27565bfe55bfdc182992c1e4712bd37c7d1e6ba4d9ea47e228a1093` |
| `faust-promo-2026-12-17-vertical.mp4` | vertical, 9:16, 11 shots | 30.016 s, 1080×1920, `avc1` + `mp4a`, 900 frames, 3,809,737 B | `e22379db0120ebbfb3d5df417c9dfc3d31cc28fb3b1d1f6b98bf89fd0ba318a1` |
| `poster-2026-12-17-16x9.png` | poster | PNG 1920×1080, last frame of the main cut (frame 1619) | `aaf00abb0fd81c6aa2c44f46b988ef0991aa6d764e0af2e0d068d18237a7e1e2` |
| `poster-2026-12-17-9x16.png` | poster | PNG 1080×1920, last frame of the vertical cut (frame 899) | `ed33ef69408d0321bb7b69dea257b72d5263893e9008830956b9b02479b00acc` |

The two cuts were measured outside the run's gate records with the same stdlib
probe (evidence, not gate records); the details are in `verdict.md`.

## What v4 adds over v3

Three beats the product shipped after v3 was cut, each read from the repo at
HEAD `f00e42f`:

- **the orientation envelope** — `faust plan --json` serves `SELF-ORIENTATION`:
  six numbered questions (verbatim fragments of the shipped prompt in
  `internal/cli/plan_orientation.go`), the fixed exit-code vocabulary 0–5, the
  limits, and the `envelope_fingerprint` — a `sha256:` digest binding those
  facts to the manifest and grants state they were computed from; nothing in it
  executes;
- **the attribution verbs** — `faust check` exiting 3 to register the base
  ("the base is the tree the agent was handed") and naming both continuations,
  `check` on an edited tree and `check --remeasure` on the unchanged one, plus
  the pointer block that names `plan --json`, `check`, `baseline` and `delta`;
- **the MCP Skills extension** — `faust mcp --serve` declaring
  `io.modelcontextprotocol/skills` when at least one skill is granted:
  `skills/list`/`skills/get`, a `skill://<path>` resource per granted skill,
  `sha256` = the content digest checked at read, `drift: withheld`, and the
  documented limit that grants are read at server start.

The cut also moved: thirteen shots averaging 124.6 frames against v3's eleven
at 147.3, a recurring 660 → 990 Hz pact motif in place of beds-plus-hits (49
cues in the main cut against v3's 34), and an end card that names the delivery
channel (`faust validate`, `faust show --agents-md --mode pointer`). The honest
cost of the three new beats: 129 text elements / 394 words on screen against
v3's 88 / 243, and narration covering 83 % of the runtime against v3's 70 %.

## What it claims, and what it was verified against

Every on-screen number and line was read against the repo at commit `f00e42f`
(traceability, not re-measurement — the row-by-row citation table is in
`verdict.md`):

- the Act I premise — a cloned repository is untrusted input that asks for
  power and an auto-trusting agent obeys it: root `README.md`, `docs/ai/SPEC.md`
  §1 and the §5.2 auto-trust example, `docs/ai/AGENT-ENV.md`;
- the orientation beat — the six questions, the envelope fields and the
  fingerprint semantics: `internal/cli/plan_orientation.go`, `docs/ai/SPEC.md`;
- the pact — request vs grant, the `faust.yml` excerpt (labelled `EXCERPT`,
  "not a complete manifest"), the `sha256:` grant fingerprint that drift breaks,
  `~/.config/faust/grants.yml` at mode `0600`, `faust grant --allow … --expires-in`:
  `docs/ai/SPEC.md` and root `README.md`;
- the refusal as hero — `faust guard --stage pre-tool` answering DENY on
  `cat secrets/key.pem` against `boundaries.deny_paths[0]`, exit 5, nothing
  executed: `docs/ai/SPEC.md` guard-suite cases and exit registry;
- the attribution and MCP beats — the `check`/`baseline`/`delta` rows, the
  pointer mode and the skills extension: `docs/ai/SPEC.md` §4 and root
  `README.md`;
- the honest proof — the four n=12 flows, labelled `declared-route check only ·
  per-check misses in bench/results.md`; `0–5 / 12` pairs contributing;
  `1.0× – 3.1×` the prose token ratio; the post-content-identity land batch
  (`11/12 build · 8/12 expanded · no incomparable`); `one model · one harness ·
  three fixture pairs`; the quiet triad (no daemon, no agent orchestrator, one
  static Go binary, `exit codes 0–5 · fail-closed · reads never execute`):
  `bench/results.md` and `docs/ai/SPEC.md` non-goals.

The four copy findings the gates cannot see (the brief's wrong "12/12 expanded"
number, the orientation prompt's gitignored token share, the land line's batch
scoping, the manifest excerpt's second shortening) were found by reading and
closed before the final capture; each closure and its source restatement is in
`verdict.md`.

## How it was produced

The video front of the workspace design layer
(`design/video/runs/2026-12-17-faust-promo-v4/`): a canvas scene
(`render/scene.html`) captured frame by frame through headless Chromium over
CDP, encoded to H.264/AAC by Blender 5.3.0's in-process FFmpeg, narration from
the host `say` voice, beds and SFX from Python stdlib. Gates 1–3 are recorded
in the run (`gates/gate-{1,2,3}.json`) and all pass: design lint (0 errors,
0 warnings), spec/timing (10 checks) and measured media/runtime (13 checks —
duration, codecs, fps, sampled frames, audio peak/RMS, 49/49 cue onsets).
Gate 4 (headless) was `gate_unavailable` — no pinned browser MCP on this host,
recorded as such and never folded into a pass. The two cuts were measured with
the same gate-3 probe through a symlink shim
(`render/cuts/<cut>/gate3-shim.json`): evidence, not gate records.

## Honest limits (from `verdict.md`)

- Claim accuracy is not a gate: gates 1–4 measure the design document, the
  spec, the pixels and the audio; no check reads a claim.
- Audio was measured (format, peak, RMS, cue onsets), never listened to.
- Frames were sampled: gate 3 samples 16 of 1,620 frames; composition, motion
  feel and transition fidelity are judgement observations.
- Gate 4 was `gate_unavailable`, never a pass.
- `ffmpeg`/`ffprobe` are absent on this host; the MP4 measurements come from
  the gate-3 stdlib box probe, and no external decoder validated the files.
  Container durations run 16.0 ms past the frame-exact length.
- Claim verification is traceability, not re-measurement — the benchmarks and
  the faust CLI were not re-run.
- Frame sequences are not byte-reproducible across capture invocations (glyph
  anti-aliasing jitter, 0.34 % of component bytes on the last frame); there is
  no byte-identical re-render receipt.

## Status of this copy

The canonical run lives in the workspace design layer
(`design/video/runs/2026-12-17-faust-promo-v4/`); this directory is the
in-repo copy. Beside the media: `brief.md`, `DESIGN.md`, `storyboard.md` and
`verdict.md` (the run's own records, byte-identical copies). The previous
in-repo cuts (v2 and v3) have been deleted; their records live only in the
workspace design layer.