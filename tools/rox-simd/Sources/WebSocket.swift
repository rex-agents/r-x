import CommonCrypto
import Foundation

/// RFC 6455, the parts a server needs: the handshake key, reading masked client frames, writing frames.
enum WebSocket {
    static func acceptKey(_ key: String) -> String {
        let s = key.trimmingCharacters(in: .whitespaces) + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
        var digest = [UInt8](repeating: 0, count: Int(CC_SHA1_DIGEST_LENGTH))
        let bytes = Array(s.utf8)
        CC_SHA1(bytes, CC_LONG(bytes.count), &digest)
        return Data(digest).base64EncodedString()
    }

    enum Opcode: UInt8 {
        case continuation = 0, text = 1, binary = 2, close = 8, ping = 9, pong = 10
    }

    static func frame(_ opcode: Opcode, _ payload: Data) -> Data {
        var d = Data(capacity: payload.count + 10)
        d.append(0x80 | opcode.rawValue)
        let n = payload.count
        if n < 126 {
            d.append(UInt8(n))
        } else if n <= 0xFFFF {
            d.append(126)
            d.append(UInt8(n >> 8))
            d.append(UInt8(n & 0xFF))
        } else {
            d.append(127)
            for i in (0..<8).reversed() { d.append(UInt8((UInt64(n) >> (UInt64(i) * 8)) & 0xFF)) }
        }
        d.append(payload)
        return d
    }

    struct Message {
        let opcode: Opcode
        let payload: Data
    }

    enum ParseError: Error {
        case protocolError(String)
    }

    /// Parses one frame from the front of `buf`. Returns nil if more bytes are needed.
    /// Client frames must be masked; messages over `limit` bytes are refused.
    static func parse(_ buf: inout Data, limit: Int = 1 << 20) throws -> (fin: Bool, opcode: UInt8, payload: Data)? {
        let b = [UInt8](buf.prefix(14))
        guard b.count >= 2 else { return nil }
        let fin = b[0] & 0x80 != 0
        let opcode = b[0] & 0x0F
        let masked = b[1] & 0x80 != 0
        var len = Int(b[1] & 0x7F)
        var off = 2
        if len == 126 {
            guard b.count >= 4 else { return nil }
            len = Int(b[2]) << 8 | Int(b[3])
            off = 4
        } else if len == 127 {
            guard b.count >= 10 else { return nil }
            var l: UInt64 = 0
            for i in 2..<10 { l = l << 8 | UInt64(b[i]) }
            guard l <= UInt64(limit) else { throw ParseError.protocolError("frame too large") }
            len = Int(l)
            off = 10
        }
        guard len <= limit else { throw ParseError.protocolError("frame too large") }
        guard masked else { throw ParseError.protocolError("client frames must be masked") }
        guard b.count >= off + 4 else { return nil }
        let mask = Array(b[off..<off + 4])
        off += 4
        guard buf.count >= off + len else { return nil }
        let start = buf.startIndex
        var payload = Data(buf[(start + off)..<(start + off + len)])
        payload.withUnsafeMutableBytes { p in
            let u = p.bindMemory(to: UInt8.self)
            for i in 0..<u.count { u[i] ^= mask[i & 3] }
        }
        buf.removeFirst(off + len)
        return (fin, opcode, payload)
    }
}
