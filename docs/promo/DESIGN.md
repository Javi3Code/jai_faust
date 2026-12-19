# Design rationale — faust promo, definitive single cut (`faust-promo-single-2026-12-19`)

The design rationale actually used for the surviving cut. The full design-system contract
(tokens, type scale, motion grammar, sound palette) lives in the run at
`runs/faust-promo-single-2026-12-19/DESIGN.md`; this document records why the piece is built
the way it is. `brief.md` remains the design input; the cut was built from zero — no old frames,
audio, copy deck or render artifacts were reused.

## Front and engine

- **Front: `video`** (contract `design/video/AGENTS.md`, skill `video-studio`), resolved through
  the capability index. One definitive main 16:9 cut (1920×1080, 30 fps, 1620 frames, 54.0 s)
  and its poster (last frame, 1619, PNG 1920×1080).
- **Pipeline**: canvas scene (`render/scene.html`, a pure function of the frame index) →
  Playwright-cache `chrome-headless-shell 1255` CDP capture (1620 frames, 80.0 s wall —
  `render/capture-receipt.json`) → H.264/AAC encode.
- **Declared-engine deviation, observed and recorded**: the declared encode path was Blender's
  in-process FFmpeg; Blender 5.3.0 on this host refuses `file_format='FFMPEG'` in both
  `--background` and GUI contexts. `render/encode.py` keeps that declared path and its failure;
  the delivered MP4 was encoded by `render/encode.swift` (AVFoundation, preinstalled host tool:
  no install, no network, no payment).
- **Audio**: pure-stdlib synthesis (`render/make_audio.py`) plus the local `say` voice, mixed to
  peak −3.1 dBFS (measured; never heard — no external decoder on this host).

## Recipe stack

`{universe} × {composition} × {typography} × {motion} × {transition} × {finishing} × {sound cue}`
as declared in the brief and `stack-declaration.json`:

- **universe**: Technological, dominant, no accent universe. Palette seeds: Terminal Black,
  Phosphor Green, Circuit Blue, Grid Grey, Signal Amber; Ink, Chrome and Panel carry primary
  text, secondary text and surfaces. Grammar: data occupies cells and command lines (monospace),
  structure occupies lines (the Act II vertical seam, hairline rules, the frame-top verdict
  rule), state change occupies the amber accent. Flat-on screen, no perspective.
- **typography**: `type-mask-reveal` — claim lines rise through a clipped mask; terminal lines
  type on in place; the six question lines enter as a numbered stagger, never pop-ins. The one
  exception: the opening prompt line (`$ git clone acme/api.git`) is on screen from frame 0, so
  the first frame carries the image instead of a cursor.
- **motion**: `chart-race-sweep` reduced to the data callouts — the `12/12` / `0/12` stamps and
  the `0–5 / 12` / `1.0× – 3.1×` callouts settle with an `easeOut` scale stamp; rules and the
  seam grow (`growx`/`growy`) with linear easing. Speed ceiling 24 px/frame.
- **transitions**: two designed recipes — `luminance-wipe` (the Act I→II turn and the
  refusal→attribution release) and `wipe` (the 14 px Circuit scan bar on the orientation-seam
  beats). Every other beat is a plain `cut` (2 frames, no overlay): the absence of a transition
  rather than a third recipe. Every transition ≤ half its shot.
- **finishing**: flat screen-emissive; no grain, no vignette, no halation (declared absent by
  decision).
- **composition**: per-act — symmetric two-owner beats (declare, seal and grant), a two-column
  question/envelope lockup (orientation), a centred verdict (refusal), a two-column proof
  (behaviour), a centred wordmark (coda); shared grid: 96 px safe margin.

The five cited recipe cards (`type-mask-reveal`, `editorial-grid-lockup`, `chart-race-sweep`,
`luminance-wipe`, `impact-timed-to-cut`, under the design workspace's video-studio skill) are
**`documented`** — cited by the brief and the stack declaration — not `verified`: they were not
re-read in this run.

## The refusal silence

The refusal is the hero, and it is designed twice over:

1. **Silence as a cue.** The pact bed stops 10 frames before the hit: frames 768–777 carry no
   cue and no element moves. The gap is measured, not asserted — RMS over frames 768–777 is 0.0
   in `render/audio-receipt.json`, and gate 3's hit-deny pre-window check passes on it.
2. **The hit and the verdict land together.** `hit-deny` (sub drop 92→36 Hz + noise slam +
   metal partials) and the `DENY` / `exit 5` verdict land on the same frame, 778, with
   `boundaries.deny_paths[0]`, `secrets/key.pem` and "nothing executed." The `DENY` stamp is
   opaque at its entry frame (a stamp-alpha defect found by frame inspection was fixed at the
   renderer and the affected frames re-captured; frame 778 now carries DENY with the hit).

## The pact motif

A recurring two-note figure, **660 Hz question → 990 Hz answer**, that states the piece's
thesis sonically and recurs with meaning:

- `motif-ask` states it on the `envelope_fingerprint` stamp (orientation beat);
- `confirm-grant` answers it as the machine grants (660 → 990);
- `branch-a` / `branch-b` split it into two notes on the two continuations of `faust check`;
- `verified` re-affirms it as the MCP digest check;
- `resolve-chord` and `final-bell` close it in the coda.

Around it: a threat bed for Act I (55 Hz drone, heartbeat thump tightening before the turn),
pads for the acts after the turn, six counted pings — one per numbered orientation question, a
rising arpeggio that stops on the `envelope_fingerprint` question note — and the `hit-deny`
hero event. Mix discipline: bed → sfx → voice, linear sum, master peak 0.70 (≈ −3.1 dBFS) under
the −1 dBFS gate ceiling. Voice: local `say` (Samantha, rate 205), trimmed with a 12.5 ms
pre-roll so every voice cue onset sits on its declared frame; the three lines that opened on a
soft `f` were rewritten to open on a stop or voiced `th` so their onsets are measurable.

## What the rationale does not cover

Composition balance, motion feel, legibility as experienced, timbre and musicality, and whether
the refusal and the orientation land emotionally are judgement observations recorded in
`verdict.md`; no token or gate here measures them. The audio is measured but never heard, and
no external decoder exists on this host: listening stays outside every gate.