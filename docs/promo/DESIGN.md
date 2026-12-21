# Design-system contract — jai_faust announcement, the close-to-main refresh (2026-12-21)

Run: `design/video/runs/2026-12-21-faust-promo-refresh/`. This contract governs the build; the
gates measure it (gate 1 lints this document, gate 2 the spec, gate 3 the render).

## Universe

Dominant: **Technological** — the system itself is the visual: terminal ground, lattice, state
changes in the accent; motion needs a job. Accent: **Futurist** — emission grammar only: glow
marks state or capability, never decoration; no rainbow gradients, no glow on everything.

The palette is the agentic house grammar (`references/visual-language-agentic.md` §4), recorded
as a documented deviation from the Technological token seeds: the film's subject is an agentic
repository and the house grammar is this front's declared visual language for that genre. The
state-colour rule binds: one emission family (cyan + blue) for structure and capability, three
named state colours (green / amber / red), and the only warm white in the frame is the agent and
the words it carries.

## Palette tokens (`Name (#hex) for role`)

- Void (#0B0E11) for stage background of every shot and the flat frame border
- Panel (#151A22) for panels, cards, chips and the manifest excerpt surface
- Warm (#F4F1EA) for the agent's body, captions and the wordmark
- Grey (#C6CDD8) for labels, secondary mono and portal labels
- Cyan (#38D5F0) for capability and permission emission, kickers and the alive under-glow
- Blue (#5A95FF) for depth glow behind the stage and panel halos
- Green (#46D68B) for approved and granted states only
- Amber (#F5B54A) for pending approval and stale authority only
- Red (#F26B6B) for blocked or dangerous states only
- Dim (#8E9AAC) for the brand bug and unavailable rows — never a caption

Contrast is measured, never claimed: every declared text/background pair is checked by gate 2
against the S8 thresholds (≥ 4.5:1 normal text, ≥ 3.0:1 large text at px ≥ 0.06·h = 64.8 px on
this 1080p frame). Warm, Grey, Cyan, Green, Amber, Red and Dim on Void all clear the normal-text
threshold at the sizes used; the measurement is gate 2's, not this document's claim.

## Type scale

Two families only, per the house grammar: one grotesque for captions and the wordmark, one mono
for labels, kickers, commands and status lines.

- wordmark — 150 px, grotesque, the closing lockup and the wake title
- title — 96 px, grotesque, act titles where an act needs a name
- caption — 44 px, grotesque, claim lines, left-aligned on the fixed safe margin
- label — 32 px, mono, portal labels, card labels, kickers
- micro — 30 px, mono, source lines and status lines

Legibility floor: no text below ceil(0.026·1080) = 29 px; micro sits at 30 px. Overshoot never
touches text: text arrives on easeOut rises and mask reveals; spring belongs to objects only.

## Motion tokens

- easing vocabulary closed: `linear`, `easeInOut`, `easeOut`, `easeIn`, `spring`
- easeOut for arrivals; easeInOut for the camera pull-back and the split of attention; easeIn
  for the denial pulse; spring reserved for objects (portals, badge, cards, tablet, slab)
- declared element travel 4–8 px/frame; the speed ceiling is 24 px/frame (S8)
- the agent glides, arcs and settles; it never teleports and never slides linearly
- one continuous camera path over the whole film with a deterministic handheld float (sines of
  t = frame/fps); no frame is static and no shot is a locked-off diagram
- captions fade 8 frames in / 8 out; panels rise 12–16 px on a 16–18 frame easeOut; the wordmark
  rises over 20 frames; nothing bounces and nothing overshoots on text
- transitions carry meaning: crossfade (16 f) when state continues across the cut; luminance
  wipe (16 f) when the plane changes; every transition ≤ 50 % of its shot

## Engine and motion system

`three` (WebGL2) at 1920×1080, captured frame-by-frame by `chrome-headless-shell` (SwiftShader,
single process) through `window.__renderAt(i)` — the frame index is the only input: no rAF, no
wall clock, no unseeded randomness in animation state (particle bases use a fixed-seed LCG at
load; grain is keyed by frame index). Springs are analytic (`spr()` closed-form underdamped
step) evaluated at the frame time. Encode: AVFoundation Swift encoder compiled in this run
(the Blender 5.3 compositor encode path is superseded — frozen-encode defect). Determinism is
verified by the decoded-MP4 probe (gate 3 `decoded-mp4`), not asserted.

## Finishing and sound

Finishing: `grain-vignette-halation` realised in-engine — seeded grain at ±3/255 keyed by frame
index, a radial vignette that stays within the background tolerance at the edges, and glow
sprites as halation on emissive state marks only. The ffmpeg finishing pass is `gate_unavailable`
(ffmpeg absent on this host); the technique is realised in the render engine and labelled as
such.

Sound: ambient-bed music under the whole piece (three beds, synthesised, −21 dB), voice
narration on six lines (host `say`, trimmed, onset-gated), percussive-impact sfx on the state
marks (wake flicker, portal ticks, slab, tablet, allow/deny, card landings, lockup hit). Every
cue declares `atFrame`, `gainDb` and `durationFrames`; gate 3 measures onsets within ±2 frames.
Audio is measured but never heard by this run — that limit is stated in `verdict.md`.

## Text containment

All on-screen text is screen-space DOM (captions, kickers, labels, panels, the lockup), inside
the declared safe margin; portal labels are DOM projected through the live camera each frame so
they track their portals, but no text sits on a 3D face this run. The containment audit therefore
has an empty anchored-group domain: `audit.json` reports `containment.groups = {}`,
`violations = []`, and the sampled-frame count; the text-overflow half of the audit measures
every declared text element's rendered rect against its box at tolerance 0. The design decision
and its consequence are recorded in `verdict.md`.

## What this contract does not cover

Composition taste, motion feel, musicality, caption reading time, whether the agent reads as
charming, and the truthfulness of the mapping table are judgement observations, recorded under
`### Observations` in `verdict.md`, never gate results. This document lints as a vocabulary
check; it says nothing about the render.