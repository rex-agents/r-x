import Foundation

// The wire protocol: JSON lines on the Unix socket, the same ops as text messages on the WebSocket.
// docs/research/rox-simd-spec.md is the contract; field names not given there are listed in its
// "Wire details" section.

enum ErrorCode: String {
    case notFound = "not_found"
    case notBooted = "not_booted"
    case booting
    case unsupported
    case badRequest = "bad_request"
    case timeout
    case internalError = "internal"
}

struct SimError: Error, CustomStringConvertible {
    let code: ErrorCode
    let message: String
    init(_ code: ErrorCode, _ message: String) {
        self.code = code
        self.message = message
    }
    var description: String { "\(code.rawValue): \(message)" }
    var json: [String: Any] { ["code": code.rawValue, "message": message] }
}

enum TouchPhase: String {
    case down, move, up
}

enum ScreenshotFormat: String {
    case png, jpeg
}

enum Op {
    case devices
    case boot(target: String, timeout: Double)
    case shutdown(udid: String)
    case install(udid: String, path: String)
    case launch(udid: String, bundle: String?, name: String?)
    case terminate(udid: String, bundle: String)
    case openurl(udid: String, url: String)
    case apps(udid: String)
    case touch(udid: String, phase: TouchPhase, x: Double, y: Double)
    case tap(udid: String, x: Double, y: Double)
    case swipe(udid: String, x1: Double, y1: Double, x2: Double, y2: Double, seconds: Double)
    case key(udid: String, press: KeyPress)
    case text(udid: String, text: String)
    case button(udid: String, name: String)
    case snapshot(udid: String, interactiveOnly: Bool)
    case screenshot(udid: String, format: ScreenshotFormat)
    case keyframe
    case check
    case version
}

struct Request {
    let id: Any?
    let op: Op

    static let buttons: Set<String> = ["home", "lock", "side", "siri", "volumeup", "volumedown"]

    /// Parses one request. `udid` is the device for WebSocket messages, which don't carry one.
    static func parse(_ data: Data, udid defaultUDID: String? = nil) throws -> Request {
        let obj: Any
        do {
            obj = try JSONSerialization.jsonObject(with: data, options: [])
        } catch {
            throw SimError(.badRequest, "The request isn't valid JSON.")
        }
        guard let dict = obj as? [String: Any] else { throw SimError(.badRequest, "The request must be a JSON object.") }
        let f = Fields(dict: dict, defaultUDID: defaultUDID)
        let id = dict["id"]
        guard let opName = dict["op"] as? String else { throw SimError(.badRequest, "The request has no \"op\".") }
        let op: Op
        switch opName {
        case "devices": op = .devices
        case "boot":
            guard let target = f.optString("udid") ?? f.optString("name") else {
                throw SimError(.badRequest, "boot needs \"udid\" or \"name\".")
            }
            op = .boot(target: target, timeout: try f.optDouble("timeout") ?? 180)
        case "shutdown": op = .shutdown(udid: try f.udid())
        case "install": op = .install(udid: try f.udid(), path: try f.string("path"))
        case "launch":
            let bundle = f.optString("bundle"), name = f.optString("name")
            if bundle == nil && name == nil { throw SimError(.badRequest, "launch needs \"bundle\" or \"name\".") }
            op = .launch(udid: try f.udid(), bundle: bundle, name: name)
        case "terminate": op = .terminate(udid: try f.udid(), bundle: try f.string("bundle"))
        case "openurl": op = .openurl(udid: try f.udid(), url: try f.string("url"))
        case "apps": op = .apps(udid: try f.udid())
        case "touch":
            guard let phase = TouchPhase(rawValue: try f.string("phase")) else {
                throw SimError(.badRequest, "touch \"phase\" must be down, move or up.")
            }
            op = .touch(udid: try f.udid(), phase: phase, x: try f.double("x"), y: try f.double("y"))
        case "tap": op = .tap(udid: try f.udid(), x: try f.double("x"), y: try f.double("y"))
        case "swipe":
            let seconds = try f.optDouble("seconds") ?? 0.3
            if seconds < 0 || seconds > 60 { throw SimError(.badRequest, "swipe \"seconds\" must be between 0 and 60.") }
            op = .swipe(udid: try f.udid(), x1: try f.double("x1"), y1: try f.double("y1"), x2: try f.double("x2"), y2: try f.double("y2"),
                        seconds: seconds)
        case "key":
            let mods = try f.optStringArray("modifiers") ?? []
            let press: KeyPress
            if let usage = try f.optDouble("usage") {
                guard usage >= 0, usage <= 0xFFFF, usage == usage.rounded() else {
                    throw SimError(.badRequest, "key \"usage\" must be a HID usage on the keyboard page.")
                }
                press = try KeyMap.press(usage: UInt32(usage), modifiers: mods)
            } else if let name = f.optString("name") ?? f.optString("key") {
                press = try KeyMap.press(name: name, modifiers: mods)
            } else {
                throw SimError(.badRequest, "key needs \"usage\" or \"name\".")
            }
            op = .key(udid: try f.udid(), press: press)
        case "text":
            guard let text = f.optString("text") ?? f.optString("string") else { throw SimError(.badRequest, "text needs \"text\".") }
            op = .text(udid: try f.udid(), text: text)
        case "button":
            guard let name = (f.optString("button") ?? f.optString("name"))?.lowercased() else {
                throw SimError(.badRequest, "button needs \"button\".")
            }
            guard buttons.contains(name) else {
                throw SimError(.badRequest, "Unknown button \(name). Use one of \(buttons.sorted().joined(separator: ", ")).")
            }
            op = .button(udid: try f.udid(), name: name)
        case "snapshot": op = .snapshot(udid: try f.udid(), interactiveOnly: try f.optBool("interactive_only") ?? false)
        case "screenshot":
            let raw = f.optString("format") ?? "png"
            guard let format = ScreenshotFormat(rawValue: raw == "jpg" ? "jpeg" : raw) else {
                throw SimError(.badRequest, "screenshot \"format\" must be png or jpeg.")
            }
            op = .screenshot(udid: try f.udid(), format: format)
        case "keyframe": op = .keyframe
        case "check": op = .check
        case "version": op = .version
        default: throw SimError(.badRequest, "Unknown op \(opName).")
        }
        return Request(id: id, op: op)
    }
}

/// Typed access to a request's fields, with errors that name the field.
private struct Fields {
    let dict: [String: Any]
    let defaultUDID: String?

    func udid() throws -> String {
        if let u = optString("udid") { return u }
        if let u = defaultUDID { return u }
        throw SimError(.badRequest, "The request needs \"udid\".")
    }
    func optString(_ k: String) -> String? {
        guard let s = dict[k] as? String, !s.isEmpty else { return nil }
        return s
    }
    func string(_ k: String) throws -> String {
        guard let s = optString(k) else { throw SimError(.badRequest, "The request needs \"\(k)\".") }
        return s
    }
    func optDouble(_ k: String) throws -> Double? {
        guard let v = dict[k], !(v is NSNull) else { return nil }
        // JSON booleans are NSNumbers too; don't take them as numbers.
        guard let n = v as? NSNumber, CFGetTypeID(n) != CFBooleanGetTypeID(), n.doubleValue.isFinite else {
            throw SimError(.badRequest, "\"\(k)\" must be a number.")
        }
        return n.doubleValue
    }
    func double(_ k: String) throws -> Double {
        guard let d = try optDouble(k) else { throw SimError(.badRequest, "The request needs \"\(k)\".") }
        return d
    }
    func optBool(_ k: String) throws -> Bool? {
        guard let v = dict[k], !(v is NSNull) else { return nil }
        guard let n = v as? NSNumber, CFGetTypeID(n) == CFBooleanGetTypeID() else { throw SimError(.badRequest, "\"\(k)\" must be true or false.") }
        return n.boolValue
    }
    func optStringArray(_ k: String) throws -> [String]? {
        guard let v = dict[k], !(v is NSNull) else { return nil }
        if let s = v as? String { return s.isEmpty ? [] : s.split(separator: "+").map(String.init) }
        guard let a = v as? [Any], let strs = a as? [String] else { throw SimError(.badRequest, "\"\(k)\" must be a list of strings.") }
        return strs
    }
}

/// Encodes a response line: `{"id":…,"ok":true,…}` or `{"id":…,"ok":false,"error":{…}}`.
func responseLine(id: Any?, result: Result<[String: Any], SimError>) -> Data {
    var obj: [String: Any] = [:]
    if let id = id { obj["id"] = id }
    switch result {
    case .success(let fields):
        for (k, v) in fields { obj[k] = v }
        obj["ok"] = true
    case .failure(let err):
        obj["ok"] = false
        obj["error"] = err.json
    }
    var data = (try? JSONSerialization.data(withJSONObject: obj, options: [.sortedKeys, .withoutEscapingSlashes])) ?? Data("{\"ok\":false}".utf8)
    data.append(0x0A)
    return data
}

func jsonData(_ obj: Any) -> Data {
    (try? JSONSerialization.data(withJSONObject: obj, options: [.sortedKeys, .withoutEscapingSlashes])) ?? Data("{}".utf8)
}
