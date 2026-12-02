import Foundation

/// One key press: modifiers go down in order, the key goes down and up, the modifiers go up in reverse.
struct KeyPress: Equatable {
    let usage: UInt32
    let modifiers: [UInt32]
}

/// HID usages (keyboard page 0x07) for a US keyboard layout.
enum KeyMap {
    static let leftControl: UInt32 = 0xE0
    static let leftShift: UInt32 = 0xE1
    static let leftAlt: UInt32 = 0xE2
    static let leftCommand: UInt32 = 0xE3

    static let modifierNames: [String: UInt32] = [
        "cmd": leftCommand, "command": leftCommand, "meta": leftCommand,
        "shift": leftShift,
        "ctrl": leftControl, "control": leftControl,
        "alt": leftAlt, "option": leftAlt, "opt": leftAlt,
    ]

    static let names: [String: UInt32] = {
        var m: [String: UInt32] = [
            "enter": 0x28, "return": 0x28,
            "escape": 0x29, "esc": 0x29,
            "backspace": 0x2A, "delete": 0x2A,
            "tab": 0x2B,
            "space": 0x2C,
            "forwarddelete": 0x4C,
            "right": 0x4F, "left": 0x50, "down": 0x51, "up": 0x52,
            "arrowright": 0x4F, "arrowleft": 0x50, "arrowdown": 0x51, "arrowup": 0x52,
            "home": 0x4A, "end": 0x4D, "pageup": 0x4B, "pagedown": 0x4E,
        ]
        for i in 1...12 { m["f\(i)"] = 0x3A + UInt32(i - 1) }
        return m
    }()

    /// Characters a US layout types: usage and whether shift is held.
    static let characters: [Character: (usage: UInt32, shift: Bool)] = {
        var m: [Character: (UInt32, Bool)] = [:]
        let lower = Array("abcdefghijklmnopqrstuvwxyz")
        for (i, c) in lower.enumerated() {
            m[c] = (0x04 + UInt32(i), false)
            m[Character(c.uppercased())] = (0x04 + UInt32(i), true)
        }
        let digits = Array("1234567890"), shifted = Array("!@#$%^&*()")
        for i in 0..<10 {
            m[digits[i]] = (0x1E + UInt32(i), false)
            m[shifted[i]] = (0x1E + UInt32(i), true)
        }
        let pairs: [(Character, Character, UInt32)] = [
            ("-", "_", 0x2D), ("=", "+", 0x2E), ("[", "{", 0x2F), ("]", "}", 0x30), ("\\", "|", 0x31),
            (";", ":", 0x33), ("'", "\"", 0x34), ("`", "~", 0x35), (",", "<", 0x36), (".", ">", 0x37), ("/", "?", 0x38),
        ]
        for (plain, shift, usage) in pairs {
            m[plain] = (usage, false)
            m[shift] = (usage, true)
        }
        m["\n"] = (0x28, false)
        m["\r"] = (0x28, false)
        m["\t"] = (0x2B, false)
        m[" "] = (0x2C, false)
        return m
    }()

    static func modifiers(_ names: [String]) throws -> [UInt32] {
        var out: [UInt32] = []
        for n in names {
            guard let u = modifierNames[n.lowercased()] else {
                throw SimError(.badRequest, "Unknown modifier \(n). Use cmd, shift, ctrl or alt.")
            }
            if !out.contains(u) { out.append(u) }
        }
        return out
    }

    static func press(name: String, modifiers mods: [String]) throws -> KeyPress {
        let key = name.lowercased()
        if let u = names[key] { return KeyPress(usage: u, modifiers: try modifiers(mods)) }
        // A single character names its own key ("a", "A" is shift+a).
        if name.count == 1, let c = characters[Character(name)] {
            var m = try modifiers(mods)
            if c.shift && !m.contains(leftShift) { m.append(leftShift) }
            return KeyPress(usage: c.usage, modifiers: m)
        }
        throw SimError(.badRequest, "Unknown key \(name).")
    }

    static func press(usage: UInt32, modifiers mods: [String]) throws -> KeyPress {
        KeyPress(usage: usage, modifiers: try modifiers(mods))
    }

    /// The key presses that type `text`, or an error naming every character a US layout can't type.
    static func presses(for text: String) throws -> [KeyPress] {
        var out: [KeyPress] = []
        var bad: [Character] = []
        for ch in text {
            if let c = characters[ch] {
                out.append(KeyPress(usage: c.usage, modifiers: c.shift ? [leftShift] : []))
            } else if !bad.contains(ch) {
                bad.append(ch)
            }
        }
        if !bad.isEmpty {
            let list = bad.map { c -> String in
                let scalars = c.unicodeScalars.map { String(format: "U+%04X", $0.value) }.joined(separator: " ")
                return "\"\(c)\" (\(scalars))"
            }.joined(separator: ", ")
            throw SimError(.badRequest, "Can't type \(list) with a US keyboard layout. Nothing was typed.")
        }
        return out
    }
}
