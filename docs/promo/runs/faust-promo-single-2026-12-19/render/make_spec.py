#!/usr/bin/env python3
"""make_spec.py — emit video-spec.json for the faust promo definitive single cut.

Pure stdlib. The copy deck lives here and nowhere else: every on-screen word is
named by docs/promo/brief.md or docs/promo/DESIGN.md (see storyboard.md, "Copy
provenance"). Run from the run directory:  python3 render/make_spec.py
"""

import json
import os

RUN = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

W, H = 1920, 1080
FPS = 30
LENGTH = 1620
MARGIN = 96


def text(eid, box, colour, px, font, weight, align, content, kind, enter, dur,
         easing="easeOut", speed=4, dy=0):
    return {
        "id": eid, "type": "text", "box": box, "colour": colour, "px": px,
        "font": font, "weight": weight, "align": align, "text": content,
        "kind": kind, "enter": enter, "dur": dur, "dy": dy,
        "motion": {"easing": easing, "maxPxPerFrame": speed},
    }


def shape(eid, box, colour, kind, enter, dur, easing="easeOut", speed=4):
    return {
        "id": eid, "type": "shape", "box": box, "colour": colour,
        "kind": kind, "enter": enter, "dur": dur,
        "motion": {"easing": easing, "maxPxPerFrame": speed},
    }


def box(x, y, w, h):
    return {"x": x, "y": y, "w": w, "h": h}


SHOTS = []


def shot(sid, frm, frames, elements, transition=None):
    entry = {"id": sid, "from": frm, "frames": frames, "background": "void",
             "elements": elements}
    if transition is not None:
        tid, tframes = transition
        entry["transitionOut"] = {"id": tid, "frames": tframes}
    SHOTS.append(entry)


# ---- Act I — the scene (0-342) -------------------------------------------------

shot("clone", 0, 84, [
    text("s1-prompt", box(96, 96, 1100, 64), "ink", 48, "mono", 400, "left",
         "$ git clone acme/api.git", "static", 0, 1, "linear", 4),
    shape("s1-pane", box(96, 280, 1728, 600), "panel", "in", 4, 12),
    text("s1-repo", box(96, 460, 1728, 90), "chrome", 64, "mono", 700, "center",
         "acme/api.git", "rise", 18, 14, "easeOut", 3, 40),
    text("s1-sub", box(96, 580, 1728, 60), "chrome", 44, "sans", 400, "center",
         "not yet trusted.", "rise", 36, 12, "easeOut", 3, 30),
], ("cut", 2))

shot("asks", 84, 126, [
    text("s2-label", box(96, 180, 800, 48), "chrome", 36, "mono", 400, "left",
         "the config asks", "in", 90, 10),
    text("s2-q1", box(240, 320, 1200, 60), "amber", 48, "mono", 400, "left",
         "an MCP server", "rise", 102, 12, "easeOut", 3, 30),
    text("s2-q2", box(240, 420, 1200, 60), "amber", 48, "mono", 400, "left",
         "a skill", "rise", 118, 12, "easeOut", 3, 30),
    text("s2-q3", box(240, 520, 1200, 60), "amber", 48, "mono", 400, "left",
         "a service", "rise", 134, 12, "easeOut", 3, 30),
    text("s2-q4", box(240, 620, 1200, 60), "amber", 48, "mono", 400, "left",
         "a boundary", "rise", 150, 12, "easeOut", 3, 30),
], ("cut", 2))

shot("obey", 210, 132, [
    text("s3-c1", box(96, 260, 1728, 170), "ink", 150, "sans", 700, "left",
         "A clone is", "rise", 216, 14, "easeOut", 4, 54),
    text("s3-c2", box(96, 440, 1728, 170), "ink", 150, "sans", 700, "left",
         "untrusted input.", "rise", 232, 14, "easeOut", 4, 54),
    text("s3-auto", box(96, 680, 1728, 90), "amber", 72, "sans", 700, "left",
         "Auto-trust obeys.", "rise", 260, 12, "easeOut", 3, 36),
    shape("s3-rule", box(96, 830, 1728, 6), "amber", "growx", 270, 72, "linear", 24),
], ("luminance-wipe", 10))

# ---- Act II — the pact (342-1110) ----------------------------------------------

shot("declare", 342, 132, [
    text("s4-label", box(96, 180, 900, 48), "chrome", 36, "mono", 400, "left",
         "faust.yml — excerpt", "in", 348, 10),
    text("s4-l1", box(240, 300, 1200, 60), "phosphor", 44, "mono", 400, "left",
         "boundaries:", "type", 360, 12, "linear", 4),
    text("s4-l2", box(240, 380, 1200, 60), "chrome", 44, "mono", 400, "left",
         "deny_paths:", "type", 376, 12, "linear", 4),
    text("s4-l3", box(240, 460, 1200, 60), "amber", 44, "mono", 400, "left",
         "- secrets/key.pem", "type", 392, 12, "linear", 4),
    shape("s4-seam", box(956, 200, 8, 680), "grid", "growy", 350, 40, "linear", 17),
], ("wipe", 10))

shot("orientation", 474, 168, [
    text("s5-cmd", box(96, 150, 1200, 60), "ink", 44, "mono", 400, "left",
         "$ faust plan --json", "type", 474, 12, "linear", 4),
    text("s5-title", box(96, 250, 1728, 110), "circuit", 88, "sans", 700, "left",
         "SELF-ORIENTATION", "rise", 486, 14, "easeOut", 3, 40),
    text("s5-q1", box(240, 400, 1400, 56), "chrome", 40, "mono", 400, "left",
         "1  what may I do now", "in", 498, 10),
    text("s5-q2", box(240, 472, 1400, 56), "chrome", 40, "mono", 400, "left",
         "2  what is granted", "in", 510, 10),
    text("s5-q3", box(240, 544, 1400, 56), "chrome", 40, "mono", 400, "left",
         "3  what is denied", "in", 522, 10),
    text("s5-q4", box(240, 616, 1400, 56), "chrome", 40, "mono", 400, "left",
         "4  what are the limits", "in", 534, 10),
    text("s5-q5", box(240, 688, 1400, 56), "chrome", 40, "mono", 400, "left",
         "5  exit codes 0–5", "in", 546, 10),
    text("s5-q6", box(240, 760, 1400, 56), "chrome", 40, "mono", 400, "left",
         "6  envelope_fingerprint", "in", 558, 10),
    text("s5-limits", box(96, 880, 1728, 48), "chrome", 36, "mono", 400, "left",
         "limits: declared in the envelope", "in", 590, 10),
], ("wipe", 8))

shot("seal-grant", 642, 96, [
    text("s6-label", box(96, 170, 900, 48), "chrome", 36, "mono", 400, "left",
         "envelope_fingerprint", "in", 646, 10),
    shape("s6-lattice", box(240, 250, 1440, 56), "grid", "stamp", 654, 10),
    text("s6-sealed", box(96, 400, 1728, 110), "ink", 96, "sans", 700, "left",
         "sealed.", "stamp", 666, 10),
    text("s6-granted", box(96, 540, 1728, 110), "phosphor", 96, "sans", 700, "left",
         "granted.", "stamp", 690, 10),
    text("s6-answer", box(96, 700, 1728, 80), "circuit", 64, "sans", 700, "left",
         "the machine answers a question.", "rise", 706, 12, "easeOut", 3, 30),
    text("s6-dialog", box(96, 800, 1728, 90), "ink", 72, "sans", 700, "left",
         "one trust dialog.", "rise", 718, 12, "easeOut", 3, 30),
], ("cut", 2))

shot("refusal", 738, 108, [
    text("s7-c1", box(96, 150, 1400, 60), "ink", 44, "mono", 400, "left",
         "$ faust guard --stage pre-tool", "type", 744, 12, "linear", 4),
    text("s7-c2", box(96, 230, 1400, 60), "ink", 44, "mono", 400, "left",
         "cat secrets/key.pem", "type", 756, 12, "linear", 4),
    text("s7-deny", box(660, 340, 600, 300), "amber", 280, "sans", 700, "center",
         "DENY", "stamp", 778, 10),
    text("s7-exit", box(96, 700, 600, 64), "amber", 48, "mono", 400, "left",
         "exit 5", "stamp", 778, 10),
    text("s7-deny0", box(96, 790, 900, 52), "chrome", 40, "mono", 400, "left",
         "boundaries.deny_paths[0]", "in", 790, 10),
    text("s7-key", box(96, 856, 900, 52), "chrome", 40, "mono", 400, "left",
         "secrets/key.pem", "in", 798, 10),
    text("s7-nothing", box(96, 916, 1728, 64), "ink", 64, "sans", 700, "left",
         "nothing executed.", "rise", 806, 10, "easeOut", 3, 24),
], ("luminance-wipe", 8))

shot("attribution", 846, 132, [
    text("s8-cmd", box(96, 150, 1200, 64), "ink", 48, "mono", 400, "left",
         "$ faust check", "type", 852, 12, "linear", 4),
    text("s8-exit3", box(96, 280, 900, 200), "amber", 190, "sans", 700, "left",
         "exit 3", "stamp", 870, 10),
    text("s8-reg", box(96, 540, 1728, 90), "chrome", 72, "sans", 700, "left",
         "registers the base.", "rise", 886, 12, "easeOut", 3, 30),
    text("s8-cont", box(96, 650, 1728, 60), "chrome", 46, "sans", 400, "left",
         "both continuations named.", "rise", 900, 12, "easeOut", 2, 24),
    text("s8-ptr", box(96, 760, 1728, 60), "phosphor", 44, "mono", 400, "left",
         "faust show --agents-md --mode pointer", "type", 920, 16, "linear", 4),
    text("s8-note", box(96, 860, 1728, 48), "chrome", 36, "mono", 400, "left",
         "the pointer block names them all.", "in", 944, 10),
], ("cut", 2))

shot("mcp-skills", 978, 132, [
    text("s9-label", box(96, 150, 1200, 48), "chrome", 36, "mono", 400, "left",
         "MCP skills — granted only", "in", 982, 10),
    text("s9-l1", box(96, 250, 1200, 60), "phosphor", 44, "mono", 400, "left",
         "skills/list", "type", 990, 12, "linear", 4),
    text("s9-l2", box(96, 330, 1200, 60), "circuit", 44, "mono", 400, "left",
         "skill://<path>", "type", 1006, 12, "linear", 4),
    text("s9-l3", box(96, 410, 1400, 60), "chrome", 44, "mono", 400, "left",
         "sha256 = the content digest", "type", 1022, 14, "linear", 4),
    text("s9-l4", box(96, 510, 1728, 60), "ink", 46, "sans", 400, "left",
         "digest checked at read.", "rise", 1044, 12, "easeOut", 2, 24),
    text("s9-l5", box(96, 610, 1200, 60), "amber", 44, "mono", 400, "left",
         "drift: withheld", "stamp", 1062, 10),
    text("s9-l6", box(96, 880, 1728, 48), "chrome", 36, "mono", 400, "left",
         "limit: grants read at server start", "in", 1086, 10),
], ("wipe", 8))

# ---- Act III — proof and honesty (1110-1524) ------------------------------------

shot("behaviour", 1110, 132, [
    text("s10-label", box(96, 150, 1200, 48), "chrome", 36, "mono", 400, "left",
         "on the declared route", "in", 1114, 10),
    shape("s10-rule", box(96, 640, 1728, 6), "grid", "growx", 1120, 80, "linear", 22),
    text("s10-a", box(240, 360, 700, 200), "phosphor", 190, "sans", 700, "center",
         "12/12", "stamp", 1140, 10),
    text("s10-b", box(1000, 360, 700, 200), "amber", 190, "sans", 700, "center",
         "0/12", "stamp", 1170, 10),
    text("s10-n", box(96, 700, 1728, 60), "chrome", 46, "sans", 400, "left",
         "n=12 · four flows", "rise", 1190, 12, "easeOut", 2, 24),
], ("cut", 2))

shot("honesty", 1242, 156, [
    text("s11-a", box(96, 180, 1728, 120), "ink", 104, "sans", 700, "left",
         "It buys behaviour.", "rise", 1246, 14, "easeOut", 3, 40),
    text("s11-b", box(96, 330, 1728, 120), "amber", 104, "sans", 700, "left",
         "Not tokens.", "rise", 1262, 14, "easeOut", 3, 40),
    text("s11-c1", box(96, 540, 1400, 60), "chrome", 46, "mono", 400, "left",
         "0–5 / 12 pairs contributing", "stamp", 1290, 10),
    text("s11-c2", box(96, 620, 1400, 60), "chrome", 46, "mono", 400, "left",
         "1.0× – 3.1× prose token ratio", "stamp", 1314, 10),
    text("s11-c3", box(96, 720, 1728, 52), "chrome", 40, "mono", 400, "left",
         "11/12 build · 8/12 expanded · no incomparable", "type", 1340, 20, "linear", 4),
    text("s11-c4", box(96, 880, 1728, 48), "chrome", 36, "mono", 400, "left",
         "limits declared.", "in", 1390, 10),
], ("cut", 2))

shot("triad", 1398, 126, [
    text("s12-a", box(96, 300, 1728, 100), "chrome", 88, "sans", 700, "left",
         "no daemon", "rise", 1404, 12, "easeOut", 3, 30),
    text("s12-b", box(96, 430, 1728, 100), "chrome", 88, "sans", 700, "left",
         "no agent orchestrator", "rise", 1422, 12, "easeOut", 3, 30),
    text("s12-c", box(96, 560, 1728, 100), "ink", 88, "sans", 700, "left",
         "one static Go binary", "rise", 1440, 12, "easeOut", 3, 30),
], ("cut", 2))

# ---- Coda (1524-1620) -------------------------------------------------------------

shot("coda", 1524, 96, [
    text("s13-word", box(96, 140, 1728, 320), "ink", 300, "sans", 700, "left",
         "faust", "rise", 1528, 14, "easeOut", 4, 60),
    text("s13-tag", box(96, 500, 1728, 80), "circuit", 64, "sans", 700, "left",
         "the pact between a repo and your agent", "rise", 1548, 12, "easeOut", 3, 30),
    shape("s13-pane", box(96, 620, 1728, 300), "panel", "in", 1552, 12),
    text("s13-v1", box(160, 680, 1500, 60), "phosphor", 44, "mono", 400, "left",
         "$ faust validate", "type", 1560, 12, "linear", 4),
    text("s13-v2", box(160, 760, 1600, 60), "phosphor", 44, "mono", 400, "left",
         "$ faust show --agents-md --mode pointer", "type", 1576, 14, "linear", 4),
    text("s13-v3", box(160, 850, 1500, 48), "chrome", 36, "mono", 400, "left",
         "README.md · docs/ai/SPEC.md", "in", 1596, 10),
])

# ---- Audio cue sheet ----------------------------------------------------------------

def cue(cid, at, kind, gain, dur):
    return {"id": cid, "atFrame": at, "kind": kind, "gainDb": gain,
            "durationFrames": dur}


CUES = [
    # beds
    cue("threat-bed", 0, "music", -12, 342),
    cue("clean-pad", 342, "music", -14, 426),          # stops at 768: the silence
    cue("airy-pad", 846, "music", -16, 552),
    cue("quiet-pad", 1398, "music", -18, 126),
    cue("resolved-pad", 1524, "music", -14, 96),
    # act turn
    cue("riser", 332, "sfx", -10, 10),
    cue("turn-declare", 342, "sfx", -8, 24),
    # orientation: six counted pings + the motif ask
    cue("count-1", 498, "sfx", -12, 12),
    cue("count-2", 510, "sfx", -12, 12),
    cue("count-3", 522, "sfx", -12, 12),
    cue("count-4", 534, "sfx", -12, 12),
    cue("count-5", 546, "sfx", -12, 12),
    cue("count-6", 558, "sfx", -12, 12),
    cue("motif-ask", 654, "sfx", -8, 24),
    # seal and grant
    cue("seal", 666, "sfx", -8, 18),
    cue("confirm-grant", 690, "sfx", -8, 24),
    # refusal: silence 768-777, then the hero hit
    cue("hit-deny", 778, "sfx", -3, 30),
    cue("hold-deny", 808, "sfx", -14, 38),
    # attribution
    cue("branch-a", 886, "sfx", -10, 14),
    cue("branch-b", 900, "sfx", -10, 14),
    # MCP skills
    cue("digest", 1002, "sfx", -10, 12),
    cue("verified", 1044, "sfx", -8, 18),
    cue("withhold", 1062, "sfx", -10, 12),
    # stamps and callouts
    cue("stamp-12", 1140, "sfx", -6, 18),
    cue("stamp-0", 1170, "sfx", -10, 12),
    cue("tick-a", 1290, "sfx", -12, 10),
    cue("tick-b", 1314, "sfx", -12, 10),
    # coda
    cue("resolve-chord", 1548, "sfx", -8, 40),
    cue("final-bell", 1590, "sfx", -6, 30),
    # voice (local say, Samantha, rate 205). Durations are the measured
    # trimmed lengths (see render/vo-metrics.json); the three lines that open
    # on a soft f were rewritten to open on a stop or a voiced th so the cue
    # onset energy is measurable (gate 3 audio-cue-onset), per the v4 lesson.
    cue("vo-1", 60, "voice", -6, 98),      # "A clone lands on your machine. Its config asks for power."
    cue("vo-2", 360, "voice", -6, 68),     # "Then faust splits the request from the grant."
    cue("vo-3", 486, "voice", -6, 86),     # "The machine answers a question: what may I do now?"
    cue("vo-4", 694, "voice", -6, 74),     # "Before anything runs, faust refuses." — ends 767, before the silence
    cue("vo-4b", 778, "voice", -6, 28),    # "Exit five." — lands with DENY
    cue("vo-5", 852, "voice", -6, 64),     # "The same boundary works after the fact."
    cue("vo-6", 1120, "voice", -6, 92),    # "Behaviour, bought. Token economy, not bought."
    cue("vo-7", 1530, "voice", -6, 62),    # "The pact between a repo and your agent."
]

SPEC = {
    "id": "faust-promo-single-2026-12-19",
    "fps": FPS,
    "size": {"w": W, "h": H},
    "lengthFrames": LENGTH,
    "tokens": {
        "palette": [
            {"name": "void", "hex": "#0A0F0D"},
            {"name": "panel", "hex": "#121C18"},
            {"name": "ink", "hex": "#F2F7F4"},
            {"name": "chrome", "hex": "#C9D1D9"},
            {"name": "primary", "hex": "#38BDF8"},
            {"name": "phosphor", "hex": "#4ADE80"},
            {"name": "circuit", "hex": "#38BDF8"},
            {"name": "amber", "hex": "#FBBF24"},
            {"name": "grid", "hex": "#26302B"},
        ],
        "type": [
            {"name": "display", "px": 300},
            {"name": "headline", "px": 190},
            {"name": "title", "px": 104},
            {"name": "lead", "px": 72},
            {"name": "body", "px": 46},
            {"name": "code", "px": 50},
            {"name": "label", "px": 36},
        ],
        "safeMarginPx": MARGIN,
    },
    "shots": SHOTS,
    "audio": {"sampleRate": 48000, "channels": 2, "cues": CUES},
}


def main():
    out = os.path.join(RUN, "video-spec.json")
    with open(out, "w", encoding="utf-8") as stream:
        json.dump(SPEC, stream, indent=2, ensure_ascii=False)
        stream.write("\n")
    # sanity: gapless tiling
    cursor = 0
    for s in SHOTS:
        assert s["from"] == cursor, (s["id"], s["from"], cursor)
        cursor += s["frames"]
    assert cursor == LENGTH, cursor
    print(f"wrote {out}: {len(SHOTS)} shots, {LENGTH} frames, {len(CUES)} cues")


if __name__ == "__main__":
    main()