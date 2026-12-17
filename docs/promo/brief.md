# Brief — faust promo, fourth cut (v4) — the orientation

Run: `design/video/runs/2026-12-17-faust-promo-v4/`
Request (verbatim, human, 2026-12-17, relayed by the parent): *"deja video design nuevo
actualizado elimina antiguos, dejalo en el repo"* — produce a new, updated faust promo video
(v4) that supersedes v3; the parent swaps it into the repo and deletes the old files. This
run's scope is `design/video/runs/` only.

## Honest critique of v3 (the starting point)

`runs/2026-12-16-faust-promo-v3/` is a solid three-act cut (54 s main, 15 s short, 30 s
vertical, two posters) whose copy a five-correction round fixed. As a creative director:

1. **It holds too long on static cards.** Eleven shots average 147 frames (4.9 s); the
   declare beat (s4) runs 150 frames with seventeen text elements on screen. Tension built in
   Act I is spent on dwell time, not on arrivals.
2. **It stops at the grant boundary, and the product moved.** Since v3 the product added the
   `orientation` envelope of `faust plan --json` (the self-orientation prompt, the fixed 0–5
   exit-code vocabulary, the limits and `envelope_fingerprint`), the MCP Skills extension
   (`skills/list`, `skills/get`, `skill://` resources, digest verified at read), the
   attribution verbs (`faust check` / `baseline` / `delta`, exit 3 registering the base and
   naming both honest continuations) and a pointer block that names all of it. A v4 that
   ignored those would be a film of a product that is no longer the one shipped.
3. **The words-per-card budget drifts.** v3 labels its own s4 and s8 as dense after the copy
   fixes; the honest half (s9) carries five texts plus a limits line.
4. **Sonic identity is a bed plus hits, not a motif.** v3 has 34 crafted cues but nothing that
   recurs and means something.
5. **The end card asks for one command** (`$ faust validate`) and never names the delivery
   channel the product now ships (`show --agents-md --mode pointer`).

This cut keeps the three acts, the refusal as the boundary hero and the honest-evidence act,
and refuses v3's dwell: thirteen shots averaging 125 frames (v3: 147), the declare card cut to
eight manifest lines, and three new beats (orientation, attribution, MCP skills). The honest
cost of those three beats: measured on the specs, v4 puts 129 text elements / 394 words on
screen where v3 put 88 / 243, and its narration covers 83 % of the runtime (v3: 70 %).

## Decision the piece must enable

An AI engineer who has never heard of `faust` feels, in Act I, that a cloned repository is
untrusted input that asks for power; sees in Act II that faust splits the request from the
grant — a committed `faust.yml`, a fingerprint, a machine-owned grant, an agent that can ask
*what may I do now* and get facts instead of permission, and a refusal that is the product
(`DENY`, `exit 5`, nothing executed) — and sees that the same boundary works after the fact
(`faust check`: `exit 3` registers the base and names both ways on; a granted skill is served
with its digest and withheld on drift); then sees, in Act III, the honest proof — behaviour
bought, token economy not bought, limits and the post-content-identity land-and-consume batch
declared — and leaves knowing two commands: `faust validate` and the pointer block.

## Audience

AI engineers, skeptical of hype, who read a terminal faster than a paragraph. Everything
on-screen is a word, a code line or a number; the argument is carried by the narration.

## One-line concept

**A pact with a question built in: the repository asks for power, the machine answers with
facts — a fingerprint, a grant, a refusal — and the agent's first move is to ask what it may
do now, never to assume.**

## Emotional arc (three acts + coda)

1. **Act I — the scene (0–11.4 s, 342 f): calm → dread.** A clone lands; its config asks for
   an MCP server, a skill, a service, a boundary; auto-trust obeys. The tension rule grows and
   the heartbeat bed tightens; the act ends on a luminance wipe.
2. **Act II — the pact (11.4–38.8 s, 342–1164 f): order → the beat → the slam → the repair.**
   Declare (`faust.yml` excerpt), then **the orientation** — `faust plan --json` serves
   `SELF-ORIENTATION`: six numbered questions, the 0–5 exit codes, the limits, the
   `envelope_fingerprint` — then the seal and the grant, then 10 frames of true silence and
   the refusal (`$ faust guard --stage pre-tool` → `cat secrets/key.pem` → **DENY** /
   `boundaries.deny_paths[0]` / `secrets/key.pem` / `exit 5` / nothing executed), then the
   attribution (`$ faust check`, exit 3, both continuations, and the pointer block that names
   them) and the MCP skills beat (granted only, `skill://<path>`, `sha256 = the content
   digest`, digest checked at read, `drift: withheld`, and the documented limit: grants read
   at server start).
3. **Act III — proof and honesty (38.8–50.8 s, 1164–1524 f): dry relief.** `12/12` against
   `0/12` on the declared route, four flows at n=12; then the honest half — "It buys
   behaviour. / Not tokens." with `0–5 / 12` pairs contributing, `1.0× – 3.1×` the prose token
   ratio, the post-content-identity land batch (`11/12 build · 8/12 expanded · no
   incomparable`) and the limits line; then the quiet triad: no daemon, no agent orchestrator,
   one static Go binary.
4. **Coda — wordmark and call to action (50.8–54.0 s, 1524–1620 f).** `faust`, "the pact
   between a repo and your agent", then the pane: `$ faust validate`,
   `$ faust show --agents-md --mode pointer`, `README.md · docs/ai/SPEC.md`. The last frame
   is the poster.

## Surprise mechanism

The refusal is still designed twice over — **silence** (the pact bed stops 10 frames before
the hit, measured 0.0 RMS over frames 768–777 in `render/audio.wav`) followed by the one
designed `hit-deny` event and a **visual verdict** landing on the same frame (778) as
`DENY` / `exit 5`. The second surprise is new and is the reason for the cut: **the machine
answers a question**. After the seam establishes two owners, the orientation beat turns the
envelope into six counted lines, one per question of the shipped prompt, with six ascending
pings — the first time in the piece the machine speaks without an order being given.

## Declared universe

**Technological** (dominant, no accent universe) — `references/art-direction-universes.md`,
Technological section. Palette seeds: Terminal Black (`#0A0F0D`), Phosphor Green (`#4ADE80`),
Circuit Blue (`#38BDF8`), Grid Grey (`#26302B`), Signal Amber (`#FBBF24`), plus Ink
(`#F2F7F4`), Chrome (`#C9D1D9`) and Panel (`#121C18`). Grammar carried: grid-first geometry
(the seam, hairline rules, one hex lattice), monospace for data and commands, sans display for
claim lines, amber only for state change. Pitfalls avoided: amber is not used for everything,
the lattice is one hash row, no constant micro-motion.

## Recipe stack

`{universe} × {composition} × {typography} × {motion} × {transition} × {finishing} × {sound cue}`

- universe: **Technological**
- composition: per-act, not one template — symmetric two-owner seam beats (declare, seal and
  grant), a two-column question/envelope lockup (orientation), a centred verdict (refusal), a
  two-column proof and callout pair (behaviour, honesty), a centred wordmark (coda); the
  shared grid is the 96 px safe margin and the 1920/16 column.
- typography: `type-mask-reveal` — claim lines rise through a clipped mask; terminal lines
  type on in place; the six questions enter as a five-frame numbered stagger (`rise`/`in`
  grammar), never pop-ins.
- motion: `chart-race-sweep` reduced to the data callouts (the `12/12` / `0/12` stamps and the
  `0–5 / 12` / `1.0× – 3.1×` callouts settle with an `easeOut` scale stamp); rules and the
  seam grow (`growx`/`growy`) with linear easing.
- transitions: **two designed recipes** — `luminance-wipe` (the Act I→II turn and the
  refusal→attribution release) and `wipe` (the 14 px Circuit scan bar on the orientation-seam
  beats s4, s6, s9). Every other beat is a plain `cut` (2 frames, no overlay) — the absence of
  a transition, not a third recipe.
- finishing: flat screen-emissive look, **no grain / vignette / halation**
  (`grain-vignette-halation` explicitly absent by decision).
- sound cue families: `ambient-bed` (5 designed beds: threat / clean pad / airy pad / quiet
  pad / resolved coda), `percussive-impact` + a recurring **pact motif** (660 → 990 Hz):
  `hit-deny` (the hero hit), the six counted pings of the orientation beat, the digest double
  ping, `verified`, `withhold`, the two `branch` notes of `faust check`, the seal, the grant
  confirm, the stamps, the resolve chord and the final bell; `voice-narration` (local `say`).

Cards cited from `.agents/skills/video-studio/references/recipes/`.

## Formats (one source of truth)

All three cuts are emitted by one generator, `render/make_specs.py`, from one copy deck, one
palette and one cue-sheet grammar; `render/scene.html` renders any spec whose `size` and
`shots` it is given:

| Cut | Format | Frames | Duration | Path |
| --- | --- | --- | --- | --- |
| main | 1920×1080, 30 fps | 1620 | 54.0 s | `video-spec.json`, `render/piece.mp4` |
| short | 1920×1080, 30 fps | 450 | 15.0 s | `render/cuts/short/video-spec.json`, `render/cuts/short/piece.mp4` |
| vertical | 1080×1920, 30 fps | 900 | 30.0 s | `render/cuts/vertical/video-spec.json`, `render/cuts/vertical/piece.mp4` |
| poster | PNG 1920×1080 | — | — | `render/poster.png` (last frame of the main cut, 1619) |
| vertical poster | PNG 1080×1920 | — | — | `render/cuts/vertical/poster.png` (last frame, 899) |

The short cut reuses the main beat builders retimed onto six beats (clone, obey, orientation,
refusal, behaviour, wordmark), with one dedicated orientation builder; the vertical cut is a
9:16 recomposition of the same copy deck with its own boxes and a 50 px text floor
(`ceil(0.026 × 1920) = 50`).

## Constraints

- Local tools only: `node`, `python3`, `blender`, host `say`, the Playwright-cache
  `chrome-headless-shell 1255` already on this host; zero payments, no network in the render
  path, no installs.
- Engine: `canvas-svg` scene (`render/scene.html`) captured frame by frame through headless
  Chromium by CDP (`render/capture.mjs`, pure function of the frame index) and encoded to
  H.264/AAC MP4 by Blender 5.3.0's in-process FFmpeg (`render/encode-mp4.py`). `ffmpeg` /
  `ffprobe` are absent on the host (verified 2026-12-16, unchanged); the MP4 probe is gate 3's
  stdlib box probe. Gate 4 is `gate_unavailable`: no pinned browser MCP.
- Safe margin 96 px (16:9) and 64 px (9:16); text floor 34 px (16:9) and 50 px (9:16), every
  used size at or above it.
- Every on-screen claim and number traces to a repo file:line at HEAD `f00e42f`; the mapping
  lives in `verdict.md`.
- Nothing inside `jai_org_tools/faust` is modified; all edits are under `design/`.

## Non-goals

- No conformance claim and no self-scored quality claim; measured numbers and named limits only.
- No caption strip: narration is un-captioned by design.
- No dense table: the four measured flows appear as one comparison and one callout pair.
- No fake terminal output: every command, rule, path, exit code, field and number shown was
  read from `README.md`, `docs/ai/SPEC.md`, `docs/ai/AGENT-ENV.md`, `bench/results.md` or
  `internal/cli/plan_orientation.go`.
- No number the repo does not carry: the orientation prompt's word count (182, measured from
  `internal/cli/plan_orientation.go:31-39`) is recorded in `verdict.md` and is not shown on
  screen; the token share of the orientation object in the plan document is not shown because
  it lives in the gitignored harness state, not in the committed repo.
- No external asset, logo, stock footage or generative weight.
