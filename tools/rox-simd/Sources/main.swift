import Foundation

let usage = """
    usage:
      rox-simd serve [--listen 127.0.0.1:7790] [--socket ~/.rox-simd/sock]
                     # HTTP needs the launch token in ~/.rox-simd/token, or $ROX_SIMD_TOKEN_FILE
      rox-simd check [--json]
      rox-simd version
      rox-simd call '{"op":"devices"}'      # one request over the Unix socket, for scripts
      rox-simd watch --udid UDID [--seconds 10] [--query 'format=jpeg&fps=30'] [--dump frame.jpg]

    """

func flag(_ args: [String], _ name: String) -> String? {
    guard let i = args.firstIndex(of: name), i + 1 < args.count else { return nil }
    return args[i + 1]
}

func serve(_ args: [String]) -> Never {
    signal(SIGPIPE, SIG_IGN)
    let listen = flag(args, "--listen") ?? "127.0.0.1:7790"
    let sockPath = (flag(args, "--socket") ?? stateDir().appendingPathComponent("sock").path) as NSString
    let token: String
    do {
        token = try LaunchToken.load()
    } catch {
        log("\(error)")
        exit(1)
    }
    let service = Service(stateDir: stateDir())
    let server = Server(service: service, token: token)
    do {
        let unixFD = try Listener.unix(path: sockPath.expandingTildeInPath)
        let tcpFD = try Listener.tcp(listen)
        Listener.acceptLoop(unixFD, name: "unix") { server.serveLines($0) }
        Listener.acceptLoop(tcpFD, name: "tcp") { server.serveHTTP($0) }
    } catch {
        log("\(error)")
        exit(1)
    }
    if service.bridge == nil {
        log("private simulator APIs unavailable; lifecycle ops still work. `rox-simd check` says why.")
    }
    log("\(roxSimdVersion) serving on \(sockPath.expandingTildeInPath) and http://\(listen) (Xcode \(service.xcodeVersion()))")
    let path = sockPath.expandingTildeInPath
    var st = stat()
    let ourInode = stat(path, &st) == 0 ? st.st_ino : 0
    for sig in [SIGTERM, SIGINT] {
        signal(sig, SIG_IGN)
        let src = DispatchSource.makeSignalSource(signal: sig, queue: .main)
        src.setEventHandler {
            // Remove the socket only if it's still ours: a new server may already have replaced it.
            var now = stat()
            if stat(path, &now) == 0 && now.st_ino == ourInode { unlink(path) }
            exit(0)
        }
        src.resume()
        signalSources.append(src)
    }
    // The main run loop itself must run, not just the main queue (so not dispatchMain()): the accessibility
    // translator gets app-switch updates through it, and without them it keeps answering for the first app.
    while true { CFRunLoopRun() }
}

var signalSources: [DispatchSourceSignal] = []

func check(_ args: [String]) -> Never {
    let service = Service(stateDir: stateDir())
    let report = service.check()
    if args.contains("--json") {
        FileHandle.standardOutput.write(jsonData(report) + Data("\n".utf8))
    } else {
        print("rox-simd \(roxSimdVersion), Xcode \(report["xcode"] ?? "?"), macOS \(report["macos"] ?? "?")")
        print("developer dir: \(report["developer_dir"] ?? "?")")
        let gui = report["gui_session"] as? Bool ?? false
        print(String(format: "%-12@ %@", "gui-session" as NSString, gui ? "ok" : "missing: frames and input need the user's GUI (autologin) session"))
        for f in report["features"] as? [[String: Any]] ?? [] {
            let ok = f["ok"] as? Bool ?? false
            print(String(format: "%-12@ %@  %@", (f["feature"] as? String ?? "") as NSString, ok ? "ok" : "unsupported", (f["detail"] as? String ?? "") as NSString))
        }
    }
    let allOK = (report["features"] as? [[String: Any]] ?? []).allSatisfy { $0["ok"] as? Bool ?? false }
    exit(allOK ? 0 : 2)
}

/// Sends one request line to a running server and prints the response.
func call(_ args: [String]) -> Never {
    guard let body = args.first(where: { $0.hasPrefix("{") }) else {
        FileHandle.standardError.write(Data(usage.utf8))
        exit(64)
    }
    let path = (flag(args, "--socket") ?? stateDir().appendingPathComponent("sock").path as String) as NSString
    let fd = socket(AF_UNIX, SOCK_STREAM, 0)
    var addr = sockaddr_un()
    addr.sun_family = sa_family_t(AF_UNIX)
    let bytes = Array(path.expandingTildeInPath.utf8)
    withUnsafeMutableBytes(of: &addr.sun_path) { p in
        for (i, b) in bytes.prefix(p.count - 1).enumerated() { p[i] = b }
    }
    let r = withUnsafePointer(to: &addr) { $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) } }
    guard r == 0 else {
        FileHandle.standardError.write(Data("rox-simd: can't connect to \(path): \(String(cString: strerror(errno))). Is `rox-simd serve` running?\n".utf8))
        exit(1)
    }
    let c = Conn(fd: fd)
    c.write(Data((body + "\n").utf8))
    guard let line = c.readLine(limit: 64 << 20) else { exit(1) }
    FileHandle.standardOutput.write(line + Data("\n".utf8))
    let ok = (try? JSONSerialization.jsonObject(with: line) as? [String: Any])?["ok"] as? Bool ?? false
    exit(ok ? 0 : 1)
}

let argv = Array(CommandLine.arguments.dropFirst())
switch argv.first {
case "serve": serve(Array(argv.dropFirst()))
case "check": check(Array(argv.dropFirst()))
case "call": call(Array(argv.dropFirst()))
case "watch": watch(Array(argv.dropFirst()))
case "version", "--version", "-v":
    print("rox-simd \(roxSimdVersion)")
case "help", "--help", "-h":
    print(usage, terminator: "")
default:
    FileHandle.standardError.write(Data(usage.utf8))
    exit(64)
}
