import Foundation

/// Runs `xcrun simctl`. Device lifecycle only ever goes through here (public simctl).
enum Simctl {
    struct Output {
        let status: Int32
        let stdout: Data
        let stderr: String
        var text: String { String(decoding: stdout, as: UTF8.self) }
    }

    static var developerDir: String = {
        if let d = ProcessInfo.processInfo.environment["DEVELOPER_DIR"], !d.isEmpty { return d }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/xcode-select")
        p.arguments = ["-p"]
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = FileHandle.nullDevice
        do {
            try p.run()
            p.waitUntilExit()
        } catch {
            return "/Applications/Xcode.app/Contents/Developer"
        }
        return String(decoding: pipe.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }()

    /// Runs simctl with a deadline. On timeout the process (and its children) get SIGTERM, then SIGKILL.
    static func run(_ args: [String], timeout: TimeInterval = 120) throws -> Output {
        let p = Process()
        // simctl itself rather than xcrun: saves a process start, and SIGTERM reaches simctl.
        p.executableURL = URL(fileURLWithPath: developerDir + "/usr/bin/simctl")
        if !FileManager.default.isExecutableFile(atPath: p.executableURL!.path) {
            p.executableURL = URL(fileURLWithPath: "/usr/bin/xcrun")
            p.arguments = ["simctl"] + args
        } else {
            p.arguments = args
        }
        var env = ProcessInfo.processInfo.environment
        env["DEVELOPER_DIR"] = developerDir
        p.environment = env
        let out = Pipe(), err = Pipe()
        p.standardOutput = out
        p.standardError = err
        p.standardInput = FileHandle.nullDevice
        var outData = Data(), errData = Data()
        let group = DispatchGroup()
        group.enter()
        DispatchQueue.global().async {
            outData = out.fileHandleForReading.readDataToEndOfFile()
            group.leave()
        }
        group.enter()
        DispatchQueue.global().async {
            errData = err.fileHandleForReading.readDataToEndOfFile()
            group.leave()
        }
        do {
            try p.run()
        } catch {
            throw SimError(.internalError, "Couldn't run simctl: \(error.localizedDescription)")
        }
        let done = DispatchSemaphore(value: 0)
        p.terminationHandler = { _ in done.signal() }
        if done.wait(timeout: .now() + timeout) == .timedOut {
            p.terminate()
            if done.wait(timeout: .now() + 3) == .timedOut { kill(p.processIdentifier, SIGKILL) }
            _ = group.wait(timeout: .now() + 2)
            throw SimError(.timeout, "simctl \(args.first ?? "") didn't finish within \(Int(timeout)) s.")
        }
        _ = group.wait(timeout: .now() + 5)
        return Output(status: p.terminationStatus, stdout: outData, stderr: String(decoding: errData, as: UTF8.self))
    }

    /// Runs simctl and throws its stderr when it fails.
    @discardableResult
    static func check(_ args: [String], timeout: TimeInterval = 120) throws -> Output {
        let o = try run(args, timeout: timeout)
        if o.status != 0 {
            let msg = o.stderr.split(separator: "\n").filter { !$0.contains("IOServiceMatching") }.joined(separator: " ")
            throw SimError(.internalError, "simctl \(args.first ?? "") failed: \(msg.isEmpty ? "exit status \(o.status)" : msg)")
        }
        return o
    }
}
