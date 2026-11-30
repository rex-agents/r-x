import CoreGraphics
import Foundation
import ImageIO

/// Implements every op. Thread-safe: each connection calls it from its own thread.
final class Service {
    let bridge: RSDBridge?
    private let bridgeFailure: SimError?
    private let lock = NSLock()
    private var feeds: [String: Feed] = [:]
    private var booting: Set<String> = []
    private var bundleByPID: [String: [Int: String]] = [:]
    private(set) lazy var hub = StreamHub(service: self)
    let stateDir: URL

    init(stateDir: URL) {
        self.stateDir = stateDir
        do {
            bridge = try RSDBridge(developerDir: Simctl.developerDir)
            bridgeFailure = nil
        } catch {
            bridge = nil
            bridgeFailure = bridgeError(error as NSError)
        }
    }

    func requireBridge() throws -> RSDBridge {
        if let b = bridge { return b }
        throw bridgeFailure ?? SimError(.unsupported, "CoreSimulator couldn't be loaded.")
    }

    func feed(_ udid: String) throws -> Feed {
        let b = try requireBridge()
        try requireBooted(udid)
        lock.lock()
        defer { lock.unlock() }
        if let f = feeds[udid] { return f }
        let f = Feed(udid: udid, bridge: b)
        feeds[udid] = f
        return f
    }

    func scale(_ udid: String) -> Double {
        bridge?.deviceTypeScreen(forUDID: udid)?["scale"]?.doubleValue ?? 1
    }

    // MARK: dispatch

    func handle(_ op: Op) -> Result<[String: Any], SimError> {
        do {
            return .success(try perform(op))
        } catch let e as SimError {
            return .failure(e)
        } catch {
            return .failure(SimError(.internalError, error.localizedDescription))
        }
    }

    private func perform(_ op: Op) throws -> [String: Any] {
        switch op {
        case .devices: return ["devices": try devices()]
        case let .boot(target, timeout): return try boot(target, timeout: timeout)
        case let .shutdown(udid):
            let u = try resolve(udid)
            let o = try Simctl.run(["shutdown", u], timeout: 60)
            if o.status != 0 && !o.stderr.contains("current state: Shutdown") {
                throw SimError(.internalError, "simctl shutdown failed: \(o.stderr.trimmingCharacters(in: .whitespacesAndNewlines))")
            }
            return ["udid": u, "state": "Shutdown"]
        case let .install(udid, path):
            let u = try requireBooted(resolve(udid))
            guard FileManager.default.fileExists(atPath: path) else { throw SimError(.notFound, "No app at \(path).") }
            try Simctl.check(["install", u, path], timeout: 600)
            return [:]
        case let .launch(udid, bundle, name): return try launch(try requireBooted(resolve(udid)), bundle: bundle, name: name)
        case let .terminate(udid, bundle):
            try Simctl.check(["terminate", try requireBooted(resolve(udid)), bundle], timeout: 30)
            return [:]
        case let .openurl(udid, url):
            try Simctl.check(["openurl", try requireBooted(resolve(udid)), url], timeout: 60)
            return [:]
        case let .apps(udid): return ["apps": try apps(try requireBooted(resolve(udid)))]
        case let .touch(udid, phase, x, y):
            _ = try touch(udid, phase: phase, x: x, y: y)
            return [:]
        case let .tap(udid, x, y):
            try tap(udid, x: x, y: y)
            return [:]
        case let .swipe(udid, x1, y1, x2, y2, seconds):
            try swipe(udid, x1: x1, y1: y1, x2: x2, y2: y2, seconds: seconds)
            return [:]
        case let .key(udid, press):
            try key(udid, press)
            return [:]
        case let .text(udid, text):
            let presses = try KeyMap.presses(for: text)
            for p in presses { try key(udid, p) }
            return ["typed": text.count]
        case let .button(udid, name):
            try button(udid, name)
            return [:]
        case let .snapshot(udid, interactiveOnly): return try snapshot(udid, interactiveOnly: interactiveOnly)
        case let .screenshot(udid, format): return try screenshot(udid, format: format)
        case .keyframe: throw SimError(.badRequest, "keyframe is a WebSocket stream message.")
        case .check: return check()
        case .version: return ["version": roxSimdVersion]
        }
    }

    // MARK: devices and lifecycle

    struct DeviceInfo {
        let udid, name, runtime, state: String
    }

    private func listDevices() throws -> [DeviceInfo] {
        let runtimes = try Simctl.check(["list", "-j", "runtimes"], timeout: 30)
        var runtimeNames: [String: String] = [:]
        if let obj = try? JSONSerialization.jsonObject(with: runtimes.stdout) as? [String: Any], let rs = obj["runtimes"] as? [[String: Any]] {
            for r in rs {
                if let id = r["identifier"] as? String, let n = r["name"] as? String { runtimeNames[id] = n }
            }
        }
        let o = try Simctl.check(["list", "-j", "devices"], timeout: 30)
        guard let obj = try? JSONSerialization.jsonObject(with: o.stdout) as? [String: Any], let byRuntime = obj["devices"] as? [String: [[String: Any]]]
        else { throw SimError(.internalError, "simctl list printed something rox-simd can't read.") }
        var out: [DeviceInfo] = []
        for (rt, devs) in byRuntime {
            for d in devs {
                guard (d["isAvailable"] as? Bool) ?? true, let udid = d["udid"] as? String, let name = d["name"] as? String else { continue }
                let type = d["deviceTypeIdentifier"] as? String ?? ""
                guard type.contains("iPhone") || type.contains("iPad") else { continue }
                let runtime = runtimeNames[rt] ?? rt.replacingOccurrences(of: "com.apple.CoreSimulator.SimRuntime.", with: "")
                out.append(DeviceInfo(udid: udid, name: name, runtime: runtime, state: d["state"] as? String ?? "Unknown"))
            }
        }
        // Newest runtime first, then by name.
        return out.sorted {
            $0.runtime != $1.runtime ? $0.runtime.compare($1.runtime, options: .numeric) == .orderedDescending
                : $0.name.localizedStandardCompare($1.name) == .orderedAscending
        }
    }

    private func devices() throws -> [[String: Any]] {
        try listDevices().map { d in
            var m: [String: Any] = ["udid": d.udid, "name": d.name, "runtime": d.runtime, "state": d.state]
            if let s = bridge?.deviceTypeScreen(forUDID: d.udid) {
                m["w"] = s["w"]?.intValue
                m["h"] = s["h"]?.intValue
                m["scale"] = s["scale"]?.doubleValue
            }
            return m
        }
    }

    /// A udid or a device name to a udid. Names prefer a booted device, then the newest runtime.
    func resolve(_ target: String) throws -> String {
        if UUID(uuidString: target) != nil {
            if let b = bridge, b.state(forUDID: target) >= 0 { return target.uppercased() }
            if try listDevices().contains(where: { $0.udid.caseInsensitiveCompare(target) == .orderedSame }) { return target.uppercased() }
            throw SimError(.notFound, "No simulator with udid \(target). `rux sim devices` lists them.")
        }
        let matches = try listDevices().filter { $0.name.caseInsensitiveCompare(target) == .orderedSame }
        if let booted = matches.first(where: { $0.state == "Booted" }) { return booted.udid }
        if let newest = matches.max(by: { $0.runtime.compare($1.runtime, options: .numeric) == .orderedAscending }) { return newest.udid }
        throw SimError(.notFound, "No simulator named \(target). `rux sim devices` lists them.")
    }

    @discardableResult
    func requireBooted(_ udid: String) throws -> String {
        let b = try requireBridge()
        lock.lock()
        let isBooting = booting.contains(udid)
        lock.unlock()
        switch b.state(forUDID: udid) {
        case 3:
            if isBooting { throw SimError(.booting, "Simulator \(udid) is still booting. Wait for `boot` to return.") }
            return udid
        case 2: throw SimError(.booting, "Simulator \(udid) is booting. Wait for `boot` to return.")
        case -1: throw SimError(.notFound, "No simulator with udid \(udid). `rux sim devices` lists them.")
        default: throw SimError(.notBooted, "Simulator \(udid) isn't booted. Boot it first (`rux sim boot`).")
        }
    }

    private func boot(_ target: String, timeout: Double) throws -> [String: Any] {
        let udid = try resolve(target)
        let start = Date()
        lock.lock()
        let already = booting.contains(udid)
        booting.insert(udid)
        lock.unlock()
        defer {
            if !already {
                lock.lock()
                booting.remove(udid)
                lock.unlock()
            }
        }
        // bootstatus -b boots if needed and returns once the system has finished booting. Idempotent.
        let o = try Simctl.run(["bootstatus", udid, "-b"], timeout: max(1, timeout))
        if o.status != 0 {
            throw SimError(.internalError, "simctl bootstatus failed: \(o.stderr.trimmingCharacters(in: .whitespacesAndNewlines))")
        }
        // "Finished" isn't usable: the boot logo can sit still on screen for seconds after it. Wait until
        // the accessibility service names a frontmost app with a real tree (SpringBoard), then for the
        // screen to go quiet for a second.
        let b = try requireBridge()
        var ready = false
        var noFrontSince: Date?
        while Date().timeIntervalSince(start) < timeout {
            do {
                if try b.snapshotUDID(udid).elements.count > 1 {
                    ready = true
                    log("\(udid) booted; accessibility ready after \(Int(Date().timeIntervalSince(start))) s")
                    break
                }
            } catch let e as NSError where e.code == RSDErrorCode.noFrontmostApp.rawValue {
                if ProcessInfo.processInfo.environment["ROX_SIMD_DEBUG"] != nil { log("boot: no frontmost app yet") }
                if noFrontSince == nil { noFrontSince = Date() }
                if Date().timeIntervalSince(noFrontSince!) > 3, recoverAccessibility(udid) { noFrontSince = nil }
            } catch {}
            Thread.sleep(forTimeInterval: 0.5)
        }
        if !ready && Date().timeIntervalSince(start) >= timeout {
            throw SimError(.timeout, "Simulator \(udid) booted but no app came to the front within \(Int(timeout)) s.")
        }
        let f = Feed(udid: udid, bridge: b)
        try f.acquire()
        let remaining = timeout - Date().timeIntervalSince(start)
        // Something on screen may never stop moving (a spinner, a video): give up waiting after 15 s.
        let settled = f.waitForSettle(quiet: 1.0, limit: max(0, min(remaining, 15)))
        f.release()
        if !settled && Date().timeIntervalSince(start) >= timeout {
            throw SimError(.timeout, "Simulator \(udid) booted but its screen didn't settle within \(Int(timeout)) s.")
        }
        return ["udid": udid, "state": "Booted", "settled": settled, "elapsed_ms": Int(Date().timeIntervalSince(start) * 1000)]
    }

    private func apps(_ udid: String) throws -> [[String: Any]] {
        let o = try Simctl.check(["listapps", udid], timeout: 60)
        guard let plist = try? PropertyListSerialization.propertyList(from: o.stdout, options: [], format: nil) as? [String: [String: Any]] else {
            throw SimError(.internalError, "simctl listapps printed something rox-simd can't read.")
        }
        let list: [[String: Any]] = plist.map { bundle, info in
            let name = info["CFBundleDisplayName"] as? String ?? info["CFBundleName"] as? String ?? bundle
            let type = (info["ApplicationType"] as? String ?? "").lowercased() == "user" ? "user" : "system"
            return ["bundle": bundle, "name": name, "type": type]
        }
        return list.sorted { a, b in
            let ua = a["type"] as! String == "user", ub = b["type"] as! String == "user"
            if ua != ub { return ua }
            return (a["name"] as! String).localizedCaseInsensitiveCompare(b["name"] as! String) == .orderedAscending
        }
    }

    private func launch(_ udid: String, bundle: String?, name: String?) throws -> [String: Any] {
        var id = bundle
        if id == nil, let n = name {
            let all = try apps(udid)
            id = all.first(where: { ($0["name"] as! String).caseInsensitiveCompare(n) == .orderedSame })?["bundle"] as? String
            if id == nil { throw SimError(.notFound, "No app named \(n) on \(udid). `apps` lists them.") }
        }
        let bundleID = id!
        let o = try Simctl.check(["launch", udid, bundleID], timeout: 60)
        // "com.apple.Preferences: 1234"
        let pid = Int(o.text.split(separator: ":").last?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "") ?? 0
        var frontmost = false
        if let b = bridge, pid > 0 {
            // A cold launch in a VM can take several seconds to come to the front.
            let deadline = Date().addingTimeInterval(10)
            while Date() < deadline {
                var err: NSError?
                let front = b.frontmostPID(forUDID: udid, error: &err)
                if front == pid {
                    frontmost = true
                    break
                }
                if front < 0, let e = err, e.code == RSDErrorCode.unsupported.rawValue { break }
                if front == 0 && Date() > deadline.addingTimeInterval(-7) { recoverAccessibility(udid) }
                Thread.sleep(forTimeInterval: 0.2)
            }
        }
        var r: [String: Any] = ["bundle": bundleID, "pid": pid, "frontmost": frontmost]
        if !frontmost { r["note"] = "The app started but isn't frontmost yet (it may be in the background)." }
        return r
    }

    // MARK: input

    /// Sends one touch event in client pixels. Returns false if SimulatorKit coalesced a move away.
    func touch(_ udid: String, phase: TouchPhase, x: Double, y: Double) throws -> Bool {
        let b = try requireBridge()
        let g = try feed(udid).geometry()
        guard x >= 0, y >= 0, x <= Double(g.w), y <= Double(g.h) else {
            throw SimError(.badRequest, "(\(Int(x)), \(Int(y))) is outside the \(g.w)×\(g.h) screen.")
        }
        let (nx, ny) = g.toNative(x: x, y: y)
        let p: RSDTouchPhase = phase == .down ? .down : phase == .up ? .up : .move
        var err: NSError?
        if b.touchUDID(udid, phase: p, x: nx, y: ny, error: &err) { return true }
        if let e = err { throw bridgeError(e) }
        return false
    }

    func tap(_ udid: String, x: Double, y: Double) throws {
        _ = try touch(udid, phase: .down, x: x, y: y)
        Thread.sleep(forTimeInterval: 0.05)
        _ = try touch(udid, phase: .up, x: x, y: y)
    }

    func swipe(_ udid: String, x1: Double, y1: Double, x2: Double, y2: Double, seconds: Double) throws {
        _ = try touch(udid, phase: .down, x: x1, y: y1)
        if x1 == x2 && y1 == y2 {
            Thread.sleep(forTimeInterval: seconds)  // a long press
        } else {
            let steps = max(1, Int((seconds * 60).rounded()))
            let dt = seconds / Double(steps)
            for i in 1...steps {
                Thread.sleep(forTimeInterval: dt)
                let t = Double(i) / Double(steps)
                _ = try touch(udid, phase: .move, x: x1 + (x2 - x1) * t, y: y1 + (y2 - y1) * t)
            }
        }
        _ = try touch(udid, phase: .up, x: x2, y: y2)
    }

    private func sendKey(_ udid: String, _ usage: UInt32, down: Bool) throws {
        try bridged { try requireBridge().keyUDID(udid, usage: usage, down: down) }
    }

    /// Gaps between key events. Back-to-back events lost keystrokes while Safari was busy autocompleting.
    static let keyHold = 0.010, keyGap = 0.015

    func key(_ udid: String, _ press: KeyPress) throws {
        try requireBooted(udid)
        for m in press.modifiers { try sendKey(udid, m, down: true) }
        try sendKey(udid, press.usage, down: true)
        Thread.sleep(forTimeInterval: Service.keyHold)
        try sendKey(udid, press.usage, down: false)
        for m in press.modifiers.reversed() { try sendKey(udid, m, down: false) }
        Thread.sleep(forTimeInterval: Service.keyGap)
    }

    func button(_ udid: String, _ name: String) throws {
        let b = try requireBridge()
        try requireBooted(udid)
        try bridged { try b.buttonUDID(udid, name: name, down: true) }
        Thread.sleep(forTimeInterval: 0.1)
        try bridged { try b.buttonUDID(udid, name: name, down: false) }
    }

    // MARK: snapshot

    private var lastAXRecovery: [String: Date] = [:]

    /// After some boots the simulator's CoreSimulatorBridge answers every accessibility request with "no
    /// frontmost app" until it restarts. Restart it (launchd brings it straight back), at most every 10 s.
    @discardableResult
    func recoverAccessibility(_ udid: String) -> Bool {
        lock.lock()
        if let last = lastAXRecovery[udid], Date().timeIntervalSince(last) < 10 {
            lock.unlock()
            return false
        }
        lastAXRecovery[udid] = Date()
        lock.unlock()
        log("accessibility on \(udid) names no frontmost app; restarting the simulator's CoreSimulatorBridge")
        _ = try? Simctl.run(["spawn", udid, "launchctl", "stop", "com.apple.CoreSimulator.bridge"], timeout: 15)
        Thread.sleep(forTimeInterval: 1)
        return true
    }

    static let roles: [String: String] = [
        "AXButton": "button", "AXTextField": "textfield", "AXTextArea": "textfield", "AXSearchField": "textfield",
        "AXSecureTextField": "textfield", "AXCheckBox": "checkbox", "AXSwitch": "switch", "AXToggle": "switch", "AXSlider": "slider",
        "AXLink": "link", "AXStaticText": "text", "AXHeading": "heading", "AXImage": "image", "AXGroup": "group", "AXCell": "cell",
        "AXRow": "cell", "AXApplication": "application", "AXScrollArea": "scrollview", "AXTable": "table", "AXOutline": "table",
        "AXList": "list", "AXCollection": "list", "AXTabGroup": "tabbar", "AXRadioButton": "tab", "AXPopUpButton": "button",
        "AXMenuButton": "button", "AXMenuItem": "menuitem", "AXIncrementor": "stepper", "AXProgressIndicator": "progress",
        "AXWebArea": "webview", "AXToolbar": "toolbar", "AXNavigationBar": "navbar", "AXKeyboard": "keyboard", "AXKey": "key",
        "AXPicker": "picker", "AXSegmentedControl": "segmented",
    ]
    static let interactive: Set<String> = [
        "button", "textfield", "checkbox", "switch", "slider", "link", "cell", "tab", "menuitem", "stepper", "picker", "segmented", "key",
    ]

    static func role(_ ax: String, subrole: String?) -> String {
        if let s = subrole, s == "AXSwitch" || s == "AXToggle" { return "switch" }
        if let s = subrole, s == "AXSecureTextField" || s == "AXSearchField" { return "textfield" }
        if let r = roles[ax] { return r }
        return ax.hasPrefix("AX") ? String(ax.dropFirst(2)).lowercased() : ax.lowercased()
    }

    private func bundleFor(pid: Int, udid: String) -> String? {
        lock.lock()
        if let b = bundleByPID[udid]?[pid] {
            lock.unlock()
            return b
        }
        lock.unlock()
        // launchctl in the simulator lists app jobs as "pid status UIKitApplication:<bundle>[…]".
        guard let o = try? Simctl.run(["spawn", udid, "launchctl", "list"], timeout: 10), o.status == 0 else { return nil }
        var map: [Int: String] = [:]
        for line in o.text.split(separator: "\n") {
            let cols = line.split(separator: "\t")
            guard cols.count >= 3, let p = Int(cols[0]) else { continue }
            var label = String(cols[2])
            if label.hasPrefix("UIKitApplication:") {
                label = String(label.dropFirst("UIKitApplication:".count))
                if let i = label.firstIndex(of: "[") { label = String(label[..<i]) }
            }
            map[p] = label
        }
        lock.lock()
        bundleByPID[udid] = map
        lock.unlock()
        return map[pid]
    }

    private func snapshot(_ udid: String, interactiveOnly: Bool) throws -> [String: Any] {
        let b = try requireBridge()
        let u = try requireBooted(resolve(udid))
        let f = try feed(u)
        let start = Date()
        try f.acquire()
        let settled = f.waitForSettle(quiet: 0.3, limit: 1.5)
        f.release()
        let g = try f.geometry()
        var snap: RSDSnapshot?
        var lastErr: NSError?
        // The accessibility service sometimes names no frontmost app (right after a launch or openurl). Retry.
        // A bare root (no children, zero frame) means the app is still starting. Retry those too, within ~2 s.
        var retryUntil = Date().addingTimeInterval(2)
        var noFrontSince: Date?
        while true {
            do {
                snap = try b.snapshotUDID(u)
                lastErr = nil
            } catch {
                snap = nil
                lastErr = error as NSError
            }
            if let e = lastErr, e.code == RSDErrorCode.unsupported.rawValue { break }
            if let s = snap, s.elements.count > 1 { break }
            if let e = lastErr, e.code == RSDErrorCode.noFrontmostApp.rawValue {
                if noFrontSince == nil { noFrontSince = Date() }
                if Date().timeIntervalSince(noFrontSince!) > 0.8, recoverAccessibility(u) {
                    retryUntil = Date().addingTimeInterval(2)
                    noFrontSince = nil
                    continue
                }
            }
            if Date() >= retryUntil { break }
            Thread.sleep(forTimeInterval: 0.3)
        }
        guard let s = snap else { throw bridgeError(lastErr) }
        // Frames come in points; convert with the root element's width so it holds in any orientation.
        let rootW = s.elements.first.map { Double($0.frame.width) } ?? 0
        let k = rootW > 0 ? Double(g.w) / rootW : scale(u)
        if ProcessInfo.processInfo.environment["ROX_SIMD_DEBUG"] != nil {
            log("snapshot: \(s.elements.count) raw elements, root \(s.elements.first.map { "\($0.role) \($0.frame)" } ?? "none"), k=\(k)")
        }
        let screen = CGRect(x: 0, y: 0, width: g.w, height: g.h)
        var elements: [[String: Any]] = []
        for e in s.elements.dropFirst() {
            let r = CGRect(x: e.frame.origin.x * k, y: e.frame.origin.y * k, width: e.frame.size.width * k, height: e.frame.size.height * k)
            guard r.width > 0, r.height > 0, r.intersects(screen) else { continue }
            let role = Service.role(e.role, subrole: e.subrole)
            if interactiveOnly && !Service.interactive.contains(role) { continue }
            var m: [String: Any] = [
                "role": role, "enabled": e.enabled, "selected": e.selected, "depth": max(0, e.depth - 1),
                "frame": ["x": Int(r.origin.x.rounded()), "y": Int(r.origin.y.rounded()), "w": Int(r.width.rounded()), "h": Int(r.height.rounded())],
            ]
            if let v = e.label { m["label"] = v }
            if let v = e.value { m["value"] = v }
            if let v = e.identifier { m["identifier"] = v }
            elements.append(m)
        }
        var app: [String: Any] = ["pid": Int(s.pid)]
        if let n = s.appName { app["name"] = n }
        if let bundle = bundleFor(pid: Int(s.pid), udid: u) { app["bundle"] = bundle }
        return [
            "app": app, "size": ["w": g.w, "h": g.h], "orientation": g.orientationName, "settled": settled,
            "elapsed_ms": Int(Date().timeIntervalSince(start) * 1000), "elements": elements,
        ]
    }

    // MARK: screenshot

    func screenshotData(_ udid: String, format: ScreenshotFormat) throws -> (Data, Geometry) {
        let u = try requireBooted(resolve(udid))
        do {
            let (img, g) = try feed(u).capture(maxWidth: nil)
            return (format == .png ? try pngData(img) : try jpegData(img, quality: 0.9), g)
        } catch let e as SimError where e.code == .unsupported {
            // No framebuffer access on this Xcode: fall back to simctl (portrait only, ~0.4 s).
            let tmp = FileManager.default.temporaryDirectory.appendingPathComponent("rox-simd-\(UUID().uuidString).\(format.rawValue)")
            defer { try? FileManager.default.removeItem(at: tmp) }
            try Simctl.check(["io", u, "screenshot", "--type=\(format.rawValue)", tmp.path], timeout: 30)
            let data = try Data(contentsOf: tmp)
            let src = CGImageSourceCreateWithData(data as CFData, nil)
            let props = src.flatMap { CGImageSourceCopyPropertiesAtIndex($0, 0, nil) as? [CFString: Any] }
            let w = props?[kCGImagePropertyPixelWidth] as? Int ?? 0, h = props?[kCGImagePropertyPixelHeight] as? Int ?? 0
            return (data, Geometry(nativeW: w, nativeH: h, orientation: 1))
        }
    }

    private func screenshot(_ udid: String, format: ScreenshotFormat) throws -> [String: Any] {
        let (data, g) = try screenshotData(udid, format: format)
        let dir = stateDir.appendingPathComponent("shots")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        pruneShots(dir, keep: 50)
        let name = "\(try resolve(udid))-\(Int(Date().timeIntervalSince1970 * 1000)).\(format == .png ? "png" : "jpg")"
        let url = dir.appendingPathComponent(name)
        try data.write(to: url)
        return ["path": url.path, "format": format.rawValue, "w": g.w, "h": g.h, "bytes": data.count]
    }

    private func pruneShots(_ dir: URL, keep: Int) {
        guard let files = try? FileManager.default.contentsOfDirectory(at: dir, includingPropertiesForKeys: [.contentModificationDateKey]),
              files.count > keep else { return }
        let sorted = files.sorted {
            let a = (try? $0.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate) ?? .distantPast
            let b = (try? $1.resourceValues(forKeys: [.contentModificationDateKey]).contentModificationDate) ?? .distantPast
            return a < b
        }
        for f in sorted.prefix(files.count - keep) { try? FileManager.default.removeItem(at: f) }
    }

    // MARK: check

    func check() -> [String: Any] {
        let features = RSDBridge.check(withDeveloperDir: Simctl.developerDir).map { f -> [String: Any] in
            ["feature": f["feature"] as? String ?? "", "ok": (f["ok"] as? NSNumber)?.boolValue ?? false, "detail": f["detail"] as? String ?? ""]
        }
        var lifecycle: [String: Any] = ["feature": "lifecycle", "ok": true, "detail": "xcrun simctl"]
        if let o = try? Simctl.run(["help"], timeout: 30), o.status == 0 {} else {
            lifecycle["ok"] = false
            lifecycle["detail"] = "simctl doesn't run with DEVELOPER_DIR=\(Simctl.developerDir)"
        }
        let os = ProcessInfo.processInfo.operatingSystemVersion
        return [
            "version": roxSimdVersion, "xcode": xcodeVersion(), "developer_dir": Simctl.developerDir,
            "macos": "\(os.majorVersion).\(os.minorVersion).\(os.patchVersion)", "gui_session": guiSessionPresent(),
            "features": [lifecycle] + features,
        ]
    }

    func xcodeVersion() -> String {
        let plist = URL(fileURLWithPath: Simctl.developerDir).deletingLastPathComponent().appendingPathComponent("version.plist")
        guard let d = NSDictionary(contentsOf: plist), let v = d["CFBundleShortVersionString"] as? String else { return "unknown" }
        return "\(v) (\(d["ProductBuildVersion"] as? String ?? "?"))"
    }

    /// Whether this user has a GUI (Aqua) session, which the simulator's display and input need.
    func guiSessionPresent() -> Bool {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/bin/launchctl")
        p.arguments = ["print", "gui/\(getuid())"]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do {
            try p.run()
            p.waitUntilExit()
        } catch { return false }
        return p.terminationStatus == 0
    }
}
