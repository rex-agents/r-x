package rux

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fakeGuest = "rv-fake-0123456789ab"

// fakeRox puts a rox on PATH that logs its calls to a file. MODE picks what rox up does.
func fakeRox(t *testing.T, mode string) (log string) {
	t.Helper()
	dir := dataTempDir(t) // the fake rox may still be logging as the test ends
	log = filepath.Join(dir, "calls.log")
	script := `#!/bin/sh
echo "$@" >> "` + log + `"
case "$1" in
up)
  [ "` + mode + `" = late ] || [ "` + mode + `" = gated ] || echo "Starting ` + fakeGuest + `"
  case "` + mode + `" in
  hang) sleep 1; echo "Started ` + fakeGuest + `"; exit 0 ;;
  late) sleep 1; echo "Workspace ` + fakeGuest + `"; exit 0 ;;
  gated) while [ ! -f "` + dir + `/gate" ]; do sleep 0.05; done; echo "Started ` + fakeGuest + `"; exit 0 ;;
  fail) echo "boom"; exit 1 ;;
  ok) echo "Started ` + fakeGuest + `"; exit 0 ;;
  silent) echo "an unrelated rv-other-aaaaaaaaaaaa guest exists"; exit 0 ;;
  esac ;;
inspect) echo '{"name":"` + fakeGuest + `","home":"/home/x"}' ;;
down) [ -f "` + dir + `/downfail" ] && { echo nope; exit 1; }; exit 0 ;;
esac
exit 0
`
	if mode == "silent" {
		script = strings.Replace(script, `echo "Starting `+fakeGuest+`"`, ":", 1)
	}
	if err := os.WriteFile(filepath.Join(dir, "rox"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func readLog(log string) string { b, _ := os.ReadFile(log); return string(b) }

func TestLaunchedGuest(t *testing.T) {
	for line, want := range map[string]string{
		"Starting " + fakeGuest:                      fakeGuest,
		"◐ Starting " + fakeGuest + " …":             fakeGuest,
		"✓ Started " + fakeGuest + " · container":    fakeGuest,
		"Workspace " + fakeGuest:                     fakeGuest,
		"\x1b[1mStarting\x1b[0m \x1b[1m" + fakeGuest: fakeGuest,
		"Registered Rex host " + fakeGuest + " here": fakeGuest,
		"Using the rv-other-aaaaaaaaaaaa guest":      "",
		"rv-other-aaaaaaaaaaaa is reachable":         "",
		"Cloning something into " + fakeGuest:        "",
		"Starting rv-short":                          "",
	} {
		if got := launchedGuest(line); got != want {
			t.Errorf("launchedGuest(%q) = %q, want %q", line, got, want)
		}
	}
}

func cliAgent(t *testing.T, mut func(*subAgent)) *subAgent {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("REX_SESSION", "s1")
	dir := sessionDir("s1")
	os.MkdirAll(dir, 0o700)
	a := &subAgent{ID: "c1", Name: "c1", Agent: "claude", Session: "s1", Phase: "provisioning", Guest: fakeGuest, GuestType: "container",
		Created: time.Now(), path: filepath.Join(dir, "c1.json")}
	if mut != nil {
		mut(a)
	}
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAgentStopRemovesNamedGuestAndMarksStopped(t *testing.T) {
	log := fakeRox(t, "ok")
	a := cliAgent(t, func(a *subAgent) { a.Host = "edge" })
	agentStop([]string{"c1"})
	got, _ := loadAgent(a.path)
	if got.Phase != "stopped" || got.Guest != "" || !got.StopDone {
		t.Errorf("state = %+v", got)
	}
	if !strings.Contains(readLog(log), "down -S edge "+fakeGuest) {
		t.Errorf("rox down didn't route to the host: %s", readLog(log))
	}
}

func TestAgentStopKeepsSharedGuestAndFailedRemovalKeepsRecord(t *testing.T) {
	log := fakeRox(t, "ok")
	a := cliAgent(t, func(a *subAgent) { a.Shared = true })
	agentStop([]string{"c1"})
	if strings.Contains(readLog(log), "down") {
		t.Errorf("removed a shared guest")
	}
	a = cliAgent(t, nil)
	os.WriteFile(filepath.Join(filepath.Dir(log), "downfail"), nil, 0o600)
	if err := removeGuest(a); err == nil {
		t.Fatal("expected an error")
	}
	if got, _ := loadAgent(a.path); got.Guest != fakeGuest {
		t.Errorf("guest forgotten after failed removal: %+v", got)
	}
}

func countOf(s, sub string) int { return strings.Count(s, sub) }

func TestPaneHelper(t *testing.T) {
	if p := os.Getenv("RUX_PANE_STATE"); p != "" {
		agentPane([]string{p})
		os.Exit(0)
	}
}

func TestCLISlowUpPaneRemovesGuestAfterStop(t *testing.T) {
	log := fakeRox(t, "gated")
	gate := filepath.Join(filepath.Dir(log), "gate")
	a := cliAgent(t, func(a *subAgent) { a.Guest = "" })
	launchWait = 300 * time.Millisecond
	t.Cleanup(func() { launchWait = 10 * time.Minute })
	pane := exec.Command(os.Args[0], "-test.run=^TestPaneHelper$")
	pane.Env = append(os.Environ(), "RUX_PANE_STATE="+a.path)
	if err := pane.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { pane.Wait(); close(exited) }()
	waitFor(t, "pane running rox up", func() bool {
		cur, _ := loadAgent(a.path)
		return strings.Contains(readLog(log), "up ") && cur != nil && cur.Pane == pane.Process.Pid
	})
	agentStop([]string{"c1"}) // returns after launchWait, leaving the cleanup to the pane
	cur, _ := loadAgent(a.path)
	if cur.Phase != "stopped" || cur.Guest != "" || !cur.Cleanup {
		t.Fatalf("after stop: %+v", cur)
	}
	if strings.Contains(readLog(log), "down") {
		t.Fatal("removed a guest before rox named it")
	}
	os.WriteFile(gate, nil, 0o600)
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("pane never exited")
	}
	cur, _ = loadAgent(a.path)
	if cur.Phase != "stopped" || cur.Guest != "" || cur.Error != "" {
		t.Errorf("final state: %+v", cur)
	}
	if got := readLog(log); countOf(got, "down "+fakeGuest) != 1 {
		t.Errorf("log: %s", got)
	}
}
