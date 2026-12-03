import Foundation

/// `rox-simd watch`: a WebSocket client for the acceptance script. Connects to a stream for a while and
/// reports frames, fps, bytes per second and server-to-client delay; can save the last frame.
func watch(_ args: [String]) -> Never {
    guard let udid = flag(args, "--udid") else {
        FileHandle.standardError.write(Data("usage: rox-simd watch --udid UDID [--seconds 10] [--listen 127.0.0.1:7790] [--query 'format=jpeg&fps=30'] [--dump frame.jpg] [--record stream.h264] [--latency X,Y|key --trials N]\n".utf8))
        exit(64)
    }
    let seconds = Double(flag(args, "--seconds") ?? "10") ?? 10
    let listen = flag(args, "--listen") ?? "127.0.0.1:7790"
    let query = flag(args, "--query") ?? "format=jpeg&fps=30"
    guard let url = URL(string: "ws://\(listen)/devices/\(udid)/stream?\(query)") else { exit(64) }

    final class State {
        var frames = 0, bytes = 0, texts: [String] = []
        var delays: [Double] = []
        var last: Data?
        var all = Data()
        var first: Date?
        // --latency: the time a touch went out, and the touch-to-frame times measured so far.
        var probeSent: Double?
        var touchToFrame: [Double] = []
    }
    let st = State()
    let lock = NSLock()
    var request = URLRequest(url: url)
    do {
        request.setValue("Bearer " + (try LaunchToken.load()), forHTTPHeaderField: "Authorization")
    } catch {
        FileHandle.standardError.write(Data("rox-simd: \(error)\n".utf8))
        exit(1)
    }
    let task = URLSession.shared.webSocketTask(with: request)
    func receive() {
        task.receive { result in
            guard case .success(let msg) = result else { return }
            lock.lock()
            switch msg {
            case .data(let d) where d.count > 9:
                let now = Date().timeIntervalSince1970 * 1_000_000
                let ts = d[1..<9].reduce(UInt64(0)) { $0 << 8 | UInt64($1) }
                st.delays.append((now - Double(ts)) / 1000)
                st.frames += 1
                st.bytes += d.count
                st.last = d
                st.all.append(d.dropFirst(9))
                // The first frame captured after a probe touch is the screen's response to it.
                if let sent = st.probeSent, Double(ts) >= sent {
                    st.touchToFrame.append((now - sent) / 1000)
                    st.probeSent = nil
                }
                if st.first == nil { st.first = Date() }
            case .string(let s): st.texts.append(s)
            default: break
            }
            lock.unlock()
            receive()
        }
    }
    task.resume()
    receive()
    let start = Date()
    if flag(args, "--latency") == "key" {
        // Type "a" into whatever field has focus, then delete it; time the frame that shows the letter.
        let trials = Int(flag(args, "--trials") ?? "10") ?? 10
        func send(_ obj: [String: Any]) { task.send(.string(String(decoding: jsonData(obj), as: UTF8.self))) { _ in } }
        Thread.sleep(forTimeInterval: 1.5)
        for _ in 0..<trials {
            lock.lock()
            st.probeSent = Date().timeIntervalSince1970 * 1_000_000
            lock.unlock()
            send(["op": "key", "name": "a"])
            Thread.sleep(forTimeInterval: 0.7)
            send(["op": "key", "name": "backspace"])
            Thread.sleep(forTimeInterval: 0.8)
        }
    } else if let spec = flag(args, "--latency"), let comma = spec.firstIndex(of: ","), let x = Double(spec[..<comma]),
       let y = Double(spec[spec.index(after: comma)...]) {
        // Touch down at (x, y), wait for the response frame, then drag away and lift so nothing activates.
        let trials = Int(flag(args, "--trials") ?? "10") ?? 10
        func send(_ obj: [String: Any]) { task.send(.string(String(decoding: jsonData(obj), as: UTF8.self))) { _ in } }
        Thread.sleep(forTimeInterval: 1.5)
        for _ in 0..<trials {
            lock.lock()
            st.probeSent = Date().timeIntervalSince1970 * 1_000_000
            lock.unlock()
            send(["op": "touch", "phase": "down", "x": x, "y": y])
            Thread.sleep(forTimeInterval: 0.6)
            for i in 1...10 {
                send(["op": "touch", "phase": "move", "x": x, "y": y + Double(i) * 40])
                Thread.sleep(forTimeInterval: 0.02)
            }
            send(["op": "touch", "phase": "up", "x": x, "y": y + 400])
            Thread.sleep(forTimeInterval: 1.4)
        }
    } else {
        Thread.sleep(forTimeInterval: seconds)
    }
    task.cancel(with: .goingAway, reason: nil)
    lock.lock()
    defer { lock.unlock() }
    let elapsed = Date().timeIntervalSince(start)
    let sorted = st.delays.sorted()
    func pct(_ p: Double) -> Double { sorted.isEmpty ? 0 : sorted[min(sorted.count - 1, Int(Double(sorted.count) * p))] }
    var report: [String: Any] = [
        "seconds": elapsed, "frames": st.frames, "fps": Double(st.frames) / elapsed, "bytes": st.bytes,
        "bytes_per_s": Double(st.bytes) / elapsed, "delay_ms_p50": pct(0.5), "delay_ms_p95": pct(0.95),
        "messages": st.texts,
    ]
    if !st.touchToFrame.isEmpty {
        let t = st.touchToFrame.sorted()
        report["touch_to_frame_ms"] = ["n": t.count, "min": t[0], "p50": t[t.count / 2], "max": t[t.count - 1]]
    }
    FileHandle.standardOutput.write(jsonData(report) + Data("\n".utf8))
    if let path = flag(args, "--record") { try? st.all.write(to: URL(fileURLWithPath: path)) }
    if let path = flag(args, "--dump"), let d = st.last {
        try? d.dropFirst(9).write(to: URL(fileURLWithPath: path))
    }
    exit(st.frames > 0 ? 0 : 1)
}
