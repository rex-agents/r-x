import Foundation

/// The HTTP side's launch token. Whoever starts `rox-simd serve` (rox's launchd agent, or rux)
/// writes a fresh random token to ~/.rox-simd/token (mode 0600) first, or names another file in
/// ROX_SIMD_TOKEN_FILE. Every HTTP request and WebSocket must carry it as
/// `Authorization: Bearer TOKEN`; the Unix socket needs none (it's 0600 in a 0700 directory).
enum LaunchToken {
    static let minLength = 32

    static func path() -> String {
        if let p = ProcessInfo.processInfo.environment["ROX_SIMD_TOKEN_FILE"], !p.isEmpty {
            return (p as NSString).expandingTildeInPath
        }
        return stateDir().appendingPathComponent("token").path
    }

    /// Reads the token. It must be at least minLength characters, in a file only its owner can read.
    static func load(_ path: String = path()) throws -> String {
        var st = stat()
        guard stat(path, &st) == 0 else {
            throw SimError(.badRequest, "no launch token at \(path): start rox-simd through its launchd agent (rox template macos --xcode), or write a random token there (mode 0600) first.")
        }
        guard st.st_mode & 0o077 == 0, st.st_uid == getuid() else {
            throw SimError(.badRequest, "\(path) must belong to this user with mode 0600.")
        }
        guard let d = FileManager.default.contents(atPath: path) else {
            throw SimError(.badRequest, "can't read \(path).")
        }
        let t = String(decoding: d, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
        guard t.utf8.count >= minLength, t.utf8.allSatisfy({ $0 > 0x20 && $0 < 0x7F }) else {
            throw SimError(.badRequest, "the launch token in \(path) must be at least \(minLength) printable characters.")
        }
        return t
    }
}

func stateDir() -> URL {
    FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent(".rox-simd")
}

/// Decides whether an HTTP request may use the server: nil when it may, else the status to answer.
/// headers are lower-cased names. The Host must be loopback (127.0.0.1 or localhost, any port), an
/// Origin, if any, must be that same host over http, and the launch token must match.
func admitHTTP(_ headers: [String: String], token: String) -> Int? {
    guard let host = headers["host"]?.lowercased(), loopbackHost(host) else { return 403 }
    if let origin = headers["origin"], origin.lowercased() != "http://" + host { return 403 }
    guard let auth = headers["authorization"], auth.hasPrefix("Bearer ") else { return 401 }
    return constantTimeEqual(String(auth.dropFirst(7)), token) ? nil : 401
}

/// 127.0.0.1 or localhost, with an optional numeric port.
func loopbackHost(_ host: String) -> Bool {
    var name = Substring(host)
    if let colon = host.lastIndex(of: ":") {
        let port = host[host.index(after: colon)...]
        guard !port.isEmpty, port.count <= 5, port.allSatisfy({ $0.isASCII && $0.isNumber }) else { return false }
        name = host[..<colon]
    }
    return name == "127.0.0.1" || name == "localhost"
}

func constantTimeEqual(_ a: String, _ b: String) -> Bool {
    let x = Array(a.utf8), y = Array(b.utf8)
    var diff = UInt8(x.count == y.count ? 0 : 1)
    for i in 0..<max(x.count, y.count) {
        diff |= (i < x.count ? x[i] : 0) ^ (i < y.count ? y[i] : 0)
    }
    return diff == 0
}
