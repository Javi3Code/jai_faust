#!/usr/bin/env node
/**
 * capture.mjs — frame-by-frame capture of render/scene.html through the
 * Playwright-cache chrome-headless-shell 1255 over CDP. Zero dependencies:
 * node 22 built-in fetch + WebSocket. The scene is a pure function of the
 * frame index; this script holds no animation state.
 *
 * Usage: node render/capture.mjs [--from N] [--to N]
 */

import { spawn } from "node:child_process";
import { mkdirSync, writeFileSync, existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { homedir } from "node:os";

const RUN = dirname(dirname(fileURLToPath(import.meta.url)));
const BIN = join(homedir(), "Library/Caches/ms-playwright/chromium_headless_shell-1255/chrome-headless-shell-mac-arm64/chrome-headless-shell");
const PORT = 9333;
const FRAMES_DIR = join(RUN, "render", "frames");

const args = process.argv.slice(2);
const getArg = (name, dflt) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 ? Number(args[i + 1]) : dflt;
};
const FROM = getArg("from", 0);
const TO = getArg("to", 1619);

if (!existsSync(BIN)) {
  console.error(`missing binary: ${BIN}`);
  process.exit(2);
}
mkdirSync(FRAMES_DIR, { recursive: true });

const child = spawn(BIN, [
  `--remote-debugging-port=${PORT}`,
  "--window-size=1920,1080",
  "--hide-scrollbars",
  "--force-device-scale-factor=1",
  "--disable-gpu",
  "--no-first-run",
  "--no-default-browser-check",
  `file://${join(RUN, "render", "scene.html")}`,
], { stdio: "ignore" });

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function waitForDevtools() {
  for (let i = 0; i < 100; i++) {
    try {
      const res = await fetch(`http://127.0.0.1:${PORT}/json/version`);
      if (res.ok) return res.json();
    } catch { /* not up yet */ }
    await sleep(200);
  }
  throw new Error("devtools endpoint never came up");
}

async function newTarget(url) {
  // newer chromium requires PUT for /json/new
  const res = await fetch(`http://127.0.0.1:${PORT}/json/new?${encodeURIComponent(url)}`, { method: "PUT" });
  if (res.ok) return res.json();
  const list = await (await fetch(`http://127.0.0.1:${PORT}/json`)).json();
  const page = list.find((t) => t.type === "page");
  if (!page) throw new Error("no page target");
  return page;
}

class CDP {
  constructor(ws) { this.ws = ws; this.id = 0; this.pending = new Map();
    ws.addEventListener("message", (ev) => {
      const msg = JSON.parse(ev.data);
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve, reject } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        if (msg.error) reject(new Error(msg.error.message)); else resolve(msg.result);
      }
    });
  }
  send(method, params = {}) {
    const id = ++this.id;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }
}

async function main() {
  await waitForDevtools();
  const target = await newTarget(`file://${join(RUN, "render", "scene.html")}`);
  const ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    ws.addEventListener("open", resolve, { once: true });
    ws.addEventListener("error", reject, { once: true });
  });
  const cdp = new CDP(ws);
  await cdp.send("Page.enable");
  await cdp.send("Emulation.setDeviceMetricsOverride",
    { width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false });
  // wait for the scene script to define renderFrame
  for (let i = 0; i < 50; i++) {
    const r = await cdp.send("Runtime.evaluate",
      { expression: "typeof window.renderFrame === 'function'" });
    if (r.result.value === true) break;
    await sleep(100);
  }

  const t0 = Date.now();
  for (let i = FROM; i <= TO; i++) {
    await cdp.send("Runtime.evaluate", { expression: `renderFrame(${i})` });
    const shot = await cdp.send("Page.captureScreenshot", { format: "png" });
    writeFileSync(join(FRAMES_DIR, `frame-${String(i).padStart(4, "0")}.png`),
      Buffer.from(shot.data, "base64"));
    if ((i - FROM) % 120 === 0) {
      const el = ((Date.now() - t0) / 1000).toFixed(1);
      console.log(`frame ${i}/${TO} (${el}s elapsed)`);
    }
  }
  const seconds = (Date.now() - t0) / 1000;
  writeFileSync(join(RUN, "render", "capture-receipt.json"),
    JSON.stringify({ frames: TO - FROM + 1, from: FROM, to: TO, seconds: Number(seconds.toFixed(1)),
      binary: BIN, port: PORT, size: { w: 1920, h: 1080 } }, null, 2) + "\n");
  console.log(`captured ${TO - FROM + 1} frames in ${seconds.toFixed(1)}s`);
  ws.close();
  child.kill();
  process.exit(0);
}

main().catch((err) => { console.error(err); child.kill(); process.exit(1); });