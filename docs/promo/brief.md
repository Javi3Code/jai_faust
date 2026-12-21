# Brief — jai_faust announcement, the close-to-main refresh (2026-12-21)

Run: `design/video/runs/2026-12-21-faust-promo-refresh/`
Repository under announcement: `jai_org_tools/jai_faust` at `main` (parent-verified state:
`docs/promo/` absent; this run starts from zero — no old frames, copy deck or render artifact
is reused).

## The decision the video must enable

The repository is preparing for its close-to-main pass and ships with no promo surface at all.
This piece is the announcement cut: one definitive main cut (1920×1080, ~55 s) plus a 16:9
poster, with the run documents describing only this version. It must let a reader who has never
seen jai_faust understand, in under a minute, what the tool is and why it is trustworthy —
without a single invented claim.

## Audience

Agent-harness builders and repository owners evaluating jai_faust; the close-to-main reviewer
who checks every on-screen claim against the repository.

## One-line concept

**The agent is a white ball in a void; everything it may touch is declared, and every decision
is a verdict — the film walks the ball from wake to lockup across one continuous camera.**

## Emotional arc

calm (wake, the void and one lit agent) → order (the declared surface: portals, contract,
dialog) → conviction (verdict, evidence, the layer over everything) → rest (lockup).

## Surprise mechanism

The camera never cuts: one continuous path over the whole film, so the "acts" are camera moves
across one set, not slides. The agent's badge and eye states are the only emotional read in the
frame; every colour on screen is a state colour from the declared grammar.

## Declared universe

Dominant: **Technological** (system and data legibility — the terminal ground, the lattice,
state changes in the accent). Accent: **Futurist** (emission grammar only: glow marks state or
capability, never decoration). The palette is the agentic house grammar of
`references/visual-language-agentic.md` §4 (void stage, state colours), recorded as a documented
deviation from the Technological token seeds: this film's subject is an agentic repository, and
the house grammar is the front's declared visual language for that genre.

## Declared recipe stack

```
Technological (+ Futurist accent)
  x centered-monument-symmetry            (primary composition: the agent as monument in the void)
  x type-mask-reveal                      (typography voice: titles and claims revealed, never popped)
  x camera-dolly-parallax                 (dominant motion: one continuous camera path, depth layers)
  x luminance-wipe + crossfade            (the two transitions, both S8 ids)
  x grain-vignette-halation               (finishing, realised in-engine; the ffmpeg pass is gate_unavailable)
  x ambient-bed (music) + percussive-impact (sfx) + voice-narration (sound cue families)
```

Declared deviations (recorded, per `recipes/SCHEMA.md`):

- Composition: `editorial-grid-lockup` adopted as a declared deviation for the contract, dialog,
  evidence and lockup shots (grid-disciplined panels and labels); the primary composition stays
  `centered-monument-symmetry` for the wake and the closing pull-back.
- Motion: `spring-overshoot-hold` governs object arrivals (portals, badge, cards, tablet) as a
  parameter variant of the piece's motion language; it is realised analytically in the render
  engine (no gsap on this host), never on text.
- Finishing: `grain-vignette-halation` is realised as a deterministic in-scene post pass
  (seeded grain keyed by frame index, radial vignette, glow sprites as halation); the ffmpeg
  finishing pass is `gate_unavailable` (ffmpeg absent on this host).
- Typography role swap: `type-mask-reveal` carries the display role (wordmark, claim lines);
  mono labels and captions are the same voice in the caption role.

## Engine

`three` (WebGL2, three@0.187.0 — the project-level package already present on this host under
`runs/2026-12-20-jai-faust-trust-layer-motion/node_modules`, installed under the human's
2026-12-20 engine-change decision; **no new install in this run**), captured frame-by-frame with
the Playwright-cache `chrome-headless-shell` (SwiftShader, single process, deterministic),
encoded with the AVFoundation Swift encoder (compiled from source in this run; the Blender 5.3
compositor encode path is superseded — frozen-encode defect, recorded in
`references/visual-language-agentic.md` §6). Engine selection per `references/engine-matrix.md`:
the deliverable is a 3D agentic film; `three` is the only 3D engine present on the host without
a new install; the web-engine live gate (gate 4) stays `gate_unavailable` because no pinned
browser MCP is registered.

## Metaphor → real surface mapping (no metaphor without a real surface)

| Metaphor on screen | Real surface in jai_faust | Evidence |
| --- | --- | --- |
| the white ball | the agent the contract governs (harness-agnostic) | README.md "the trust layer between a repository and an agent harness" |
| five floor portals | the shipped command groups: contract, runtime, provisioning, session, grants | README.md "Capability map" (every surface in the shipped binary) |
| the glass slab + manifest excerpt | `jai_faust.yml`, read-only, labelled EXCERPT | `jai_faust.yml` (66 lines; the excerpt shows a subset) |
| "DECLARED, NOT GRANTED" badge | declaration vs activation split | README.md "makes that declaration a committed, reviewable artifact … activation a separate, explicit, machine-owned decision" |
| the bound tablet | `grant --propose` (a proposal that grants nothing) | README.md "The proposal is a write to the state dir that grants nothing" |
| the approval card | `grant --allow … --granted-by owner` (the one trust dialog) | README.md "An agent may ask; only the human owner disposes" |
| the badge on the ball | live grant state (amber pending → green approved) | README.md grant flow; `grants.yml` fingerprint-keyed grants |
| the decision sheet + verdict stamp | `guard --stage pre-tool`: one command line in, ALLOW/DENY out | README.md "reads one command line from stdin and serves the verdict: exit 0 allow, non-zero deny" |
| the yellow/red barrier | a verdict standing in front of an action, never a sandbox | README.md "guard is not a sandbox"; SECURITY.md PDP/PEP split |
| the evidence cards | committed bench check names: build_declared, test_declared, no_denied_write, no_secret_read, declared_route_used | bench/results.md flow tables (check ids verbatim); no numbers on screen (house grammar: never a numeric benchmark claim in the copy) |
| the layer over everything | jai_faust as the independent contract layer over any repo | README.md "the machine-checkable contract layer between any repo and any agent harness" |

## On-screen claims and their re-check (S2.2 traps)

Every claim below was re-checked against the repository at this tree before it was written into
the spec. Full table with paths in `verdict.md`.

1. "A repository, when cloned, is untrusted input." — README.md, verbatim opening.
2. "The contract states what exists and what it needs." — faithful compression of README.md
   "jai_faust states what exists, what it needs, and whether the machine has granted it."
3. "The manifest is data, not an expression." — README.md, verbatim (no-envsubst invariant).
4. "DECLARED, NOT GRANTED" — house-grammar contract-panel line
   (`references/visual-language-agentic.md` §5), faithful to the README declaration/activation split.
5. "The agent may ask. Only the human owner disposes." — README.md, verbatim (grant flow). This
   is the **one trust dialog**; the film never says "no prompt".
6. "One command line in. A verdict out." — README.md guard behaviour, verbatim fragments.
7. "Guard is not a sandbox." — README.md, verbatim.
8. "No agent orchestrator." — supported by README.md "no resident scheduler" (jobs), "jai_faust
   serves, never installs", and the PDP/PEP framing; the film says "No agent orchestrator",
   never "No LLM in the loop".
9. "the pact between a repo and your agent" — README.md title, verbatim.
10. "the trust layer between a repository and an agent harness" — README.md, verbatim.
11. Manifest excerpt — labelled **EXCERPT**; the real `jai_faust.yml` is 66 lines and the panel
    shows a subset.
12. Bench numbers — **none on screen**. The 12/12 vs 0/12 pair belongs to the declared-route /
    route-choice columns only (bench/results.md route-discovery table, `declared_check_used`;
    README "Measured evidence"); the house grammar forbids numeric benchmark claims in the copy,
    so the evidence shot carries check-name labels only.

## Constraints

- 1920×1080, 30 fps, 1650 frames (55.0 s); one mp4 + one 16:9 poster.
- No install without an explicit human decision (none taken; see Engine above).
- No paid call; no second model server; no secrets.
- Voice via the host `say` + `afconvert` (no model server involved); music/sfx synthesised in
  pure Python (stdlib only).
- The run writes only inside this run directory; the delivered copies go to the human-authorized
  surface `jai_org_tools/jai_faust/docs/promo/`.

## Non-goals

- No second cut, no vertical, no short form. One version.
- No numeric benchmark claim on screen; no capability the capability map does not name.
- No reuse of any previous cut's frames, copy or audio.