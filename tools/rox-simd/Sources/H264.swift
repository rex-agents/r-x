import CoreGraphics
import CoreMedia
import CoreVideo
import Foundation
import VideoToolbox

/// H.264 (baseline, no reordering) as Annex B access units, with SPS/PPS before every IDR.
/// Uses public VideoToolbox; in a VM without a media engine that's the software encoder.
final class H264Encoder: FrameEncoder {
    private let fps: Int
    private let lock = NSLock()
    private var session: VTCompressionSession?
    private var size = (0, 0)
    private var frameIndex: Int64 = 0
    private var pending: Data?

    init(fps: Int) throws {
        self.fps = fps
    }

    func reset() {
        lock.lock()
        defer { lock.unlock() }
        if let s = session {
            VTCompressionSessionInvalidate(s)
            session = nil
        }
    }

    private func makeSession(_ w: Int, _ h: Int) throws -> VTCompressionSession {
        var s: VTCompressionSession?
        let st = VTCompressionSessionCreate(allocator: nil, width: Int32(w), height: Int32(h), codecType: kCMVideoCodecType_H264,
                                            encoderSpecification: nil, imageBufferAttributes: nil, compressedDataAllocator: nil,
                                            outputCallback: nil, refcon: nil, compressionSessionOut: &s)
        guard st == noErr, let session = s else { throw SimError(.unsupported, "VideoToolbox has no H.264 encoder here (status \(st)).") }
        VTSessionSetProperty(session, key: kVTCompressionPropertyKey_RealTime, value: kCFBooleanTrue)
        VTSessionSetProperty(session, key: kVTCompressionPropertyKey_ProfileLevel, value: kVTProfileLevel_H264_Baseline_AutoLevel)
        VTSessionSetProperty(session, key: kVTCompressionPropertyKey_AllowFrameReordering, value: kCFBooleanFalse)
        VTSessionSetProperty(session, key: kVTCompressionPropertyKey_ExpectedFrameRate, value: fps as CFNumber)
        VTSessionSetProperty(session, key: kVTCompressionPropertyKey_MaxKeyFrameInterval, value: (fps * 10) as CFNumber)
        // About 0.4 bits per pixel per second at 30 fps: sharp text, few MB/s.
        let bitrate = max(500_000, min(8_000_000, w * h * 2))
        VTSessionSetProperty(session, key: kVTCompressionPropertyKey_AverageBitRate, value: bitrate as CFNumber)
        VTCompressionSessionPrepareToEncodeFrames(session)
        return session
    }

    func encode(_ image: CGImage, keyframe: Bool) throws -> Data? {
        lock.lock()
        defer { lock.unlock() }
        // H.264 needs even dimensions.
        let w = image.width & ~1, h = image.height & ~1
        var forceKey = keyframe
        if session == nil || size != (w, h) {
            if let s = session { VTCompressionSessionInvalidate(s) }
            session = try makeSession(w, h)
            size = (w, h)
            forceKey = true
        }
        guard let session = session else { return nil }

        var pb: CVPixelBuffer?
        let attrs = [kCVPixelBufferIOSurfacePropertiesKey: [:]] as CFDictionary
        guard CVPixelBufferCreate(nil, w, h, kCVPixelFormatType_32BGRA, attrs, &pb) == kCVReturnSuccess, let buf = pb else {
            throw SimError(.internalError, "Couldn't allocate a pixel buffer.")
        }
        CVPixelBufferLockBaseAddress(buf, [])
        let ctx = CGContext(data: CVPixelBufferGetBaseAddress(buf), width: w, height: h, bitsPerComponent: 8,
                            bytesPerRow: CVPixelBufferGetBytesPerRow(buf), space: CGColorSpace(name: CGColorSpace.sRGB)!,
                            bitmapInfo: CGImageAlphaInfo.noneSkipFirst.rawValue | CGBitmapInfo.byteOrder32Little.rawValue)
        ctx?.draw(image, in: CGRect(x: 0, y: 0, width: image.width, height: image.height))
        CVPixelBufferUnlockBaseAddress(buf, [])

        pending = nil
        let pts = CMTime(value: frameIndex, timescale: Int32(fps))
        frameIndex += 1
        let props = forceKey ? [kVTEncodeFrameOptionKey_ForceKeyFrame: kCFBooleanTrue] as CFDictionary : nil
        var out: Data?
        let st = VTCompressionSessionEncodeFrame(session, imageBuffer: buf, presentationTimeStamp: pts, duration: .invalid,
                                                 frameProperties: props, infoFlagsOut: nil) { status, _, sample in
            guard status == noErr, let sample = sample else { return }
            out = annexB(sample)
        }
        guard st == noErr else { throw SimError(.internalError, "H.264 encoding failed (status \(st)).") }
        VTCompressionSessionCompleteFrames(session, untilPresentationTimeStamp: pts)
        return out
    }
}

/// Converts an AVCC sample (length-prefixed NAL units) to Annex B, adding SPS and PPS on keyframes.
func annexB(_ sample: CMSampleBuffer) -> Data? {
    guard let block = CMSampleBufferGetDataBuffer(sample) else { return nil }
    let start: [UInt8] = [0, 0, 0, 1]
    var out = Data()
    var isKey = true
    if let atts = CMSampleBufferGetSampleAttachmentsArray(sample, createIfNecessary: false) as? [[CFString: Any]],
       let first = atts.first, let notSync = first[kCMSampleAttachmentKey_NotSync] as? Bool {
        isKey = !notSync
    }
    if isKey, let fmt = CMSampleBufferGetFormatDescription(sample) {
        var count = 0
        CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmt, parameterSetIndex: 0, parameterSetPointerOut: nil, parameterSetSizeOut: nil,
                                                           parameterSetCountOut: &count, nalUnitHeaderLengthOut: nil)
        for i in 0..<count {
            var ptr: UnsafePointer<UInt8>?
            var len = 0
            if CMVideoFormatDescriptionGetH264ParameterSetAtIndex(fmt, parameterSetIndex: i, parameterSetPointerOut: &ptr, parameterSetSizeOut: &len,
                                                                  parameterSetCountOut: nil, nalUnitHeaderLengthOut: nil) == noErr, let p = ptr {
                out.append(contentsOf: start)
                out.append(p, count: len)
            }
        }
    }
    var total = 0
    var raw: UnsafeMutablePointer<Int8>?
    guard CMBlockBufferGetDataPointer(block, atOffset: 0, lengthAtOffsetOut: nil, totalLengthOut: &total, dataPointerOut: &raw) == noErr,
          let base = raw
    else { return nil }
    var off = 0
    base.withMemoryRebound(to: UInt8.self, capacity: total) { p in
        while off + 4 <= total {
            let n = Int(p[off]) << 24 | Int(p[off + 1]) << 16 | Int(p[off + 2]) << 8 | Int(p[off + 3])
            off += 4
            if n <= 0 || off + n > total { break }
            out.append(contentsOf: start)
            out.append(p + off, count: n)
            off += n
        }
    }
    return out
}
