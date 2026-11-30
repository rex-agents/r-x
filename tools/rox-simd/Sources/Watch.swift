import Foundation

/// `rox-simd watch`: a WebSocket client for the acceptance script. Connects to a stream for a while and
/// reports frames, fps, bytes per second and server-to-client delay; can save the last frame.
func watch(_ args: [String]) -> Never {
    guard let udid = flag(args, "--udid") else {
        FileHandle.standardError.write(Data("usage: rox-simd watch --udid UDID [--seconds 10] [--listen 127.0.0.1:7790] [--query 'format=jpeg&fps=30'] [--dump frame.jpg] [--record stream.h264]\n".utf8))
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
    }
    let st = State()
    let lock = NSLock()
    let task = URLSession.shared.webSocketTask(with: url)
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
    Thread.sleep(forTimeInterval: seconds)
    task.cancel(with: .goingAway, reason: nil)
    lock.lock()
    defer { lock.unlock() }
    let elapsed = Date().timeIntervalSince(start)
    let sorted = st.delays.sorted()
    func pct(_ p: Double) -> Double { sorted.isEmpty ? 0 : sorted[min(sorted.count - 1, Int(Double(sorted.count) * p))] }
    let report: [String: Any] = [
        "seconds": elapsed, "frames": st.frames, "fps": Double(st.frames) / elapsed, "bytes": st.bytes,
        "bytes_per_s": Double(st.bytes) / elapsed, "delay_ms_p50": pct(0.5), "delay_ms_p95": pct(0.95),
        "messages": st.texts,
    ]
    FileHandle.standardOutput.write(jsonData(report) + Data("\n".utf8))
    if let path = flag(args, "--record") { try? st.all.write(to: URL(fileURLWithPath: path)) }
    if let path = flag(args, "--dump"), let d = st.last {
        try? d.dropFirst(9).write(to: URL(fileURLWithPath: path))
    }
    exit(st.frames > 0 ? 0 : 1)
}
