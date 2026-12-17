# Storyboard — faust promo v3, "the pact" (2026-12-16)

Run: `design/video/runs/2026-12-16-faust-promo-v3/`

Reconstructed 2026-12-16 from `video-spec.json`, the generator `render/make_specs.py` and the
rendered frames in `render/frames/` (first, middle and last frame of every shot inspected).
This file was missing from the interrupted run and is written from the artifacts, not from
memory; where the built spec and the brief disagree the spec is recorded here and the
difference is named under `### Spec vs brief` at the end.

Main cut: 54.0 s at 30 fps = 1620 frames, 1920×1080. Eleven shots, 0-based, gapless
(138+144+138+150+146+154+210+150+160+110+120 = 1620). Safe margin 96 px on every side.
Background `void` (#0A0F0D) on every shot and every cut. The last shot has no
`transitionOut`.

## Timing and shots (main cut, 16:9)

| Shot | id | Frames | Range | Arc beat | On-screen content | Transition out |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | s1 | 138 | 0–137 (0.00–4.60 s) | Act I — the scene: a clone lands | `$ git clone acme/api.git` (mono 68 px, phosphor, on screen from frame 0) · "A clone is" (190 px, ink) · "untrusted input." (190 px, amber) · "anything it declares may never activate." (46 px, chrome) | cut, 2 |
| 2 | s2 | 144 | 138–281 (4.60–9.40 s) | Act I — the request | kicker "THE REPO ASKS FOR" · "It asks for power." (132 px) · MCP server / skill / service / boundary (84 px, phosphor) · REQUEST pane (panel surface, amber accent rule): REQUEST · `mcp: db` · `command: node` · `args: ["-e",` · `  "<arbitrary code>"]` | cut, 2 |
| 3 | s3 | 138 | 282–419 (9.40–14.00 s) | Act I — the consequence and the turn | "Auto-trust obeys." (160 px) · `harness auto-trust -> spawns server` · `-> arbitrary code runs with your credentials` · `no grant, no review, one trust dialog.` · amber tension rule grows over 110 frames | luminance-wipe, 10 |
| 4 | s4 | 150 | 420–569 (14.00–19.00 s) | Act II — the pact: declare | circuit seam at x = 958 · REPO · COMMITTED / MACHINE · NEVER COMMITTED · `faust.yml` (96 px) + `EXCERPT` (34 px, amber) · `version: 1` · `name: acme-api` · `short: acme` · `tooling:` · `  mcp:` · `    - name: postgres` · `      transport: stdio` · `      command: npx` · `boundaries:` · `  deny_paths: ["secrets/**"]` (42 px code) · "request only · never activates" · `not a complete manifest` (34 px) · right pane: `grants: none` · "nothing activates." (72 px) | wipe, 10 |
| 5 | s5 | 146 | 570–715 (19.00–23.87 s) | Act II — fingerprint | "FINGERPRINT" kicker · `sha256:…` (168 px) · 16 hex blocks 34×34 (staggered stamps from frame 26) · "one byte," / "new fingerprint." (84 px) · "the grant stops matching." · right: MACHINE GRANT · "the seal" · 220 px ring (amber, stroke 6, stamped) · "match" | wipe, 8 |
| 6 | s6 | 154 | 716–869 (23.87–29.00 s) | Act II — grant | REPO / MACHINE labels · "requests" (140 px, circuit) / "grants" (140 px, amber) · `faust.yml + faust.lock` · `committed` · "request only · never activates" · right: `~/.config/faust/grants.yml` · `mode 0600` · `expires_at · granted_by` · amber grant rule · `$ faust grant --allow mcp/postgres --expires-in 720h` | cut, 2 |
| 7 | s7 | 210 | 870–1079 (29.00–36.00 s) | Act II — the refusal, the hero beat | amber top rule · `$ faust guard --stage pre-tool` (58 px) · `cat secrets/key.pem` (84 px) · amber verdict rule grows at local frame 52 · **DENY** (280 px, amber, stamped at local frame 52 = global frame 922) · boundary → `boundaries.deny_paths[0]` · input → `secrets/key.pem` · `exit 5` (84 px) · "nothing executed." (72 px) | luminance-wipe, 8 |
| 8 | s8 | 150 | 1080–1229 (36.00–41.00 s) | Act III — the proof | "FOUR FLOWS · n=12 PER ARM" · faust `12/12` (240 px, phosphor) vs prose `0/12` (240 px, chrome) · "the declared route, held." (92 px) · `cold-build-test · services-up-status · route-discovery · land-and-consume` · `declared-route check only · per-check misses in bench/results.md` (36 px) | wipe, 8 |
| 9 | s9 | 160 | 1230–1389 (41.00–46.33 s) | Act III — the honest half | "It buys behaviour." / "Not tokens." (128 px; the negative in amber) · `0–5 / 12` "pairs contributing" · `1.0× – 3.1×` "the prose token ratio" (104 px, amber) · "one model · one harness · three fixture pairs" | cut, 2 |
| 10 | s10 | 110 | 1390–1499 (46.33–50.00 s) | Act III — the quiet triad | "No daemon." · "No agent orchestrator." · "One static Go binary." (112 px; the third in phosphor) · grid hairline rule · `exit codes 0–5 · fail-closed · reads never execute` | cut, 2 |
| 11 | s11 | 120 | 1500–1619 (50.00–54.00 s) | Coda — wordmark and call to action | `faust` (300 px) · "the pact between a repo and your agent" (68 px, circuit) · CTA pane (panel) with a circuit accent rule · `$ faust validate` · `README.md · docs/ai/SPEC.md` · frame 1619 is `render/poster.png` | none |

Shot 7 is the longest beat (210 frames): the pact bed stops at frame 912, frames 912–921
measure 0.0 RMS in `render/audio.wav`, and `hit-deny` lands at 922 — the same frame the
`DENY` stamp starts.

## Motion (as declared in `video-spec.json`)

- Reveal grammar per element: `rise` for headline and claim lines (translate inside an
  overflow-hidden box, dy 26–60 px over 12–14 frames, opacity ramps over the first quarter);
  `type` for terminal lines (one character per `step` frames, 0.5–3.0, with a cursor span on
  six of them); `in` for fades (dy 8–14 px, 8–12 frames); `growx` / `growy` for rules and the
  seam (linear); `stamp` for numbers, the `DENY` verdict, the seal and the hex blocks
  (`easeOut`, fromScale 1.10–1.25, 4–10 frames). No `spring` on text; `pulse` is declared in
  the generator but used by no element.
- Easing vocabulary in use: `easeOut` (arrivals, stamps) and `linear` (type-on, rules, seam).
- Declared `maxPxPerFrame` per element: 4–24 (ceiling 24). Largest declared travel: the
  wordmark 60 px over 14 frames (≈ 4.3 px/frame), the headline 54 px over 14 frames
  (≈ 3.9 px/frame).
- Transitions: `luminance-wipe` (s3, 10 frames; s7, 8 frames) fills the frame toward Ink with
  `easeIn` opacity; `wipe` (s4, 10; s5, 8; s8, 8) sweeps a 14 px Circuit bar left to right
  across W + 60 px; `cut` (2 frames, no overlay) everywhere else. Every transition length is
  ≤ half its shot (largest 10 of 138).
- No persistent chrome: no progress rule, no caption strip, no per-shot header.

## Audio cue sheet (main cut, 34 cues, 48000 Hz stereo)

Built by `render/make_audio.py` from this cue sheet; stems from `render/prep_voice.py` (host
`say`, Samantha, rate 205). Bed, sfx and voice are summed linearly and the master is peak
normalised to 0.70 (measured −3.1 dBFS, RMS −18.90 dBFS; −18.86 before the copy-correction pass
that rewrote the s10 narration stem).

| Cue | atFrame | Kind | gainDb | durationFrames |
| --- | --- | --- | --- | --- |
| bed-act1 | 0 | music | -19 | 420 |
| bed-act2 | 420 | music | -20 | 492 |
| bed-act3 | 1080 | music | -22 | 420 |
| bed-coda | 1500 | music | -19 | 120 |
| riser-act1 | 356 | sfx | -14 | 64 |
| turn-declare | 421 | sfx | -12 | 24 |
| tick-fp1 | 600 | sfx | -20 | 4 |
| tick-fp2 | 608 | sfx | -20 | 4 |
| tick-fp3 | 616 | sfx | -20 | 4 |
| tick-fp4 | 624 | sfx | -20 | 4 |
| tick-fp5 | 632 | sfx | -20 | 4 |
| tick-fp6 | 640 | sfx | -20 | 4 |
| seal | 660 | sfx | -14 | 18 |
| confirm-grant | 840 | sfx | -13 | 22 |
| hit-deny | 922 | sfx | -8 | 26 |
| hold-deny | 934 | sfx | -22 | 140 |
| stamp-12 | 1098 | sfx | -15 | 6 |
| stamp-0 | 1106 | sfx | -18 | 6 |
| tick-honest1 | 1260 | sfx | -17 | 6 |
| tick-honest2 | 1274 | sfx | -17 | 6 |
| resolve-chord | 1504 | sfx | -15 | 70 |
| cta-click | 1538 | sfx | -18 | 5 |
| final-bell | 1596 | sfx | -20 | 24 |
| vo-s1 | 14 | voice | -1 | 86 |
| vo-s2 | 142 | voice | -1 | 130 |
| vo-s3 | 290 | voice | -1 | 81 |
| vo-s4 | 428 | voice | -1 | 116 |
| vo-s5 | 578 | voice | -1 | 119 |
| vo-s6 | 724 | voice | -1 | 140 |
| vo-s7 | 956 | voice | -1 | 119 |
| vo-s8 | 1086 | voice | -1 | 139 |
| vo-s9 | 1238 | voice | -1 | 126 |
| vo-s10 | 1391 | voice | -1 | 107 |
| vo-s11 | 1508 | voice | -1 | 70 |

Declared silence windows (from `render/audio-receipt-main.json`): frames 912–921 (10 frames,
before `hit-deny`) and frames 1075–1079 (5 frames, before `bed-act3` enters at 1080).
Re-measured on `render/audio.wav` for this pass: frames 912–921 are 0.0 RMS, frame 922 is
0.258; frames 1075–1079 are 0.0 RMS, with `hold-deny`'s release tail decaying through 1073–1074
(0.0047 and 0.00125 RMS). The first window is the designed surprise (the pact bed stops, the
hit lands alone); the second is the gap between the refusal hold and the proof bed.

## Narration (verbatim spoken lines)

| Shot | Cue | atFrame | Spoken line |
| --- | --- | --- | --- |
| s1 | vo-s1 | 14 | "A repository, when cloned, is untrusted input." |
| s2 | vo-s2 | 142 | "Its config can ask for an MCP server, a skill, a service, a boundary." |
| s3 | vo-s3 | 290 | "Auto-trust obeys, and runs it with your credentials." |
| s4 | vo-s4 | 428 | "faust turns the request into one committed file: faust dot y m l." |
| s5 | vo-s5 | 578 | "Take its fingerprint. Change one byte, and the old grant no longer fits." |
| s6 | vo-s6 | 724 | "The repo requests. The machine grants. Scoped, expiring, owner only." |
| s7 | vo-s7 | 956 | "faust refuses before anything runs. A named boundary. Exit five." |
| s8 | vo-s8 | 1086 | "Twelve runs per arm, across four flows. The declared route held, twelve to zero." |
| s9 | vo-s9 | 1238 | "It buys behaviour, not tokens. Honest numbers, and the limits declared." |
| s10 | vo-s10 | 1391 | "No daemon. No agent orchestrator. One static Go binary." |
| s11 | vo-s11 | 1508 | "faust. Validate, then read the spec." |

There is no caption strip: narration is un-captioned by design, and the on-screen text is
a separate, shorter copy deck (see the shot table). The s5 line was rewritten in the
correction round of this pass (`Fingerprint it. ...` → `Take its fingerprint. ...`, 111 → 119
frames); the reason and the before/after numbers are in `verdict.md` under the correction
rounds. A later copy-correction pass rewrote the s10 line (`No L L M in the loop.` → `No
agent orchestrator.`, 103 → 107 frames) and the s3, s4, s8 and s9 on-screen copy (no stem
change on those four); see `verdict.md`, correction round 3.

The vertical cut carries the same corrections in its own beats: `v3` shows the labelled
excerpt (`EXCERPT`, `short: acme`, the four-line `tooling.mcp` list, `not a complete
manifest`), `v7` adds `declared-route check only` / `misses: bench/results.md`, `v8` reads
`three fixture pairs`, and `v9` reads `No agent` / `orchestrator.`. The short cut retimes
`beat_obey_h` and `beat_behaviour_h`, so it carries the corrected s3 line and the s8 scope
line.

## The other two cuts (same generator, same copy deck grammar)

`render/make_specs.py` emits all three cuts and the matching `scene-data.js` / `scene.html`
copies from one copy deck, one palette and one cue-sheet grammar.

| Cut | Format | Frames | Duration | Shots | Cues | Path |
| --- | --- | --- | --- | --- | --- | --- |
| main | 1920×1080, 30 fps | 1620 | 54.0 s | 11 | 34 | `video-spec.json`, `render/piece.mp4` |
| short | 1920×1080, 30 fps | 450 | 15.0 s | 6 | 18 | `render/cuts/short/video-spec.json`, `render/cuts/short/piece.mp4` |
| vertical | 1080×1920, 30 fps | 900 | 30.0 s | 10 | 30 | `render/cuts/vertical/video-spec.json`, `render/cuts/vertical/piece.mp4` |

- **short** (six beats, main beat builders retimed by `retime()`): `sh1` clone 0–59 (2.0 s) ·
  `sh3` obey 60–125 · `sh6` grant 126–203 · `sh7` refusal 204–313 · `sh8` proof 314–391 ·
  `sh11` wordmark 392–449. Narration: "Every clone is untrusted input." / "Auto-trust would
  run it." / "The repo requests. The machine grants." / "faust refuses. Exit five." /
  "Twelve to zero. Behaviour, not tokens." / "faust. Run faust validate." Silence windows:
  216–230 (15 frames) and 303–313 (11 frames).
- **vertical** (ten beats recomposed for 9:16, margin 64 px, text floor 50 px): `v1` 0–79 ·
  `v2` 80–159 · `v3` 160–255 · `v4` 256–341 · `v5` 342–433 · `v6` 434–573 · `v7` 574–665 ·
  `v8` 666–761 · `v9` 762–835 · `v10` 836–899. Narration: "Every clone is untrusted input." /
  "Auto-trust obeys." / "faust turns it into one committed file." / "Take its fingerprint.
  One byte changes the grant." / "The repo requests. The machine grants." / "faust refuses
  before anything runs. Exit five." / "Twelve to zero on the declared route." / "Behaviour,
  not tokens." / "No daemon. One static binary." / "faust. Run faust validate." Silence
  window: 468–477 (10 frames).

## On-screen claims → source (faust repo, HEAD 55da691)

Every on-screen word, command, rule, path, exit code and number is traced to a file:line in
the faust repository in `verdict.md` (`## What this cut claims, and where each claim was
verified`). That table is the register; it is not duplicated here.

## Spec vs brief

- `brief.md` and `DESIGN.md` (before this pass) named **two** transition ids
  (`luminance-wipe`, `cut`); the built spec declares three (`wipe` for s4, s5 and s8 as well).
  `DESIGN.md` was corrected to the built spec in this pass; `brief.md` is the original brief
  and was left as written.
- The brief's Act I is 420 frames and its Act II 420–1080; the built shots tile the same
  range as 138+144+138 = 420 and 150+146+154+210 = 660.
- The brief says the last frame holds two seconds and is the poster; s11 is 120 frames
  (4.0 s) and its last frame 1619 is `render/poster.png`.
