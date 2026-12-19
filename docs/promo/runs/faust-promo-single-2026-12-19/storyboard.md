# Storyboard — faust promo, definitive single cut

13 shots, 1620 frames, 30 fps, 1920×1080. One source of truth: `video-spec.json`; this file is
the per-shot plan beside it. Frame ranges are half-open `[from, from+frames)`.

| # | id | frames | from | beat | content | transitionOut |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | clone | 84 | 0 | Act I | `$ git clone acme/api.git` on screen from frame 0 (SC-07); request pane; `acme/api.git` / `not yet trusted.` | cut 2 |
| 2 | asks | 126 | 84 | Act I | `the config asks` + four amber lines: `an MCP server`, `a skill`, `a service`, `a boundary` (numbered stagger) | cut 2 |
| 3 | obey | 132 | 210 | Act I | claim `A clone is` / `untrusted input.` (mask rise); `Auto-trust obeys.`; tension rule grows | luminance-wipe 10 |
| 4 | declare | 132 | 342 | Act II | labelled `faust.yml — excerpt`: `boundaries:` / `deny_paths:` / `- secrets/key.pem`; vertical seam grows | wipe 10 |
| 5 | orientation | 168 | 474 | Act II | `$ faust plan --json` → `SELF-ORIENTATION`; six counted question lines (stagger); limits line | wipe 8 |
| 6 | seal-grant | 96 | 642 | Act II | `envelope_fingerprint` lattice stamps; `sealed.` / `granted.`; `the machine answers a question.` / `one trust dialog.` | cut 2 |
| 7 | refusal | 108 | 738 | Act II | `$ faust guard --stage pre-tool` / `cat secrets/key.pem`; **silence 768–777**; `DENY` + `exit 5` + `boundaries.deny_paths[0]` + `secrets/key.pem` + `nothing executed.` at 778 | luminance-wipe 8 |
| 8 | attribution | 132 | 846 | Act II | `$ faust check`; `exit 3`; `registers the base.`; `both continuations named.`; pointer command | cut 2 |
| 9 | mcp-skills | 132 | 978 | Act II | `MCP skills — granted only`; `skills/list`; `skill://<path>`; `sha256 = the content digest`; `digest checked at read.`; `drift: withheld`; limit line | wipe 8 |
| 10 | behaviour | 132 | 1110 | Act III | `on the declared route`; `12/12` vs `0/12` stamps; `n=12 · four flows` | cut 2 |
| 11 | honesty | 156 | 1242 | Act III | `It buys behaviour.` / `Not tokens.`; `0–5 / 12 pairs contributing`; `1.0× – 3.1× prose token ratio`; land batch line; `limits declared.` | cut 2 |
| 12 | triad | 126 | 1398 | Act III | quiet triad: `no daemon` / `no agent orchestrator` / `one static Go binary` | cut 2 |
| 13 | coda | 96 | 1524 | Coda | wordmark `faust`; `the pact between a repo and your agent`; CTA pane: `$ faust validate`, `$ faust show --agents-md --mode pointer`, `README.md · docs/ai/SPEC.md` | — (last) |

## Timing rules

- Shots tile `[0, 1620)` gapless (gate 2 `shots-coverage`).
- The refusal silence is frames 768–777: no cue spans them and no element moves; `hit-deny` and
  the `DENY` verdict land on frame 778 together.
- The six question lines of shot 5 enter on a 12-frame numbered stagger (frames 498, 510, 522,
  534, 546, 558), one ping per line.
- Type-on stays on every terminal line that enters later than frame 0; the opening prompt line
  is the one exception (on screen from frame 0).
- Transitions: `luminance-wipe` (10 and 8 frames), `wipe` (14 px Circuit scan bar, 10/8/8
  frames), plain `cut` (2 frames, no overlay) elsewhere; every transition ≤ half its shot.

## Copy provenance

Every on-screen word is named by `docs/promo/brief.md` or `docs/promo/DESIGN.md`. The six
question lines are the envelope's declared parts as the brief names them (what may I do now,
what is granted, what is denied, the limits, the 0–5 exit codes, the fingerprint), not a
verbatim prompt transcript. The fingerprint is a grid-colour lattice shape, never a fabricated
hex string. `12/12` vs `0/12` appears only under the label `on the declared route`. The
manifest excerpt carries its label. "one trust dialog" replaces any "no prompt" claim; "No
agent orchestrator" replaces any "No LLM in the loop" claim.