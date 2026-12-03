import Foundation

// rox-simd unit tests: `make rox-simd-test`. A tiny runner, so the tests need nothing beyond swiftc.

var failures = 0
var count = 0

func expect(_ cond: @autoclosure () -> Bool, _ msg: String, file: String = #fileID, line: Int = #line) {
    count += 1
    if !cond() {
        failures += 1
        print("FAIL \(file):\(line): \(msg)")
    }
}

func parse(_ s: String, udid: String? = nil) -> Result<Request, SimError> {
    do { return .success(try Request.parse(Data(s.utf8), udid: udid)) } catch let e as SimError { return .failure(e) } catch {
        return .failure(SimError(.internalError, "\(error)"))
    }
}

func code(_ r: Result<Request, SimError>) -> ErrorCode? {
    if case .failure(let e) = r { return e.code }
    return nil
}

func test(_ name: String, _ body: () -> Void) {
    let before = failures
    body()
    print("\(failures == before ? "ok  " : "FAIL") \(name)")
}

// MARK: protocol

test("tap parses with id and coordinates") {
    guard case .success(let r) = parse(#"{"id":1,"op":"tap","udid":"U","x":600,"y":1400}"#) else { return expect(false, "parse failed") }
    expect((r.id as? Int) == 1, "id")
    guard case let .tap(u, x, y) = r.op else { return expect(false, "op") }
    expect(u == "U" && x == 600 && y == 1400, "fields")
}

test("snapshot interactive_only defaults to false and must be a bool") {
    guard case .success(let r) = parse(#"{"op":"snapshot","udid":"U"}"#), case let .snapshot(_, io) = r.op else { return expect(false, "parse") }
    expect(io == false, "default")
    guard case .success(let r2) = parse(#"{"op":"snapshot","udid":"U","interactive_only":true}"#), case let .snapshot(_, io2) = r2.op else {
        return expect(false, "parse true")
    }
    expect(io2, "true")
    expect(code(parse(#"{"op":"snapshot","udid":"U","interactive_only":1}"#)) == .badRequest, "1 is not a bool")
}

test("errors are bad_request with a message naming the field") {
    expect(code(parse("not json")) == .badRequest, "invalid json")
    expect(code(parse("[1]")) == .badRequest, "not an object")
    expect(code(parse(#"{"id":2}"#)) == .badRequest, "no op")
    expect(code(parse(#"{"op":"fly","udid":"U"}"#)) == .badRequest, "unknown op")
    if case .failure(let e) = parse(#"{"op":"tap","udid":"U","x":1}"#) {
        expect(e.message.contains("\"y\""), "names y: \(e.message)")
    } else { expect(false, "missing y accepted") }
    expect(code(parse(#"{"op":"tap","udid":"U","x":"1","y":2}"#)) == .badRequest, "string number")
    expect(code(parse(#"{"op":"tap","udid":"U","x":true,"y":2}"#)) == .badRequest, "bool as number")
    expect(code(parse(#"{"op":"tap","x":1,"y":2}"#)) == .badRequest, "no udid")
}

test("websocket messages take the stream's udid") {
    guard case .success(let r) = parse(#"{"op":"touch","phase":"down","x":1,"y":2}"#, udid: "S"), case let .touch(u, p, _, _) = r.op else {
        return expect(false, "parse")
    }
    expect(u == "S" && p == .down, "udid from stream")
    expect(code(parse(#"{"op":"touch","phase":"hover","x":1,"y":2}"#, udid: "S")) == .badRequest, "bad phase")
    guard case .success(let k) = parse(#"{"op":"keyframe"}"#, udid: "S"), case .keyframe = k.op else { return expect(false, "keyframe") }
}

test("boot takes udid or name, with a default timeout") {
    guard case .success(let r) = parse(#"{"op":"boot","name":"iPhone 17"}"#), case let .boot(t, timeout) = r.op else { return expect(false, "parse") }
    expect(t == "iPhone 17" && timeout == 180, "name and default timeout")
    expect(code(parse(#"{"op":"boot"}"#)) == .badRequest, "needs a target")
}

test("swipe, launch, button, screenshot, text") {
    guard case .success(let s) = parse(#"{"op":"swipe","udid":"U","x1":1,"y1":2,"x2":3,"y2":4}"#), case let .swipe(_, _, _, _, _, secs) = s.op else {
        return expect(false, "swipe")
    }
    expect(secs == 0.3, "default seconds")
    expect(code(parse(#"{"op":"swipe","udid":"U","x1":1,"y1":2,"x2":3,"y2":4,"seconds":-1}"#)) == .badRequest, "negative seconds")
    expect(code(parse(#"{"op":"launch","udid":"U"}"#)) == .badRequest, "launch needs bundle or name")
    guard case .success(let b) = parse(#"{"op":"button","udid":"U","button":"Home"}"#), case let .button(_, name) = b.op else { return expect(false, "button") }
    expect(name == "home", "lowercased")
    expect(code(parse(#"{"op":"button","udid":"U","button":"power"}"#)) == .badRequest, "unknown button")
    guard case .success(let sh) = parse(#"{"op":"screenshot","udid":"U","format":"jpg"}"#), case let .screenshot(_, f) = sh.op else {
        return expect(false, "screenshot")
    }
    expect(f == .jpeg, "jpg alias")
    guard case .success(let t) = parse(#"{"op":"text","udid":"U","string":"hi"}"#), case let .text(_, txt) = t.op else { return expect(false, "text") }
    expect(txt == "hi", "string alias")
}

test("responses: ok, error, id echoed, newline-terminated") {
    let ok = responseLine(id: 7, result: .success(["x": 1]))
    expect(ok.last == 0x0A, "newline")
    let o = try! JSONSerialization.jsonObject(with: ok) as! [String: Any]
    expect(o["ok"] as? Bool == true && o["id"] as? Int == 7 && o["x"] as? Int == 1, "ok fields")
    let bad = try! JSONSerialization.jsonObject(with: responseLine(id: "a", result: .failure(SimError(.notFound, "nope")))) as! [String: Any]
    let err = bad["error"] as? [String: Any]
    expect(bad["ok"] as? Bool == false && bad["id"] as? String == "a", "error fields")
    expect(err?["code"] as? String == "not_found" && err?["message"] as? String == "nope", "error object")
}

// MARK: key map

test("US key map: letters, shift, digits, punctuation") {
    let p = try! KeyMap.presses(for: "aZ1!-_ \n")
    expect(p.count == 8, "count")
    expect(p[0] == KeyPress(usage: 0x04, modifiers: []), "a")
    expect(p[1] == KeyPress(usage: 0x1D, modifiers: [KeyMap.leftShift]), "Z")
    expect(p[2] == KeyPress(usage: 0x1E, modifiers: []), "1")
    expect(p[3] == KeyPress(usage: 0x1E, modifiers: [KeyMap.leftShift]), "!")
    expect(p[4] == KeyPress(usage: 0x2D, modifiers: []), "-")
    expect(p[5] == KeyPress(usage: 0x2D, modifiers: [KeyMap.leftShift]), "_")
    expect(p[6].usage == 0x2C, "space")
    expect(p[7].usage == 0x28, "newline is enter")
    for (c, u) in [("0", 0x27), ("/", 0x38), ("?", 0x38), ("~", 0x35), ("\"", 0x34), ("|", 0x31), ("}", 0x30)] {
        expect((try? KeyMap.presses(for: c))?.first?.usage == UInt32(u), "usage of \(c)")
    }
    // Every printable ASCII character is typable.
    let ascii = String((32...126).map { Character(UnicodeScalar($0)) })
    expect((try? KeyMap.presses(for: ascii))?.count == 95, "all printable ASCII")
}

test("untypable characters: error names them, nothing typed") {
    do {
        _ = try KeyMap.presses(for: "héllo ✓ é")
        expect(false, "should fail")
    } catch let e as SimError {
        expect(e.code == .badRequest, "code")
        expect(e.message.contains("\"é\"") && e.message.contains("✓") && e.message.contains("U+00E9"), "names them: \(e.message)")
        expect(e.message.components(separatedBy: "\"é\"").count == 2, "each named once")
    } catch { expect(false, "other error") }
}

test("key names and modifiers") {
    expect(try! KeyMap.press(name: "enter", modifiers: []) == KeyPress(usage: 0x28, modifiers: []), "enter")
    expect(try! KeyMap.press(name: "Escape", modifiers: []).usage == 0x29, "escape")
    expect(try! KeyMap.press(name: "backspace", modifiers: []).usage == 0x2A, "backspace")
    expect(try! KeyMap.press(name: "tab", modifiers: []).usage == 0x2B, "tab")
    expect(try! KeyMap.press(name: "space", modifiers: []).usage == 0x2C, "space")
    expect(try! KeyMap.press(name: "up", modifiers: []).usage == 0x52, "up")
    expect(try! KeyMap.press(name: "left", modifiers: []).usage == 0x50, "left")
    expect(try! KeyMap.press(name: "home", modifiers: []).usage == 0x4A, "home")
    expect(try! KeyMap.press(name: "end", modifiers: []).usage == 0x4D, "end")
    expect(try! KeyMap.press(name: "pageup", modifiers: []).usage == 0x4B, "pageup")
    expect(try! KeyMap.press(name: "pagedown", modifiers: []).usage == 0x4E, "pagedown")
    expect(try! KeyMap.press(name: "f1", modifiers: []).usage == 0x3A, "f1")
    expect(try! KeyMap.press(name: "F12", modifiers: []).usage == 0x45, "f12")
    let cmdA = try! KeyMap.press(name: "a", modifiers: ["cmd", "shift", "cmd"])
    expect(cmdA == KeyPress(usage: 0x04, modifiers: [KeyMap.leftCommand, KeyMap.leftShift]), "cmd+shift+a, deduped")
    expect(try! KeyMap.press(name: "A", modifiers: ["ctrl"]).modifiers == [KeyMap.leftControl, KeyMap.leftShift], "A adds shift")
    expect(try! KeyMap.press(name: "x", modifiers: ["alt"]).modifiers == [KeyMap.leftAlt], "alt")
    expect((try? KeyMap.press(name: "f13", modifiers: [])) == nil, "f13 unknown")
    expect((try? KeyMap.press(name: "a", modifiers: ["hyper"])) == nil, "unknown modifier")
    guard case .success(let r) = parse(#"{"op":"key","udid":"U","name":"enter","modifiers":"cmd+shift"}"#), case let .key(_, kp) = r.op else {
        return expect(false, "key op")
    }
    expect(kp.modifiers == [KeyMap.leftCommand, KeyMap.leftShift], "modifiers as a + string")
    guard case .success(let r2) = parse(#"{"op":"key","udid":"U","usage":40}"#), case let .key(_, kp2) = r2.op else { return expect(false, "usage") }
    expect(kp2.usage == 40, "raw usage")
    expect(code(parse(#"{"op":"key","udid":"U","usage":1.5}"#)) == .badRequest, "fractional usage")
}

// MARK: websocket

test("websocket accept key (RFC 6455 example)") {
    expect(WebSocket.acceptKey("dGhlIHNhbXBsZSBub25jZQ==") == "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=", "accept key")
}

test("websocket frames: masked client text, lengths, partial reads") {
    let payload = Data(#"{"op":"keyframe"}"#.utf8)
    let mask: [UInt8] = [1, 2, 3, 4]
    var f = Data([0x81, 0x80 | UInt8(payload.count)] + mask)
    f.append(contentsOf: payload.enumerated().map { $0.element ^ mask[$0.offset & 3] })
    var partial = f.prefix(5)
    expect((try? WebSocket.parse(&partial)) ?? nil == nil, "needs more bytes")
    var buf = f + Data([0x81])
    let m = try! WebSocket.parse(&buf)
    expect(m?.fin == true && m?.opcode == 1 && m?.payload == payload, "decoded")
    expect(buf == Data([0x81]), "consumed exactly one frame")
    var unmasked = Data([0x81, 0x01, 0x41])
    expect((try? WebSocket.parse(&unmasked)) == nil, "unmasked client frame refused")
    let big = WebSocket.frame(.binary, Data(count: 70000))
    expect(big[0] == 0x82 && big[1] == 127 && big.count == 70010, "64-bit length")
    let mid = WebSocket.frame(.text, Data(count: 300))
    expect(mid[1] == 126 && mid[2] == 1 && mid[3] == 44, "16-bit length")
}

test("frame packet header") {
    let p = framePacket(type: 1, timestampMicros: 0x0102030405060708, payload: Data([0xFF, 0xD8]))
    expect(Array(p) == [1, 1, 2, 3, 4, 5, 6, 7, 8, 0xFF, 0xD8], "type, big-endian µs, payload")
}

// MARK: stream config and geometry

test("stream query parsing") {
    let c = try! StreamConfig.parse(udid: "U", query: ["format": "jpeg", "max_width": "1200", "fps": "30"])
    expect(c.maxWidth == 1200 && c.fps == 30 && c.quality == 70 && c.format == .jpeg, "values and defaults")
    expect((try? StreamConfig.parse(udid: "U", query: ["fps": "0"])) == nil, "fps 0")
    expect((try? StreamConfig.parse(udid: "U", query: ["fps": "61"])) == nil, "fps 61")
    expect((try? StreamConfig.parse(udid: "U", query: ["format": "png"])) == nil, "png stream")
    expect((try? StreamConfig.parse(udid: "U", query: ["quality": "101"])) == nil, "quality 101")
}

test("geometry: orientation maps client points into the portrait framebuffer") {
    let p = Geometry(nativeW: 1206, nativeH: 2622, orientation: 1)
    expect(p.w == 1206 && p.h == 2622 && p.toNative(x: 10, y: 20) == (10, 20), "portrait")
    let u = Geometry(nativeW: 1206, nativeH: 2622, orientation: 2)
    expect(u.toNative(x: 0, y: 0) == (1206, 2622), "upside down")
    for o in [UInt32(3), 4] {
        let l = Geometry(nativeW: 1206, nativeH: 2622, orientation: o)
        expect(l.w == 2622 && l.h == 1206, "landscape \(o) swaps")
        // The four corners of the landscape screen land on the four corners of the framebuffer.
        let corners = [(0.0, 0.0), (2622.0, 0.0), (0.0, 1206.0), (2622.0, 1206.0)].map { l.toNative(x: $0.0, y: $0.1) }
        let set = Set(corners.map { "\(Int($0.0)),\(Int($0.1))" })
        expect(set == ["0,0", "1206,0", "0,2622", "1206,2622"], "landscape \(o) corners: \(set)")
    }
}

test("roles map to the spec's names") {
    expect(Service.role("AXButton", subrole: nil) == "button", "button")
    expect(Service.role("AXCheckBox", subrole: "AXSwitch") == "switch", "switch subrole")
    expect(Service.role("AXStaticText", subrole: nil) == "text", "text")
    expect(Service.role("AXTextField", subrole: "AXSecureTextField") == "textfield", "secure field")
    expect(Service.role("AXSomethingNew", subrole: nil) == "somethingnew", "fallback")
}

test("HTTP requests need a loopback Host, no foreign Origin and the launch token") {
    let tok = String(repeating: "a1", count: 32)
    let ok = ["host": "127.0.0.1:7790", "authorization": "Bearer " + tok]
    expect(admitHTTP(ok, token: tok) == nil, "token and loopback host")
    expect(admitHTTP(["host": "localhost", "authorization": "Bearer " + tok], token: tok) == nil, "localhost without port")
    expect(admitHTTP(ok.merging(["origin": "http://127.0.0.1:7790"]) { $1 }, token: tok) == nil, "same-host origin")
    expect(admitHTTP(["host": "127.0.0.1:7790"], token: tok) == 401, "no token")
    expect(admitHTTP(ok.merging(["authorization": "Bearer " + tok + "x"]) { $1 }, token: tok) == 401, "wrong token")
    expect(admitHTTP(ok.merging(["authorization": "Basic " + tok]) { $1 }, token: tok) == 401, "other scheme")
    expect(admitHTTP(ok.merging(["host": "sim.example.com:7790"]) { $1 }, token: tok) == 403, "other host name")
    expect(admitHTTP(ok.merging(["host": "127.0.0.1.example.com"]) { $1 }, token: tok) == 403, "loopback prefix")
    expect(admitHTTP(ok.merging(["host": "127.0.0.1:x"]) { $1 }, token: tok) == 403, "bad port")
    expect(admitHTTP(["authorization": "Bearer " + tok], token: tok) == 403, "no host")
    expect(admitHTTP(ok.merging(["origin": "http://example.com"]) { $1 }, token: tok) == 403, "other origin")
    expect(admitHTTP(ok.merging(["origin": "null"]) { $1 }, token: tok) == 403, "null origin")
}

test("launch token file: owner-only, long enough") {
    let dir = FileManager.default.temporaryDirectory.appendingPathComponent("rox-simd-token-\(getpid())")
    try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: dir) }
    let p = dir.appendingPathComponent("token").path
    let tok = String(repeating: "0f", count: 32)
    FileManager.default.createFile(atPath: p, contents: Data((tok + "\n").utf8), attributes: [.posixPermissions: 0o600])
    expect((try? LaunchToken.load(p)) == tok, "reads a 0600 token")
    chmod(p, 0o644)
    expect((try? LaunchToken.load(p)) == nil, "refuses a readable token")
    chmod(p, 0o600)
    FileManager.default.createFile(atPath: p, contents: Data("short".utf8), attributes: [.posixPermissions: 0o600])
    expect((try? LaunchToken.load(p)) == nil, "refuses a short token")
    expect((try? LaunchToken.load(dir.appendingPathComponent("none").path)) == nil, "missing file")
}

print("\(count) checks, \(failures) failed")
exit(failures == 0 ? 0 : 1)
