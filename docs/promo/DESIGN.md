---
version: alpha
name: Faust promo v4 — the orientation
description: >-
  Design-system contract for the faust promo fourth cut: a three-act piece
  (the scene, the pact with the refusal and the orientation, proof and
  honesty, wordmark) rendered as a canvas-svg scene at 1920x1080 and
  recomposed at 1080x1920, 30 fps. Tokens and prose only; this document does
  not measure a render.
colors:
  void: "#0A0F0D"
  panel: "#121C18"
  ink: "#F2F7F4"
  chrome: "#C9D1D9"
  primary: "#38BDF8"
  phosphor: "#4ADE80"
  circuit: "#38BDF8"
  amber: "#FBBF24"
  grid: "#26302B"
typography:
  display:
    fontFamily: 'Helvetica Neue, Arial, sans-serif'
    fontSize: 300px
    fontWeight: 700
    lineHeight: "1.0"
  headline:
    fontFamily: 'Helvetica Neue, Arial, sans-serif'
    fontSize: 190px
    fontWeight: 700
    lineHeight: "1.0"
  title:
    fontFamily: 'Helvetica Neue, Arial, sans-serif'
    fontSize: 104px
    fontWeight: 700
    lineHeight: "1.0"
  lead:
    fontFamily: 'Helvetica Neue, Arial, sans-serif'
    fontSize: 72px
    fontWeight: 700
    lineHeight: "1.0"
  body:
    fontFamily: 'Helvetica Neue, Arial, sans-serif'
    fontSize: 46px
    fontWeight: 400
    lineHeight: "1.0"
  code:
    fontFamily: 'Menlo, Andale Mono, monospace'
    fontSize: 50px
    fontWeight: 400
    lineHeight: "1.0"
  label:
    fontFamily: 'Menlo, Andale Mono, monospace'
    fontSize: 36px
    fontWeight: 400
    lineHeight: "1.0"
rounded:
  none: 0px
spacing:
  safe-margin-h: 96px
  safe-margin-v: 64px
  xs: 8px
  sm: 16px
  md: 32px
  lg: 64px
---

# Design-system contract — faust promo v4, "the orientation"

## Universe

Declared universe: **Technological**, dominant, no accent universe
(`references/art-direction-universes.md`, Technological section). The palette seeds are the
universe's own: Terminal Black, Phosphor Green, Circuit Blue, Grid Grey, Signal Amber; Ink,
Chrome and Panel carry primary text, secondary text and surfaces.

Grammar carried into the piece: data occupies cells and command lines (monospace); structure
occupies lines (the Act II vertical seam at x = 958/16:9 and x = 534/9:16, hairline rules, the
frame-top verdict rule); state change occupies the amber accent — the untrusted line, the
tension rule, the deny verdict, the honest negative callouts, exit 3. Flat-on screen, no
perspective.

Pitfalls refused: amber is not used for everything (Act II is circuit/phosphor with amber on
the machine side, the deny and exit 3); the lattice is a single hash row, sparser than the
data; no decoration without a datum; no constant micro-motion.

## Palette tokens (`Name (#hex) for role`)

- Void (#0A0F0D) for the stage background of every shot in every cut
- Panel (#121C18) for the request pane (Act I) and the CTA pane (coda)
- Ink (#F2F7F4) for claim lines, wordmark and the primary terminal input
- Chrome (#C9D1D9) for labels, the six question rows, the limits and secondary mono
- Phosphor (#4ADE80) for data, commands, the repo side and positive values
- Primary (#38BDF8) for the system primary token (same hex as Circuit, the structure role)
- Circuit (#38BDF8) for structure: the seam, repo-side words, the envelope fields, the tagline
- Amber (#FBBF24) for state change: danger, deny, honest negatives, exit 3, the
  lowest-freedom line, the machine-side word
- Grid (#26302B) for hairline rules and the seam in the vertical grant shot (shape-only, never text)

## Type scale

16:9 (1920×1080; static floor ceil(0.026 × 1080) = 29 px; the minimum used is 34 px):

- display 300 px — wordmark (`faust`), Arial-class bold
- headline 190 px — Act I claim lines (`A clone is`, `untrusted input.`), the `12/12` / `0/12` numerals
- display 280 px — the `DENY` verdict (one word, one frame)
- title 88–160 px — `SELF-ORIENTATION`, `Auto-trust obeys.`, the seam words, the proof claim,
  `granted only.`, the honesty claim lines, the quiet triad, the callouts
- lead 72 px — `nothing activates.`, `nothing executed.`, `one byte,`, `new fingerprint.`, tagline 64 px
- body 42–60 px — sublines, terminal commands, paths, manifest lines, the six question rows
- code 34–56 px — mono commands, field labels, the scope, land and pointer lines
- label 34–44 px — mono kickers and field labels

9:16 (1080×1920; floor ceil(0.026 × 1920) = 50 px; the minimum used is 50 px): a recomposed
scale at 2/3 of the 16:9 sizes (display 200, headline 190, title 88–220, lead 68–96, body 50–60,
code 50–54, label 50), so the vertical cut reads at the same size band on a phone.

Large text is declared as `px >= 0.06 × h` (64.8 px at 1080, 115.2 px at 1920) and takes the
3.0:1 ratio; every other pair takes the 4.5:1 one. Each declared text/background pair is
measured by gate 2 (`studio-spec.mjs`); the pairs actually rendered are the same pairs.

## Motion tokens

- easing vocabulary: the S8 enum only (`linear`, `easeInOut`, `easeOut`, `easeIn`, `spring`);
  this piece uses `easeOut` for arrivals and stamps, `linear` for type-on, rules and grow.
- speed ceiling: 24 px per frame; declared per element 4–24 px/frame. Largest declared travel:
  the Act I headline rises 54 px over 14 frames (≈ 3.9 px/frame), the wordmark 60 px over 14.
- reveal grammar: claim lines enter by a clipped **rise** (translate inside an overflow-hidden
  box, 18–60 px, 12–14 frames); terminal lines **type** on in place; rules **seam** grow along
  their axis (`growx`/`growy`); numbers, the verdict, the hex blocks and the seal **stamp**
  (fast opacity, 1.10–1.25 scale settle on `easeOut`, never `spring` on text); the six
  question rows of the orientation beat enter by `in` on a five-frame stagger, one per
  numbered question.
  The one exception: the opening prompt line (`$ git clone acme/api.git`) is on screen from
  frame 0 in the 16:9, short and 9:16 cuts, so the first frame carries the image instead of a
  cursor (gate 3 `frame-content`, SC-07); type-on stays on every terminal line that enters
  later in the piece.
- no persistent chrome: no progress rule, no caption strip, no per-shot header; the frame is
  the stage.
- transition budget: two designed transition recipes — `luminance-wipe` (the Act I → Act II
  turn at s3 and the refusal → attribution release at s7; the frame fills toward Ink over 10
  and 8 frames) and `wipe` (the 14 px Circuit scan bar across the orientation seam beats s4,
  s6 and s9, over 10/8/8 frames); every other beat is a plain `cut` (2 frames, no overlay),
  the absence of a transition rather than a third recipe. Frame count ≤ half the shot in every
  case (largest: 10 of 108).

## Finishing and sound

Finishing: flat screen-emissive, no grain, no vignette, no halation (declared absent by
decision; `grain-vignette-halation` is not applied).

Sound palette (measured by gate 3, designed in `render/make_audio.py`):

- **the pact motif** — a two-note figure, 660 Hz question → 990 Hz answer. It states itself in
  the orientation beat (`motif-ask` on the `envelope_fingerprint` stamp), answers as the grant
  confirmation (`confirm-grant`, 660 → 990), splits into two notes on the two continuations of
  `faust check` (`branch-a` 660, `branch-b` 990), re-affirms as the MCP `verified` tone, and
  closes in the coda (`resolve-chord`, `final-bell`).
- **threat bed** — 55 Hz drone, 82.4 Hz fifth, heartbeat thump 64→40 Hz every 24 frames
  tightening to 18 frames in the last 3 s (Act I; short and vertical open with the same bed)
- **entry bloom** — every bed enters with a 5 ms attack and an entry bloom (`env_entry`, decay
  τ = 0.5 s: threat ×2.6, clean pad ×1.8, airy pad ×6.0, quiet pad ×6.2, resolved pad ×2.8)
  that settles to the bed's resting level; the bloom is what makes each bed audible on its
  declared cue frame (gate 3 `audio-cue-onset`), the resting level is unchanged
- **clean pad** — 110 / 164.81 / 220 Hz with a slow tremolo (the pact, after the turn; short
  cut x2.6 bloom on its second entry)
- **airy pad** — 220 / 329.63 / 440 Hz, sparse (attribution, MCP, proof and honesty); **quiet
  pad** — the same chord at half the level (the quiet triad); **resolved pad** — 220 / 329.63 /
  440 / 554.37 Hz (coda)
- **riser** — fast-attack noise + 180→900 Hz sweep into the act turn
- **turn-declare** — 880 Hz bell with 1760 Hz partial, 4 ms attack, 0.8 s decay
- **six counted pings** — `count-1` … `count-6`, one pitched ping per numbered question of the
  SELF-ORIENTATION prompt (523.25 · 587.33 · 659.25 · 783.99 · 880 · 1046.5 Hz), a rising
  arpeggio that stops on the `envelope_fingerprint` question note
- **ticks** — 15 ms noise burst + 2400 Hz ping on the fingerprint hex row, the honest callouts
  and the CTA
- **seal** — 150 Hz thud + 950 Hz ping (the fingerprint is sealed)
- **digest** — two fast pings, 1600 Hz then 2400 Hz, on the `sha256` field of `skills/list`
- **withhold** — a dry closed low tick (260→170 Hz thud + click) on `drift: withheld`
- **confirm-grant** — 660 Hz → 990 Hz two-tone (the machine grants)
- **hit-deny** — the hero event: sub drop 92→36 Hz + noise slam + 1150/1730 Hz metal
  partials, landing on the same frame as `DENY`
- **hold-deny** — 52 Hz + 104 Hz low tone under the refusal after the hit
- **stamps** — 70 Hz thud on `12/12` and on `exit 3`, dry click on `0/12`
- **resolve-chord** — 220 / 277.18 / 329.63 / 440 Hz; **final-bell** — 1318.5 / 659.25 Hz
- **silence as a cue** — the pact bed stops 10 frames (16:9, 9:16) / 11 frames (short) before
  `hit-deny`; no cue spans the gap, and the gap is measured in `audio-receipt-main.json`

Mix discipline: bed → sfx → voice, linear sum, master peak 0.70 (≈ −3.1 dBFS) under the
−1 dBFS gate ceiling; measured RMS stays above −40 dBFS. Voice: local `say` (Samantha, rate
205), trimmed with a 12.5 ms pre-roll so every voice cue onset sits on its declared frame;
the three lines that started on a soft `f` in v3 (s7, v13 and their vertical and short
siblings) were rewritten to open on a stop so the onset energy is measurable (s7: "Before
anything runs, faust refuses. Exit five.").

## What this contract does not cover

Composition balance, motion feel, legibility as experienced, timbre and musicality, and
whether the refusal and the orientation land emotionally are judgement observations recorded
under `## Observations` in `verdict.md`; no token here measures them.
