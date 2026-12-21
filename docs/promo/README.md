# jai_faust — announcement promo

One definitive announcement cut for jai_faust, version **2026-12-21**, built from zero by the
design gateway's `video` front (run
`design/video/runs/2026-12-21-faust-promo-refresh/`). This directory holds exactly one version:
one main cut, one poster, and the documents that describe it.

## The piece

**The agent is a white ball in a void; everything it may touch is declared, and every decision is
a verdict.** One continuous camera walks the ball from wake to lockup across seven camera acts on
a single set: WAKE, SURFACE, CONTRACT, DIALOG, VERDICT, EVIDENCE, lockup. 55.0 s, 1920×1080,
30 fps, 1650 frames. H.264 (High) video with AAC stereo audio at 48 kHz; the voice is the host
`say` synthesiser, the music and sfx are pure-stdlib synthesis. No claim on screen is invented:
every line was re-checked against this repository before it was written into the spec (the table
is in `verdict.md`).

## Artifacts

| File | What it is | Bytes | SHA-256 |
| --- | --- | --- | --- |
| `faust-promo-2026-12-21.mp4` | the main cut, 1920×1080, 55.0 s, 1650 frames @ 30 fps, H.264 High + AAC 48 kHz stereo | 28,867,471 | `d93fb1b2a86be58cf3f447c518c4d316ff639c109261d96074cd6d013d83a694` |
| `poster-2026-12-21-16x9.png` | 16:9 poster, frame 1640 of the cut (the lockup), 1920×1080 | 2,527,874 | `44987eac0e9d4245edbfc34845cd842c1358e36fe233d585cfe3c3a03b66f570` |

Play the cut with any H.264/AAC player (QuickTime, VLC, `afplay` for audio only). The poster is a
plain PNG; no player needed.

## Documents

- `DESIGN.md` — the design-system contract the build obeys and the gates measure: universe,
  palette tokens, type scale, motion tokens, engine, finishing, sound, non-coverage.
- `storyboard.md` — shot-by-shot: frame ranges, camera, on-screen text, audio cues, transitions.
- `brief.md` — the design input: concept, audience, declared recipe stack with recorded
  deviations, metaphor→real-surface mapping, constraints, non-goals. It makes no version claim.
- `verdict.md` — the gate record: every gate with its observed output including the unavailable
  ones, the measured limits, the claim re-check table, and what no check covered.

## Claim policy

The film carries no numeric benchmark claim and no capability the repository does not name. The
manifest panel is labelled **EXCERPT**; the grant exchange is shown as **one trust dialog** (an
agent may ask; only the human owner disposes); the closing line is **No agent orchestrator**, not
"No LLM in the loop". `verdict.md` maps every on-screen claim to its evidence path in this
repository.