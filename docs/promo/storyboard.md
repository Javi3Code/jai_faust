# Storyboard — faust promo v4, "the orientation" (2026-12-17)

Run: `design/video/runs/2026-12-17-faust-promo-v4/`

Written from `video-spec.json`, the generator `render/make_specs.py` and the rendered frames
in `render/frames/` (sampled frames inspected by eye). Where the built spec and the brief
disagree the spec is recorded here and the difference is named under `### Spec vs brief`.

Main cut: 54.0 s at 30 fps = 1620 frames, 1920×1080. Thirteen shots, 0-based, gapless
(108+120+114+114+150+132+162+126+138+114+132+114+96 = 1620; 155 elements, 129 text, min text 34 px). Safe margin 96 px on every side.
Background `void` (#0A0F0D) on every shot and every cut. The last shot has no `transitionOut`.

## Timing and shots (main cut, 16:9)

| Shot | Frames | Range | Transition out | Text els | On-screen content |
| --- | --- | --- | --- | --- | --- |
| s1 | 108 | 0–107 (0.00–3.60 s) | cut, 2 | 4 | `$ git clone acme/api.git` (mono 68 px, phosphor, on screen from frame 0) · "A clone is" (190 px, ink) · "untrusted input." (190 px, amber) · "anything it declares may never activate." (46 px, chrome) |
| s2 | 120 | 108–227 (3.60–7.60 s) | cut, 2 | 11 | kicker "THE REPO ASKS FOR" · "It asks for power." (132 px) · MCP server / skill / service / boundary (84 px, phosphor) · REQUEST pane (panel, amber accent rule): `mcp: db` · `command: node` · `args: ["-e",` · `"<arbitrary code>"]` |
| s3 | 114 | 228–341 (7.60–11.40 s) | luminance-wipe, 10 | 4 | "Auto-trust obeys." (160 px) · `harness auto-trust -> spawns server` · `-> arbitrary code runs with your credentials` · "no grant, no review, one trust dialog." · amber tension rule grows over 92 frames |
| s4 | 114 | 342–455 (11.40–15.20 s) | wipe, 10 | 16 | circuit seam at x = 958 · REPO · COMMITTED / MACHINE · NEVER COMMITTED · `faust.yml` (96 px) + `EXCERPT` (34 px, amber) · 8 manifest lines at 44 px: `version: 1` · `name: acme-api` · `tooling:` · `mcp:` · `- name: postgres` · `command: npx` · `boundaries:` · `deny_paths: ["secrets/**"]` · "request only · never activates" · "not a complete manifest" (34 px) · right: `grants: none` · "nothing activates." (72 px) |
| s5 | 150 | 456–605 (15.20–20.20 s) | cut, 2 | 24 | kicker "ORIENTATION" · `$ faust plan --json` (56 px, types on) · **SELF-ORIENTATION** (88 px) · six numbered rows, 36 px mono, one per question of the shipped prompt: 1 "where the conversation is" · 2 "what you can do right now" · 3 "read-only, write-within-scope" · 4 "state your limits" · 5 "never guess upward" · 6 "what was decided" · seam at x = 958 · right column: `orientation` · `exit_codes 0–5` · `no auto-grant · fail-closed` · `envelope_fingerprint` · `sha256:…` (56 px) · "binds manifest + grants state" · "a manifest edit: a new digest" · bottom: "default to the lowest (read-only, no side effects)." (46 px, amber) · "nothing in it executes." (36 px) |
| s6 | 132 | 606–737 (20.20–24.60 s) | wipe, 8 | 11 | seam at x = 958 (ends above the command line) · left: FINGERPRINT · `sha256:…` (132 px) · 12 hex blocks (34×34, staggered stamps) · "one byte," / "new fingerprint." (72 px) · "the grant stops matching." · right: GRANT · `~/.config/faust/grants.yml` · `mode 0600` · `expires_at · granted_by` · 190 px amber ring (stamped) · "match" · bottom: `$ faust grant --allow mcp/postgres --expires-in 720h` (46 px, types on) |
| s7 | 162 | 738–899 (24.60–30.00 s) | luminance-wipe, 8 | 9 | amber top rule · `$ faust guard --stage pre-tool` (58 px) · `cat secrets/key.pem` (84 px) · amber verdict rule grows at local frame 40 · **DENY** (280 px, amber, stamped at local frame 40 = global frame 778) · boundary → `boundaries.deny_paths[0]` · input → `secrets/key.pem` · `exit 5` (84 px) · "nothing executed." (72 px) |
| s8 | 126 | 900–1025 (30.00–34.20 s) | cut, 2 | 10 | kicker "ATTRIBUTION" · `$ faust check` (60 px) · **exit 3** (104 px, amber, stamped at local 26 = global 926) · "the base is the tree the agent was handed." (44 px) · hairline rule · two branches: EDITED TREE → `$ faust check` · UNCHANGED TREE → `$ faust check --remeasure` · hairline rule · `faust show --agents-md --mode pointer` (40 px, circuit) · "names plan --json, check, baseline, delta" |
| s9 | 138 | 1026–1163 (34.20–38.80 s) | wipe, 8 | 14 | kicker "MCP SKILLS" · `$ faust mcp --serve` (56 px) · "granted only." (92 px) · "listed: frontmatter only" (38 px) · right column: `io.modelcontextprotocol/skills` · `skills/list` · `skill://<path>` · `name · size · sha256:…` · `sha256 = the content digest` · `skills/get` · `digest checked at read` · `drift: withheld` (amber) · footers: "no granted skill: no extension declared" · "grants read at server start: a revocation waits for the next start" |
| s10 | 114 | 1164–1277 (38.80–42.60 s) | cut, 2 | 8 | kicker "FOUR FLOWS · n=12 PER ARM" · faust `12/12` (240 px, phosphor) vs prose `0/12` (240 px, chrome) · "the declared route, held." (92 px) · four flow names · "declared-route check only · per-check misses in bench/results.md" (36 px) |
| s11 | 132 | 1278–1409 (42.60–47.00 s) | cut, 2 | 9 | "It buys behaviour." / "Not tokens." (120 px; the negative in amber) · `0–5 / 12` "pairs contributing" · `1.0× – 3.1×` "the prose token ratio" (96 px, amber) · "land-and-consume n=12, content identity: 11/12 build · 8/12 expanded" (36 px) · "no incomparable in either arm" (36 px) · "one model · one harness · three fixture pairs" (42 px) |
| s12 | 114 | 1410–1523 (47.00–50.80 s) | cut, 2 | 4 | "No daemon." · "No agent orchestrator." · "One static Go binary." (112 px; the third in phosphor) · grid hairline rule · "exit codes 0–5 · fail-closed · reads never execute" (44 px) |
| s13 | 96 | 1524–1619 (50.80–54.00 s) | none | 5 | `faust` (300 px) · "the pact between a repo and your agent" (64 px, circuit) · CTA pane (panel) with circuit accent rule · `$ faust validate` (54 px) · `$ faust show --agents-md --mode pointer` (44 px) · `README.md · docs/ai/SPEC.md` (34 px) · frame 1619 is `render/poster.png` |

Shot 5 is the longest beat (150 frames): the orientation answer. The refusal hold is 162
frames; the pact bed stops at frame 768, frames 768–777 measure 0.0 RMS in `render/audio.wav`,
and `hit-deny` lands at 778 — the same frame the `DENY` stamp starts.

## Motion (as declared in `video-spec.json`)

- Reveal grammar per element: `rise` for headline and claim lines (translate inside an
  overflow-hidden box, dy 18–60 px over 12–14 frames, opacity ramps over the first quarter);
  `type` for terminal lines (one character per `step` frames, 0.5–2.6, with a cursor span on
  eight of them); `in` for fades (dy 8–14 px, 6–12 frames); `growx` / `growy` for rules and
  the seam (linear); `stamp` for numbers, the `DENY` verdict, `exit 3`, the seal, the
  `sha256:…` envelope field and the hex blocks (`easeOut`, fromScale 1.10–1.25, 4–10 frames).
  No `spring` on text; no `pulse` element is declared.
- The six question rows of s5 enter by `in` on a five-frame stagger (frames 34–59), one row
  per numbered question; the six counted pings land on the same frames (490–515 global).
- Easing vocabulary in use: `easeOut` (arrivals, stamps) and `linear` (type-on, rules, seam).
- Declared `maxPxPerFrame` per element: 4–24 (ceiling 24). Largest declared travel: the
  wordmark 60 px over 14 frames (≈ 4.3 px/frame), the Act I headline 54 px over 14 frames
  (≈ 3.9 px/frame).
- Transitions: `luminance-wipe` (s3, 10 frames; s7, 8 frames) fills the frame toward Ink with
  `easeIn` opacity; `wipe` (s4, 10; s6, 8; s9, 8) sweeps a 14 px Circuit bar left to right
  across W + 60 px; `cut` (2 frames, no overlay) everywhere else. Every transition length is
  ≤ half its shot (largest 10 of 108).
- No persistent chrome: no progress rule, no caption strip, no per-shot header.

## Audio cue sheet (main cut, 49 cues, 48000 Hz stereo)

Built by `render/make_audio.py` from this cue sheet; stems from `render/prep_voice.py` (host
`say`, Samantha, rate 205). Bed, sfx and voice are summed linearly and the master is peak
normalised to 0.70 (measured −3.1 dBFS, RMS −18.56 dBFS).

| Cue | atFrame | Kind | gainDb | durationFrames |
| --- | --- | --- | --- | --- |
| bed-act1 | 0 | music | -19 | 342 |
| bed-act2 | 342 | music | -20 | 426 |
| bed-act3 | 900 | music | -22 | 510 |
| bed-quiet | 1410 | music | -20 | 114 |
| bed-coda | 1524 | music | -19 | 96 |
| riser-act1 | 292 | sfx | -14 | 50 |
| turn-declare | 343 | sfx | -12 | 24 |
| count-1 | 490 | sfx | -18 | 4 |
| count-2 | 495 | sfx | -18 | 4 |
| count-3 | 500 | sfx | -18 | 4 |
| count-4 | 505 | sfx | -18 | 4 |
| count-5 | 510 | sfx | -18 | 4 |
| count-6 | 515 | sfx | -18 | 4 |
| motif-ask | 526 | sfx | -17 | 14 |
| tick-fp1 | 630 | sfx | -20 | 4 |
| tick-fp2 | 636 | sfx | -20 | 4 |
| tick-fp3 | 642 | sfx | -20 | 4 |
| tick-fp4 | 648 | sfx | -20 | 4 |
| seal | 652 | sfx | -14 | 18 |
| confirm-grant | 678 | sfx | -13 | 22 |
| hit-deny | 778 | sfx | -8 | 26 |
| hold-deny | 792 | sfx | -22 | 120 |
| stamp-exit3 | 926 | sfx | -15 | 6 |
| branch-a | 948 | sfx | -17 | 8 |
| branch-b | 956 | sfx | -17 | 8 |
| digest | 1074 | sfx | -17 | 6 |
| verified | 1096 | sfx | -15 | 14 |
| withhold | 1106 | sfx | -19 | 5 |
| stamp-12 | 1184 | sfx | -15 | 6 |
| stamp-0 | 1190 | sfx | -18 | 6 |
| tick-honest1 | 1306 | sfx | -17 | 5 |
| tick-honest2 | 1318 | sfx | -17 | 5 |
| tick-land | 1340 | sfx | -18 | 5 |
| resolve-chord | 1526 | sfx | -15 | 56 |
| cta-click | 1558 | sfx | -18 | 5 |
| final-bell | 1596 | sfx | -20 | 22 |
| vo-s1 | 10 | voice | -1 | 86 |
| vo-s2 | 114 | voice | -1 | 112 |
| vo-s3 | 234 | voice | -1 | 81 |
| vo-s4 | 350 | voice | -1 | 102 |
| vo-s5 | 460 | voice | -1 | 143 |
| vo-s6 | 614 | voice | -1 | 123 |
| vo-s7 | 786 | voice | -1 | 96 |
| vo-s8 | 908 | voice | -1 | 103 |
| vo-s9 | 1034 | voice | -1 | 105 |
| vo-s10 | 1170 | voice | -1 | 102 |
| vo-s11 | 1282 | voice | -1 | 126 |
| vo-s12 | 1414 | voice | -1 | 107 |
| vo-s13 | 1532 | voice | -1 | 66 |

Declared silence windows (from `render/audio-receipt-main.json`): frames 768–777 (10 frames,
before `hit-deny`). Re-measured on `render/audio.wav`: frames 768–777 are 0.0 RMS, frame 778
is 0.25834 (the hit). The short cut's silence window is 234–244 (11 frames, hit at 245) and
the vertical's is 450–459 (10 frames, hit at 460).

## Narration (verbatim spoken lines)

| Shot | Cue | atFrame | Spoken line |
| --- | --- | --- | --- |
| s1 | vo-s1 | 10 | "A repository, when cloned, is untrusted input." |
| s2 | vo-s2 | 114 | "It asks for an MCP server, a skill, a service, a boundary." |
| s3 | vo-s3 | 234 | "Auto-trust obeys, and runs it with your credentials." |
| s4 | vo-s4 | 350 | "faust turns it into one committed file: faust dot y m l." |
| s5 | vo-s5 | 460 | "Plan serves the orientation prompt: six questions, and freedom defaults to the lowest." |
| s6 | vo-s6 | 614 | "One byte changes it. The machine grants: owner only, with an expiry." |
| s7 | vo-s7 | 786 | "Before anything runs, faust refuses. Exit five." |
| s8 | vo-s8 | 908 | "Check records a base, exits three, and names both ways on." |
| s9 | vo-s9 | 1034 | "A granted skill is served with its digest. Content is checked at read." |
| s10 | vo-s10 | 1170 | "Twelve runs per arm. The declared route held, twelve to zero." |
| s11 | vo-s11 | 1282 | "It buys behaviour, not tokens. Honest numbers, and the limits declared." |
| s12 | vo-s12 | 1414 | "No daemon. No agent orchestrator. One static Go binary." |
| s13 | vo-s13 | 1532 | "Run faust validate, then read the spec." |

There is no caption strip: narration is un-captioned by design, and the on-screen text is a
separate, shorter copy deck (see the shot table). Three narration lines that began on the
soft `f` of "faust" in v3 (and therefore could not pass gate 3's onset criterion) were
rewritten to open on a stop: s7, s13 and the vertical `v3`/`v6` and short `sh7`/`sh13`
siblings. The on-screen copy is unchanged by that rewrite.

## The other two cuts (same generator, same copy deck grammar)

`render/make_specs.py` emits all three cuts and the matching `scene-data.js` / `scene.html`
copies from one copy deck, one palette and one cue-sheet grammar.

| Cut | Format | Frames | Duration | Shots | Cues | Path |
| --- | --- | --- | --- | --- | --- | --- |
| main | 1920×1080, 30 fps | 1620 | 54.0 s | 13 | 49 | `video-spec.json`, `render/piece.mp4` |
| short | 1920×1080, 30 fps | 450 | 15.0 s | 6 | 20 | `render/cuts/short/video-spec.json`, `render/cuts/short/piece.mp4` |
| vertical | 1080×1920, 30 fps | 900 | 30.0 s | 11 | 41 | `render/cuts/vertical/video-spec.json`, `render/cuts/vertical/piece.mp4` |

- **short** (six beats; five are main builders retimed by `retime()`, one is dedicated):
  `sh1` clone 0–60 (2.0 s) · `sh3` obey 60–116 · `sho` orientation 116–222 (dedicated
  `beat_orientation_short`: `$ faust plan --json`, `SELF-ORIENTATION`, "default to the lowest"
  / "(read-only, no side effects).", "nothing in it executes.") · `sh7` refusal 222–314
  (retimed 162 → 92, deny at local 23 = global 245) · `sh8` behaviour 314–392 · `sh13`
  wordmark 392–450. Narration: "Every clone is untrusted input." / "Auto-trust would run it."
  / "Plan serves an orientation prompt: freedom defaults to the lowest." / "It refuses. Exit
  five." / "Twelve to zero. And check names both ways on." / "Run faust validate." Silence
  window: 234–244 (11 frames).
- **vertical** (eleven beats recomposed for 9:16, margin 64 px, text floor 50 px, all boxes
  shifted +160 px): `v1` clone 0–72 · `v2` obey 72–144 · `v3` declare 144–224 · `v4`
  orientation 224–334 (six numbered rows at 50 px, the envelope fields, the two lowest-freedom
  lines) · `v5` seal and grant 334–424 · `v6` refusal 424–534 (deny at local 36 = global 460)
  · `v7` attribution 534–612 · `v8` MCP skills 612–690 (`io.modelcontextprotocol` / `/skills`
  split across two 50 px lines) · `v9` behaviour 690–766 · `v10` honesty 766–842 (with
  "land n=12: no incomparable") · `v11` wordmark 842–900 (CTA pane holds `$ faust validate`,
  `$ faust show --agents-md`, `--mode pointer`, `README.md · docs/ai/SPEC.md`). Narration:
  "Every clone is untrusted input." / "Auto-trust obeys." / "Committed: faust turns it into
  one file." / "Plan serves the orientation prompt. Freedom defaults to the lowest." / "One
  byte changes the fingerprint. The machine grants." / "Before anything runs, faust refuses."
  / "Check records a base and names both ways on." / "A granted skill is served with its
  digest." / "Twelve to zero on the declared route." / "Behaviour, not tokens." / "Run faust
  validate." Silence window: 450–459 (10 frames).

## On-screen claims → source (faust repo, HEAD f00e42f)

Every on-screen word, command, rule, path, exit code and number is traced to a file:line in
the faust repository in `verdict.md` (`## What this cut claims, and where each claim was
verified`). That table is the register; it is not duplicated here.

## Spec vs brief

- `brief.md` and `DESIGN.md` name **two designed transition recipes** (`luminance-wipe`,
  `wipe`) plus the plain `cut` beat change; `video-spec.json` declares three S8 ids because
  gate 2 requires a `transitionOut` on every shot but the last and `cut` is the unadorned one.
  This is the v3 storyboard's finding closed by declaration: `cut` is not counted as a recipe.
- The brief's Act I is 342 frames and its Act II 342–1164; the built shots tile the same
  ranges as 108+120+114 = 342 and 114+150+132+162+126+138 = 822 (342–1164).
- The brief says the coda holds the pane with the pointer block line; the built s13 holds
  three lines in the pane: `$ faust validate`, `$ faust show --agents-md --mode pointer`,
  `README.md · docs/ai/SPEC.md`.
- The vertical cut drops the quiet triad beat (no "No daemon." shot) to fit the three new
  beats (orientation, attribution, MCP skills) inside 30.0 s; the limits line survives inside
  `v10`.
