import Accelerate
import CoreGraphics
import Foundation
import IOSurface

/// The screen geometry clients see: pixels in the current orientation.
struct Geometry: Equatable {
    let nativeW: Int  // the framebuffer (portrait) size
    let nativeH: Int
    let orientation: UInt32  // UIInterfaceOrientation

    var rotated: Bool { orientation == 3 || orientation == 4 }
    var w: Int { rotated ? nativeH : nativeW }
    var h: Int { rotated ? nativeW : nativeH }
    var orientationName: String {
        switch orientation {
        case 2: return "portrait_upside_down"
        case 3: return "landscape_right"
        case 4: return "landscape_left"
        default: return "portrait"
        }
    }

    /// Maps a point in client space (current orientation) to framebuffer pixels.
    func toNative(x: Double, y: Double) -> (Double, Double) {
        let W = Double(nativeW), H = Double(nativeH)
        switch orientation {
        case 2: return (W - x, H - y)
        // Unverified on a real rotation: there's no public simctl call to rotate a device.
        case 3: return (W - y, x)
        case 4: return (y, H - x)
        default: return (x, y)
        }
    }
}

/// One device's screen: frame-change callbacks from the simulator, shared by every stream and by
/// snapshot's settle wait. Callbacks are registered only while someone holds the feed.
final class Feed {
    let udid: String
    private let bridge: RSDBridge
    private let lock = NSCondition()
    private var users = 0
    private var token: UUID?
    private(set) var generation: UInt64 = 0
    private(set) var lastChange = Date.distantPast
    private var propertiesDirty = true
    private var cachedGeometry: Geometry?
    private let queue: DispatchQueue

    init(udid: String, bridge: RSDBridge) {
        self.udid = udid
        self.bridge = bridge
        queue = DispatchQueue(label: "rox-simd.feed.\(udid)")
    }

    /// Starts watching the screen (if this is the first user).
    func acquire() throws {
        lock.lock()
        defer { lock.unlock() }
        if users == 0 {
            token = try bridged {
                try bridge.registerScreenCallbacks(
                    forUDID: udid, queue: queue,
                    frame: { [weak self] in self?.changed(properties: false) },
                    surfacesChanged: { [weak self] in self?.changed(properties: false) },
                    propertiesChanged: { [weak self] in self?.changed(properties: true) })
            }
            // We don't know when the screen last changed; count from now.
            lastChange = Date()
            propertiesDirty = true
        }
        users += 1
    }

    func release() {
        lock.lock()
        defer { lock.unlock() }
        users -= 1
        if users == 0, let t = token {
            bridge.unregisterScreenCallbacks(forUDID: udid, token: t)
            token = nil
        }
    }

    private func changed(properties: Bool) {
        lock.lock()
        generation &+= 1
        lastChange = Date()
        if properties { propertiesDirty = true }
        lock.broadcast()
        lock.unlock()
    }

    /// Wakes everyone waiting for a frame, e.g. for a keyframe request or shutdown.
    func poke() {
        lock.lock()
        generation &+= 1
        lock.broadcast()
        lock.unlock()
    }

    /// Waits until the generation moves past `seen` or the deadline passes. Returns the new generation.
    func waitForChange(after seen: UInt64, until deadline: Date) -> UInt64 {
        lock.lock()
        defer { lock.unlock() }
        while generation == seen {
            if !lock.wait(until: deadline) { break }
        }
        return generation
    }

    /// Waits until the screen hasn't changed for `quiet` seconds, up to `limit`. Returns whether it settled.
    func waitForSettle(quiet: TimeInterval, limit: TimeInterval) -> Bool {
        let deadline = Date().addingTimeInterval(limit)
        lock.lock()
        defer { lock.unlock() }
        while true {
            let settleAt = lastChange.addingTimeInterval(quiet)
            if settleAt <= Date() { return true }
            if settleAt > deadline {
                _ = lock.wait(until: deadline)
                return lastChange.addingTimeInterval(quiet) <= Date()
            }
            _ = lock.wait(until: settleAt)
        }
    }

    func geometry() throws -> Geometry {
        lock.lock()
        if !propertiesDirty, let g = cachedGeometry {
            lock.unlock()
            return g
        }
        lock.unlock()
        let s = try bridged { try bridge.screen(forUDID: udid) }
        let g = Geometry(nativeW: Int(s.pixelSize.width), nativeH: Int(s.pixelSize.height), orientation: s.orientation)
        lock.lock()
        cachedGeometry = g
        if token != nil { propertiesDirty = false }  // only trust the cache while callbacks keep it fresh
        lock.unlock()
        return g
    }

    /// The current screen as an image in client orientation, scaled to at most `maxWidth` pixels wide.
    func capture(maxWidth: Int?) throws -> (CGImage, Geometry) {
        let g = try geometry()
        let surface = try bridged { try bridge.copyFramebuffer(forUDID: udid) }
        IOSurfaceLock(surface, .readOnly, nil)
        defer { IOSurfaceUnlock(surface, .readOnly, nil) }
        let sw = IOSurfaceGetWidth(surface), sh = IOSurfaceGetHeight(surface)
        let space = CGColorSpace(name: CGColorSpace.sRGB)!
        let info = CGImageAlphaInfo.noneSkipFirst.rawValue | CGBitmapInfo.byteOrder32Little.rawValue
        guard let src = CGContext(data: IOSurfaceGetBaseAddress(surface), width: sw, height: sh, bitsPerComponent: 8,
                                  bytesPerRow: IOSurfaceGetBytesPerRow(surface), space: space, bitmapInfo: info)
        else { throw SimError(.internalError, "Couldn't read the framebuffer (\(sw)×\(sh)).") }
        let geom = Geometry(nativeW: sw, nativeH: sh, orientation: g.orientation)
        var outW = geom.w, outH = geom.h
        if let mw = maxWidth, mw > 0, mw < outW {
            outH = max(1, Int((Double(outH) * Double(mw) / Double(outW)).rounded()))
            outW = mw
        }
        if outW == sw && outH == sh && geom.orientation <= 1 {
            // Copies the pixels, so the surface can be unlocked right after.
            guard let img = src.makeImage() else { throw SimError(.internalError, "Couldn't copy the framebuffer.") }
            return (img, geom)
        }
        // Scale with vImage (much cheaper than drawing through CoreGraphics), then rotate into the client's
        // orientation. The scaled size is the output size before rotation.
        var source = vImage_Buffer(data: IOSurfaceGetBaseAddress(surface), height: vImagePixelCount(sh), width: vImagePixelCount(sw),
                                   rowBytes: IOSurfaceGetBytesPerRow(surface))
        let scaledW = geom.rotated ? outH : outW, scaledH = geom.rotated ? outW : outH
        var scaled = try vImageBuffer(width: scaledW, height: scaledH)
        defer { free(scaled.data) }
        if scaledW == sw && scaledH == sh {
            vImageCopyBuffer(&source, &scaled, 4, vImage_Flags(kvImageNoFlags))
        } else {
            let err = vImageScale_ARGB8888(&source, &scaled, nil, vImage_Flags(kvImageNoFlags))
            if err != kvImageNoError { throw SimError(.internalError, "Scaling the framebuffer failed (vImage \(err)).") }
        }
        var final = scaled
        var rotated: vImage_Buffer?
        if geom.orientation >= 2 && geom.orientation <= 4 {
            // UIInterfaceOrientation → counterclockwise quarter turns (see Geometry.toNative).
            let turns: UInt8 = geom.orientation == 2 ? 2 : geom.orientation == 3 ? 1 : 3
            var r = try vImageBuffer(width: outW, height: outH)
            var back: [UInt8] = [0, 0, 0, 0]
            let err = vImageRotate90_ARGB8888(&scaled, &r, turns, &back, vImage_Flags(kvImageNoFlags))
            if err != kvImageNoError {
                free(r.data)
                throw SimError(.internalError, "Rotating the framebuffer failed (vImage \(err)).")
            }
            rotated = r
            final = r
        }
        defer { if let r = rotated { free(r.data) } }
        guard let dst = CGContext(data: final.data, width: Int(final.width), height: Int(final.height), bitsPerComponent: 8,
                                  bytesPerRow: final.rowBytes, space: space, bitmapInfo: info),
              let img = dst.makeImage()
        else { throw SimError(.internalError, "Couldn't scale the framebuffer.") }
        return (img, geom)
    }
}

private func vImageBuffer(width: Int, height: Int) throws -> vImage_Buffer {
    let rowBytes = (width * 4 + 63) & ~63
    guard let data = malloc(rowBytes * height) else { throw SimError(.internalError, "Out of memory for a \(width)×\(height) frame.") }
    return vImage_Buffer(data: data, height: vImagePixelCount(height), width: vImagePixelCount(width), rowBytes: rowBytes)
}

/// Runs a throwing bridge call, turning its NSError into a SimError.
func bridged<T>(_ body: () throws -> T) throws -> T {
    do {
        return try body()
    } catch let e as SimError {
        throw e
    } catch {
        throw bridgeError(error as NSError)
    }
}

func bridgeError(_ err: NSError?) -> SimError {
    guard let e = err else { return SimError(.internalError, "The simulator bridge failed without saying why.") }
    let code: ErrorCode
    switch RSDErrorCode(rawValue: e.code) {
    case .unsupported: code = .unsupported
    case .notFound: code = .notFound
    case .notBooted: code = .notBooted
    case .timeout: code = .timeout
    default: code = .internalError
    }
    return SimError(code, e.localizedDescription)
}
