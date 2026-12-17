# Brief — faust promo, third cut (v3) — a three-act promo with tension

Run: `design/video/runs/2026-12-16-faust-promo-v3/`
Request (verbatim, human, 2026-12-16): *"todo a main — pero creo que tenemos mucho mas
potencial en FAUST para mejor video promo no??"* — everything is on main (HEAD `55da691`,
tree clean); produce a substantially better faust promo video.

## Honest critique of v2 (the starting point)

`runs/2026-12-16-faust-promo-v2/` is a feature walkthrough: eight shots of explanatory text, a
static evidence table, a BEFORE/AFTER panel, a caption strip on every shot duplicating the
narration, and four SFX hits over a continuous synth bed. It informs someone who already cares.
It does not make a stranger feel the problem in the first four seconds, it never creates
tension, and its refusal (the product's strongest moment) is a small line inside a busy shot.
Too many words per card; no sonic identity beyond a bed; one format; no poster.

This cut refuses that shape at the concept stage. No caption strip, no dense table, no
BEFORE/AFTER panel, no uniform slide chrome.

## Decision the piece must enable

An AI engineer who has never heard of `faust` feels, in Act I, that a cloned repository is
untrusted input that asks for power and that an auto-trusting agent will obey it; then sees in
Act II that faust splits the request from the grant and that its refusal is the product; then
sees in Act III the honest proof — deterministic behaviour bought, token economy not bought,
limits declared — and leaves knowing the one command to run: `faust validate`.

## Audience

AI engineers, skeptical of hype, who read a terminal faster than a paragraph. Everything
on-screen is a word, a code line or a number; the argument is carried by the narration.

## One-line concept

**A pact signed in the dark: the repository slides a request across the table, the machine
holds the seal, and the seal is a refusal — a named boundary, a path, exit five, nothing
executed.**

## Emotional arc (three acts + coda)

1. **Act I — the scene (0–14.0 s, 420 f): calm → dread.** A clone lands. Its config asks for
   an MCP server, a skill, a service, a boundary. Auto-trust obeys and runs with your
   credentials. A tension rule grows across the frame and the heartbeat bed tightens; the act
   ends on a light flash (luminance wipe) — the turn.
2. **Act II — the pact (14.0–36.0 s, 420–1080 f): order → precision → the slam.** A vertical
   seam splits the frame into REPO (left, committed) and MACHINE (right, never committed).
   Declare (`faust.yml`), fingerprint (`sha256:…`, one byte changes it), grant (`grants.yml`,
   `0600`, `expires_at`, `granted_by`). Then 10 frames of true silence and the refusal lands:
   `$ faust guard --stage pre-tool` → `cat secrets/key.pem` → **DENY** /
   `boundaries.deny_paths[0]` / `secrets/key.pem` / `exit 5` / nothing executed.
3. **Act III — proof and honesty (36.0–50.0 s, 1080–1500 f): dry relief.** `12/12` against
   `0/12` on the declared route, four flows at n=12; then the honest half: "It buys behaviour.
   Not tokens." — `0–5 / 12` pairs contributing, `1.0× – 3.1×` the prose tokens, limits
   declared; then the quiet triad: no daemon, no LLM in the loop, one static Go binary.
4. **Coda — wordmark and call to action (50.0–54.0 s, 1500–1620 f).** `faust`,
   "the pact between a repo and your agent", `$ faust validate`, `README.md · docs/ai/SPEC.md`.
   The last frame holds two seconds and is the poster.

## Surprise mechanism

The refusal is the hero, and it is designed twice over: **silence** (the pact bed ends 10
frames before the hit; no cue spans the gap — declared in `audio-receipt.json` as a 10-frame
silence window) followed by the one designed `hit-deny` event (sub drop 92→36 Hz + noise slam +
metal partials), and a **visual verdict** that lands on the same frame (frame 922) as
`DENY` / `exit 5`. The v2 cut had a table as its showpiece; this cut's showpiece is a refusal.

Second surprise: the seam. It is introduced at the act turn and holds through declare,
fingerprint, grant and refusal, so "the repo requests, the machine grants" is the geometry of
the frame, not a sentence in a box.

## Declared universe

**Technological** (dominant, no accent universe) — `references/art-direction-universes.md`,
Technological section. Palette seeds used: Terminal Black (`#0A0F0D`), Phosphor Green
(`#4ADE80`), Circuit Blue (`#38BDF8`), Grid Grey (`#26302B`), Signal Amber (`#FBBF24`), plus
Ink (`#F2F7F4`), Chrome (`#C9D1D9`) and Panel (`#121C18`) for text/secondary/surface.
Grammar carried: grid-first geometry (the seam, the hairline rules, the 48 px hex lattice),
monospace for data and commands, sans display for the claim lines, amber reserved for state
change (danger, deny, the honest negative), no decoration without a datum. Pitfalls avoided:
amber is not used for everything (acts II and III keep phosphor/circuit as their base), the
lattice is sparser than the data, no constant micro-motion (the only pulse in the piece is the
tension rule in Act I and the denial hold).

## Recipe stack skeleton

`{universe} × {composition} × {typography} × {motion} × {transition} × {finishing} × {sound cue}`

- universe: **Technological**
- composition: `editorial-grid-lockup` is **not** used as a uniform template; the piece uses a
  per-act composition: asymmetric terminal stage (Act I), a two-owner seam split (Act II, the
  declared deviation), a dry two-column proof and a centred wordmark (Act III/coda). The
  shared grid is the 96 px safe margin and the 1920/16 column.
- typography: `type-mask-reveal` — claim lines rise through a clipped mask (`rise`), terminal
  lines type on in place (`type`); no pop-ins.
- motion: `chart-race-sweep` reduced to the data callouts (the 12/12 / 0/12 stamps and the
  `0–5 / 12` / `1.0× – 3.1×` callouts settle with an `easeOut` scale stamp); the tension rule
  and hairline rules grow (`growx`) with linear easing.
- transitions: two only — `luminance-wipe` (the Act I→II turn and the refusal→proof release)
  and `cut` (every other beat, including the snap into the refusal). Every transition maps to
  an S8 `transitionOut` id.
- finishing: flat screen-emissive look, **no grain / vignette / halation**
  (`grain-vignette-halation` explicitly absent by decision: the universe renders flat-on
  screen and a grain layer would compete with 34 px monospace).
- sound cue families: `ambient-bed` (three designed beds: threat / clean pad / airy pad +
  resolved coda), `percussive-impact` (`impact-timed-to-cut`: the `hit-deny` hero hit, stamps,
  seal clunk, confirm two-tone, riser into the turn), `voice-narration` (local `say`).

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

The short cut reuses the same beat builders, retimed onto six beats; the vertical cut is a
9:16 recomposition of the same copy deck with its own boxes and a 50 px text floor
(`ceil(0.026 × 1920) = 50`).

## Constraints

- Local tools only: `node`, `python3`, `blender`, host `say`, the Playwright-cache
  `chrome-headless-shell 1255` already on this host (used by the front's
  `runs/2026-12-15-jai-context-retrieval-promo/`); zero payments, no network in the render
  path, no installs.
- Engine: `canvas-svg` scene (`render/scene.html`) captured frame by frame through the local
  headless Chromium by CDP (`render/capture.mjs`, pure function of the frame index) and
  encoded to H.264/AAC MP4 by Blender 5.3.0's in-process FFmpeg (`render/encode-mp4.py`).
  `ffmpeg`/`ffprobe` are absent on the host (verified 2026-12-16); the MP4 probe is gate 3's
  stdlib box probe. Gate 4 is `gate_unavailable`: no pinned browser MCP.
- Safe margin 96 px (16:9) and 64 px (9:16); text floor 34 px (16:9) and 50 px (9:16), every
  used size at or above it.
- Every on-screen claim and number traces to a repo file:line at HEAD `55da691`; the mapping
  lives in `verdict.md` (and in `storyboard.md` beside the copy).
- Nothing inside `jai_org_tools/faust` is modified; all edits are under `design/`.

## Non-goals

- No conformance claim and no self-scored quality claim; measured numbers and named limits only.
- No caption strip: narration is un-captioned by design (fewer words per card).
- No dense table: the four measured flows appear as one comparison and one callout pair.
- No fake terminal output: every command, rule, path, exit code, field and number shown was
  read from `README.md`, `docs/ai/SPEC.md`, `bench/results.md` or `docs/ai/AGENT-ENV.md`.
- No external asset, logo, stock footage or generative weight.
