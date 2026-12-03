package rox

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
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

// simdLaunchScript starts rox-simd with a fresh launch token: it writes 32 random bytes as hex to
// $1/.rox-simd/token (mode 0600, in a 0700 directory), then runs $2 serve. rox-simd requires that
// token on every HTTP request and WebSocket; clients on the same account read it from the file.
// launchd runs it at every start, so each launch has its own token.
const simdLaunchScript = `set -eu
umask 077
d="$1/.rox-simd"
mkdir -p "$d"
chmod 700 "$d"
t=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
[ ${#t} -eq 64 ]
printf '%s\n' "$t" > "$d/token.new"
mv -f "$d/token.new" "$d/token"
exec "$2" serve
`

// SimdLaunchdPlist is rox-simd's launchd agent for a user whose home is home. It runs only in the
// GUI session, which the simulator's display and input need, and restarts if it exits. Each start
// goes through simdLaunchScript, which gives the helper a new launch token.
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
	for _, arg := range []string{"/bin/sh", "-c", simdLaunchScript, "rox-simd", home, bin} {
		fmt.Fprintf(&b, "\t\t<string>%s</string>\n", xmlEscape(arg))
	}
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

// simdRunningCheck succeeds once rox-simd's socket and launch token are there after the user signs in.
const simdRunningCheck = `test -S "$HOME/.rox-simd/sock" && test -s "$HOME/.rox-simd/token"`

// InstallSimdLocal builds rox-simd from its embedded sources with this Mac's Xcode, installs it in
// ~/.local/bin and loads its launchd agent in the signed-in user's GUI session: what an Xcode
// template gets (installSimd), on the machine rox runs on. The ios-sim action uses it when the
// helper isn't running. It needs Xcode and a desktop session; it asks for no permissions (TCC).
// It returns rox-simd check's report.
func InstallSimdLocal(version string) (string, error) {
	if runtime.GOOS != "darwin" {
		return "", errors.New("rox-simd runs on macOS only")
	}
	if out, err := exec.Command("xcode-select", "-p").Output(); err != nil || strings.Contains(string(out), "CommandLineTools") {
		return "", errors.New("rox-simd needs Xcode with its iOS simulators: install Xcode from the App Store, open it once, then run sudo xcode-select -s /Applications/Xcode.app")
	}
	if err := exec.Command("launchctl", "print", fmt.Sprintf("gui/%d", os.Getuid())).Run(); err != nil {
		return "", errors.New("there's no desktop session for this user: the iOS Simulator needs one. Sign in to the Mac's desktop (screen sharing works) and try again")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	src, err := roxsimd.Tar()
	if err != nil {
		return "", err
	}
	plist := base64.StdEncoding.EncodeToString([]byte(SimdLaunchdPlist(home)))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", templateSimdScript, "rox", simdVersion(version), plist)
	cmd.Stdin = bytes.NewReader(src)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("building rox-simd failed: %v\n%s", err, strings.TrimSpace(out.String()))
	}
	return out.String(), nil
}
