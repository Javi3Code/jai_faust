#!/usr/bin/env python3
"""make_audio.py — synthesize render/audio.wav from the spec cue sheet.

Pure stdlib, deterministic (seeded LCG noise, no clock, no random module).
Beds, sfx and the local `say` voice are summed linearly with the declared
gains; the master peak is normalized to 0.70 (≈ -3.1 dBFS) under the -1 dBFS
gate ceiling. The refusal silence (frames 768-777) is real: no cue spans it.

Usage: python3 render/make_audio.py
"""

from array import array
import json
import math
import os
import struct
import wave

RUN = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SR = 48000
FPS = 30
PER_FRAME = SR // FPS          # 1600
LENGTH = 1620
N = LENGTH * PER_FRAME

with open(os.path.join(RUN, "video-spec.json"), encoding="utf-8") as stream:
    SPEC = json.load(stream)
CUES = SPEC["audio"]["cues"]

MASTER = array("d", [0.0]) * N

# deterministic noise: seeded LCG, never the random module
_seed = 987654321


def noise():
    global _seed
    _seed = (_seed * 1103515245 + 12345) & 0x7FFFFFFF
    return _seed / 0x7FFFFFFF * 2.0 - 1.0


def frame_samples(f):
    return int(round(f * PER_FRAME))


def add(start_frame, dur_frames, gen):
    """gen(i, n) -> sample for i in [0, n); added at start_frame."""
    s0 = frame_samples(start_frame)
    n = frame_samples(dur_frames)
    for i in range(n):
        idx = s0 + i
        if 0 <= idx < N:
            MASTER[idx] += gen(i, n)


def tone(freq, amp, attack=0.004, tau=None, sweep_to=None, trem=None):
    def gen(i, n):
        t = i / SR
        f = freq if sweep_to is None else freq + (sweep_to - freq) * (i / max(1, n - 1))
        a = amp
        if attack > 0:
            a *= min(1.0, t / attack)
        if tau is not None:
            a *= math.exp(-t / tau)
        if trem is not None:
            a *= 1.0 + trem * math.sin(2 * math.pi * 0.5 * t)
        return a * math.sin(2 * math.pi * f * t)
    return gen


def layered(*gens):
    def gen(i, n):
        return sum(g(i, n) for g in gens)
    return gen


def bloom(rest, mult, tau=0.5):
    def env(i):
        return rest * (1.0 + (mult - 1.0) * math.exp(-(i / SR) / tau))
    return env


def bed(start, end, partials, bloom_mult, trem=None):
    """partials: list of (freq, rest_amp). Entry bloom settles to rest."""
    def gen(i, n):
        t = i / SR
        env = 1.0 + (bloom_mult - 1.0) * math.exp(-t / 0.5)
        if trem is not None:
            env *= 1.0 + trem * math.sin(2 * math.pi * 0.5 * t)
        return sum(a * env * math.sin(2 * math.pi * f * t) for f, a in partials)
    add(start, end - start, gen)


def heartbeat_bed():
    # 55 Hz drone + 82.4 Hz fifth; thump 64->40 Hz every 24 frames,
    # tightening to 18 frames in the last 3 s (frames 312-342)
    def drone(i, n):
        t = i / SR
        env = 1.0 + 1.6 * math.exp(-t / 0.5)
        return env * (0.07 * math.sin(2 * math.pi * 55 * t)
                      + 0.035 * math.sin(2 * math.pi * 82.4 * t))
    add(0, 342, drone)
    f = 0
    period = 24
    while f < 342:
        period = 18 if f >= 312 else 24
        s0 = frame_samples(f)
        n = frame_samples(5)
        for i in range(n):
            t = i / SR
            freq = 64 + (40 - 64) * (i / max(1, n - 1))
            a = 0.16 * math.exp(-t / 0.05)
            if s0 + i < N:
                MASTER[s0 + i] += a * math.sin(2 * math.pi * freq * t)
        f += period


def noise_burst(amp, tau=0.03, attack=0.002):
    def gen(i, n):
        t = i / SR
        a = amp * min(1.0, t / attack) * math.exp(-t / tau)
        return a * noise()
    return gen


def ping(freq, amp, tau=0.12, attack=0.002):
    def gen(i, n):
        t = i / SR
        a = amp * min(1.0, t / attack) * math.exp(-t / tau)
        return a * math.sin(2 * math.pi * freq * t)
    return gen


def two_note(f1, f2, amp, half=12, tau=0.15):
    def gen(i, n):
        t = i / SR
        f = f1 if i < frame_samples(half) else f2
        a = amp * min(1.0, t / 0.003) * math.exp(-t / tau)
        return a * math.sin(2 * math.pi * f * t)
    return gen


def build_sfx():
    by_id = {c["id"]: c for c in CUES}

    def at(cid):
        return by_id[cid]["atFrame"]

    def dur(cid):
        return by_id[cid]["durationFrames"]

    # act turn
    add(at("riser"), dur("riser"),
        layered(noise_burst(0.10, tau=0.05), tone(180, 0.08, sweep_to=900, tau=0.04)))
    add(at("turn-declare"), dur("turn-declare"),
        layered(ping(880, 0.22, tau=0.25), ping(1760, 0.08, tau=0.18)))
    # orientation: six counted pings
    freqs = [523.25, 587.33, 659.25, 783.99, 880.0, 1046.5]
    for k, fq in enumerate(freqs, 1):
        add(at(f"count-{k}"), dur(f"count-{k}"), ping(fq, 0.20, tau=0.10))
    add(at("motif-ask"), dur("motif-ask"), two_note(660, 990, 0.22))
    # seal and grant
    add(at("seal"), dur("seal"), layered(tone(150, 0.30, tau=0.08), ping(950, 0.16, tau=0.10)))
    add(at("confirm-grant"), dur("confirm-grant"), two_note(660, 990, 0.20))
    # refusal: silence 768-777, then the hero hit
    add(at("hit-deny"), dur("hit-deny"),
        layered(tone(92, 0.42, sweep_to=36, tau=0.30),
                noise_burst(0.38, tau=0.06),
                ping(1150, 0.12, tau=0.15), ping(1730, 0.10, tau=0.12)))
    add(at("hold-deny"), dur("hold-deny"),
        layered(tone(52, 0.10, attack=0.05), tone(104, 0.05, attack=0.05)))
    # attribution branches
    add(at("branch-a"), dur("branch-a"), ping(660, 0.18, tau=0.10))
    add(at("branch-b"), dur("branch-b"), ping(990, 0.18, tau=0.10))
    # MCP skills
    add(at("digest"), dur("digest"), layered(ping(1600, 0.18, tau=0.05), ping(2400, 0.14, tau=0.05)))
    add(at("verified"), dur("verified"), two_note(660, 990, 0.18))
    add(at("withhold"), dur("withhold"),
        layered(tone(260, 0.22, sweep_to=170, tau=0.05), noise_burst(0.18, tau=0.008)))
    # stamps and callouts
    add(at("stamp-12"), dur("stamp-12"), tone(70, 0.34, tau=0.10))
    add(at("stamp-0"), dur("stamp-0"), layered(noise_burst(0.16, tau=0.006), ping(2400, 0.10, tau=0.04)))
    add(at("tick-a"), dur("tick-a"), layered(noise_burst(0.14, tau=0.005), ping(2400, 0.12, tau=0.04)))
    add(at("tick-b"), dur("tick-b"), layered(noise_burst(0.14, tau=0.005), ping(2400, 0.12, tau=0.04)))
    # coda
    add(at("resolve-chord"), dur("resolve-chord"),
        layered(tone(220, 0.10, tau=0.6), tone(277.18, 0.10, tau=0.6),
                tone(329.63, 0.10, tau=0.6), tone(440, 0.10, tau=0.6)))
    add(at("final-bell"), dur("final-bell"),
        layered(ping(1318.5, 0.24, tau=0.5), ping(659.25, 0.16, tau=0.4)))


def build_beds():
    heartbeat_bed()
    bed(342, 768, [(110, 0.10), (164.81, 0.08), (220, 0.07)], 1.8, trem=0.10)
    bed(846, 1398, [(220, 0.045), (329.63, 0.04), (440, 0.035)], 6.0)
    bed(1398, 1524, [(220, 0.022), (329.63, 0.02), (440, 0.017)], 6.2)
    bed(1524, 1620, [(220, 0.09), (329.63, 0.08), (440, 0.07), (554.37, 0.06)], 2.8)


def build_voice():
    vo_dir = os.path.join(RUN, "render", "vo")
    for cue in CUES:
        if cue["kind"] != "voice":
            continue
        path = os.path.join(vo_dir, cue["id"] + ".wav")
        with wave.open(path, "rb") as w:
            n = w.getnframes()
            pcm = struct.unpack(f"<{n * w.getnchannels()}h", w.readframes(n))
        ch0 = pcm[0::w.getnchannels()]
        s0 = frame_samples(cue["atFrame"])
        gain = 10 ** (cue["gainDb"] / 20)
        for i, s in enumerate(ch0):
            idx = s0 + i
            if 0 <= idx < N:
                MASTER[idx] += (s / 32768.0) * gain


def write_wav(path):
    peak = max(abs(s) for s in MASTER)
    scale = 0.70 / peak if peak > 0.70 else 1.0
    pcm = array("h", [0]) * (N * 2)
    for i, s in enumerate(MASTER):
        v = int(max(-32768, min(32767, round(s * scale * 32768))))
        pcm[2 * i] = v
        pcm[2 * i + 1] = v
    with wave.open(path, "wb") as w:
        w.setnchannels(2)
        w.setsampwidth(2)
        w.setframerate(SR)
        w.writeframes(pcm.tobytes())
    return peak, scale


def window_rms(a, b):
    a = max(0, a)
    b = min(N, b)
    if b <= a:
        return 0.0
    seg = MASTER[a:b]
    return math.sqrt(sum(s * s for s in seg) / len(seg))


def main():
    build_beds()
    build_sfx()
    build_voice()
    peak, scale = write_wav(os.path.join(RUN, "render", "audio.wav"))

    # receipt: the same metrics gate 3 measures, plus the silence gap
    def dbfs(v):
        return round(20 * math.log10(v), 2) if v > 0 else "-inf"

    rms = math.sqrt(sum(s * s for s in MASTER) / N)
    receipt = {
        "sample_rate": SR, "channels": 2, "frames": LENGTH,
        "peak_dbfs": dbfs(peak * scale), "rms_dbfs": dbfs(rms * scale),
        "master_scale": round(scale, 4),
        "silence_gap_768_777_rms": round(window_rms(frame_samples(768), frame_samples(777)), 8),
        "cue_onsets": [],
    }
    for cue in CUES:
        at = frame_samples(cue["atFrame"])
        span = window_rms(at, at + frame_samples(cue["durationFrames"]))
        onset = window_rms(at, at + frame_samples(2))
        pre = window_rms(at - 7, at)
        receipt["cue_onsets"].append({
            "cue": cue["id"], "atFrame": cue["atFrame"],
            "onset_rms": round(onset, 6), "span_rms": round(span, 6),
            "pre_rms": round(pre, 6),
            "onset_ratio": round(onset / span, 3) if span else 0,
        })
    with open(os.path.join(RUN, "render", "audio-receipt.json"), "w", encoding="utf-8") as stream:
        json.dump(receipt, stream, indent=2)
        stream.write("\n")
    print(f"audio.wav written: peak {receipt['peak_dbfs']} dBFS, rms {receipt['rms_dbfs']} dBFS, "
          f"silence gap rms {receipt['silence_gap_768_777_rms']}")


if __name__ == "__main__":
    main()