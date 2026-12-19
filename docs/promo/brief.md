# Brief — faust promo, the definitive single cut

Version-agnostic design input for the single definitive cut `faust-promo-single-2026-12-19`.
This brief is a design input, not a verbatim transcript of the original request: it states what
the promo must communicate and the constraints the cut must honour. The cut was built from zero
from this brief and the design contract (`DESIGN.md`); the delivery record is
`faust-promo-single-2026-12-19-record.md` and the run record is
`runs/faust-promo-single-2026-12-19/`.

## Decision the piece must enable

An AI engineer who has never heard of `faust` feels, in Act I, that a cloned repository is
untrusted input that asks for power; sees in Act II that faust splits the request from the grant
— a committed `faust.yml`, a fingerprint, a machine-owned grant, an agent that can ask *what may
I do now* and get facts instead of permission, and a refusal that is the product (`DENY`,
`exit 5`, nothing executed) — and sees that the same boundary works after the fact (`faust
check`: `exit 3` registers the base and names both continuations; a granted skill is served with
its digest and withheld on drift); then sees, in Act III, the honest proof — behaviour bought,
token economy not bought, the declared-route comparison and the land batch declared — and leaves
knowing two commands: `faust validate` and the pointer block.

## Audience

AI engineers, skeptical of hype, who read a terminal faster than a paragraph. Everything
on-screen is a word, a code line or a number; the argument is carried by motion and sound.

## One-line concept

**A pact with a question built in: the repository asks for power, the machine answers with
facts — a fingerprint, a grant, a refusal — and the agent's first move is to ask what it may
do now, never to assume.**

## Emotional arc (three acts + coda)

1. **Act I — the scene (0–11.4 s, frames 0–342): calm → dread.** A clone lands; its config asks
   for an MCP server, a skill, a service, a boundary; auto-trust obeys. The tension rule grows
   and the heartbeat bed tightens; the act ends on a luminance wipe.
2. **Act II — the pact (11.4–37.0 s, frames 342–1110): order → the beat → the slam → the
   repair.** Declare (`faust.yml` excerpt), then **the orientation** — `faust plan --json`
   serves `SELF-ORIENTATION`: six numbered questions, the 0–5 exit codes, the limits, the
   `envelope_fingerprint` — then the seal and the grant, then 10 frames of true silence and the
   refusal (`$ faust guard --stage pre-tool` → `cat secrets/key.pem` → **DENY** /
   `boundaries.deny_paths[0]` / `secrets/key.pem` / `exit 5` / nothing executed), then the
   attribution (`$ faust check`, `exit 3`, both continuations, and the pointer block that names
   them) and the MCP skills beat (granted only, `skill://<path>`, `sha256 = the content digest`,
   digest checked at read, `drift: withheld`, and the documented limit: grants read at server
   start).
3. **Act III — proof and honesty (37.0–50.8 s, frames 1110–1524): dry relief.** `12/12` against
   `0/12` **on the declared route**, four flows at n=12; then the honest half — "It buys
   behaviour. / Not tokens." with `0–5 / 12` pairs contributing, `1.0× – 3.1×` the prose token
   ratio, the land batch (`11/12 build · 8/12 expanded · no incomparable`) and the limits line;
   then the quiet triad: no daemon, no agent orchestrator, one static Go binary.
4. **Coda — wordmark and call to action (50.8–54.0 s, frames 1524–1620).** `faust`, "the pact
   between a repo and your agent", then the pane: `$ faust validate`,
   `$ faust show --agents-md --mode pointer`, `README.md · docs/ai/SPEC.md`. The last frame
   (1619) is the poster.

## Surprise mechanism

The refusal is designed twice over — **silence** (the pact bed stops 10 frames before the hit;
frames 768–777 carry no cue, and the gap measures 0.0 RMS in `render/audio-receipt.json`)
followed by the one designed `hit-deny` event and a **visual verdict** landing on the same frame
(778) as `DENY` / `exit 5`. The second surprise: **the machine answers a question** — the
orientation beat turns the envelope into six counted lines, one per question, with six ascending
pings; the first time in the piece the machine speaks without an order being given.

## Declared universe

**Technological** (dominant, no accent universe). Palette seeds: Terminal Black (`#0A0F0D`),
Phosphor Green (`#4ADE80`), Circuit Blue (`#38BDF8`), Grid Grey (`#26302B`), Signal Amber
(`#FBBF24`), plus Ink (`#F2F7F4`), Chrome (`#C9D1D9`) and Panel (`#121C18`). Grammar carried:
grid-first geometry (the seam, hairline rules, the fingerprint lattice), monospace for data and
commands, sans display for claim lines, amber only for state change. Pitfalls refused: amber is
not used for everything, the lattice is a single hash row, no decoration without a datum, no
constant micro-motion.

## Recipe stack

`{universe} × {composition} × {typography} × {motion} × {transition} × {finishing} × {sound cue}`

- universe: **Technological**
- composition: per-act, not one template — symmetric two-owner beats (declare, seal and grant),
  a two-column question/envelope lockup (orientation), a centred verdict (refusal), a
  two-column proof and callout pair (behaviour, honesty), a centred wordmark (coda); the shared
  grid is the 96 px safe margin and the 1920/16 column.
- typography: `type-mask-reveal` — claim lines rise through a clipped mask; terminal lines type
  on in place; the six question lines enter as a numbered stagger (12 frames per line, frames
  498–558), never pop-ins. The one exception: the opening prompt line is on screen from frame 0,
  so the first frame carries the image instead of a cursor.
- motion: `chart-race-sweep` reduced to the data callouts (the `12/12` / `0/12` stamps and the
  `0–5 / 12` / `1.0× – 3.1×` callouts settle with an `easeOut` scale stamp); rules and the seam
  grow (`growx`/`growy`) with linear easing; speed ceiling 24 px/frame.
- transitions: **two designed recipes** — `luminance-wipe` (the Act I→II turn and the
  refusal→attribution release) and `wipe` (the 14 px Circuit scan bar on the orientation-seam
  beats). Every other beat is a plain `cut` (2 frames, no overlay) — the absence of a transition,
  not a third recipe. Every transition ≤ half its shot.
- finishing: flat screen-emissive look, **no grain / vignette / halation** (declared absent by
  decision).
- sound cue families: `ambient-bed` (threat / clean pad / airy pad / quiet pad / resolved coda),
  `percussive-impact` + a recurring **pact motif** (660 → 990 Hz): `hit-deny` (the hero hit),
  the six counted pings of the orientation beat, the digest double ping, `verified`, `withhold`,
  the two `branch` notes of `faust check`, the seal, the grant confirm, the stamps, the resolve
  chord and the final bell; `voice-narration` (local `say`).

Cards cited from the design workspace's video-studio skill
(`design/video/.agents/skills/video-studio/references/recipes/`): `type-mask-reveal`,
`editorial-grid-lockup`, `chart-race-sweep`, `luminance-wipe`, `impact-timed-to-cut`. They are
`documented` (cited here and by the stack declaration), not `verified` — they were not re-read
when the cut was built.

## Formats (one source of truth)

One definitive main cut and its poster; one generator emits both from one spec, one copy deck
and one cue sheet:

| Artifact | Format | Frames | Duration | Path |
| --- | --- | --- | --- | --- |
| main | 1920×1080, 30 fps | 1620 | 54.0 s | `faust-promo-single-2026-12-19.mp4` (run: `video-spec.json`) |
| poster | PNG 1920×1080 | — | — | `faust-promo-single-2026-12-19-poster.png` (frame 1619; run: `render/poster.png`) |

## Guardrails (claim accuracy)

- `12/12` vs `0/12` appears **only** under the label `on the declared route` — the
  declared-route columns of the n=12 batches; never a general conformance claim.
- The `faust.yml` manifest card carries its **EXCERPT** label.
- **"one trust dialog"** — never "no prompt".
- **"No agent orchestrator"** — never "No LLM in the loop".
- The repo carries three fixture pairs — never a different count.
- The six orientation question lines are the envelope's declared parts as this brief names them
  (what may I do now, what is granted, what is denied, the limits, the 0–5 exit codes, the
  fingerprint), not a verbatim transcript of the shipped prompt; the `envelope_fingerprint` is a
  grid-colour lattice shape, never a fabricated hex string.
- No invented metric or capability; every on-screen claim is re-checked against the repository
  before publication.

## Constraints

- Local tools only: `node`, `python3` (stdlib), host `say`; the Playwright-cache
  `chrome-headless-shell 1255` already on this host; zero payments, no network in the render
  path, no installs.
- Engine: canvas scene (`render/scene.html`, a pure function of the frame index) captured frame
  by frame over CDP (`render/capture.mjs`; 1620 frames, 80.0 s wall) and encoded to H.264/AAC.
  The declared Blender in-process FFmpeg path is observed unavailable on this host (Blender
  5.3.0 refuses `file_format='FFMPEG'`); the delivered encode is `render/encode.swift`
  (AVFoundation). `ffmpeg` / `ffprobe` are absent on this host: the MP4 probe is gate 3's stdlib
  box probe. Gate 4 is `gate_unavailable`: no pinned browser MCP.
- Safe margin 96 px; text floor 29 px (`ceil(0.026 × 1080)`); every used size at or above it.
- Audio: stdlib synthesis plus the local `say` voice (Samantha, rate 205); measured peak
  −3.1 dBFS, RMS −22.91 dBFS, 37/37 cue onsets (gate 3). Measured but never heard: no external
  decoder on this host, and listening is outside every gate.

## Non-goals

- No conformance claim and no self-scored quality claim; measured numbers and named limits only.
- No caption strip: narration is un-captioned by design.
- No dense table: the measured flows appear as one comparison and one callout pair.
- No fake terminal output: every command, rule, path, exit code, field and number shown is named
  by this brief or the design contract.
- No external asset, logo, stock footage or generative weight.
- No reuse of any earlier cut's frames, audio, copy deck or render artifacts: this cut was built
  from zero.