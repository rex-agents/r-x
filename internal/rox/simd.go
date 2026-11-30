package rox

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	roxsimd "github.com/rex-agents/r-x/tools/rox-simd"
)

// SimdLabel is the launchd label of rox-simd, the iOS Simulator helper that Xcode templates run.
const SimdLabel = "io.rox.simd"

// templateSimdScript builds rox-simd from the tar of its sources on stdin with the guest's Xcode,
// installs it in ~/.local/bin, and loads it as a launchd agent in the user's GUI (Aqua) session.
// $1 is the version, $2 the agent's plist (base64). The agent starts at every desktop sign-in; it
// also starts now if the user is signed in. rox-simd check's report ends the output.
const templateSimdScript = `set -eu
quiet() {
  log=$("$@" 2>&1) || { printf '%s\n' "$log" >&2; exit 1; }
}
src=$(mktemp -d /tmp/rox-simd.XXXXXX)
trap 'rm -rf "$src"' EXIT
tar -x -C "$src"
printf 'let roxSimdVersion = "%s"\n' "$1" > "$src/Version.swift"
target="$(uname -m)-apple-macos14.0"
quiet xcrun clang -c -fobjc-arc -O2 -target "$target" -o "$src/SimBridge.o" "$src/bridge/SimBridge.m"
quiet xcrun swiftc -O -target "$target" -import-objc-header "$src/bridge/SimBridge.h" "$src"/Sources/*.swift \
  "$src/Version.swift" "$src/SimBridge.o" -framework AppKit -o "$src/rox-simd"
mkdir -p "$HOME/.local/bin" "$HOME/Library/LaunchAgents" "$HOME/Library/Logs"
install -m 755 "$src/rox-simd" "$HOME/.local/bin/rox-simd"
plist="$HOME/Library/LaunchAgents/` + SimdLabel + `.plist"
printf '%s' "$2" | base64 -D > "$plist"
uid=$(id -u)
launchctl bootout "gui/$uid/` + SimdLabel + `" 2>/dev/null || true
if ! launchctl bootstrap "gui/$uid" "$plist" 2>/dev/null; then
  echo "rox-simd starts when $(id -un) signs in to the desktop"
fi
"$HOME/.local/bin/rox-simd" version
"$HOME/.local/bin/rox-simd" check || true
`

// SimdLaunchdPlist is rox-simd's launchd agent for a user whose home is home. It runs only in the
// GUI session, which the simulator's display and input need, and restarts if it exits.
func SimdLaunchdPlist(home string) string {
	bin := home + "/.local/bin/rox-simd"
	logPath := home + "/Library/Logs/rox-simd.log"
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>KeepAlive</key>
	<true/>
	<key>Label</key>
	<string>` + SimdLabel + `</string>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>ProgramArguments</key>
	<array>
`)
	fmt.Fprintf(&b, "\t\t<string>%s</string>\n\t\t<string>serve</string>\n", xmlEscape(bin))
	b.WriteString("\t</array>\n\t<key>RunAtLoad</key>\n\t<true/>\n")
	fmt.Fprintf(&b, "\t<key>StandardErrorPath</key>\n\t<string>%s</string>\n\t<key>StandardOutPath</key>\n\t<string>%s</string>\n", xmlEscape(logPath), xmlEscape(logPath))
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

// installSimd builds and starts rox-simd in an Xcode template, and returns its check report.
func installSimd(g *Guest, version string) (string, error) {
	home, err := guestRun(g, []string{"bash", "-c", `printf %s "$HOME"`}, "", 30*time.Second)
	if err != nil {
		return "", err
	}
	src, err := roxsimd.Tar()
	if err != nil {
		return "", err
	}
	plist := base64.StdEncoding.EncodeToString([]byte(SimdLaunchdPlist(strings.TrimSpace(home))))
	return guestRun(g, []string{"bash", "-c", templateSimdScript, "rox", simdVersion(version), plist}, string(src), 10*time.Minute)
}

// simdVersion is the version rox-simd reports: rox's, since rox ships its sources.
func simdVersion(version string) string {
	if version == "" {
		return "dev"
	}
	return version
}

// simdRunningCheck succeeds once rox-simd's socket is up after the user signs in.
const simdRunningCheck = `test -S "$HOME/.rox-simd/sock"`
