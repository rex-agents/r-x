import CoreGraphics
import Foundation
import ImageIO

enum StreamFormat: String {
    case jpeg, h264
}

struct StreamConfig: Hashable {
    let udid: String
    let format: StreamFormat
    let maxWidth: Int  // 0: native
    let quality: Int  // JPEG 0–100
    let fps: Int  // 1–60

    static func parse(udid: String, query: [String: String]) throws -> StreamConfig {
        guard let format = StreamFormat(rawValue: query["format"] ?? "jpeg") else {
            throw SimError(.badRequest, "format must be jpeg or h264.")
        }
        func int(_ k: String, _ def: Int, _ range: ClosedRange<Int>) throws -> Int {
            guard let s = query[k], !s.isEmpty else { return def }
            guard let v = Int(s), range.contains(v) else {
                throw SimError(.badRequest, "\(k) must be a whole number from \(range.lowerBound) to \(range.upperBound).")
            }
            return v
        }
        return StreamConfig(udid: udid, format: format, maxWidth: try int("max_width", 0, 0...10000),
                            quality: try int("quality", 70, 0...100), fps: try int("fps", 30, 1...60))
    }
}

/// What a viewer receives: control messages in order, and only the newest frame.
final class ViewerQueue {
    private let cond = NSCondition()
    private var texts: [Data] = []
    private var frame: Data?
    private var closed = false
    private(set) var dropped = 0

    func pushText(_ d: Data) {
        cond.lock()
        texts.append(d)
        cond.signal()
        cond.unlock()
    }

    func pushFrame(_ d: Data) {
        cond.lock()
        if frame != nil { dropped += 1 }
        frame = d
        cond.signal()
        cond.unlock()
    }

    func close() {
        cond.lock()
        closed = true
        cond.broadcast()
        cond.unlock()
    }

    enum Item {
        case text(Data)
        case frame(Data)
    }

    /// Blocks for the next item; nil once closed.
    func next() -> Item? {
        cond.lock()
        defer { cond.unlock() }
        while true {
            if closed { return nil }
            if !texts.isEmpty { return .text(texts.removeFirst()) }
            if let f = frame {
                frame = nil
                return .frame(f)
            }
            cond.wait()
        }
    }
}

protocol FrameEncoder: AnyObject {
    /// Encodes one frame. `keyframe` forces an H.264 IDR. Returns the payload, or nil to skip.
    func encode(_ image: CGImage, keyframe: Bool) throws -> Data?
    func reset()
}

final class JPEGEncoder: FrameEncoder {
    let quality: Double
    init(quality: Int) { self.quality = Double(quality) / 100 }

    func encode(_ image: CGImage, keyframe: Bool) throws -> Data? {
        try jpegData(image, quality: quality)
    }
    func reset() {}
}

func jpegData(_ image: CGImage, quality: Double) throws -> Data {
    let out = NSMutableData()
    guard let dst = CGImageDestinationCreateWithData(out, "public.jpeg" as CFString, 1, nil) else {
        throw SimError(.internalError, "ImageIO has no JPEG encoder.")
    }
    CGImageDestinationAddImage(dst, image, [kCGImageDestinationLossyCompressionQuality: quality] as CFDictionary)
    guard CGImageDestinationFinalize(dst) else { throw SimError(.internalError, "JPEG encoding failed.") }
    return out as Data
}

func pngData(_ image: CGImage) throws -> Data {
    let out = NSMutableData()
    guard let dst = CGImageDestinationCreateWithData(out, "public.png" as CFString, 1, nil) else {
        throw SimError(.internalError, "ImageIO has no PNG encoder.")
    }
    CGImageDestinationAddImage(dst, image, nil)
    guard CGImageDestinationFinalize(dst) else { throw SimError(.internalError, "PNG encoding failed.") }
    return out as Data
}

/// Frame payload on the wire: 1 byte type (1 JPEG, 2 H.264), 8 bytes big-endian µs timestamp, payload.
func framePacket(type: UInt8, timestampMicros: UInt64, payload: Data) -> Data {
    var d = Data(capacity: 9 + payload.count)
    d.append(type)
    withUnsafeBytes(of: timestampMicros.bigEndian) { d.append(contentsOf: $0) }
    d.append(payload)
    return d
}

func helloMessage(type: String, geometry g: Geometry, frameW: Int, frameH: Int, scale: Double, format: StreamFormat) -> Data {
    jsonData([
        "type": type, "w": g.w, "h": g.h, "frame_w": frameW, "frame_h": frameH, "scale": scale,
        "orientation": g.orientationName, "format": format.rawValue,
    ] as [String: Any])
}

/// Stats for one encoder, for the acceptance report and `GET /stats`.
struct StreamStats {
    var frames = 0
    var bytes = 0
    var encodeMillis = 0.0
    var started = Date()
}

/// One encoder for one StreamConfig, shared by all its viewers. Runs only while it has viewers.
final class Encoder {
    let config: StreamConfig
    private let feed: Feed
    private let scale: Double
    private let encoder: FrameEncoder
    private let lock = NSLock()
    private var viewers: [ObjectIdentifier: ViewerQueue] = [:]
    private var running = false
    private var keyframeWanted = true
    private var lastFrame: Data?
    private var lastHello: Data?
    private(set) var stats = StreamStats()
    private let onIdle: (Encoder) -> Void

    init(config: StreamConfig, feed: Feed, scale: Double, onIdle: @escaping (Encoder) -> Void) throws {
        self.config = config
        self.feed = feed
        self.scale = scale
        self.onIdle = onIdle
        switch config.format {
        case .jpeg: encoder = JPEGEncoder(quality: config.quality)
        case .h264: encoder = try H264Encoder(fps: config.fps)
        }
    }

    var viewerCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return viewers.count
    }

    /// Adds a viewer. It gets the current hello and, for JPEG, the last frame right away.
    func add(_ v: ViewerQueue) throws {
        lock.lock()
        let start = !running
        viewers[ObjectIdentifier(v)] = v
        if let h = lastHello { v.pushText(h) }
        if config.format == .jpeg, let f = lastFrame { v.pushFrame(f) } else { keyframeWanted = true }
        if start { running = true }
        lock.unlock()
        if start {
            do {
                try feed.acquire()
            } catch {
                lock.lock()
                running = false
                viewers.removeAll()
                lock.unlock()
                throw error
            }
            let t = Thread { [weak self] in self?.loop() }
            t.name = "rox-simd encoder \(config.udid)"
            t.qualityOfService = .userInteractive
            t.start()
        } else {
            feed.poke()
        }
    }

    /// Removes a viewer; the last one out stops the encoder.
    func remove(_ v: ViewerQueue) {
        lock.lock()
        viewers.removeValue(forKey: ObjectIdentifier(v))
        let empty = viewers.isEmpty
        lock.unlock()
        if empty { feed.poke() }
    }

    func requestKeyframe() {
        lock.lock()
        keyframeWanted = true
        lock.unlock()
        feed.poke()
    }

    private func broadcast(text: Data? = nil, frame: Data? = nil) {
        lock.lock()
        let vs = Array(viewers.values)
        if let f = frame { lastFrame = f }
        if let t = text { lastHello = t }
        lock.unlock()
        for v in vs {
            if let t = text { v.pushText(t) }
            if let f = frame { v.pushFrame(f) }
        }
    }

    private func loop() {
        let interval = 1.0 / Double(config.fps)
        var seen: UInt64 = .max  // forces a first frame
        var lastEncode = Date.distantPast
        var announced: Geometry?
        var announcedSize: (Int, Int)?
        while true {
            lock.lock()
            let stop = viewers.isEmpty
            if stop { running = false }
            let wantKey = keyframeWanted
            lock.unlock()
            if stop { break }

            let gen = feed.generation
            if gen == seen && !wantKey {
                _ = feed.waitForChange(after: seen, until: Date().addingTimeInterval(1))
                continue
            }
            // Cap the rate: wait out the rest of the interval, then take the newest screen.
            let wait = lastEncode.addingTimeInterval(interval).timeIntervalSinceNow
            if wait > 0 { Thread.sleep(forTimeInterval: wait) }
            seen = feed.generation
            lock.lock()
            keyframeWanted = false
            lock.unlock()

            let t0 = Date()
            // The frame's timestamp is when it was taken, so a client's delay includes encoding.
            let ts = UInt64(t0.timeIntervalSince1970 * 1_000_000)
            do {
                let (img, geom) = try feed.capture(maxWidth: config.maxWidth > 0 ? config.maxWidth : nil)
                let size = (img.width, img.height)
                // Announce the size before the first frame of a new size or orientation.
                if announced != geom || announcedSize.map({ $0 != size }) ?? true {
                    if announced != nil { encoder.reset() }
                    broadcast(text: helloMessage(type: announced == nil ? "hello" : "size", geometry: geom, frameW: size.0, frameH: size.1,
                                                 scale: scale, format: config.format))
                    announced = geom
                    announcedSize = size
                }
                if let payload = try encoder.encode(img, keyframe: wantKey) {
                    let packet = framePacket(type: config.format == .jpeg ? 1 : 2, timestampMicros: ts, payload: payload)
                    broadcast(frame: packet)
                    lock.lock()
                    stats.frames += 1
                    stats.bytes += packet.count
                    stats.encodeMillis += Date().timeIntervalSince(t0) * 1000
                    lock.unlock()
                }
            } catch let e as SimError {
                broadcast(text: jsonData(["type": "error", "code": e.code.rawValue, "message": e.message]))
                Thread.sleep(forTimeInterval: 1)
            } catch {
                Thread.sleep(forTimeInterval: 1)
            }
            lastEncode = t0
        }
        encoder.reset()
        feed.release()
        onIdle(self)
    }
}

/// All encoders, keyed by config. Viewers with the same config share one.
final class StreamHub {
    private let lock = NSLock()
    private var encoders: [StreamConfig: Encoder] = [:]
    private let service: Service

    init(service: Service) { self.service = service }

    func join(_ config: StreamConfig, _ v: ViewerQueue) throws -> Encoder {
        lock.lock()
        defer { lock.unlock() }
        if let e = encoders[config] {
            try e.add(v)
            return e
        }
        let feed = try service.feed(config.udid)
        let e = try Encoder(config: config, feed: feed, scale: service.scale(config.udid), onIdle: { [weak self] enc in
            self?.idle(enc)
        })
        encoders[config] = e
        try e.add(v)
        return e
    }

    private func idle(_ e: Encoder) {
        lock.lock()
        defer { lock.unlock() }
        if encoders[e.config] === e, e.viewerCount == 0 { encoders.removeValue(forKey: e.config) }
    }

    func stats() -> [[String: Any]] {
        lock.lock()
        let es = Array(encoders.values)
        lock.unlock()
        return es.map { e in
            let s = e.stats
            let secs = max(0.001, Date().timeIntervalSince(s.started))
            return [
                "udid": e.config.udid, "format": e.config.format.rawValue, "max_width": e.config.maxWidth, "fps_cap": e.config.fps,
                "viewers": e.viewerCount, "frames": s.frames, "bytes": s.bytes, "seconds": secs,
                "avg_encode_ms": s.frames > 0 ? s.encodeMillis / Double(s.frames) : 0,
            ]
        }
    }
}
