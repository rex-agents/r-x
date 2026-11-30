package rux

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWindowsArgQuotesForCommandLineToArgv(t *testing.T) {
	// The expectations are what syscall.EscapeArg returns on Windows.
	for in, want := range map[string]string{
		"plain":              "plain",
		"":                   `""`,
		"two words":          `"two words"`,
		`C:\Program Files\x`: `"C:\Program Files\x"`,
		`say "hi"`:           `"say \"hi\""`,
		`trail\ `:            `"trail\ "`,
		`ends with\`:         `"ends with\\"`,
		`back\"quote x`:      `"back\\\"quote x"`,
		`no\space`:           `no\space`,
	} {
		if got := windowsArg(in); got != want {
			t.Errorf("windowsArg(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestWindowsRunnerArgs(t *testing.T) {
	s, _, _ := testServer(t)
	m := &threadMeta{ID: "t1", Token: "tok", Repo: "github.com/a/b", Branch: "main", Effort: "high", Kind: "worker"}
	args, err := s.windowsRunnerArgs(m, "host.tail:7777")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(args, " ")
	for _, want := range []string{"runner --server ws://host.tail:7777/runner --thread t1 --token tok", "--repo github.com/a/b", "--branch main", "--effort high", "--role worker"} {
		if !strings.Contains(got, want) {
			t.Errorf("args %q lack %q", got, want)
		}
	}
	if strings.Contains(got, "$HOME") {
		t.Error("no POSIX shell expands $HOME in a Windows guest")
	}
	if _, err := s.windowsRunnerArgs(&threadMeta{ID: "t2", SharedGuest: true}, "h"); err == nil {
		t.Error("shared Windows guests aren't supported yet")
	}
}

func decodePowerShell(t *testing.T, argv []string) string {
	t.Helper()
	if argv[0] != "powershell" || argv[len(argv)-2] != "-EncodedCommand" {
		t.Fatalf("argv %v", argv)
	}
	raw, err := base64.StdEncoding.DecodeString(argv[len(argv)-1])
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	return string(utf16.Decode(u))
}

func TestWindowsRunnerScript(t *testing.T) {
	script := windowsRunnerScript("host.tail:7777", "t1", []string{"runner", "--server", "ws://host.tail:7777/runner", "--model", "it's two"})
	if got := decodePowerShell(t, powershellCommand(script)); got != script {
		t.Fatal("the encoded command doesn't decode to the script")
	}
	for _, want := range []string{
		`-Uri 'http://host.tail:7777/dl/rux-runner?os=windows&arch=amd64'`,
		`$task = 'rux-runner-t1'`,
		`-Argument 'runner --server ws://host.tail:7777/runner --model "it''s two"'`,
		`-LogonType S4U`,
		`Start-ScheduledTask -TaskName $task`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %s", want)
		}
	}
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh is not installed")
	}
	path := filepath.Join(t.TempDir(), "s.ps1")
	_ = os.WriteFile(path, []byte(script), 0o644)
	check := `$e = $null; [void][System.Management.Automation.Language.Parser]::ParseFile('` + path + `', [ref]$null, [ref]$e); if ($e) { $e | % { $_.ToString() }; exit 1 }`
	if out, err := exec.Command(pwsh, "-NoProfile", "-Command", check).CombinedOutput(); err != nil {
		t.Errorf("the script doesn't parse: %s", out)
	}
}

func TestGuestOSAndRunnerNames(t *testing.T) {
	for in, want := range map[string]string{"Linux": "linux", "Darwin": "darwin", "Windows_NT": "windows", "windows": "windows",
		"MINGW64_NT-10.0-26100": "windows", "": "linux"} {
		if got := guestOS(in); got != want {
			t.Errorf("guestOS(%q) = %s, want %s", in, got, want)
		}
	}
	s := &server{selfBin: "/opt/rux/rux", dataDir: "/data"}
	if c := s.runnerCandidates("windows", "amd64"); c[0] != "/opt/rux/rux-windows-amd64.exe" {
		t.Errorf("candidates %v", c)
	}
}

func TestWindowsRuntimeIsOptIn(t *testing.T) {
	t.Setenv("RUX_EXPERIMENTAL_WINDOWS", "")
	savedWhich, savedProxmox := capLookPath, capProxmox
	t.Cleanup(func() { capLookPath, capProxmox = savedWhich, savedProxmox })
	capLookPath = func(name string) (string, error) { return "/bin/" + name, nil }
	capProxmox = func(string) error { return nil }
	if _, missing := detectCaps(true); !strings.Contains(missing[windowsRuntime], "RUX_EXPERIMENTAL_WINDOWS") {
		t.Errorf("expected Windows guests off by default: %v", missing[windowsRuntime])
	}
	t.Setenv("RUX_EXPERIMENTAL_WINDOWS", "1")
	if kinds, missing := detectCaps(true); missing[windowsRuntime] != "" || !strings.Contains(strings.Join(kinds, ","), windowsRuntime) {
		t.Errorf("expected Windows guests with the opt-in: %v %v", kinds, missing[windowsRuntime])
	}
}

// splitWindowsArgs splits a command line as CommandLineToArgvW does: 2n backslashes and a quote
// are n backslashes and a quote that toggles quoting; 2n+1 are n and a literal quote.
func splitWindowsArgs(line string) []string {
	var args []string
	var cur strings.Builder
	inQuote, have := false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\':
			n := 0
			for i < len(line) && line[i] == '\\' {
				n++
				i++
			}
			if i < len(line) && line[i] == '"' {
				cur.WriteString(strings.Repeat(`\`, n/2))
				if n%2 == 1 {
					cur.WriteByte('"')
				} else {
					inQuote = !inQuote
				}
				have = true
			} else {
				cur.WriteString(strings.Repeat(`\`, n))
				i--
				have = true
			}
		case c == '"':
			inQuote, have = !inQuote, true
		case (c == ' ' || c == '\t') && !inQuote:
			if have {
				args = append(args, cur.String())
				cur.Reset()
				have = false
			}
		default:
			cur.WriteByte(c)
			have = true
		}
	}
	if have {
		args = append(args, cur.String())
	}
	return args
}

func TestWindowsArgRoundTrips(t *testing.T) {
	pieces := []string{"a", " ", `\`, `"`, "\t", "b c", `\\`, `x\"y`}
	var inputs []string
	for _, p := range pieces {
		for _, q := range pieces {
			for _, r := range pieces {
				inputs = append(inputs, p+q+r)
			}
		}
	}
	for _, in := range append(inputs, "") {
		line := "prog " + windowsArg(in) + " next"
		got := splitWindowsArgs(line)
		if len(got) != 3 || got[1] != in || got[2] != "next" {
			t.Errorf("%q quoted as %s splits to %q", in, windowsArg(in), got)
		}
	}
}
