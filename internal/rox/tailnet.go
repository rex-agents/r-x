package rox

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

// Exposures: Tailscale on the launcher serves a guest port at an https:// URL, through an SSH
// tunnel to the guest. A funnel (rox funnel) is public; a serve (rox serve) reaches only the tailnet.

var FunnelPorts = []int{443, 8443, 10000}

func tailscaleCLI() (string, error) {
	if p, err := sys.R.LookPath("tailscale"); err == nil {
		return p, nil
	}
	app := "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
	if sys.IsFile(app) {
		return app, nil
	}
	return "", errors.New("Install Tailscale on this machine to serve or funnel guest ports. Rex's own tailnet node can't")
}

// The binary in Tailscale.app starts the GUI without a terminal, as under the service, unless this is set.
var tailscaleEnv = map[string]string{"TAILSCALE_BE_CLI": "1"}

func tailscale(timeout time.Duration, args ...string) (sys.Result, error) {
	cli, err := tailscaleCLI()
	if err != nil {
		return sys.Result{}, err
	}
	return sys.Try(sys.Cmd{Argv: append([]string{cli}, args...), Env: tailscaleEnv, Timeout: timeout})
}

func tailscaleJSON(args ...string) (map[string]any, error) {
	result, err := tailscale(20*time.Second, append(args, "--json")...)
	if err != nil {
		return nil, err
	}
	if result.Code != 0 {
		return nil, fmt.Errorf("tailscale %s failed: %s", strings.Join(args, " "), firstLine(result.Output()))
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(firstNonEmpty(result.Stdout, "{}")), &v); err != nil {
		return nil, fmt.Errorf("tailscale %s didn't print JSON", strings.Join(args, " "))
	}
	return v, nil
}

// exposureKind says whether exposures are public (funnels) or tailnet-only (serves), and holds
// what differs between them: the guest's list, the tailscale and rox subcommands and the wording.
type exposureKind struct {
	public bool
	// command is both the rox and the tailscale subcommand: funnel or serve.
	command string
	// verb, noun and past word messages: "funnels"/"funnel"/"funneled", "serves"/"serve"/"served".
	verb, noun, past string
}

var (
	funnelKind = exposureKind{public: true, command: "funnel", verb: "funnels", noun: "funnel", past: "funneled"}
	serveKind  = exposureKind{public: false, command: "serve", verb: "serves", noun: "serve", past: "served"}
	// exposureKinds are every kind, funnels first.
	exposureKinds = []exposureKind{funnelKind, serveKind}
)

func (k exposureKind) of(g *Guest) []*Exposure {
	if k.public {
		return g.Funnels
	}
	return g.Serves
}

func (k exposureKind) set(g *Guest, list []*Exposure) {
	if list == nil {
		list = []*Exposure{}
	}
	if k.public {
		g.Funnels = list
	} else {
		g.Serves = list
	}
}

// access is the ls column: who can open the URL.
func (k exposureKind) access() string {
	if k.public {
		return "public"
	}
	return "tailnet"
}

func exposureTarget(e *Exposure) string { return fmt.Sprintf("http://127.0.0.1:%d", e.Local) }

func exposurePathArgs(e *Exposure) []string {
	if e.Path != "/" {
		return []string{"--set-path=" + e.Path}
	}
	return nil
}

// onArgs is the tailscale argv that serves e in the background: tailscale serve keeps it on the
// tailnet, and tailscale funnel also puts it on the internet.
func (k exposureKind) onArgs(e *Exposure) []string {
	args := append([]string{k.command, "--bg", "--yes", fmt.Sprintf("--https=%d", e.HTTPS)}, exposurePathArgs(e)...)
	return append(args, exposureTarget(e))
}

func (k exposureKind) offArgs(e *Exposure) []string {
	args := append([]string{k.command, "--yes", fmt.Sprintf("--https=%d", e.HTTPS)}, exposurePathArgs(e)...)
	return append(args, "off")
}

// exposureURL is where Tailscale serves path on https port of the machine named dns.
func exposureURL(dns string, https int, path string) string {
	url := "https://" + dns
	if https != 443 {
		url += fmt.Sprintf(":%d", https)
	}
	return url + path
}

type handlerKey struct {
	https int
	path  string
}

type handler struct {
	proxy  string
	public bool
}

// serveStatus is what this machine's Tailscale serves, from tailscale serve status --json.
type serveStatus struct {
	handlers map[handlerKey]handler
	// public are the HTTPS ports Funnel is on for. Funnel is on or off for a whole port.
	public map[int]bool
	// tcp are ports Tailscale forwards as raw TCP, not as HTTPS sites.
	tcp map[int]bool
}

func tailscaleServeStatus() (serveStatus, error) {
	status, err := tailscaleJSON("serve", "status")
	if err != nil {
		return serveStatus{}, err
	}
	return parseServeStatus(status), nil
}

func keyPort(key string) int {
	port, _ := strconv.Atoi(key[strings.LastIndexByte(key, ':')+1:])
	return port
}

func parseServeStatus(status map[string]any) serveStatus {
	st := serveStatus{handlers: map[handlerKey]handler{}, public: map[int]bool{}, tcp: map[int]bool{}}
	if allow, ok := status["AllowFunnel"].(map[string]any); ok {
		for key, allowed := range allow {
			if allowed == true {
				st.public[keyPort(key)] = true
			}
		}
	}
	if tcp, ok := status["TCP"].(map[string]any); ok {
		for key, v := range tcp {
			if m, _ := v.(map[string]any); m != nil {
				if forward, _ := m["TCPForward"].(string); forward != "" {
					st.tcp[keyPort(key)] = true
				}
			}
		}
	}
	web, _ := status["Web"].(map[string]any)
	for key, site := range web {
		https := keyPort(key)
		siteMap, _ := site.(map[string]any)
		hs, _ := siteMap["Handlers"].(map[string]any)
		for p, h := range hs {
			hm, _ := h.(map[string]any)
			proxy, _ := hm["Proxy"].(string)
			st.handlers[handlerKey{https, p}] = handler{proxy, st.public[https]}
		}
	}
	return st
}

// checkExposure finds what stops guest name from adding a k exposure of port at https and path:
// rox's own exposures in guests, then what Tailscale already serves. It returns the guest's
// exposure of that kind at the same address, which the new one replaces.
func checkExposure(k exposureKind, name string, guests []*Guest, st serveStatus, port, https int, path string) (*Exposure, error) {
	var previous *Exposure
	ours := map[handlerKey]bool{}
	for _, o := range guests {
		for _, kk := range exposureKinds {
			for _, e := range kk.of(o) {
				ours[handlerKey{e.HTTPS, e.Path}] = true
				switch {
				case kk != k && o.Name == name && e.Port == port:
					return nil, fmt.Errorf("Port %d of %s is already %s at %s (%s). Remove it first with rox %s remove %s %d",
						port, name, kk.past, e.URL, kk.access(), kk.command, name, port)
				case kk != k && e.HTTPS == https:
					return nil, fmt.Errorf("%s already %s HTTPS port %d to the %s, and Tailscale makes a whole port public or tailnet-only. Pick another with --https",
						o.Name, kk.verb, https, map[bool]string{true: "internet", false: "tailnet"}[kk.public])
				case kk == k && e.HTTPS == https && e.Path == path:
					if o.Name != name {
						return nil, fmt.Errorf("%s already %s port %d at %s. Pick another with --https or --path", o.Name, kk.verb, https, path)
					}
					previous = e
				}
			}
		}
	}
	if st.tcp[https] {
		return nil, fmt.Errorf("Tailscale already forwards TCP port %d. Pick another with --https, or turn it off with tailscale serve", https)
	}
	if h, ok := st.handlers[handlerKey{https, path}]; ok && previous == nil {
		return nil, fmt.Errorf("Tailscale already serves %s on port %d at %s. Pick another with --https or --path, or turn it off with tailscale %s", h.proxy, https, path, k.command)
	}
	for key, h := range st.handlers {
		if key.https != https || ours[key] {
			continue
		}
		if k.public && !h.public {
			return nil, fmt.Errorf("Tailscale serves %s on port %d at %s to the tailnet only, and Funnel would make it public too. Pick another with --https", h.proxy, https, key.path)
		}
		if !k.public && h.public {
			return nil, fmt.Errorf("Tailscale funnels %s on port %d at %s, and serving the port would take it off the internet. Pick another with --https", h.proxy, https, key.path)
		}
	}
	return previous, nil
}

// The tunnel to a guest port is shared by every exposure of that port, and named after it.
func exposureSocket(g *Guest, e *Exposure) string {
	return filepath.Join(g.Runtime(), fmt.Sprintf("f%d", e.Port))
}

func exposureTunnelUp(g *Guest, e *Exposure) bool {
	sock := exposureSocket(g, e)
	return sys.IsSocket(sock) && sys.Status(sshCommand(g, "-S", sock, "-O", "check")...) == 0
}

// openExposureTunnel tunnels a launcher port to the guest port, picking a new launcher port if
// it's taken. It reports whether the launcher port changed.
func openExposureTunnel(g *Guest, e *Exposure) (bool, error) {
	if exposureTunnelUp(g, e) {
		return false, nil
	}
	if err := ensureRuntimeDirs(g); err != nil {
		return false, err
	}
	changed := false
	for attempt := 0; attempt < 2; attempt++ {
		result, err := sys.Try(sys.Cmd{Timeout: 20 * time.Second, Argv: sshCommand(g, "-fNM", "-S", exposureSocket(g, e),
			"-o", "ControlPersist=no", "-E", g.Log("ssh-tunnel.log"), "-o", "ForwardAgent=no", "-o", "ExitOnForwardFailure=yes",
			"-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", e.Local, e.Port))})
		if err == nil && result.Code == 0 {
			return changed, nil
		}
		e.Local, changed = sys.FreePort(), true
	}
	return changed, fmt.Errorf("Could not tunnel to port %d in %s. See %s", e.Port, g.Name, g.Log("ssh-tunnel.log"))
}

func closeExposureTunnel(g *Guest, e *Exposure) {
	if sock := exposureSocket(g, e); sys.IsSocket(sock) {
		sys.Status(sshCommand(g, "-S", sock, "-O", "exit")...)
	}
}

// closeExposureTunnels closes every tunnel of the guest's exposures and rox tunnels.
func closeExposureTunnels(g *Guest) {
	for _, e := range g.exposures() {
		closeExposureTunnel(g, e.Exposure)
	}
	for _, t := range g.Tunnels {
		closeExposureTunnel(g, t)
	}
}

func exposureOn(k exposureKind, e *Exposure) error {
	result, err := tailscale(30*time.Second, k.onArgs(e)...)
	var timeout *sys.TimeoutError
	if errors.As(err, &timeout) {
		what := "Serve"
		if k.public {
			what = "Funnel"
		}
		return fmt.Errorf("Tailscale is waiting for %s to be enabled. %s", what, strings.TrimSpace(timeout.Stdout))
	}
	if err != nil {
		return err
	}
	if result.Code != 0 {
		return fmt.Errorf("Tailscale couldn't %s port %d: %s", k.command, e.HTTPS, firstLine(result.Output()))
	}
	return nil
}

func exposureOff(k exposureKind, e *Exposure) error {
	_, err := tailscale(30*time.Second, k.offArgs(e)...)
	return err
}

// kindExposure is an exposure with its kind, for code that handles funnels and serves together.
type kindExposure struct {
	*Exposure
	kind exposureKind
}

func (g *Guest) exposures() []kindExposure {
	var all []kindExposure
	for _, k := range exposureKinds {
		for _, e := range k.of(g) {
			all = append(all, kindExposure{e, k})
		}
	}
	return all
}

// restoreExposures brings funnels and serves back after a restart: it reopens their tunnels and
// tells Tailscale again where any that moved or went missing are. Problems are reported, not
// returned, so an exposure never keeps the guest itself from coming back.
func restoreExposures(g *Guest) bool {
	// rox tunnels first: exposures of the same port share their SSH tunnel.
	opened, failed, moved := restoreTunnels(g)
	all := g.exposures()
	if len(all) == 0 {
		if len(moved) > 0 {
			g.MustSave()
		}
		return false
	}
	st, err := tailscaleServeStatus()
	if err != nil {
		ui.Warn("Could not restore the funnels and serves for %s: %s", g.Name, firstLine(err.Error()))
		if len(moved) > 0 {
			g.MustSave()
		}
		return false
	}
	for _, e := range all {
		if opened[e.Port] || failed[e.Port] {
			continue // the port's tunnel is shared
		}
		opened[e.Port] = true
		changed, err := openExposureTunnel(g, e.Exposure)
		if err != nil {
			ui.Warn("Could not restore %s: %s", e.URL, firstLine(err.Error()))
			failed[e.Port] = true
			continue
		}
		if changed {
			moved[e.Port] = true
			// The exposures and tunnels of a port share its SSH tunnel, so they all move with it.
			setPortLocal(g, e.Port, e.Local)
		}
	}
	restored := false
	for _, e := range all {
		if failed[e.Port] {
			continue
		}
		h := st.handlers[handlerKey{e.HTTPS, e.Path}]
		if moved[e.Port] || h.proxy != exposureTarget(e.Exposure) || h.public != e.kind.public {
			if err := exposureOn(e.kind, e.Exposure); err != nil {
				ui.Warn("Could not restore %s: %s", e.URL, firstLine(err.Error()))
				continue
			}
			restored = true
		}
	}
	if restored || len(moved) > 0 {
		g.MustSave()
	}
	return restored
}

// stopExposures takes chosen exposures of kind k off Tailscale and closes the tunnels no kept
// exposure still uses. The record keeps them.
func stopExposures(g *Guest, k exposureKind, chosen []*Exposure) {
	for _, e := range chosen {
		if err := exposureOff(k, e); err != nil {
			ui.Warn("Could not turn off %s. Run tailscale %s status to check (%v)", e.URL, k.command, err)
		}
	}
	inUse := map[int]bool{}
	for _, e := range g.exposures() {
		if !containsExposure(chosen, e.Exposure) {
			inUse[e.Port] = true
		}
	}
	for _, t := range g.Tunnels {
		inUse[t.Port] = true
	}
	for _, e := range chosen {
		if !inUse[e.Port] {
			closeExposureTunnel(g, e)
		}
	}
}

// stopAllExposures takes every funnel and serve of the guest off Tailscale, for stop and down.
func stopAllExposures(g *Guest) {
	for _, e := range g.exposures() {
		if err := exposureOff(e.kind, e.Exposure); err != nil {
			ui.Warn("Could not turn off %s. Run tailscale %s status to check (%v)", e.URL, e.kind.command, err)
		}
	}
	closeExposureTunnels(g)
}

func containsExposure(list []*Exposure, e *Exposure) bool {
	for _, x := range list {
		if x == e {
			return true
		}
	}
	return false
}

// ExposureJSON is one line of rox funnel ls --json and rox serve ls --json.
type ExposureJSON struct {
	Guest  string `json:"guest"`
	Port   int    `json:"port"`
	HTTPS  int    `json:"https"`
	Path   string `json:"path"`
	URL    string `json:"url"`
	Access string `json:"access"`
}

// listExposures prints a guest's exposures of the given kinds, or those of every guest here.
// With both kinds it adds an access column: public or tailnet.
func listExposures(kinds []exposureKind, name string, asJSON bool) error {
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
	lines := []ExposureJSON{}
	var rows [][]string
	for _, g := range guests {
		for _, k := range kinds {
			for _, e := range k.of(g) {
				lines = append(lines, ExposureJSON{g.Name, e.Port, e.HTTPS, e.Path, e.URL, k.access()})
				row := []string{ui.Accent(e.URL), strconv.Itoa(e.Port), g.Name}
				if len(kinds) > 1 {
					row = []string{ui.Accent(e.URL), k.access(), strconv.Itoa(e.Port), g.Name}
				}
				rows = append(rows, row)
			}
		}
	}
	if asJSON {
		RecordJSON(map[string]any{"schema": 1, "exposures": lines})
		return nil
	}
	main := kinds[len(kinds)-1]
	if len(rows) == 0 {
		who := "No guest here has"
		if name != "" {
			who = name + " has no"
		}
		what := "funnels"
		if len(kinds) > 1 {
			what = "serves or funnels"
		}
		ui.Skip("%s %s", who, what)
		ui.Hint("Start one with " + ui.Code("rox "+main.command+" add "+firstNonEmpty(name, "NAME")+" PORT"))
		return nil
	}
	if len(kinds) > 1 {
		ui.Table([]string{"url", "access", "port", "guest"}, rows)
	} else {
		ui.Table([]string{"url", "port", "guest"}, rows)
	}
	return nil
}

// removeExposures takes a guest's exposures of kind k for port, or all of them, off Tailscale for good.
func removeExposures(k exposureKind, name string, port int) error {
	var chosen []*Exposure
	err := withGuest(name, true, func(g *Guest) error {
		var kept []*Exposure
		for _, e := range k.of(g) {
			if port == 0 || e.Port == port {
				chosen = append(chosen, e)
			} else {
				kept = append(kept, e)
			}
		}
		if len(chosen) == 0 {
			return nil
		}
		stopExposures(g, k, chosen)
		k.set(g, kept)
		return g.Save()
	})
	if err != nil {
		return err
	}
	if len(chosen) == 0 {
		which := "s"
		if port != 0 {
			which = fmt.Sprintf(" for port %d", port)
		}
		ui.Skip("%s has no %s%s", name, k.noun, which)
	}
	for _, e := range chosen {
		if k.public {
			ui.Done("Stopped funneling %s to port %d on %s", e.URL, e.Port, name)
		} else {
			ui.Done("Stopped serving %s to port %d on %s", e.URL, e.Port, name)
		}
	}
	return nil
}

// addExposure serves a guest port through this machine's Tailscale: on the tailnet, and with a
// funnel on the internet too. It prints and returns the URL.
func addExposure(k exposureKind, name string, port, https int, path string) (string, error) {
	ui.Header(k.command+" add", fmt.Sprintf("%s:%d", name, port))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	var entry *Exposure
	err := withGuest(name, true, func(g *Guest) error {
		if g.Stopped {
			return fmt.Errorf("%s is stopped. Start it with rox start %s", name, name)
		}
		if g.Phase != "ready" {
			return fmt.Errorf("%s is not ready", name)
		}
		if _, err := tailscaleCLI(); err != nil {
			return err
		}
		if _, err := resumeGuest(g, 120*time.Second, false); err != nil {
			return err
		}
		// Each address serves one target, and Tailscale makes a whole HTTPS port public or not,
		// so don't take an address or a port that's already in use the other way.
		guests := []*Guest{g}
		for _, other := range LocalGuests() {
			if other.Name != name {
				guests = append(guests, other)
			}
		}
		st, err := tailscaleServeStatus()
		if err != nil {
			return err
		}
		previous, err := checkExposure(k, name, guests, st, port, https, path)
		if err != nil {
			return err
		}
		var kept []*Exposure
		for _, e := range k.of(g) {
			if e != previous {
				kept = append(kept, e)
			}
		}
		k.set(g, kept)
		// Another exposure or rox tunnel of the port shares its tunnel; the replaced one's tunnel
		// goes when unused.
		local := portLocal(g, port)
		if previous != nil && previous.Port == port {
			local = previous.Local
		} else if previous != nil && !portInUse(g, previous.Port) {
			closeExposureTunnel(g, previous)
		}
		if local == 0 {
			local = sys.FreePort()
		}
		status, err := tailscaleJSON("status")
		if err != nil {
			return err
		}
		self, _ := status["Self"].(map[string]any)
		dns, _ := self["DNSName"].(string)
		dns = strings.TrimRight(dns, ".")
		if dns == "" {
			return errors.New("tailscale status didn't report this machine's tailnet name. Is Tailscale signed in?")
		}
		url := exposureURL(dns, https, path)
		entry = &Exposure{Port: port, HTTPS: https, Path: path, Local: local, URL: url}
		gerund := map[bool]string{true: "Funneling", false: "Serving"}[k.public]
		s := ui.Start("%s %s", gerund, url)
		changed, err := openExposureTunnel(g, entry)
		if err != nil {
			s.Fail(err)
			return err
		}
		if changed {
			// The tunnel moved, so the port's other exposures point at the new launcher port too.
			setPortLocal(g, port, entry.Local)
			for _, e := range g.exposures() {
				if e.Port == port {
					e.Local = entry.Local
					if err := exposureOn(e.kind, e.Exposure); err != nil {
						ui.Warn("Could not move %s to the new tunnel: %s", e.URL, firstLine(err.Error()))
					}
				}
			}
		}
		if err := exposureOn(k, entry); err != nil {
			if !portInUse(g, port) {
				closeExposureTunnel(g, entry)
			}
			s.Fail(err)
			return err
		}
		s.Done("%s %s to port %d", gerund, ui.Accent(url), port)
		k.set(g, append(k.of(g), entry))
		return g.Save()
	})
	if err != nil {
		return "", err
	}
	if k.public {
		ui.Warn("Anyone on the internet can open it")
	} else {
		ui.Info("Only devices on your tailnet can open it")
	}
	ui.Hint("Stop it with " + ui.Code(fmt.Sprintf("rox %s remove %s %d", k.command, name, port)))
	return entry.URL, nil
}

// resumeGuest is resume, which tests replace.
var resumeGuest = resume

// portInUse reports whether any of the guest's exposures or rox tunnels uses its port.
func portInUse(g *Guest, port int) bool {
	for _, e := range g.exposures() {
		if e.Port == port {
			return true
		}
	}
	return tunnelFor(g, port) != nil
}

// AddFunnel puts a guest port on the internet through this machine's Tailscale.
func AddFunnel(name string, port, https int, path string) error {
	_, err := addExposure(funnelKind, name, port, https, path)
	return err
}

// AddServe puts a guest port on the tailnet, and only the tailnet, through this machine's Tailscale.
func AddServe(name string, port, https int, path string) error {
	_, err := addExposure(serveKind, name, port, https, path)
	return err
}

// RemoveFunnels takes a guest's funnels for port, or all of them (port 0), off the internet for good.
func RemoveFunnels(name string, port int) error { return removeExposures(funnelKind, name, port) }

// RemoveServes takes a guest's serves for port, or all of them (port 0), off the tailnet for good.
func RemoveServes(name string, port int) error { return removeExposures(serveKind, name, port) }

// ListFunnels prints a guest's funnels, or every funnel of this machine's guests.
func ListFunnels(name string, asJSON bool) error {
	return listExposures([]exposureKind{funnelKind}, name, asJSON)
}

// ListServes prints a guest's serves and funnels together, or those of every guest here.
func ListServes(name string, asJSON bool) error {
	return listExposures(exposureKinds, name, asJSON)
}

// TailnetName is this machine's Tailscale DNS name, like mac.tail1234.ts.net.
func TailnetName() (string, error) {
	status, err := tailscaleJSON("status")
	if err != nil {
		return "", err
	}
	self, _ := status["Self"].(map[string]any)
	dns, _ := self["DNSName"].(string)
	dns = strings.TrimRight(dns, ".")
	if dns == "" {
		return "", errors.New("tailscale status didn't report this machine's tailnet name. Is Tailscale signed in?")
	}
	return dns, nil
}

// ServeLocal puts a port of this machine (127.0.0.1:local) on Tailscale at the root of one of
// the HTTPS ports in candidates, in order: with a funnel on the internet when public, else on the
// tailnet only. A port already serving that same target is reused. Ports that rox's guests or
// anything else use for something else, or the other way (public or tailnet-only), are skipped.
// It returns the HTTPS port and URL. rux's review host uses it for its two listeners.
func ServeLocal(public bool, candidates []int, local int) (int, string, error) {
	k := serveKind
	if public {
		k = funnelKind
	}
	dns, err := TailnetName()
	if err != nil {
		return 0, "", err
	}
	st, err := tailscaleServeStatus()
	if err != nil {
		return 0, "", err
	}
	target := fmt.Sprintf("http://127.0.0.1:%d", local)
	var reasons []string
	for _, https := range candidates {
		if public && !containsInt(FunnelPorts, https) {
			reasons = append(reasons, fmt.Sprintf("%d isn't a Funnel port", https))
			continue
		}
		if why := localPortConflict(st, k, https, target); why != "" {
			reasons = append(reasons, why)
			continue
		}
		e := &Exposure{HTTPS: https, Path: "/", Local: local}
		if h, ok := st.handlers[handlerKey{https, "/"}]; !ok || h.proxy != target || h.public != public {
			if err := exposureOn(k, e); err != nil {
				return 0, "", err
			}
		}
		return https, exposureURL(dns, https, "/"), nil
	}
	return 0, "", fmt.Errorf("no free HTTPS port to %s on: %s", k.command, strings.Join(reasons, "; "))
}

// localPortConflict says why https can't serve target with kind k, or "".
func localPortConflict(st serveStatus, k exposureKind, https int, target string) string {
	if st.tcp[https] {
		return fmt.Sprintf("Tailscale forwards TCP on %d", https)
	}
	for key, h := range st.handlers {
		if key.https != https {
			continue
		}
		if h.public != k.public {
			return fmt.Sprintf("%d is %s", https, map[bool]string{true: "funneled to the internet", false: "served to the tailnet only"}[h.public])
		}
		if key.path == "/" && h.proxy != target {
			return fmt.Sprintf("%d already serves %s", https, h.proxy)
		}
	}
	return ""
}

// StopServeLocal takes what ServeLocal put on https off Tailscale.
func StopServeLocal(public bool, https int) error {
	k := serveKind
	if public {
		k = funnelKind
	}
	return exposureOff(k, &Exposure{HTTPS: https, Path: "/"})
}
