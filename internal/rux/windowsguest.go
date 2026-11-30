package rux

// Starting a thread's runner in a Windows guest (rox's proxmox-windows runtime). A Linux guest's
// runner starts inside the Rex session rox up's "-- bash -lc RUNNER" makes, and a shared guest's
// under nohup. Windows has neither: no Rex server runs there, and Windows' OpenSSH ends every
// process a session started when the session closes. So once rox up is done, rux runs a
// PowerShell script through rox exec that downloads rux-runner.exe and registers it as a
// scheduled task of the guest user's, which Windows keeps running and restarts at boot.
//
// Prototype: it builds and its script parses, but has not run on Windows. See
// docs/research/windows-guests.md for what's verified.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"unicode/utf16"
)

const windowsRuntime = "proxmox-windows"

// windowsRunnerArgs are the runner's flags for a thread in a Windows guest, as runnerCommand's
// are for a Unix one, but as a list, since no POSIX shell expands them.
func (s *server) windowsRunnerArgs(t *threadMeta, serverHost string) ([]string, error) {
	if t.LocalDir != "" || t.SharedGuest {
		return nil, errors.New("Windows guests take neither local-directory projects nor shared guests yet")
	}
	args := []string{"runner", "--server", "ws://" + serverHost + "/runner", "--thread", t.ID, "--token", t.Token}
	add := func(flag, value string) {
		if value != "" {
			args = append(args, flag, value)
		}
	}
	add("--repo", t.Repo)
	add("--branch", t.Branch)
	if t.Engine == "harness" {
		args = append(args, "--engine", "harness")
	}
	add("--model", s.threadModel(t))
	add("--effort", t.Effort)
	add("--role", t.Kind)
	if s.proxy != nil {
		add("--model-proxy", "http://"+serverHost)
	}
	return args, nil
}

// windowsArg quotes one argument for a Windows command line, as CommandLineToArgvW and Go's
// runtime split it again (syscall.EscapeArg, which only builds for Windows).
func windowsArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			slashes++
		case '"':
			// The slashes before it are written already; double them and escape the quote.
			b.WriteString(strings.Repeat(`\`, slashes+1))
			slashes = 0
			b.WriteByte(c)
			continue
		default:
			slashes = 0
		}
		b.WriteByte(s[i])
	}
	b.WriteString(strings.Repeat(`\`, slashes))
	b.WriteByte('"')
	return b.String()
}

func psLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// windowsRunnerTask is the scheduled task's name for a thread.
func windowsRunnerTask(threadID string) string { return "rux-runner-" + threadID }

// windowsRunnerScript downloads the Windows runner and starts it as a scheduled task.
func windowsRunnerScript(serverHost, threadID string, args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = windowsArg(a)
	}
	return strings.Join([]string{
		`$ErrorActionPreference = 'Stop'`,
		`$ProgressPreference = 'SilentlyContinue'`,
		`$bin = Join-Path $HOME '.local\bin'`,
		`New-Item -ItemType Directory -Force -Path $bin, (Join-Path $HOME '.rux') | Out-Null`,
		`$exe = Join-Path $bin 'rux-runner.exe'`,
		`$new = "$exe.$PID"`,
		fmt.Sprintf(`Invoke-WebRequest -UseBasicParsing -Uri %s -OutFile $new`, psLiteral("http://"+serverHost+"/dl/rux-runner?os=windows&arch=amd64")),
		// Windows won't overwrite a running program, which other threads' runners may be, but renames it.
		`if (Test-Path $exe) { Move-Item -Force $exe "$exe.old.$PID" }`,
		`Move-Item -Force $new $exe`,
		`Get-ChildItem "$exe.old.*" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue`,
		fmt.Sprintf(`$task = %s`, psLiteral(windowsRunnerTask(threadID))),
		fmt.Sprintf(`$action = New-ScheduledTaskAction -Execute $exe -Argument %s -WorkingDirectory $HOME`, psLiteral(strings.Join(quoted, " "))),
		// S4U runs the task as this user whether or not they're logged on, without storing a password.
		`$principal = New-ScheduledTaskPrincipal -UserId $env:USERNAME -LogonType S4U -RunLevel Highest`,
		`$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1)`,
		`Register-ScheduledTask -TaskName $task -Action $action -Principal $principal -Settings $settings -Trigger (New-ScheduledTaskTrigger -AtStartup) -Force | Out-Null`,
		`Start-ScheduledTask -TaskName $task`,
	}, "\n")
}

// powershellCommand is the argv that runs script in Windows PowerShell, for rox exec.
func powershellCommand(script string) []string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, 2*len(u))
	for i, v := range u {
		b[2*i], b[2*i+1] = byte(v), byte(v>>8)
	}
	return []string{"powershell", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", base64.StdEncoding.EncodeToString(b)}
}

// startWindowsRunner starts the thread's runner in its Windows guest, after rox up made it.
func (s *server) startWindowsRunner(t *thread, m threadMeta, guest string) error {
	host := s.advertiseFor(m.Runtime)
	args, err := s.windowsRunnerArgs(&m, host)
	if err != nil {
		return err
	}
	t.event(ruxEv("rux_setup", "text", "starting the runner in "+guest+" as a scheduled task"))
	// Not runLogged: it shows the command, and the token inside the encoded script would show with it.
	out, err := exec.Command(s.roxBin, append([]string{"exec", guest, "--"}, powershellCommand(windowsRunnerScript(host, m.ID, args))...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("couldn't start the runner: %s", outputLine(string(out), err))
	}
	return nil
}
