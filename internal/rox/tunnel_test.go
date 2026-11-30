package rox

import (
	"strings"
	"testing"

	"github.com/rex-agents/r-x/internal/sys"
)

func TestTunnelAddSharesTheExposureTunnel(t *testing.T) {
	isolate(t)
	noResume(t)
	g := testGuest(t, sampleName)
	g.Serves = []*Exposure{{Port: 5173, HTTPS: 8443, Path: "/", Local: 45000, URL: "s"}}
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	fake := fakeTailscale(t, map[string]any{})
	local, err := AddTunnel(sampleName, 5173)
	if err != nil {
		t.Fatal(err)
	}
	if local != 45000 {
		t.Errorf("tunnel didn't reuse the serve's local port: %d", local)
	}
	if len(fake.Ran("-L 127.0.0.1:45000:127.0.0.1:5173")) != 1 {
		t.Errorf("ssh calls %v", fake.Calls)
	}
	// Adding again keeps one record.
	if _, err := AddTunnel(sampleName, 5173); err != nil {
		t.Fatal(err)
	}
	g, _ = LoadGuest(sampleName)
	if len(g.Tunnels) != 1 || g.Tunnels[0].Port != 5173 || g.Tunnels[0].Local != 45000 {
		t.Fatalf("tunnels %+v", g.Tunnels)
	}
	// Removing the serve keeps the SSH tunnel, which the rox tunnel still uses.
	fake = fakeTailscale(t, map[string]any{})
	if err := RemoveServes(sampleName, 5173); err != nil {
		t.Fatal(err)
	}
	if len(fake.Ran("-O exit")) != 0 {
		t.Errorf("serve removal closed a tunnel in use: %v", fake.Calls)
	}
	// Removing the rox tunnel then closes it. (The fake has no sockets, so check the record.)
	n, err := RemoveTunnels(sampleName, 0)
	if err != nil || n != 1 {
		t.Fatalf("remove: %d %v", n, err)
	}
	g, _ = LoadGuest(sampleName)
	if len(g.Tunnels) != 0 {
		t.Fatalf("tunnels left %+v", g.Tunnels)
	}
}

func TestTunnelListJSON(t *testing.T) {
	out, _ := isolate(t)
	g := testGuest(t, sampleName)
	g.Tunnels = []*Exposure{{Port: 3000, Path: "/", Local: 41000}}
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	if err := ListTunnels("", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"local": 41000`) || !strings.Contains(out.String(), `"guest": "`+sampleName+`"`) {
		t.Errorf("ls --json: %s", out.String())
	}
}

func TestRestoreMovesTunnelAndItsServes(t *testing.T) {
	isolate(t)
	g := testGuest(t, sampleName)
	g.Tunnels = []*Exposure{{Port: 5173, Path: "/", Local: 45000}}
	g.Serves = []*Exposure{{Port: 5173, HTTPS: 8443, Path: "/", Local: 45000, URL: "s"}}
	if err := g.Save(); err != nil {
		t.Fatal(err)
	}
	fake := fakeTailscale(t, map[string]any{})
	handle := fake.Handle
	fake.Handle = func(c sys.Call) sys.Result {
		// The old local port is taken: the first tunnel attempt fails.
		if strings.Contains(c.Line(), "127.0.0.1:45000:127.0.0.1:5173") {
			return sys.Result{Code: 255}
		}
		return handle(c)
	}
	restoreExposures(g)
	g, _ = LoadGuest(sampleName)
	if g.Tunnels[0].Local == 45000 || g.Serves[0].Local != g.Tunnels[0].Local {
		t.Fatalf("tunnel %+v serve %+v", g.Tunnels[0], g.Serves[0])
	}
	if len(fake.Ran("tailscale serve --bg --yes --https=8443")) != 1 {
		t.Errorf("serve not moved to the new port: %v", fake.Calls)
	}
}
