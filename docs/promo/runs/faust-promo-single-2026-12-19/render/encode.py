#!/usr/bin/env python3
"""encode.py — Blender VSE encode: image sequence + audio.wav -> H.264/AAC MP4.

Run: blender --background --python render/encode.py -- --run <run> [--length N]
Reads <run>/render/frames/frame-XXXX.png and <run>/render/audio.wav, writes
<run>/render/piece.mp4 (normalized name after render). Color management is
pinned to Standard so the flat screen-emissive look survives the encode.
"""

import glob
import os
import sys

import bpy

argv = sys.argv
run = argv[argv.index("--") + 1] if "--" in argv else os.getcwd()
length = 1620
if "--length" in argv:
    length = int(argv[argv.index("--length") + 1])

render_dir = os.path.join(run, "render")
frames_dir = os.path.join(render_dir, "frames")

scene = bpy.context.scene
for obj in list(bpy.data.objects):
    bpy.data.objects.remove(obj, do_unlink=True)

scene.sequence_editor_create()
se = scene.sequence_editor

first = os.path.join(frames_dir, "frame-0000.png")
strip = se.strips.new_image(name="frames", filepath=first, channel=1, frame_start=0)
for i in range(1, length):
    # Blender 5.3: StripElements.append takes a filename string
    strip.elements.append(os.path.join(frames_dir, f"frame-{i:04d}.png"))

se.strips.new_sound(name="audio", filepath=os.path.join(render_dir, "audio.wav"),
                    channel=2, frame_start=0)

scene.render.fps = 30
scene.frame_start = 0
scene.frame_end = length - 1
scene.render.resolution_x = 1920
scene.render.resolution_y = 1080
scene.render.resolution_percentage = 100
scene.view_settings.view_transform = "Standard"
scene.view_settings.look = "None"
scene.render.image_settings.file_format = "FFMPEG"
scene.render.ffmpeg.format = "MPEG4"
scene.render.ffmpeg.codec = "H264"
scene.render.ffmpeg.audio_codec = "AAC"
scene.render.ffmpeg.constant_rate_factor = "HIGH"
scene.render.filepath = os.path.join(render_dir, "piece")

bpy.ops.render.render(animation=True)

produced = sorted(glob.glob(os.path.join(render_dir, "*.mp4")), key=os.path.getmtime)
target = os.path.join(render_dir, "piece.mp4")
if produced:
    newest = produced[-1]
    if os.path.abspath(newest) != os.path.abspath(target):
        os.replace(newest, target)
    print(f"encode ok: {target} ({os.path.getsize(target)} bytes)")
else:
    print("encode FAILED: no mp4 produced")
    sys.exit(1)