import Foundation

/// A blocking socket with a read buffer. One per connection, used from that connection's threads.
final class Conn {
    let fd: Int32
    private var buf = Data()
    private let writeLock = NSLock()
    private var closed = false

    init(fd: Int32) {
        self.fd = fd
        var on: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, socklen_t(MemoryLayout<Int32>.size))
    }

    deinit { close() }

    func close() {
        writeLock.lock()
        defer { writeLock.unlock() }
        if !closed {
            closed = true
            Darwin.shutdown(fd, SHUT_RDWR)
            Darwin.close(fd)
        }
    }

    private func fill() -> Bool {
        var chunk = [UInt8](repeating: 0, count: 65536)
        let n = recv(fd, &chunk, chunk.count, 0)
        if n <= 0 { return false }
        buf.append(chunk, count: n)
        return true
    }

    /// The next line without its newline, or nil at EOF. Lines over `limit` bytes end the connection.
    func readLine(limit: Int = 1 << 20) -> Data? {
        while true {
            if let i = buf.firstIndex(of: 0x0A) {
                var line = Data(buf[buf.startIndex..<i])
                buf.removeSubrange(buf.startIndex...i)
                if line.last == 0x0D { line.removeLast() }
                return line
            }
            if buf.count > limit || !fill() { return nil }
        }
    }

    /// Reads HTTP headers up to the blank line.
    func readHead(limit: Int = 16384) -> String? {
        let sep = Data("\r\n\r\n".utf8)
        while true {
            if let r = buf.range(of: sep) {
                let head = String(decoding: buf[buf.startIndex..<r.lowerBound], as: UTF8.self)
                buf.removeSubrange(buf.startIndex..<r.upperBound)
                return head
            }
            if buf.count > limit || !fill() { return nil }
        }
    }

    func readWebSocket() throws -> (fin: Bool, opcode: UInt8, payload: Data)? {
        while true {
            if let m = try WebSocket.parse(&buf) { return m }
            if !fill() { return nil }
        }
    }

    @discardableResult
    func write(_ d: Data) -> Bool {
        writeLock.lock()
        defer { writeLock.unlock() }
        if closed { return false }
        return d.withUnsafeBytes { p -> Bool in
            var off = 0
            while off < p.count {
                let n = send(fd, p.baseAddress! + off, p.count - off, 0)
                if n <= 0 {
                    if n < 0 && errno == EINTR { continue }
                    return false
                }
                off += n
            }
            return true
        }
    }
}

enum Listener {
    /// Listens on a Unix socket with mode 0600 in a 0700 directory.
    static func unix(path: String) throws -> Int32 {
        let dir = (path as NSString).deletingLastPathComponent
        try FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        chmod(dir, 0o700)
        unlink(path)
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { throw SimError(.internalError, "socket: \(String(cString: strerror(errno)))") }
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        let bytes = Array(path.utf8)
        guard bytes.count < MemoryLayout.size(ofValue: addr.sun_path) else { throw SimError(.badRequest, "Socket path too long: \(path)") }
        withUnsafeMutableBytes(of: &addr.sun_path) { p in
            for (i, b) in bytes.enumerated() { p[i] = b }
        }
        let old = umask(0o077)
        let r = withUnsafePointer(to: &addr) { $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) } }
        umask(old)
        guard r == 0 else { throw SimError(.internalError, "bind \(path): \(String(cString: strerror(errno)))") }
        chmod(path, 0o600)
        guard listen(fd, 64) == 0 else { throw SimError(.internalError, "listen: \(String(cString: strerror(errno)))") }
        return fd
    }

    /// Listens on TCP. Only loopback addresses are allowed.
    static func tcp(_ spec: String) throws -> Int32 {
        guard let colon = spec.lastIndex(of: ":"), let port = UInt16(spec[spec.index(after: colon)...]) else {
            throw SimError(.badRequest, "--listen must be HOST:PORT, e.g. 127.0.0.1:7790.")
        }
        let host = String(spec[..<colon])
        guard host == "127.0.0.1" || host == "localhost" else {
            throw SimError(.badRequest, "rox-simd only listens on 127.0.0.1.")
        }
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { throw SimError(.internalError, "socket: \(String(cString: strerror(errno)))") }
        var on: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &on, socklen_t(MemoryLayout<Int32>.size))
        var addr = sockaddr_in()
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = port.bigEndian
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        let r = withUnsafePointer(to: &addr) { $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) } }
        guard r == 0 else { throw SimError(.internalError, "bind \(spec): \(String(cString: strerror(errno)))") }
        guard listen(fd, 64) == 0 else { throw SimError(.internalError, "listen: \(String(cString: strerror(errno)))") }
        return fd
    }

    static func acceptLoop(_ fd: Int32, name: String, handler: @escaping (Conn) -> Void) {
        let t = Thread {
            while true {
                let c = accept(fd, nil, nil)
                if c < 0 {
                    if errno == EINTR || errno == ECONNABORTED { continue }
                    log("accept on \(name) failed: \(String(cString: strerror(errno)))")
                    Thread.sleep(forTimeInterval: 0.5)
                    continue
                }
                let conn = Conn(fd: c)
                let ct = Thread { handler(conn) }
                ct.name = "rox-simd \(name) conn"
                ct.start()
            }
        }
        t.name = "rox-simd accept \(name)"
        t.start()
    }
}

func log(_ s: String) {
    let f = ISO8601DateFormatter()
    FileHandle.standardError.write(Data("\(f.string(from: Date())) rox-simd: \(s)\n".utf8))
}

final class Server {
    let service: Service
    /// The launch token every HTTP request and WebSocket must carry (LaunchToken).
    let token: String

    init(service: Service, token: String) {
        self.service = service
        self.token = token
    }

    // MARK: Unix socket: JSON lines

    func serveLines(_ c: Conn) {
        defer { c.close() }
        while let line = c.readLine() {
            if line.allSatisfy({ $0 == 0x20 || $0 == 0x09 }) { continue }
            let out: Data
            do {
                let req = try Request.parse(line)
                out = responseLine(id: req.id, result: service.handle(req.op))
            } catch let e as SimError {
                let id = (try? JSONSerialization.jsonObject(with: line) as? [String: Any])?["id"]
                out = responseLine(id: id, result: .failure(e))
            } catch {
                out = responseLine(id: nil, result: .failure(SimError(.internalError, error.localizedDescription)))
            }
            if !c.write(out) { return }
        }
    }

    // MARK: HTTP and WebSocket

    func serveHTTP(_ c: Conn) {
        defer { c.close() }
        guard let head = c.readHead() else { return }
        var lines = head.components(separatedBy: "\r\n")
        let reqLine = lines.removeFirst().split(separator: " ")
        guard reqLine.count >= 2 else { return respond(c, 400, text: "bad request") }
        var headers: [String: String] = [:]
        for l in lines {
            guard let i = l.firstIndex(of: ":") else { continue }
            headers[l[..<i].lowercased()] = l[l.index(after: i)...].trimmingCharacters(in: .whitespaces)
        }
        if let status = admitHTTP(headers, token: token) {
            return respond(c, status, text: status == 401 ? "unauthorized" : "forbidden")
        }
        let method = String(reqLine[0])
        let comps = URLComponents(string: String(reqLine[1]))
        let path = comps?.path ?? "/"
        var query: [String: String] = [:]
        for q in comps?.queryItems ?? [] { query[q.name] = q.value ?? "" }
        guard method == "GET" || method == "HEAD" else { return respond(c, 405, text: "only GET") }
        let parts = path.split(separator: "/").map(String.init)

        switch parts.count {
        case 1 where parts[0] == "devices":
            return respondJSON(c, service.handle(.devices))
        case 1 where parts[0] == "stats":
            return respondJSON(c, .success(["streams": service.hub.stats()]))
        case 1 where parts[0] == "check":
            return respondJSON(c, .success(service.check()))
        case 3 where parts[0] == "devices" && parts[2] == "screenshot":
            let raw = query["format"] ?? "png"
            guard let format = ScreenshotFormat(rawValue: raw == "jpg" ? "jpeg" : raw) else {
                return respondJSON(c, .failure(SimError(.badRequest, "format must be png or jpeg.")))
            }
            do {
                let (data, _) = try service.screenshotData(parts[1], format: format)
                return respond(c, 200, type: format == .png ? "image/png" : "image/jpeg", body: data)
            } catch let e as SimError {
                return respondJSON(c, .failure(e))
            } catch {
                return respondJSON(c, .failure(SimError(.internalError, error.localizedDescription)))
            }
        case 3 where parts[0] == "devices" && parts[2] == "stream":
            guard headers["upgrade"]?.lowercased() == "websocket", let key = headers["sec-websocket-key"] else {
                return respond(c, 426, text: "WebSocket upgrade required")
            }
            return serveStream(c, udid: parts[1], key: key, query: query)
        default:
            return respond(c, 404, text: "not found")
        }
    }

    private func respond(_ c: Conn, _ status: Int, type: String = "text/plain; charset=utf-8", body: Data) {
        let reason = [200: "OK", 400: "Bad Request", 401: "Unauthorized", 403: "Forbidden", 404: "Not Found", 405: "Method Not Allowed", 409: "Conflict", 426: "Upgrade Required",
                      500: "Internal Server Error", 501: "Not Implemented", 503: "Service Unavailable", 504: "Gateway Timeout"][status] ?? "Error"
        var head = "HTTP/1.1 \(status) \(reason)\r\nContent-Type: \(type)\r\nContent-Length: \(body.count)\r\n"
        head += "Cache-Control: no-store\r\nConnection: close\r\n\r\n"
        c.write(Data(head.utf8) + body)
    }

    private func respond(_ c: Conn, _ status: Int, text: String) {
        respond(c, status, body: Data((text + "\n").utf8))
    }

    private func respondJSON(_ c: Conn, _ r: Result<[String: Any], SimError>) {
        var status = 200
        if case .failure(let e) = r {
            switch e.code {
            case .notFound: status = 404
            case .badRequest: status = 400
            case .notBooted, .booting: status = 409
            case .unsupported: status = 501
            case .timeout: status = 504
            case .internalError: status = 500
            }
        }
        respond(c, status, type: "application/json", body: responseLine(id: nil, result: r))
    }

    private func serveStream(_ c: Conn, udid rawUDID: String, key: String, query: [String: String]) {
        let hs = "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: \(WebSocket.acceptKey(key))\r\n\r\n"
        guard c.write(Data(hs.utf8)) else { return }
        func sendText(_ obj: [String: Any]) { c.write(WebSocket.frame(.text, jsonData(obj))) }
        func fail(_ e: SimError) {
            sendText(["type": "error", "code": e.code.rawValue, "message": e.message])
            c.write(WebSocket.frame(.close, Data([0x03, 0xE8])))
        }

        let udid: String
        let encoder: Encoder
        let viewer = ViewerQueue()
        do {
            udid = try service.requireBooted(service.resolve(rawUDID))
            encoder = try service.hub.join(StreamConfig.parse(udid: udid, query: query), viewer)
        } catch let e as SimError {
            return fail(e)
        } catch {
            return fail(SimError(.internalError, error.localizedDescription))
        }
        defer {
            viewer.close()
            encoder.remove(viewer)
        }

        // Sender: control messages in order, then the newest frame. A slow socket just skips frames.
        let sender = Thread {
            while let item = viewer.next() {
                let ok: Bool
                switch item {
                case .text(let d): ok = c.write(WebSocket.frame(.text, d))
                case .frame(let d): ok = c.write(WebSocket.frame(.binary, d))
                }
                if !ok {
                    c.close()
                    return
                }
            }
        }
        sender.name = "rox-simd ws sender"
        sender.qualityOfService = .userInteractive
        sender.start()

        let input = InputQueue(service: service, udid: udid) { obj in sendText(obj) }
        var fragments = Data()
        var fragOpcode: UInt8 = 0
        while true {
            let msg: (fin: Bool, opcode: UInt8, payload: Data)?
            do {
                msg = try c.readWebSocket()
            } catch {
                c.write(WebSocket.frame(.close, Data([0x03, 0xEA])))
                return
            }
            guard let m = msg else { return }
            switch m.opcode {
            case 0x8:
                c.write(WebSocket.frame(.close, m.payload.prefix(2)))
                return
            case 0x9: c.write(WebSocket.frame(.pong, m.payload))
            case 0xA: break
            case 0x0, 0x1, 0x2:
                if m.opcode != 0 { fragOpcode = m.opcode; fragments = Data() }
                fragments.append(m.payload)
                if fragments.count > 1 << 20 { return }
                if m.fin && fragOpcode == 0x1 {
                    input.submit(fragments, encoder: encoder)
                    fragments = Data()
                }
            default: return
            }
        }
    }
}

/// Runs a viewer's input in order on its own queue, coalescing touch moves so SimulatorKit's ~16 ms
/// move limit never silently drops the last one.
final class InputQueue {
    private let service: Service
    private let udid: String
    private let reply: ([String: Any]) -> Void
    private let queue: DispatchQueue
    private var pendingMove: (Double, Double)?
    private var lastSent = Date.distantPast
    private var flushScheduled = false
    private static let moveInterval = 0.017

    init(service: Service, udid: String, reply: @escaping ([String: Any]) -> Void) {
        self.service = service
        self.udid = udid
        self.reply = reply
        queue = DispatchQueue(label: "rox-simd.input.\(udid)", qos: .userInteractive)
    }

    func submit(_ data: Data, encoder: Encoder) {
        let req: Request
        do {
            req = try Request.parse(data, udid: udid)
        } catch let e as SimError {
            let id = (try? JSONSerialization.jsonObject(with: data) as? [String: Any])?["id"]
            var m: [String: Any] = ["type": "error", "code": e.code.rawValue, "message": e.message]
            if let id = id { m["id"] = id }
            return reply(m)
        } catch { return }
        if case .keyframe = req.op {
            encoder.requestKeyframe()
            return
        }
        queue.async { self.run(req) }
    }

    private func run(_ req: Request) {
        if case let .touch(_, phase, x, y) = req.op {
            switch phase {
            case .move:
                pendingMove = (x, y)
                flushMove()
                return
            case .down, .up:
                pendingMove = nil
            }
            do {
                _ = try service.touch(udid, phase: phase, x: x, y: y)
                lastSent = Date()
                if let id = req.id { reply(["type": "result", "id": id, "ok": true]) }
            } catch let e as SimError {
                var m: [String: Any] = ["type": "error", "code": e.code.rawValue, "message": e.message]
                if let id = req.id { m["id"] = id }
                reply(m)
            } catch {}
            return
        }
        let r = service.handle(req.op)
        switch r {
        case .success(let fields):
            if let id = req.id {
                var m = fields
                m["type"] = "result"
                m["id"] = id
                m["ok"] = true
                reply(m)
            }
        case .failure(let e):
            var m: [String: Any] = ["type": "error", "code": e.code.rawValue, "message": e.message]
            if let id = req.id { m["id"] = id }
            reply(m)
        }
    }

    private func flushMove() {
        guard let (x, y) = pendingMove else { return }
        let wait = lastSent.addingTimeInterval(InputQueue.moveInterval).timeIntervalSinceNow
        if wait > 0 {
            if !flushScheduled {
                flushScheduled = true
                queue.asyncAfter(deadline: .now() + wait) {
                    self.flushScheduled = false
                    self.flushMove()
                }
            }
            return
        }
        let sent: Bool
        do {
            sent = try service.touch(udid, phase: .move, x: x, y: y)
        } catch let e as SimError {
            pendingMove = nil
            return reply(["type": "error", "code": e.code.rawValue, "message": e.message])
        } catch {
            pendingMove = nil
            return
        }
        if sent {
            pendingMove = nil
            lastSent = Date()
        } else if !flushScheduled {
            // Coalesced by SimulatorKit: try again shortly.
            flushScheduled = true
            queue.asyncAfter(deadline: .now() + 0.008) {
                self.flushScheduled = false
                self.flushMove()
            }
        }
    }
}
