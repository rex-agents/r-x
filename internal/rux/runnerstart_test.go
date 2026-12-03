package rux

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeRoxRunner is a rox whose up says what rox up printed for a macOS guest without Rex
// (the command after -- skipped, exit 0), and whose exec does what EXEC says: "ok" starts the
// runner, "fail" fails as rox does for an unreachable guest, and "probe" answers watchConnect's
// probe with PROBE.
func fakeRoxRunner(t *testing.T, s *server, exec, probe string) (log string) {
	t.Helper()
	dir := dataTempDir(t) // the fake rox may still be logging as the test ends
	log = filepath.Join(dir, "calls")
	if err := os.WriteFile(filepath.Join(dir, "probe"), []byte(probe), 0o600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
echo "$@" >> "` + log + `"
case "$1" in
up)
  echo "✓ Started ` + fakeGuest + ` · macos VM"
  echo "! Rex isn't installed in the guest: Install the Rex app. rox-rex skipped Rex there (rox template macos --with-rex puts it in a macOS template)"
  echo "! Didn't run the command after --: it runs in a session, which needs the rox-rex hook. Run it with rox exec ` + fakeGuest + ` -- COMMAND"
  echo "● ` + fakeGuest + ` ready"
  exit 0 ;;
exec)
  case "$*" in
  *bin=yes*) cat "` + dir + `/probe"; exit 0 ;;
  esac
  [ "$3" = --stdin ] && cat >> "` + dir + `/stdin"
  [ "` + exec + `" = fail ] && { echo "✗ rox: ` + fakeGuest + ` isn't reachable yet"; exit 1; }
  exit 0 ;;
inspect) echo '{"name":"` + fakeGuest + `","address":"192.168.64.9"}' ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "rox"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s.roxBin, s.advertise, s.memory = filepath.Join(dir, "rox"), "127.0.0.1:1", "1g"
	return log
}

func eventTexts(th *thread, typ string) string {
	th.mu.Lock()
	defer th.mu.Unlock()
	var out []string
	for _, raw := range th.events {
		if s := string(raw); strings.Contains(s, `"`+typ+`"`) {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n")
}

// rox up exits 0 whatever happened to its command after --, so rux no longer gives it the
// runner: it starts the runner itself with rox exec, and a failure there fails the thread at once.
func TestRunnerStartFailureFailsTheThreadAtOnce(t *testing.T) {
	s := dirServer(t)
	log := fakeRoxRunner(t, s, "fail", "")
	th, err := s.createThread(createReq{Repo: "acme/app", Prompt: "x", Runtime: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the thread to fail", func() bool { return th.view().Status == "failed" })
	calls := readLog(log)
	up, _, _ := strings.Cut(calls, "\n")
	if !strings.HasPrefix(up, "up macos") || strings.Contains(up, " -- ") || strings.Contains(up, "rux-runner") {
		t.Errorf("rox up still carries the runner: %s", up)
	}
	errs := eventTexts(th, "rux_error")
	if !strings.Contains(errs, "couldn't start the runner in "+fakeGuest+": "+fakeGuest+" isn't reachable yet") {
		t.Errorf("errors: %s", errs)
	}
	if strings.Contains(errs, "hasn't connected") || strings.Contains(errs, roxUpFailed) {
		t.Errorf("misleading error: %s", errs)
	}
}

func TestRunnerStartsOverRoxExecWithoutRex(t *testing.T) {
	s := dirServer(t)
	log := fakeRoxRunner(t, s, "ok", "")
	th, err := s.createThread(createReq{Repo: "acme/app", Prompt: "x", Runtime: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the runner to start", func() bool { return th.view().Status == "starting" })
	var exec string
	for _, line := range strings.Split(readLog(log), "\n") {
		if strings.HasPrefix(line, "exec "+fakeGuest+" --stdin -- sh -c ") {
			exec = line
		}
	}
	for _, want := range []string{"agents.env", "nohup bash -lc", "rux-runner", "--thread " + th.view().ID, `>>"$HOME/.rux/runner.log"`, "&"} {
		if !strings.Contains(exec, want) {
			t.Errorf("runner start lacks %q: %s", want, exec)
		}
	}
	if th.view().Guest != fakeGuest {
		t.Errorf("guest %q", th.view().Guest)
	}
}

func TestNotConnectedSaysTheRunnerWasNeverDownloaded(t *testing.T) {
	old := connectWait.Swap(int64(50 * time.Millisecond))
	t.Cleanup(func() { connectWait.Store(old) })
	s := dirServer(t)
	fakeRoxRunner(t, s, "ok", "bin=no\nlog=yes\ncurl: (7) Failed to connect to 192.168.64.1 port 7777\n")
	th, err := s.createThread(createReq{Repo: "acme/app", Prompt: "x", Runtime: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the not-connected error", func() bool { return strings.Contains(eventTexts(th, "rux_error"), "hasn't connected") })
	errs := eventTexts(th, "rux_error")
	if !strings.Contains(errs, "the guest never downloaded the runner from this host") || !strings.Contains(errs, "curl: (7) Failed to connect") {
		t.Errorf("errors: %s", errs)
	}
}

func TestDiagnoseRunner(t *testing.T) {
	log := "$HOME/.rux/runner.log"
	for out, want := range map[string]string{
		"bin=no\nlog=no\n":                    "the runner never started in the guest (there's no ~/.rux/runner.log); ",
		"bin=no\nlog=yes\ncurl: (6) x\n\n":    "the guest never downloaded the runner from this host (~/.rux/runner.log ends: curl: (6) x); ",
		"bin=no\nlog=yes\n":                   "the guest never downloaded the runner from this host; ",
		"bin=yes\nlog=yes\nrunner: dialing\n": "the runner's log ~/.rux/runner.log ends: runner: dialing; ",
		"bin=yes\nlog=yes\n":                  "",
		"":                                    "",
	} {
		if got := diagnoseRunner(out, log); got != want {
			t.Errorf("diagnoseRunner(%q) = %q, want %q", out, got, want)
		}
	}
}

// The thread token reaches the runner through rox exec's stdin and a 0600 file, never a
// command line.
func TestRunnerTokenGoesByStdinAndFile(t *testing.T) {
	s := dirServer(t)
	log := fakeRoxRunner(t, s, "ok", "")
	th, err := s.createThread(createReq{Repo: "acme/app", Prompt: "x", Runtime: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the runner to start", func() bool { return th.view().Status == "starting" })
	th.mu.Lock()
	m := th.meta
	th.mu.Unlock()
	if m.Token == "" || strings.Contains(readLog(log), m.Token) {
		t.Errorf("the thread token is in rox's arguments")
	}
	if !strings.Contains(readLog(log), `--token-file "$HOME/.rux/token-`+m.ID+`"`) {
		t.Errorf("no --token-file: %s", readLog(log))
	}
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(log), "stdin"))
	if strings.TrimSpace(string(b)) != m.Token {
		t.Errorf("stdin %q, want the token", b)
	}

	// The script's first part saves stdin to the file, private to the guest's user.
	home := t.TempDir()
	sh := exec.Command("sh", "-c", writeRunnerToken(&m)+`cat "`+runnerTokenFile(&m)+`"`)
	sh.Env = append(os.Environ(), "HOME="+home)
	sh.Stdin = strings.NewReader(m.Token + "\n")
	out, err := sh.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != m.Token {
		t.Fatalf("token file: %v %q", err, out)
	}
	st, err := os.Stat(filepath.Join(home, ".rux", "token-"+m.ID))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("token file mode: %v %v", st.Mode(), err)
	}
}
