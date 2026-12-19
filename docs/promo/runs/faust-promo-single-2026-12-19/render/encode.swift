// encode.swift — native H.264/AAC MP4 encode from a PNG frame sequence + WAV.
//
// Why not Blender: observed 2026-12-19 on this host, Blender 5.3.0 refuses
// `scene.render.image_settings.file_format = 'FFMPEG'` in both --background
// and GUI contexts (the assignment-time enum excludes FFMPEG even though
// build_options.codec_ffmpeg is True). The recorded error is in the run's
// verdict.md. AVFoundation is a preinstalled host tool: no install, no
// network, no payment.
//
// Synchronous-script pattern: the writer's inputs report readiness
// asynchronously, so the pumps run on background threads while the main
// thread keeps the main runloop alive (AVFoundation dispatches readiness on
// the main queue). Blocking the main thread deadlocks the writer.
//
// Usage: swift render/encode.swift --frames <dir> --audio <wav> --out <mp4> \
//          --length <n> --fps <n> --width <n> --height <n>

import Foundation
import AVFoundation
import CoreImage
import ImageIO
import CoreGraphics

func log(_ s: String) { FileHandle.standardOutput.write((s + "\n").data(using: .utf8)!) }

func arg(_ name: String, _ dflt: String) -> String {
  if let i = CommandLine.arguments.firstIndex(of: name), i + 1 < CommandLine.arguments.count {
    return CommandLine.arguments[i + 1]
  }
  return dflt
}

let framesDir = arg("--frames", "")
let audioPath = arg("--audio", "")
let outPath = arg("--out", "")
let length = Int(arg("--length", "1620"))!
let fps = Int(arg("--fps", "30"))!
let width = Int(arg("--width", "1920"))!
let height = Int(arg("--height", "1080"))!

let outURL = URL(fileURLWithPath: outPath)
try? FileManager.default.removeItem(at: outURL)

guard let writer = try? AVAssetWriter(outputURL: outURL, fileType: .mp4) else {
  log("cannot create AVAssetWriter")
  exit(1)
}

// ---- video input ----
let vSettings: [String: Any] = [
  AVVideoCodecKey: AVVideoCodecType.h264,
  AVVideoWidthKey: width,
  AVVideoHeightKey: height,
  AVVideoCompressionPropertiesKey: [
    AVVideoAverageBitRateKey: 8_000_000,
    AVVideoAllowFrameReorderingKey: false,
  ],
]
let vInput = AVAssetWriterInput(mediaType: .video, outputSettings: vSettings)
let adaptor = AVAssetWriterInputPixelBufferAdaptor(
  assetWriterInput: vInput,
  sourcePixelBufferAttributes: [
    kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA,
    kCVPixelBufferWidthKey as String: width,
    kCVPixelBufferHeightKey as String: height,
  ])
writer.add(vInput)

// ---- audio input ----
let aSettings: [String: Any] = [
  AVFormatIDKey: kAudioFormatMPEG4AAC,
  AVNumberOfChannelsKey: 2,
  AVSampleRateKey: 48000,
  AVEncoderBitRateKey: 192000,
]
let aInput = AVAssetWriterInput(mediaType: .audio, outputSettings: aSettings)
writer.add(aInput)

let audioAsset = AVURLAsset(url: URL(fileURLWithPath: audioPath))
guard let reader = try? AVAssetReader(asset: audioAsset),
      let audioTrack = audioAsset.tracks(withMediaType: .audio).first else {
  log("cannot read audio")
  exit(1)
}
let aOutput = AVAssetReaderTrackOutput(track: audioTrack, outputSettings: nil)
guard reader.canAdd(aOutput) else {
  log("audio output not addable")
  exit(1)
}
reader.add(aOutput)

writer.startWriting()
writer.startSession(atSourceTime: .zero)
reader.startReading()
log("writer started")

// ---- audio pump on a background thread ----
let audioDone = DispatchSemaphore(value: 0)
DispatchQueue.global().async {
  var n = 0
  while let sb = aOutput.copyNextSampleBuffer() {
    while !aInput.isReadyForMoreMediaData && writer.status == .writing {
      Thread.sleep(forTimeInterval: 0.005)
    }
    aInput.append(sb)
    n += 1
  }
  aInput.markAsFinished()
  log("audio pumped: \(n) buffers")
  audioDone.signal()
}

// ---- video pump on a background thread ----
let videoDone = DispatchSemaphore(value: 0)
DispatchQueue.global().async {
  let colorSpace = CGColorSpace(name: CGColorSpace.sRGB)!
  for i in 0..<length {
    let url = URL(fileURLWithPath: String(format: "%@/frame-%04d.png", framesDir, i))
    guard let src = CGImageSourceCreateWithURL(url as CFURL, nil),
          let cg = CGImageSourceCreateImageAtIndex(src, 0, nil) else {
      log("cannot decode \(url.path)")
      exit(1)
    }
    var pb: CVPixelBuffer?
    let attrs = [kCVPixelBufferCGImageCompatibilityKey as String: true] as CFDictionary
    guard CVPixelBufferCreate(kCFAllocatorDefault, width, height,
                              kCVPixelFormatType_32BGRA, attrs, &pb) == kCVReturnSuccess,
          let buffer = pb else {
      log("cannot allocate pixel buffer")
      exit(1)
    }
    CVPixelBufferLockBaseAddress(buffer, [])
    if let base = CVPixelBufferGetBaseAddress(buffer),
       let ctx = CGContext(data: base, width: width, height: height, bitsPerComponent: 8,
                           bytesPerRow: CVPixelBufferGetBytesPerRow(buffer), space: colorSpace,
                           bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) {
      ctx.draw(cg, in: CGRect(x: 0, y: 0, width: width, height: height))
    }
    CVPixelBufferUnlockBaseAddress(buffer, [])
    while !vInput.isReadyForMoreMediaData && writer.status == .writing {
      Thread.sleep(forTimeInterval: 0.005)
    }
    adaptor.append(buffer, withPresentationTime: CMTime(value: CMTimeValue(i), timescale: CMTimeScale(fps)))
    if i % 240 == 0 { log("frame \(i)/\(length)") }
  }
  vInput.markAsFinished()
  log("video appended")
  videoDone.signal()
}

// ---- main thread: keep the runloop alive until both pumps finish ----
var audioFinished = false
var videoFinished = false
while !audioFinished || !videoFinished {
  if !audioFinished && audioDone.wait(timeout: .now()) == .success { audioFinished = true }
  if !videoFinished && videoDone.wait(timeout: .now()) == .success { videoFinished = true }
  RunLoop.main.run(until: Date().addingTimeInterval(0.01))
}
log("pumps done")

let done = DispatchSemaphore(value: 0)
writer.finishWriting { done.signal() }
log("finishing")
while done.wait(timeout: .now() + 0.05) == .timedOut {
  RunLoop.main.run(until: Date().addingTimeInterval(0.01))
}
log("writer status: \(writer.status.rawValue)")

if writer.status == .completed {
  let size = (try? FileManager.default.attributesOfItem(atPath: outPath)[.size] as? Int) ?? -1
  log("encode ok: \(outPath) (\(size ?? -1) bytes)")
  exit(0)
} else {
  log("encode failed: \(String(describing: writer.error))")
  exit(1)
}