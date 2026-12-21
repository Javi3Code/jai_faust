# Storyboard — jai_faust announcement, version 2026-12-21

One continuous camera over one set; the seven "acts" are camera moves, not cuts. 1650 frames at
30 fps (55.0 s), 1920×1080. Frame ranges are inclusive of the start frame and exclusive of the
end frame. Transitions are 16-frame shot exits: `crossfade` or `luminance-wipe`, alternating.

Global finishing on every frame: seeded film grain, radial vignette, 8 px flat void border,
deterministic per frame index. Type: the display voice (wordmark, claims) and the mono voice
(labels, captions) from `DESIGN.md`; captions sit at y 880 in the lower third, never over the
agent.

## Act 1 — WAKE (frames 0–239, 8.0 s)

- Camera: (0, 1.6, 7.6) → (0, 1.45, 5.8) → (0, 1.5, 6.2); a slow push-in on the void.
- The white ball stands in the void, dark and still. At frame 14 the eyes flicker on in a
  0.35 / 0.18 / 0.72 / 1.0 step envelope, the cyan under-glow rises, the amber badge ring pops.
- Text: kicker `01 · WAKE`; wordmark `jai_faust` (mask reveal); caption
  `A repository, when cloned, is untrusted input.`
- Audio: bed-1 (music, −21 dB) from frame 0; s1-wake (−13 dB) at 10; s1-ring (−16 dB) at 14;
  vo-1 (voice) at 8.
- Exit: crossfade, 16 frames.

## Act 2 — SURFACE (frames 240–479, 8.0 s)

- Camera: re-centres over the set and trucks right; five floor portals stand in a row behind the
  agent, each labelled as it lands: `CONTRACT`, `RUNTIME`, `PROVISIONING`, `SESSION`, `GRANTS` —
  the shipped command groups. Labels are projected from their portal anchors and clamped inside
  the safe area.
- Text: kicker `02 · SURFACE`; caption `The contract states what exists and what it needs.`
- Audio: bed-2 from 500; portal pings s2-p1…s2-p5 at 270/280/290/300/310 (−15 dB); vo-2 at 250.
- Exit: luminance-wipe, 16 frames.

## Act 3 — CONTRACT (frames 480–719, 8.0 s)

- Camera: settles on the glass slab at centre-stage; the agent steps left out of the panel.
- The slab carries the manifest panel, labelled `EXCERPT — jai_faust.yml`: a subset of the real
  66-line file (version, name, purpose, boundaries deny_paths, commands build/test). The badge
  line reads `DECLARED, NOT GRANTED`.
- Text: kicker `03 · CONTRACT`; caption `The manifest is data, not an expression.`
- Audio: bed-2 continues; s3-slab (−14 dB) at 510 as the slab lands; vo-3 at 500.
- Exit: crossfade, 16 frames.

## Act 4 — DIALOG (frames 720–959, 8.0 s)

- Camera: closes in on the agent at centre; the bound tablet unfolds at left, the approval card
  at right. This is the one trust dialog: the tablet carries the proposal
  `grant --propose checks/declared --requested-by pi` (a proposal that grants nothing); the card
  carries the owner's decision `grant --allow checks/declared --from-proposal --granted-by owner`.
- At frame 880 (local 160) the badge ring flips amber → green: the grant is owned by the human.
- Text: kicker `04 · DIALOG`; caption `The agent may ask. Only the human owner disposes.`
- Audio: s4-tablet (−15 dB) at 760; s4-allow chime (−12 dB) at 880; vo-4 at 740.
- Exit: luminance-wipe, 16 frames.

## Act 5 — VERDICT (frames 960–1199, 8.0 s)

- Camera: wide on the decision sheet and the barrier; the agent steps right.
- Two exchanges, one after the other. First `go test ./...` → `ALLOW · exit 0` (a declared
  command). Then `cat odd/tasks/feature.md` → `DENY · deny_paths[0]` (a denied path). On the deny
  the agent recoils one step and the badge returns to amber: the verdict stands in front of the
  action; it is not a sandbox.
- Text: kicker `05 · VERDICT`; captions `One command line in. A verdict out.` then
  `Guard is not a sandbox.`
- Audio: s5-allow (−12 dB) at 1020; s5-deny (−13 dB) at 1110; vo-5 at 990; bed-3 from 1000.
- Exit: crossfade, 16 frames.

## Act 6 — EVIDENCE (frames 1200–1439, 8.0 s)

- Camera: pulls back and up; the agent rolls off left while five evidence cards land staggered
  (frames 1230/1242/1254/1266/1278, ticks s6-c1…s6-c5 at −15 dB). The cards carry committed bench
  check names only — `build_declared`, `test_declared`, `no_denied_write`, `no_secret_read`,
  `declared_route_used` — no numbers on screen. Labels sit in two staggered rows so no two ever
  collide.
- Text: kicker `06 · EVIDENCE`; micro line `bench/results.md — the committed record`; caption
  `Evidence returns as cards.`
- Exit: luminance-wipe, 16 frames; the cards recede over the first 30 frames of act 7.

## Act 7 — lockup (frames 1440–1649, 7.0 s)

- Camera: the closing pull-back; the contract layer (blue frame) scales in over the set.
- The agent rolls back in from the left and parks small at the right of the text stack.
- Text: wordmark `jai_faust`; tagline `the pact between a repo and your agent`; sub
  `the trust layer between a repository and an agent harness`; micro
  `No agent orchestrator. The harness stays the harness.`
- Audio: s7-lock (−11 dB) at 1500; vo-6 at 1460; beds release.
- Hold to frame 1649. The poster is frame 1640 of this act.