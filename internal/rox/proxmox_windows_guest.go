package rox

// Running rox's own commands in a Windows guest. A Linux guest's sshd hands the command string
// to a POSIX shell, so rox POSIX-quotes argv (sys.Quote). Windows' OpenSSH hands it to the
// DefaultShell instead, which may be PowerShell, cmd or Git Bash, and each quotes differently.
// So rox sends every command as "powershell ... -EncodedCommand BASE64", which all three run
// the same way: base64 has no character any of them treats specially.

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"

	"github.com/rex-agents/r-x/internal/assets"
)

func isWindowsGuest(g *Guest) bool { return g != nil && g.OS == osWindows }

// psQuote is s as a single-quoted PowerShell string, in which only ' is special.
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// powershellEncoded is the command line that runs script in Windows PowerShell 5.1.
func powershellEncoded(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, v := range u {
		b[2*i], b[2*i+1] = byte(v), byte(v>>8)
	}
	return "powershell -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " + base64.StdEncoding.EncodeToString(b)
}

// windowsArgv is the PowerShell that runs argv as a program and exits with its status.
func windowsArgv(argv []string) string {
	if len(argv) == 1 && argv[0] == "true" {
		return "exit 0" // rox's reachability probe; Windows has no true.
	}
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = psQuote(a)
	}
	return "$ErrorActionPreference = 'Stop'; try { & " + strings.Join(quoted, " ") +
		"; exit $LASTEXITCODE } catch { [Console]::Error.WriteLine($_); exit 1 }"
}

// windowsCommand is remoteCommand's command string for a Windows guest.
func windowsCommand(argv []string) string { return powershellEncoded(windowsArgv(argv)) }

// windowsStdinScript runs the PowerShell script piped to it on stdin with args. The stub reads
// all of stdin first, so the script may be any length: a command line is limited to 32767 characters.
func windowsStdinScript(args ...string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = psQuote(a)
	}
	return powershellEncoded("$ErrorActionPreference = 'Stop'; $s = [Console]::In.ReadToEnd(); " +
		"& ([scriptblock]::Create($s)) " + strings.Join(quoted, " ") + "; exit $LASTEXITCODE")
}

// windowsStage is guestStage's argv and input for a Windows guest: bootstrap.ps1 on stdin.
func windowsStage(stage string, args []string) (string, string) {
	return windowsStdinScript(append([]string{stage}, args...)...), assets.BootstrapWindows()
}

// windowsProbe is what rox runs to check a guest's system: it prints Windows_NT.
const windowsProbe = "$env:OS"

var windowsPath = regexp.MustCompile(`^[A-Za-z]:/[^:*?"<>|]*$`)

// validGuestPaths checks the prepare stage's state and socket paths, which are absolute paths in
// the guest: /home/... for Unix, C:/Users/... (forward slashes) for Windows.
func validGuestPaths(g *Guest, paths []string) bool {
	if len(paths) != 2 {
		return false
	}
	for _, p := range paths {
		if isWindowsGuest(g) {
			if !windowsPath.MatchString(p) {
				return false
			}
		} else if !strings.HasPrefix(p, "/") || strings.Contains(p, ":") {
			return false
		}
	}
	return true
}

// checkWindowsOS is checkGuestOS's answer for a Windows guest's probe output.
func checkWindowsOS(g *Guest, system string) error {
	if strings.TrimSpace(system) != "Windows_NT" {
		return fmt.Errorf("%s expects Windows, but the guest reports %q", g.Backend, system)
	}
	return nil
}
