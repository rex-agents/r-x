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

func TestServeLocalPicksAFreePort(t *testing.T) {
	isolate(t)
	// 8443 is funneled by someone else, 7443 serves another target, 9443 is free.
	fake := fakeTailscale(t, map[string]any{
		"Web": map[string]any{
			"mac:8443": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "http://127.0.0.1:1"}}},
			"mac:7443": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "http://127.0.0.1:2"}}},
			"mac:443":  map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "http://127.0.0.1:7702"}}},
		},
		"AllowFunnel": map[string]any{"mac:8443": true},
	})
	https, url, err := ServeLocal(false, []int{8443, 7443, 9443}, 7702)
	if err != nil || https != 9443 || url != "https://mac.tail1.ts.net:9443/" {
		t.Fatalf("got %d %q %v", https, url, err)
	}
	if len(fake.Ran("tailscale serve --bg --yes --https=9443 http://127.0.0.1:7702")) != 1 {
		t.Errorf("calls %v", fake.Calls)
	}
	// A port already serving the same target is reused without calling tailscale again.
	fake = fakeTailscale(t, map[string]any{
		"Web": map[string]any{"mac:443": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "http://127.0.0.1:7702"}}}},
	})
	if https, _, err := ServeLocal(false, []int{443}, 7702); err != nil || https != 443 || len(fake.Ran("serve --bg")) != 0 {
		t.Errorf("reuse: %d %v %v", https, err, fake.Calls)
	}
	// Funnel only takes its own ports, and says why none fit.
	if _, _, err := ServeLocal(true, []int{9443}, 7703); err == nil || !strings.Contains(err.Error(), "isn't a Funnel port") {
		t.Errorf("funnel: %v", err)
	}
}
