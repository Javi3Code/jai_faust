---
version: alpha
name: Faust promo explainer (2026-12-16 cut)
description: >-
  Design-system contract for a 30-second, eight-shot technological explainer
  rendered headless through Blender Workbench at 1920x1080; second pass adding
  the n=12 measured-evidence table and the content-identity boundary. Tokens
  and prose only; this document does not measure a render.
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
    fontFamily: 'Arial Bold, sans-serif'
    fontSize: 128px
    fontWeight: 700
    lineHeight: "1.1"
  headline:
    fontFamily: 'Arial Bold, sans-serif'
    fontSize: 92px
    fontWeight: 700
    lineHeight: "1.15"
  title:
    fontFamily: 'Arial Bold, sans-serif'
    fontSize: 62px
    fontWeight: 700
    lineHeight: "1.15"
  body:
    fontFamily: 'Arial, sans-serif'
    fontSize: 46px
    fontWeight: 400
    lineHeight: "1.35"
  caption:
    fontFamily: 'Arial, sans-serif'
    fontSize: 38px
    fontWeight: 400
    lineHeight: "1.3"
  code:
    fontFamily: 'Andale Mono, monospace'
    fontSize: 36px
    fontWeight: 400
    lineHeight: "1.4"
  label:
    fontFamily: 'Andale Mono, monospace'
    fontSize: 34px
    fontWeight: 400
    lineHeight: "1.3"
rounded:
  none: 0px
spacing:
  safe-margin: 96px
  sm: 16px
  md: 32px
  lg: 64px
---

# Design-system contract — faust 30-second promo explainer (second cut)

## Universe

Declared universe: **Technological**, dominant, no accent universe
(`references/art-direction-universes.md`, Technological section). Grammar
carried into the piece: grid-first layout; data occupies cells (terminal
panels, one measured table); structure occupies lines (rules, dividers, panel
accents); state changes occupy the amber accent (denied rule, the BEFORE
panel, the token-cost line, CTA bar); flat-on screen feel with no camera
perspective; motion has a job (staggered reveal, timeline progress readout,
scan-bar wipe); phosphor green on terminal black and every other text pair
measured by gate 2, never assumed.

Palette tokens in the `Name (#hex) for role` shape the spec consumes:

- Void (#0A0F0D) for the stage background of every shot
- Panel (#121C18) for terminal cards, the measured table and the caption strip
- Ink (#F2F7F4) for primary text and captions
- Chrome (#C9D1D9) for secondary text, table headers, result lines
- Primary (#38BDF8) for the system primary token
- Phosphor (#4ADE80) for data, commands, the AFTER panel and positive values
- Circuit (#38BDF8) for structure, headings, accents, progress
- Amber (#FBBF24) for state change, denial, the BEFORE panel, warnings, CTA bar
- Grid (#26302B) for rules, dividers and lattice lines (shape-only, never text)

## Type scale

- display — 124–128px wordmark, Arial Bold
- headline — 54–92px statements and section headlines, Arial Bold
- title — 62px problem and boundary headlines, Arial Bold
- body — 46px subline, 48px one-commit-file statement, Arial
- caption — 38px caption strip (raised from 36px in the previous cut), Arial
- code — 36–38px terminal, manifest and table lines, Andale Mono
- label — 34px section headers, kickers and terminal labels, Andale Mono

The static floor is ceil(0.026 × 1080) = 29px; every text element in this cut
is at or above 34px (previous cut minimum: 32px). Large text (px >= 0.06 × 1080 = 64.8) takes the 3.0 threshold,
normal text the 4.5 one; every declared text/background pair is measured by
gate 2.

## Motion tokens

- easing vocabulary: linear, easeInOut, easeOut, easeIn, spring (the S8 enum);
  this piece uses easeOut for arrivals and linear for the progress readout and
  bed/sfx timing
- speed ceiling: 24 px per frame; every element declares 2–12 px per frame
- reveal grammar: each element enters by a short translate (8–22 px) plus a
  colour fade from the shot background, shaped by its declared easing over
  8–12 frames; no spring on text blocks
- timeline readout: the top rule fills linearly over 900 frames (one job:
  progress)
- transition budget: two recipes max — `wipe` (48 px Circuit scan bar
  sweeping left to right over 8–10 frames) and `cut` (2 frames, shot 5 → 6);
  both mapped to the S8 enum; frame count <= half the shot

## Finishing and sound

Finishing: flat Workbench emission, no grain, no vignette, no halation (the
`grain-vignette-halation` card is explicitly absent by decision because
Workbench FLAT is the declared look and adding filter noise would compete
with terminal text).

Sound palette: low sustained synth bed per shot (110/164.81/220 Hz, -17 dB),
voice narration from local `say` Samantha at rate 205 (-1 dB), four short
seeded noise/sweep SFX hits on structural cuts (-11 dB, one per new beat);
master normalised to ~0.7 peak (-3.1 dBFS). Silence is not used as a separate
design element; every shot carries bed + voice.

## What this contract does not cover

Composition balance, motion feel, legibility as experienced, timbre and
musicality, and visual quality are judgement observations recorded under
`### Observations` in verdict.md; no token here measures them.
