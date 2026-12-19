#!/usr/bin/env python3
"""make_scene.py — emit render/scene.html with the spec embedded.

The scene is a pure function of the frame index: renderFrame(i) draws frame i
with no clock, no random source and no state from frame i-1. Pure stdlib.
"""

import json
import os

RUN = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

RENDERER = r"""
const PALETTE = {
  void: "#0A0F0D", panel: "#121C18", ink: "#F2F7F4", chrome: "#C9D1D9",
  primary: "#38BDF8", phosphor: "#4ADE80", circuit: "#38BDF8",
  amber: "#FBBF24", grid: "#26302B",
};
const SANS = '"Helvetica Neue", Arial, sans-serif';
const MONO = 'Menlo, "Andale Mono", monospace';

function ease(name, t) {
  t = Math.max(0, Math.min(1, t));
  switch (name) {
    case "linear": return t;
    case "easeIn": return t * t * t;
    case "easeOut": return 1 - Math.pow(1 - t, 3);
    case "easeInOut": return t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
    case "spring": {
      // damped settle, never used on text in this piece
      return 1 - Math.exp(-6 * t) * Math.cos(10 * t);
    }
    default: return t;
  }
}

// deterministic lattice pattern for the fingerprint row (seeded, frame-independent)
function latticeBlocks(x, y, w, h) {
  const blocks = [];
  let seed = 20261219;
  const rnd = () => { seed = (seed * 1103515245 + 12345) & 0x7fffffff; return seed / 0x7fffffff; };
  const n = 24;
  const cell = w / n;
  for (let k = 0; k < n; k++) {
    const r = rnd();
    if (r < 0.22) continue; // gaps: the lattice is sparser than the data
    blocks.push({ x: x + k * cell, w: cell * (0.45 + 0.4 * rnd()) });
  }
  return { blocks, cell, h };
}

function drawText(ctx, el, alpha, dy, revealW, scale) {
  const b = el.box;
  const px = el.px;
  ctx.save();
  ctx.globalAlpha = alpha;
  if (revealW !== null && revealW < b.w) {
    ctx.beginPath();
    ctx.rect(b.x, b.y - 4, revealW, b.h + 8);
    ctx.clip();
  }
  const cx = b.x + b.w / 2;
  const cy = b.y + b.h / 2;
  ctx.translate(cx, cy + dy);
  if (scale !== 1) ctx.scale(scale, scale);
  ctx.font = `${el.weight} ${px}px ${el.font === "mono" ? MONO : SANS}`;
  ctx.textAlign = el.align === "center" ? "center" : "left";
  ctx.textBaseline = "middle";
  ctx.fillStyle = PALETTE[el.colour];
  ctx.fillText(el.text, el.align === "center" ? 0 : -b.w / 2, 0);
  ctx.restore();
}

function drawShape(ctx, el, alpha, grow, scale) {
  const b = el.box;
  ctx.save();
  ctx.globalAlpha = alpha;
  ctx.fillStyle = PALETTE[el.colour];
  if (el.id === "s6-lattice") {
    const { blocks, h } = latticeBlocks(b.x, b.y, b.w, b.h);
    const cx = b.x + b.w / 2, cy = b.y + h / 2;
    ctx.translate(cx, cy);
    if (scale !== 1) ctx.scale(scale, scale);
    ctx.translate(-cx, -cy);
    for (const blk of blocks) ctx.fillRect(blk.x, b.y, blk.w, h);
  } else if (el.kind === "growx") {
    ctx.fillRect(b.x, b.y, b.w * grow, b.h);
  } else if (el.kind === "growy") {
    ctx.fillRect(b.x, b.y, b.w, b.h * grow);
  } else {
    ctx.fillRect(b.x, b.y, b.w, b.h);
  }
  ctx.restore();
}

function renderFrame(i) {
  const ctx = document.getElementById("c").getContext("2d");
  const W = SPEC.size.w, H = SPEC.size.h;
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.globalAlpha = 1;
  ctx.fillStyle = PALETTE.void;
  ctx.fillRect(0, 0, W, H);

  let shot = null;
  for (const s of SPEC.shots) {
    if (i >= s.from && i < s.from + s.frames) { shot = s; break; }
  }
  if (!shot) return;

  for (const el of shot.elements) {
    const local = i - el.enter;
    if (local < 0) continue;
    const dur = Math.max(1, el.dur);
    const p = Math.min(1, local / dur);
    const e = ease(el.motion.easing, p);
    if (el.type === "shape") {
      const grow = (el.kind === "growx" || el.kind === "growy") ? e : 1;
      const alpha = el.kind === "in" ? e : 1;
      const scale = el.kind === "stamp" ? 1 + 0.15 * (1 - e) : 1;
      drawShape(ctx, el, alpha, grow, scale);
    } else {
      let alpha = 1, dy = 0, revealW = null, scale = 1;
      switch (el.kind) {
        case "static": break;
        case "rise": dy = (1 - e) * el.dy; break;
        case "type": revealW = e * el.box.w; break;
        case "in": alpha = e; dy = (1 - e) * 12; break;
        case "stamp": alpha = 1; scale = 1 + 0.15 * (1 - e); break;
      }
      // rise is clipped by the element box (mask reveal)
      if (el.kind === "rise") {
        const b = el.box;
        ctx.save();
        ctx.beginPath();
        ctx.rect(b.x, b.y, b.w, b.h);
        ctx.clip();
        drawText(ctx, el, alpha, dy, revealW, scale);
        ctx.restore();
      } else {
        drawText(ctx, el, alpha, dy, revealW, scale);
      }
    }
  }

  // transitions: the last `frames` frames of every shot but the last
  const last = SPEC.shots[SPEC.shots.length - 1];
  if (shot !== last && shot.transitionOut) {
    const t0 = shot.from + shot.frames - shot.transitionOut.frames;
    if (i >= t0) {
      const t = ease("easeInOut", (i - t0 + 1) / shot.transitionOut.frames);
      if (shot.transitionOut.id === "luminance-wipe") {
        ctx.save();
        ctx.globalAlpha = t;
        ctx.fillStyle = PALETTE.ink;
        ctx.fillRect(0, 0, W, H);
        ctx.restore();
      } else if (shot.transitionOut.id === "wipe") {
        const barX = -14 + t * (W + 28);
        ctx.save();
        ctx.fillStyle = PALETTE.circuit;
        ctx.fillRect(barX, 0, 14, H);
        ctx.restore();
      }
      // "cut": no overlay — the absence of a transition
    }
  }
}

window.renderFrame = renderFrame;
renderFrame(0);
"""


def main():
    with open(os.path.join(RUN, "video-spec.json"), encoding="utf-8") as stream:
        spec = json.load(stream)
    html = f"""<!doctype html>
<html>
<head>
<meta charset="utf-8">
<style>
  html, body {{ margin: 0; padding: 0; background: #0A0F0D; }}
  canvas {{ display: block; }}
</style>
</head>
<body>
<canvas id="c" width="{spec['size']['w']}" height="{spec['size']['h']}"></canvas>
<script>
const SPEC = {json.dumps(spec, ensure_ascii=False)};
{RENDERER}
</script>
</body>
</html>
"""
    out = os.path.join(RUN, "render", "scene.html")
    with open(out, "w", encoding="utf-8") as stream:
        stream.write(html)
    print(f"wrote {out} ({len(html)} bytes)")


if __name__ == "__main__":
    main()