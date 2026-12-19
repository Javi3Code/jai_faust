# Storyboard — faust promo, definitive single cut (`faust-promo-single-2026-12-19`)

13 shots, 1620 frames, 30 fps, 1920×1080, 54.0 s. One source of truth: the run's
`video-spec.json` (`runs/faust-promo-single-2026-12-19/video-spec.json`); this file is the
per-shot plan beside it. Frame ranges are half-open `[from, from+frames)` and tile `[0, 1620)`
gapless (gate 2 `shots-coverage`). Background `void` (#0A0F0D) on every shot; safe margin
96 px; the last shot has no `transitionOut`.

## Shots

| # | id | frames | from | act | beat and on-screen content | transitionOut |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | clone | 84 | 0 | I | `$ git clone acme/api.git` on screen from frame 0 (the one exception to type-on); request pane; `acme/api.git` / `not yet trusted.` | cut 2 |
| 2 | asks | 126 | 84 | I | `the config asks` + four amber lines on a numbered stagger: `an MCP server`, `a skill`, `a service`, `a boundary` | cut 2 |
| 3 | obey | 132 | 210 | I | claim `A clone is` / `untrusted input.` (mask rise); `Auto-trust obeys.`; amber tension rule grows | luminance-wipe 10 |
| 4 | declare | 132 | 342 | II | labelled `faust.yml — excerpt`: `boundaries:` / `deny_paths:` / `- secrets/key.pem` (type-on); vertical seam grows | wipe 10 |
| 5 | orientation | 168 | 474 | II | `$ faust plan --json` → `SELF-ORIENTATION`; six counted question lines on a 12-frame stagger (frames 498, 510, 522, 534, 546, 558): what may I do now / what is granted / what is denied / what are the limits / exit codes 0–5 / envelope_fingerprint; limits line | wipe 8 |
| 6 | seal-grant | 96 | 642 | II | `envelope_fingerprint` lattice stamps; `sealed.` / `granted.`; `the machine answers a question.` / `one trust dialog.` | cut 2 |
| 7 | refusal | 108 | 738 | II | `$ faust guard --stage pre-tool` / `cat secrets/key.pem`; **silence 768–777**; `DENY` + `exit 5` + `boundaries.deny_paths[0]` + `secrets/key.pem` + `nothing executed.` land at 778 | luminance-wipe 8 |
| 8 | attribution | 132 | 846 | II | `$ faust check`; `exit 3`; `registers the base.`; `both continuations named.`; `faust show --agents-md --mode pointer`; `the pointer block names them all.` | cut 2 |
| 9 | mcp-skills | 132 | 978 | II | `MCP skills — granted only`; `skills/list`; `skill://<path>`; `sha256 = the content digest`; `digest checked at read.`; `drift: withheld`; `limit: grants read at server start` | wipe 8 |
| 10 | behaviour | 132 | 1110 | III | `on the declared route`; `12/12` vs `0/12` stamps; `n=12 · four flows` | cut 2 |
| 11 | honesty | 156 | 1242 | III | `It buys behaviour.` / `Not tokens.`; `0–5 / 12 pairs contributing`; `1.0× – 3.1× prose token ratio`; `11/12 build · 8/12 expanded · no incomparable`; `limits declared.` | cut 2 |
| 12 | triad | 126 | 1398 | III | quiet triad: `no daemon` / `no agent orchestrator` / `one static Go binary` | cut 2 |
| 13 | coda | 96 | 1524 | Coda | wordmark `faust`; `the pact between a repo and your agent`; CTA pane: `$ faust validate`, `$ faust show --agents-md --mode pointer`, `README.md · docs/ai/SPEC.md` | — (last) |

Shot lengths: 84+126+132+132+168+96+108+132+132+132+156+126+96 = 1620. The longest beat is the
orientation (168 frames); the refusal hold is 108 frames.

## Timing rules

- The refusal silence is frames 768–777: no cue spans them and no element moves; `hit-deny` and
  the `DENY` verdict land on frame 778 together. The gap is measured: RMS over frames 768–777
  is 0.0 (`render/audio-receipt.json`), and gate 3's hit-deny pre-window check passes on it.
- The six question lines of shot 5 enter on a 12-frame numbered stagger (frames 498–558), one
  counted ping per line (`count-1` … `count-6`).
- Type-on stays on every terminal line that enters later than frame 0; the opening prompt line
  is the one exception (on screen from frame 0, so the first frame carries the image instead of
  a cursor).
- Transitions: `luminance-wipe` (10 and 8 frames), `wipe` (14 px Circuit scan bar, 10/8/8
  frames), plain `cut` (2 frames, no overlay) elsewhere; every transition ≤ half its shot.
- Reveal grammar: claim lines rise (clipped mask, 12–14 frames); terminal lines type on in
  place; rules and the seam grow (`growx`/`growy`, linear); numbers, the verdict and the seal
  stamp (`easeOut` scale settle, never `spring` on text). Speed ceiling 24 px/frame.

## Audio cue sheet (37 cues, 48000 Hz stereo)

Built by `render/make_audio.py` from the cue sheet in `video-spec.json`; voice stems from the
host `say` voice. Measured by gate 3: peak −3.1 dBFS, RMS −22.91 dBFS, 37/37 cue onsets within
±2 frames of their declared frame.

| Cue | atFrame | kind | gainDb | durationFrames |
| --- | --- | --- | --- | --- |
| threat-bed | 0 | music | -12 | 342 |
| clean-pad | 342 | music | -14 | 426 |
| airy-pad | 846 | music | -16 | 552 |
| quiet-pad | 1398 | music | -18 | 126 |
| resolved-pad | 1524 | music | -14 | 96 |
| riser | 332 | sfx | -10 | 10 |
| turn-declare | 342 | sfx | -8 | 24 |
| count-1 … count-6 | 498, 510, 522, 534, 546, 558 | sfx | -12 | 12 |
| motif-ask | 654 | sfx | -8 | 24 |
| seal | 666 | sfx | -8 | 18 |
| confirm-grant | 690 | sfx | -8 | 24 |
| hit-deny | 778 | sfx | -3 | 30 |
| hold-deny | 808 | sfx | -14 | 38 |
| branch-a | 886 | sfx | -10 | 14 |
| branch-b | 900 | sfx | -10 | 14 |
| digest | 1002 | sfx | -10 | 12 |
| verified | 1044 | sfx | -8 | 18 |
| withhold | 1062 | sfx | -10 | 12 |
| stamp-12 | 1140 | sfx | -6 | 18 |
| stamp-0 | 1170 | sfx | -10 | 12 |
| tick-a | 1290 | sfx | -12 | 10 |
| tick-b | 1314 | sfx | -12 | 10 |
| resolve-chord | 1548 | sfx | -8 | 40 |
| final-bell | 1590 | sfx | -6 | 30 |
| vo-1 | 60 | voice | -6 | 98 |
| vo-2 | 360 | voice | -6 | 68 |
| vo-3 | 486 | voice | -6 | 86 |
| vo-4 | 694 | voice | -6 | 74 |
| vo-4b | 778 | voice | -6 | 28 |
| vo-5 | 852 | voice | -6 | 64 |
| vo-6 | 1120 | voice | -6 | 92 |
| vo-7 | 1530 | voice | -6 | 62 |

The pact motif (660 → 990 Hz) runs through `motif-ask`, `confirm-grant`, `branch-a`/`branch-b`,
`verified`, `resolve-chord` and `final-bell` (see `DESIGN.md`). `vo-4` is re-timed to frame 694
so it ends at 767, before the silence; `vo-4b` ("Exit five.") lands with DENY at 778. Three
voice lines that opened on a soft `f` were rewritten to open on a stop or voiced `th` so their
onsets are measurable; the final evidence is gate 3's 37/37 onset pass, not the pre-rewrite
stem metrics. There is no caption strip: narration is un-captioned by design.

## Copy provenance

Every on-screen word is named by `docs/promo/brief.md` or the run's `DESIGN.md`. The six
question lines are the envelope's declared parts as the brief names them (what may I do now,
what is granted, what is denied, the limits, the 0–5 exit codes, the fingerprint), not a
verbatim prompt transcript. The fingerprint is a grid-colour lattice shape, never a fabricated
hex string. `12/12` vs `0/12` appears only under the label `on the declared route`. The
manifest excerpt carries its label. "one trust dialog" replaces any "no prompt" claim; "No
agent orchestrator" replaces any "No LLM in the loop" claim. The row-by-row verification of
each claim is in `verdict.md`.