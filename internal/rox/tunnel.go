package rox

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

// Tunnels: a guest port reachable at 127.0.0.1:LOCAL on this machine, without Tailscale. It is
// the SSH tunnel behind a serve or funnel on its own, kept in the record and brought back on start
// and reconnect like them, for programs on this machine (rux's review host) that need a stable
// way into a guest. A tunnel and the exposures of the same guest port share one SSH tunnel and
// one local port.

// TunnelJSON is rox tunnel add --json, and one line of rox tunnel ls --json.
type TunnelJSON struct {
	Guest string `json:"guest"`
	Port  int    `json:"port"`
	Local int    `json:"local"`
	// Up says, in rox tunnel ls, whether the tunnel's ssh is running (its control socket answers).
	// That's all rox can tell: an ssh whose connection to the guest died answers until it notices.
	Up *bool `json:"up,omitempty"`
}

// portLocal is the local port an existing tunnel or exposure of the guest port already uses.
func portLocal(g *Guest, port int) int {
	for _, t := range g.Tunnels {
		if t.Port == port {
			return t.Local
		}
	}
	for _, e := range g.exposures() {
		if e.Port == port {
			return e.Local
		}
	}
	return 0
}

// setPortLocal moves every tunnel and exposure of the guest port to local.
func setPortLocal(g *Guest, port, local int) {
	for _, t := range g.Tunnels {
		if t.Port == port {
			t.Local = local
		}
	}
	for _, e := range g.exposures() {
		if e.Port == port {
			e.Local = local
		}
	}
}

func tunnelFor(g *Guest, port int) *Exposure {
	for _, t := range g.Tunnels {
		if t.Port == port {
			return t
		}
	}
	return nil
}

// AddTunnel opens (or finds) the tunnel to a guest port and returns its local port.
func AddTunnel(name string, port int) (int, error) {
	var local int
	err := withGuest(name, true, func(g *Guest) error {
		if g.Stopped {
			return fmt.Errorf("%s is stopped. Start it with rox start %s", name, name)
		}
		if g.Phase != "ready" {
			return fmt.Errorf("%s is not ready", name)
		}
		if _, err := resumeGuest(g, 120*time.Second, false); err != nil {
			return err
		}
		t := tunnelFor(g, port)
		if t == nil {
			t = &Exposure{Port: port, Path: "/", Local: portLocal(g, port)}
			if t.Local == 0 {
				t.Local = sys.FreePort()
			}
			g.Tunnels = append(g.Tunnels, t)
		}
		changed, err := openExposureTunnel(g, t)
		if err != nil {
			g.Tunnels = removeExposure(g.Tunnels, t)
			return err
		}
		if changed {
			// Serves and funnels of the port follow the tunnel to its new local port.
			setPortLocal(g, port, t.Local)
			for _, e := range g.exposures() {
				if e.Port == port {
					if err := exposureOn(e.kind, e.Exposure); err != nil {
						ui.Warn("Could not move %s to the new tunnel: %s", e.URL, firstLine(err.Error()))
					}
				}
			}
		}
		local = t.Local
		return g.Save()
	})
	return local, err
}

func removeExposure(list []*Exposure, x *Exposure) []*Exposure {
	out := []*Exposure{}
	for _, e := range list {
		if e != x {
			out = append(out, e)
		}
	}
	return out
}

// RemoveTunnels drops a guest's tunnel for port, or all of them (port 0). The SSH tunnel closes
// unless a serve or funnel of the port still uses it.
func RemoveTunnels(name string, port int) (int, error) {
	removed := 0
	err := withGuest(name, true, func(g *Guest) error {
		var kept []*Exposure
		var gone []*Exposure
		for _, t := range g.Tunnels {
			if port == 0 || t.Port == port {
				gone = append(gone, t)
			} else {
				kept = append(kept, t)
			}
		}
		if len(gone) == 0 {
			return nil
		}
		g.Tunnels = kept
		if kept == nil {
			g.Tunnels = []*Exposure{}
		}
		for _, t := range gone {
			if !portInUse(g, t.Port) {
				closeExposureTunnel(g, t)
			}
		}
		removed = len(gone)
		return g.Save()
	})
	return removed, err
}

// ListTunnels prints a guest's tunnels, or those of every guest here.
func ListTunnels(name string, asJSON bool) error {
	var guests []*Guest
	if name != "" {
		g, err := LoadGuest(name)
		if err != nil {
			return err
		}
		guests = []*Guest{g}
	} else {
		guests = LocalGuests()
	}
	lines := []TunnelJSON{}
	var rows [][]string
	for _, g := range guests {
		for _, t := range g.Tunnels {
			up := exposureTunnelUp(g, t)
			lines = append(lines, TunnelJSON{Guest: g.Name, Port: t.Port, Local: t.Local, Up: &up})
			rows = append(rows, []string{ui.Accent(fmt.Sprintf("127.0.0.1:%d", t.Local)), strconv.Itoa(t.Port), g.Name})
		}
	}
	if asJSON {
		RecordJSON(map[string]any{"schema": 1, "tunnels": lines})
		return nil
	}
	if len(rows) == 0 {
		ui.Skip("No tunnels")
		ui.Hint("Open one with " + ui.Code("rox tunnel add "+firstNonEmpty(name, "NAME")+" PORT"))
		return nil
	}
	ui.Table([]string{"local", "port", "guest"}, rows)
	return nil
}

// restoreTunnels reopens the guest's tunnels after a restart. A tunnel whose local port was taken
// moves, and the serves and funnels of its port move with it. It returns the guest ports it
// opened, those it couldn't, and those that moved, for restoreExposures to skip and re-serve.
func restoreTunnels(g *Guest) (opened, failed, moved map[int]bool) {
	opened, failed, moved = map[int]bool{}, map[int]bool{}, map[int]bool{}
	for _, t := range g.Tunnels {
		if opened[t.Port] || failed[t.Port] {
			continue
		}
		opened[t.Port] = true
		changed, err := openExposureTunnel(g, t)
		if err != nil {
			ui.Warn("Could not restore the tunnel to port %d of %s: %s", t.Port, g.Name, firstLine(err.Error()))
			failed[t.Port] = true
			continue
		}
		if changed {
			moved[t.Port] = true
			setPortLocal(g, t.Port, t.Local)
		}
	}
	return opened, failed, moved
}

func tunnelCommand() *cobra.Command {
	c := &cobra.Command{Use: "tunnel", Short: "reach guest ports from this machine, without Tailscale",
		Long: "Open a lasting SSH tunnel from 127.0.0.1 on this machine to a port in a guest. Tunnels are saved with the\n" +
			"guest and come back on start, reconnect and with the service, like serves and funnels (and share their\n" +
			"tunnel when they serve the same port). Only programs on this machine can use them. rox forward is the\n" +
			"one-off, foreground version; rox serve and rox funnel put a port on the tailnet or the internet.",
		Example: "  rox tunnel add NAME 5173                 # prints 127.0.0.1:LOCAL\n" +
			"  rox tunnel add NAME 5173 --json\n" +
			"  rox tunnel ls\n" +
			"  rox tunnel remove NAME 5173\n" +
			"  rox tunnel remove NAME --all"}
	local := func(name string) error {
		if !IsLocal(name) {
			return fmt.Errorf("%s isn't a guest on this machine. A tunnel only reaches programs on the machine that runs the guest, so run rox tunnel there", name)
		}
		return nil
	}
	var asJSON bool
	addCmd := &cobra.Command{
		Use: "add NAME PORT", Short: "tunnel a guest port to 127.0.0.1 here", Args: cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, args []string) error {
			port, err := portNumber(args[1])
			if err != nil {
				return err
			}
			if err := local(args[0]); err != nil {
				return err
			}
			l, err := AddTunnel(args[0], port)
			if err != nil {
				return err
			}
			if asJSON {
				RecordJSON(TunnelJSON{Guest: args[0], Port: port, Local: l})
				return nil
			}
			ui.Done("%s %s port %d on %s", ui.Accent(fmt.Sprintf("http://127.0.0.1:%d", l)), ui.Muted("→"), port, args[0])
			ui.Hint("Remove it with " + ui.Code(fmt.Sprintf("rox tunnel remove %s %d", args[0], port)))
			return nil
		},
	}
	addCmd.Flags().BoolVar(&asJSON, "json", false, `print {"guest","port","local"}`)
	var all bool
	removeCmd := &cobra.Command{
		Use: "remove NAME [PORT|--all]", Short: "remove a guest's tunnels", Args: cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, args []string) error {
			port := 0
			if len(args) == 2 {
				var err error
				if port, err = portNumber(args[1]); err != nil {
					return err
				}
			}
			if (port == 0) == !all {
				return errors.New("Name a port, or pass --all")
			}
			if err := local(args[0]); err != nil {
				return err
			}
			n, err := RemoveTunnels(args[0], port)
			if err != nil {
				return err
			}
			if n == 0 {
				ui.Skip("%s has no tunnel%s", args[0], map[bool]string{true: "s", false: fmt.Sprintf(" for port %d", port)}[port == 0])
				return nil
			}
			ui.Done("Removed %d tunnel%s of %s", n, map[bool]string{true: "", false: "s"}[n == 1], args[0])
			return nil
		},
	}
	removeCmd.Flags().BoolVar(&all, "all", false, "remove every tunnel of the guest")
	var lsJSON bool
	lsCmd := &cobra.Command{
		Use: "ls [NAME]", Short: "list tunnels", Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			name := ""
			if len(args) == 1 {
				name = args[0]
				if err := local(name); err != nil {
					return err
				}
			}
			return ListTunnels(name, lsJSON)
		},
	}
	lsCmd.Flags().BoolVar(&lsJSON, "json", false, "print JSON")
	c.AddCommand(addCmd, removeCmd, lsCmd)
	return c
}
