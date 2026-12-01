package rux

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/contract"
	"github.com/rex-agents/r-x/internal/rux/quorum"
)

type fakeRelay struct {
	relay    bool
	startErr error
	calls    []string
	running  map[string]bool
}

func (f *fakeRelay) do(action, guest string) (quorum.SSHRelayInfo, error) {
	f.calls = append(f.calls, action+" "+guest)
	info := quorum.SSHRelayInfo{Relay: f.relay, VaultHost: "vh"}
	if f.running == nil {
		f.running = map[string]bool{}
	}
	switch action {
	case "start":
		if f.startErr != nil {
			return info, f.startErr
		}
		f.running[guest] = true
		info.Socket = "/tmp/relay-" + guest
	case "resume":
		if f.running[guest] {
			info.Socket = "/tmp/relay-" + guest
		}
	case "stop":
		delete(f.running, guest)
	}
	return info, nil
}

func runHookTest(t *testing.T, f *fakeRelay, event, url string, launch *contract.Launch) (contract.Reply, []string, error) {
	t.Helper()
	if launch == nil {
		launch = &contract.Launch{URL: url}
	}
	rec, _ := json.Marshal(contract.Guest{Schema: contract.Schema, Name: "rox-container-k3f9a", Launch: launch})
	var delegated []string
	deps := gitHookDeps{relay: f.do,
		settings: func(string) (string, bool, error) { return "github.com ssh-ed25519 AAAA", true, nil },
		delegate: func(event, name string, stdin io.Reader, stdout io.Writer) error {
			in, _ := io.ReadAll(stdin)
			delegated = append(delegated, event+" "+name+" "+strings.TrimSpace(string(in))[:1])
			stdout.Write([]byte(`{"schema":1,"done":["rix"]}` + "\n"))
			return nil
		}}
	var out bytes.Buffer
	err := gitHook(event, "rox-container-k3f9a", string(rec)+"\n", strings.NewReader(""), &out, deps)
	var reply contract.Reply
	json.Unmarshal(out.Bytes(), &reply)
	return reply, delegated, err
}

func TestGitHookRelaysTheVaultHostsAgent(t *testing.T) {
	f := &fakeRelay{relay: true}
	reply, delegated, err := runHookTest(t, f, contract.PreClone, "git@github.com:o/r.git", nil)
	if err != nil || reply.AgentSocket != "/tmp/relay-rox-container-k3f9a" || !reply.Forward || reply.KnownHosts == "" || len(delegated) != 0 {
		t.Fatalf("pre-clone: %+v %v delegated %v", reply, err, delegated)
	}
	// Resume serves it again; down stops it and lets rix forget the guest too.
	if reply, _, _ := runHookTest(t, f, contract.Resume, "", nil); reply.AgentSocket != "/tmp/relay-rox-container-k3f9a" || !reply.Forward {
		t.Errorf("resume: %+v", reply)
	}
	if _, delegated, _ := runHookTest(t, f, contract.Down, "", nil); len(delegated) != 1 || f.running["rox-container-k3f9a"] {
		t.Errorf("down: delegated %v, running %v", delegated, f.running)
	}
	// Events that aren't about Git keys go to rix, with the record on its stdin.
	if _, delegated, _ := runHookTest(t, f, contract.PostBoot, "", nil); len(delegated) != 1 || delegated[0] != "post-boot rox-container-k3f9a {" {
		t.Errorf("post-boot: %v", delegated)
	}
	// Events rix doesn't know get an empty answer.
	if reply, delegated, err := runHookTest(t, f, contract.OpenShell, "", nil); err != nil || len(delegated) != 0 || reply.Schema != 1 {
		t.Errorf("open-shell: %+v %v %v", reply, delegated, err)
	}
	// An HTTPS clone needs no keys: rix answers.
	if _, delegated, _ := runHookTest(t, f, contract.PreClone, "https://github.com/o/r.git", nil); len(delegated) != 1 {
		t.Errorf("https pre-clone: %v", delegated)
	}
	// Keys only for the clone: not forwarded, and given up at post-provision.
	launch := &contract.Launch{URL: "git@github.com:o/r.git", NoGitAgent: true}
	if reply, _, _ := runHookTest(t, f, contract.PreClone, "", launch); reply.Forward {
		t.Error("--no-git-agent forwarded the relay")
	}
	runHookTest(t, f, contract.PostProvision, "", launch)
	if f.running["rox-container-k3f9a"] {
		t.Error("post-provision kept a clone-only relay")
	}
}

func TestGitHookRefusalHasNoFallback(t *testing.T) {
	f := &fakeRelay{relay: true, startErr: errors.New("the vault host vh doesn't let b use its Git keys. On the vault host, run: rux quorum policy allow b ssh-agent")}
	_, delegated, err := runHookTest(t, f, contract.PreClone, "git@github.com:o/r.git", nil)
	if err == nil || !strings.Contains(err.Error(), "rux quorum policy allow b ssh-agent") || len(delegated) != 0 {
		t.Fatalf("a refused relay must fail the clone, not fall back to rix: %v, delegated %v", err, delegated)
	}
}

func TestGitHookWithoutRelayIsRix(t *testing.T) {
	f := &fakeRelay{relay: false}
	for _, ev := range []string{contract.PreClone, contract.Resume, contract.Down, contract.PostProvision} {
		_, delegated, err := runHookTest(t, f, ev, "git@github.com:o/r.git", nil)
		if err != nil || len(delegated) != 1 {
			t.Errorf("%s without the relay: %v %v", ev, delegated, err)
		}
	}
	for _, c := range f.calls {
		if c != "check " {
			t.Errorf("without the relay, rux asked the authority to %q", c)
		}
	}
}

func TestPackAgentName(t *testing.T) {
	for member, want := range map[string]string{"laptop": "rox-container-k3f9a@laptop", "chris-mbp": "rox-container-k3f9a@chris_mbp", "../x/y": "rox-container-k3f9a@___x_y"} {
		if got := packAgentName(member, "rox-container-k3f9a"); got != want {
			t.Errorf("packAgentName(%q) = %q, want %q", member, got, want)
		}
	}
}
