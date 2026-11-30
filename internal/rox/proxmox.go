package rox

// Proxmox VE guests, driven through the node's REST API (proxmox_api.go):
//
//	proxmox      an LXC container from a CT template (vztmpl)
//	proxmox-vm   a Linux VM cloned from a cloud-init template VM
//
// Both get the workspace user, sshd and what rox's bootstrap needs from a setup script run over
// SSH once the guest's host key is pinned, so stock templates work. The host key is checked
// against what Proxmox itself reports, never trusted from the network alone: for a container,
// the fingerprint in its create task's log; for a VM, the key file read through the QEMU guest
// agent. Guests reach rux and other devices over the tailnet, like cloud guests.

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

const (
	proxmoxDefaultCPUs   = 2
	proxmoxDefaultMemory = "4G"
	proxmoxDefaultDisk   = 16
	proxmoxDefaultBridge = "vmbr0"
	proxmoxDefaultStore  = "local-lvm"
	proxmoxTag           = "rox"
	// proxmoxTokenEnv holds the API token, ahead of the config's token_file.
	proxmoxTokenEnv = "ROX_PROXMOX_TOKEN"
)

// proxmoxBackends are the backends that run on Proxmox VE, by name. Each flavor registers
// itself with registerProxmox, so the Windows VMs can add theirs from their own file.
var proxmoxBackends = map[string]Backend{}

// registerProxmox adds a Proxmox backend: rox up NAME, its .rox.json section, and backendFor.
func registerProxmox(name string, b Backend) {
	proxmoxBackends[name] = b
	if !contains(Backends, name) {
		Backends = append(Backends, name)
	}
	// A branch may size its guest, but not pick what the launcher's node runs it from.
	ProjectKeys[name] = []string{"cpus", "memory"}
	CloudKeys[name] = proxmoxKeys
}

func init() {
	registerProxmox("proxmox", proxmoxLXC{})
	registerProxmox("proxmox-vm", proxmoxVM{})
}

func isProxmox(backend string) bool { _, ok := proxmoxBackends[backend]; return ok }

// proxmoxKeys are the proxmox section's own settings, which only the launcher's config sets.
var proxmoxKeys = []string{"url", "node", "token_file", "fingerprint", "insecure", "storage", "bridge", "vlan",
	"pool", "disk", "template", "vm_template", "full_clone", "trust_scanned_host_key", "nesting"}

// ProxmoxSettings are the config's proxmox section, with a proxmox-vm (or other flavor's)
// section laid over it.
type ProxmoxSettings struct {
	ProxmoxConn
	TokenFile string
	Storage   string
	Bridge    string
	// BridgeSet says the config named a bridge, which a VM then gets in place of its template's.
	BridgeSet bool
	VLAN      int
	Pool      string
	Disk      int
	// Template is the CT template volume, such as local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst.
	Template string
	// VMTemplate is the VMID (or name) of the template VM proxmox-vm clones.
	VMTemplate string
	FullClone  bool
	// Nesting turns on the container feature systemd and Docker need inside unprivileged containers.
	Nesting bool
	// TrustScannedHostKey takes a container's host key from the network when its create log
	// has no fingerprint to check it against.
	TrustScannedHostKey bool
	// Raw is the merged section, for flavor-specific settings.
	Raw map[string]any
}

// proxmoxSection merges the proxmox section with the flavor's own, which wins.
func proxmoxSection(c *Config, backend string) (map[string]any, error) {
	base, err := c.Section("proxmox")
	if err != nil {
		return nil, err
	}
	merged := map[string]any{}
	for k, v := range base {
		merged[k] = v
	}
	if backend != "proxmox" {
		own, err := c.Section(backend)
		if err != nil {
			return nil, err
		}
		for k, v := range own {
			merged[k] = v
		}
	}
	return merged, nil
}

var proxmoxStoragePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]*$`)

// proxmoxSettings checks the merged settings. where names the config in errors.
func proxmoxSettings(settings map[string]any, where string) (*ProxmoxSettings, error) {
	text := func(key string) (string, error) {
		raw, present := settings[key]
		value, ok := raw.(string)
		if present && raw != nil && (!ok || strings.HasPrefix(value, "-")) {
			return "", fmt.Errorf("Expected text for proxmox.%s in %s", key, where)
		}
		return strings.TrimSpace(value), nil
	}
	flag := func(key string) (bool, error) {
		raw, present := settings[key]
		if !present || raw == nil {
			return false, nil
		}
		b, ok := raw.(bool)
		if !ok {
			return false, fmt.Errorf("Expected true or false for proxmox.%s in %s", key, where)
		}
		return b, nil
	}
	p := &ProxmoxSettings{Raw: settings, FullClone: true, Nesting: true}
	var err error
	for key, dst := range map[string]*string{"url": &p.URL, "node": &p.Node, "token_file": &p.TokenFile,
		"fingerprint": &p.Fingerprint, "storage": &p.Storage, "bridge": &p.Bridge, "pool": &p.Pool, "template": &p.Template} {
		if *dst, err = text(key); err != nil {
			return nil, err
		}
	}
	switch v := settings["vm_template"].(type) {
	case nil:
	case string:
		p.VMTemplate = strings.TrimSpace(v)
	case float64:
		if n, ok := intSetting(v); ok && n >= 100 {
			p.VMTemplate = strconv.Itoa(n)
		} else {
			return nil, fmt.Errorf("Expected a VMID for proxmox.vm_template in %s", where)
		}
	default:
		return nil, fmt.Errorf("Expected a VMID or VM name for proxmox.vm_template in %s", where)
	}
	if p.Insecure, err = flag("insecure"); err != nil {
		return nil, err
	}
	if p.TrustScannedHostKey, err = flag("trust_scanned_host_key"); err != nil {
		return nil, err
	}
	if _, set := settings["full_clone"]; set {
		if p.FullClone, err = flag("full_clone"); err != nil {
			return nil, err
		}
	}
	if _, set := settings["nesting"]; set {
		if p.Nesting, err = flag("nesting"); err != nil {
			return nil, err
		}
	}
	p.Disk = proxmoxDefaultDisk
	if raw, ok := settings["disk"]; ok && raw != nil {
		n, ok := intSetting(raw)
		if _, isBool := raw.(bool); !ok || isBool || n < 1 {
			return nil, fmt.Errorf("Expected a whole number of GB for proxmox.disk in %s", where)
		}
		p.Disk = n
	}
	if raw, ok := settings["vlan"]; ok && raw != nil {
		n, ok := intSetting(raw)
		if _, isBool := raw.(bool); !ok || isBool || n < 1 || n > 4094 {
			return nil, fmt.Errorf("Expected a VLAN tag from 1 to 4094 for proxmox.vlan in %s", where)
		}
		p.VLAN = n
	}
	p.BridgeSet = p.Bridge != ""
	p.Bridge = firstNonEmpty(p.Bridge, proxmoxDefaultBridge)
	p.Storage = firstNonEmpty(p.Storage, proxmoxDefaultStore)
	for key, value := range map[string]string{"storage": p.Storage, "bridge": p.Bridge, "pool": p.Pool} {
		if value != "" && !proxmoxStoragePattern.MatchString(value) {
			return nil, fmt.Errorf("Expected a name for proxmox.%s in %s, not %q", key, where, value)
		}
	}
	if p.URL == "" || p.Node == "" {
		return nil, fmt.Errorf("Set proxmox.url (such as https://pve.example.net:8006) and proxmox.node in %s. See docs/rox/proxmox.md", where)
	}
	if p.TokenFile != "" {
		p.TokenFile = sys.Expand(p.TokenFile)
	}
	if p.Token, err = proxmoxToken(p.TokenFile); err != nil {
		return nil, err
	}
	if _, err := newProxmoxClient(p.ProxmoxConn); err != nil {
		return nil, err
	}
	return p, nil
}

// proxmoxToken is the API token from ROX_PROXMOX_TOKEN, or else the token file.
func proxmoxToken(file string) (string, error) {
	if t := strings.TrimSpace(os.Getenv(proxmoxTokenEnv)); t != "" {
		return t, nil
	}
	if file == "" {
		return "", fmt.Errorf("Set proxmox.token_file to a file holding the API token, or set %s. See docs/rox/proxmox.md", proxmoxTokenEnv)
	}
	return proxmoxTokenFromFile(file)
}

// applyProxmox records the node on a new guest, for the commands that run after rox up.
func (p *ProxmoxSettings) applyTo(g *Guest) {
	g.ProxmoxURL, g.ProxmoxNode, g.ProxmoxFingerprint, g.ProxmoxInsecure = p.URL, p.Node, p.Fingerprint, p.Insecure
	g.ProxmoxTokenFile = p.TokenFile
	g.ProxmoxStorage, g.ProxmoxBridge, g.ProxmoxVLAN, g.ProxmoxPool = p.Storage, p.Bridge, p.VLAN, p.Pool
	if !p.BridgeSet {
		g.ProxmoxBridge = ""
	}
	g.Disk, g.ProxmoxFullClone, g.ProxmoxTrustScan = p.Disk, p.FullClone, p.TrustScannedHostKey
	g.ProxmoxNoNesting = !p.Nesting
}

// proxmoxClientFor signs in to the guest's node.
func proxmoxClientFor(g *Guest) (*proxmoxClient, error) {
	token, err := proxmoxToken(g.ProxmoxTokenFile)
	if err != nil {
		return nil, err
	}
	return newProxmoxClient(ProxmoxConn{URL: g.ProxmoxURL, Node: g.ProxmoxNode, Token: token,
		Fingerprint: g.ProxmoxFingerprint, Insecure: g.ProxmoxInsecure})
}

// checkProxmox makes sure rox up can reach and sign in to the node before it names a guest.
func checkProxmox(p *ProxmoxSettings) error {
	c, err := newProxmoxClient(p.ProxmoxConn)
	if err != nil {
		return err
	}
	return ui.Run("Checking the Proxmox node "+p.Node, "Proxmox node "+p.Node+" is reachable", func(s *ui.Step) error {
		v, err := c.nodeOnline()
		if err == nil {
			s.Note("Proxmox VE " + v)
		}
		return err
	})
}

// nodeOnline checks the token signs in and the node is online, and returns its release.
func (c *proxmoxClient) nodeOnline() (string, error) {
	v, err := c.version()
	if err != nil {
		return "", err
	}
	var nodes []struct {
		Node   string `json:"node"`
		Status string `json:"status"`
	}
	if err := c.get("/nodes", nil, &nodes); err != nil {
		return "", err
	}
	var names []string
	for _, n := range nodes {
		if n.Node == c.node {
			if n.Status != "" && n.Status != "online" {
				return "", fmt.Errorf("The Proxmox node %s is %s", c.node, n.Status)
			}
			return v, nil
		}
		names = append(names, n.Node)
	}
	return "", fmt.Errorf("No Proxmox node named %s. The token sees: %s", c.node, firstNonEmpty(strings.Join(names, ", "), "none"))
}

// ProxmoxReady checks that this machine's rox config (configPath, or the default) can launch
// guests of a proxmox backend: the node and a template are set, the token is readable, and the
// node's API answers within timeout. rux uses it as a capability check.
func ProxmoxReady(configPath, backend string, timeout time.Duration) error {
	if !isProxmox(backend) {
		return fmt.Errorf("%s isn't a Proxmox backend", backend)
	}
	config, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	if _, ok := config.Data["proxmox"]; !ok {
		return fmt.Errorf("no proxmox section in %s", config.Path)
	}
	section, err := proxmoxSection(config, backend)
	if err != nil {
		return err
	}
	p, err := proxmoxSettings(section, config.Path)
	if err != nil {
		return err
	}
	switch {
	case backend == "proxmox" && p.Template == "":
		return fmt.Errorf("set proxmox.template in %s", config.Path)
	case backend == "proxmox-vm" && p.VMTemplate == "":
		return fmt.Errorf("set proxmox.vm_template in %s", config.Path)
	}
	if backend == proxmoxWindowsName {
		if _, err := windowsSettings(p, "", config.Path); err != nil {
			return err
		}
	}
	c, err := newProxmoxClient(p.ProxmoxConn)
	if err != nil {
		return err
	}
	c.http.Timeout = timeout
	_, err = c.nodeOnline()
	return err
}

func proxmoxMegabytes(g *Guest) int {
	return memoryMegabytes(firstNonEmpty(g.Memory, proxmoxDefaultMemory))
}

func proxmoxCPUs(g *Guest) int {
	if g.CPUs > 0 {
		return g.CPUs
	}
	return proxmoxDefaultCPUs
}

// proxmoxNet is a net0 value on the guest's bridge.
func proxmoxNet(g *Guest, model string) string {
	net := model + ",bridge=" + firstNonEmpty(g.ProxmoxBridge, proxmoxDefaultBridge)
	if g.ProxmoxVLAN > 0 {
		net += ",tag=" + strconv.Itoa(g.ProxmoxVLAN)
	}
	return net
}

func proxmoxDescription(g *Guest) string {
	return "rox guest " + g.Name + ". rox down " + g.Name + " removes it."
}

// proxmoxOwned reports whether the guest's VMID still holds this guest, by its name, so rox never
// stops or deletes a guest that took over a VMID after ours went away.
func proxmoxOwned(c *proxmoxClient, kind string, g *Guest) (bool, error) {
	if g.ProxmoxVMID == 0 {
		return false, nil
	}
	cfg, err := c.guestConfig(kind, g.ProxmoxVMID)
	if proxmoxMissing(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	key := map[string]string{"lxc": "hostname", "qemu": "name"}[kind]
	return cfg[key] == g.Name, nil
}

func proxmoxState(kind string, g *Guest) (string, error) {
	c, err := proxmoxClientFor(g)
	if err != nil {
		return "", err
	}
	owned, err := proxmoxOwned(c, kind, g)
	if err != nil || !owned {
		return "missing", err
	}
	status, err := c.guestStatus(kind, g.ProxmoxVMID)
	if proxmoxMissing(err) {
		return "missing", nil
	}
	if err != nil {
		return "", err
	}
	if status == "running" {
		return "running", nil
	}
	return "stopped", nil
}

func proxmoxStart(kind string, g *Guest, boot time.Duration) error {
	c, err := proxmoxClientFor(g)
	if err != nil {
		return err
	}
	return c.startGuest(kind, g.ProxmoxVMID, boot+time.Minute)
}

func proxmoxStop(kind string, g *Guest) error {
	c, err := proxmoxClientFor(g)
	if err != nil {
		return err
	}
	return c.shutdownGuest(kind, g.ProxmoxVMID, 60*time.Second)
}

func proxmoxDestroy(kind string, g *Guest) error {
	if g.ProxmoxVMID == 0 || g.ProxmoxURL == "" {
		return nil
	}
	c, err := proxmoxClientFor(g)
	if err != nil {
		return err
	}
	owned, err := proxmoxOwned(c, kind, g)
	if err != nil || !owned {
		return err
	}
	if status, err := c.guestStatus(kind, g.ProxmoxVMID); err != nil {
		return err
	} else if status != "stopped" {
		if err := c.stopGuest(kind, g.ProxmoxVMID); err != nil {
			return err
		}
	}
	err = c.deleteGuest(kind, g.ProxmoxVMID)
	if proxmoxMissing(err) {
		return nil
	}
	return err
}

// pickIPv4 is the address SSH reaches a guest at: the first global IPv4 on an interface that
// isn't loopback or one a guest makes for itself, such as Docker's bridge or Tailscale.
func pickIPv4(candidates map[string][]string) (string, bool) {
	var names []string
	for name := range candidates {
		names = append(names, name)
	}
	sort.Strings(names)
	skip := []string{"lo", "docker", "br-", "veth", "tailscale", "virbr", "cni", "flannel", "podman"}
	for _, name := range names {
		skipped := false
		for _, prefix := range skip {
			if strings.HasPrefix(name, prefix) {
				skipped = true
			}
		}
		if skipped {
			continue
		}
		for _, value := range candidates[name] {
			if prefix, err := netip.ParsePrefix(value); err == nil {
				value = prefix.Addr().String()
			}
			addr, err := netip.ParseAddr(value)
			if err == nil && addr.Is4() && !addr.IsLoopback() && !addr.IsLinkLocalUnicast() {
				return addr.String(), true
			}
		}
	}
	return "", false
}

// keyFingerprint is an OpenSSH public key's SHA256 fingerprint, as ssh-keygen -l prints it.
func keyFingerprint(key string) (string, error) {
	fields := strings.Fields(key)
	if len(fields) < 2 {
		return "", errors.New("Expected an OpenSSH public key")
	}
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		return "", errors.New("Expected an OpenSSH public key")
	}
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), nil
}

// scanHostKey is the guest's ed25519 host key as its SSH server presents it on the network.
func scanHostKey(host string, port int) (string, error) {
	out, err := sys.OutputWith(sys.Cmd{Argv: []string{"ssh-keyscan", "-T", "5", "-t", "ed25519", "-p", strconv.Itoa(port), host}, Timeout: 15 * time.Second})
	if err != nil {
		return "", err
	}
	for _, line := range sys.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) >= 3 && !strings.HasPrefix(line, "#") && fields[1] == "ssh-ed25519" {
			return fields[1] + " " + fields[2], nil
		}
	}
	return "", fmt.Errorf("%s's SSH server offered no ed25519 host key", host)
}

// pinCheckedHostKey waits until the key the network offers matches what want says it should be,
// and pins it. want returns the expected fingerprint, or "" when it doesn't know yet.
func pinCheckedHostKey(g *Guest, host string, boot time.Duration, what string, want func() (string, error)) error {
	key, err := sys.WaitFor(boot, what, func() (string, bool, error) {
		expected, err := want()
		if err != nil || expected == "" {
			return "", false, err
		}
		scanned, err := scanHostKey(host, 22)
		if err != nil {
			return "", false, err
		}
		fp, err := keyFingerprint(scanned)
		if err != nil {
			return "", false, err
		}
		if expected != fp {
			// Cloud-init may still be replacing the image's keys, so this can settle; say so if it doesn't.
			return "", false, fmt.Errorf("the SSH host key at %s (%s) doesn't match the one Proxmox reports", host, fp)
		}
		return scanned, true, nil
	})
	if err != nil {
		return err
	}
	return pinHost(g, key)
}

// proxmoxSetupScript makes a Proxmox guest a rox guest, as root: the tools rox's bootstrap
// needs, the workspace user with the launch key and sudo (each guest has its own kernel, or for
// a container its own unprivileged user namespace), lingering so Rex outlives SSH sessions, and
// key-only logins. $1 is the login public key; $2 is "lxc" when root's key should be removed.
const proxmoxSetupScript = `set -eu
key=$1
quiet() {
  log=$("$@" 2>&1) || { printf '%s\n' "$log" >&2; exit 1; }
}
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=a
if command -v cloud-init >/dev/null; then
  cloud-init status --wait >/dev/null 2>&1 || true
fi
if command -v apt-get >/dev/null; then
  quiet apt-get update -q
  quiet apt-get install -y -q --no-install-recommends git bash curl ca-certificates tar gzip xz-utils sudo openssh-server perl
elif command -v dnf >/dev/null; then
  quiet dnf install -y git bash curl ca-certificates tar gzip xz sudo openssh-server perl
elif command -v apk >/dev/null; then
  quiet apk add git bash curl ca-certificates tar gzip xz sudo openssh perl shadow
elif command -v pacman >/dev/null; then
  quiet pacman -Syu --noconfirm --needed git bash curl ca-certificates tar gzip xz sudo openssh perl
elif command -v zypper >/dev/null; then
  quiet zypper -n install git bash curl ca-certificates tar gzip xz sudo openssh perl
else
  echo "rox doesn't know this distribution's package manager. Install git, bash, curl and sudo in the template." >&2
  exit 1
fi
if ! id workspace >/dev/null 2>&1; then
  useradd --create-home --shell /bin/bash workspace
  # '*' has no password but isn't locked, which some sshd setups refuse key logins for.
  usermod -p '*' workspace
fi
home=$(getent passwd workspace | cut -d: -f6)
install -d -m 700 -o workspace -g "$(id -gn workspace)" "$home/.ssh"
touch "$home/.ssh/authorized_keys"
grep -qxF "$key" "$home/.ssh/authorized_keys" || printf '%s\n' "$key" >>"$home/.ssh/authorized_keys"
chown workspace "$home/.ssh/authorized_keys"
chmod 600 "$home/.ssh/authorized_keys"
mkdir -p /etc/sudoers.d
printf 'workspace ALL=(ALL) NOPASSWD:ALL\n' >/etc/sudoers.d/90-rox-workspace
chmod 0440 /etc/sudoers.d/90-rox-workspace
if command -v loginctl >/dev/null; then
  loginctl enable-linger workspace || true
fi
mkdir -p /etc/ssh/sshd_config.d
if ! grep -qE '^[[:space:]]*Include[[:space:]]+/etc/ssh/sshd_config\.d/' /etc/ssh/sshd_config; then
  sed -i '1i Include /etc/ssh/sshd_config.d/*.conf' /etc/ssh/sshd_config
fi
settings='PasswordAuthentication no\nPermitRootLogin no\nAllowAgentForwarding yes\nAllowStreamLocalForwarding yes\n'
if sshd -T 2>/dev/null | grep -qi '^kbdinteractiveauthentication '; then
  settings="${settings}KbdInteractiveAuthentication no\n"
fi
printf "$settings" >/etc/ssh/sshd_config.d/05-rox.conf
sshd -t
if [ "${2:-}" = lxc ] && [ -f /root/.ssh/authorized_keys ]; then
  grep -vxF "$key" /root/.ssh/authorized_keys >/root/.ssh/authorized_keys.rox || true
  mv /root/.ssh/authorized_keys.rox /root/.ssh/authorized_keys
fi
for unit in ssh.service sshd.service; do
  systemctl reload-or-restart "$unit" 2>/dev/null || true
done
`

// setupProxmoxGuest runs proxmoxSetupScript over SSH, as root for a container, or for a VM as
// the workspace user cloud-init made, through sudo.
func setupProxmoxGuest(g *Guest, host string, kind string, boot time.Duration) error {
	key, err := sys.ReadTrim(g.Identity + ".pub")
	if err != nil {
		return err
	}
	g.Address, g.Port = host, 22
	argv := []string{"bash", "-c", proxmoxSetupScript, "rox-setup", key, kind}
	if kind == "lxc" {
		g.User = "root"
		defer func() { g.User = "workspace" }()
	} else {
		argv = append([]string{"sudo", "-n"}, argv...)
	}
	if _, err := sys.WaitFor(boot, "an SSH login to "+g.Name, func() (bool, bool, error) {
		_, err := guestRun(g, []string{"true"}, "", 15*time.Second)
		return true, err == nil, err
	}); err != nil {
		return err
	}
	_, err = guestRun(g, argv, "", 20*time.Minute)
	if err != nil {
		return fmt.Errorf("Setting up the workspace user in %s failed: %w", g.Name, err)
	}
	return nil
}

// LXC containers.
type proxmoxLXC struct{}

func (proxmoxLXC) Kind() string  { return "container" }
func (proxmoxLXC) Ensure() error { return nil }

// lxcHostKeyLine finds the ed25519 host key's fingerprint in a container's create log, where
// Proxmox prints each key it makes: "Creating SSH host key 'ssh_host_ed25519_key' - this may
// take some time ..." and then "done: SHA256:… root@HOSTNAME".
var lxcHostKeyLine = regexp.MustCompile(`done:\s*(SHA256:[A-Za-z0-9+/]{43})\b`)

func lxcHostKeyFingerprint(log []string) string {
	for i, line := range log {
		if !strings.Contains(line, "ssh_host_ed25519_key") {
			continue
		}
		for _, next := range log[i:min(i+3, len(log))] {
			if m := lxcHostKeyLine.FindStringSubmatch(next); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

func (b proxmoxLXC) Launch(g *Guest, boot time.Duration, s *ui.Step) (string, int, error) {
	key, err := newLoginKey(g)
	if err != nil {
		return "", 0, err
	}
	c, err := proxmoxClientFor(g)
	if err != nil {
		return "", 0, err
	}
	s.Note("creating container from " + g.Image)
	var upid string
	_, err = c.createWithID(func(id int) { g.ProxmoxVMID = id; g.MustSave() }, func(id int) error {
		params := proxmoxParams{
			"vmid": id, "ostemplate": g.Image, "hostname": g.Name, "description": proxmoxDescription(g), "tags": proxmoxTag,
			"cores": proxmoxCPUs(g), "memory": proxmoxMegabytes(g), "swap": 512,
			"rootfs":          fmt.Sprintf("%s:%d", firstNonEmpty(g.ProxmoxStorage, proxmoxDefaultStore), max(g.Disk, 1)),
			"net0":            "name=eth0," + strings.TrimPrefix(proxmoxNet(g, ""), ",") + ",ip=dhcp",
			"ssh-public-keys": key, "unprivileged": true, "start": false, "onboot": false,
		}
		if !g.ProxmoxNoNesting {
			params["features"] = "nesting=1"
		}
		if g.ProxmoxPool != "" {
			params["pool"] = g.ProxmoxPool
		}
		upid, err = c.task(http.MethodPost, c.nodePath()+"/lxc", params, 20*time.Minute)
		return err
	})
	if err != nil {
		return "", 0, err
	}
	fingerprint := ""
	if upid != "" {
		log, err := c.taskLog(upid)
		if err != nil {
			return "", 0, err
		}
		fingerprint = lxcHostKeyFingerprint(log)
	}
	if fingerprint == "" && !g.ProxmoxTrustScan {
		return "", 0, fmt.Errorf("Proxmox's create log for %s shows no ed25519 host key to check SSH against; the template may lack openssh-server. "+
			"Use a template with it, or set proxmox.trust_scanned_host_key to trust the key the network offers", g.Name)
	}
	s.Note("starting the container")
	if err := c.startGuest("lxc", g.ProxmoxVMID, boot); err != nil {
		return "", 0, err
	}
	s.Note("waiting for its address")
	host, _, err := waitAddress(b, g, boot, "the container's IP address")
	if err != nil {
		return "", 0, err
	}
	s.Note("checking its SSH host key")
	if fingerprint == "" {
		ui.Warn("Trusting the SSH host key %s offers, as proxmox.trust_scanned_host_key says", host)
		key, err := sys.WaitFor(boot, "the container's SSH host key", func() (string, bool, error) {
			key, err := scanHostKey(host, 22)
			return key, err == nil, err
		})
		if err == nil {
			err = pinHost(g, key)
		}
	} else {
		err = pinCheckedHostKey(g, host, boot, "the container's SSH host key", func() (string, error) { return fingerprint, nil })
	}
	if err != nil {
		return "", 0, err
	}
	s.Note("setting up the workspace user")
	if err := setupProxmoxGuest(g, host, "lxc", boot); err != nil {
		return "", 0, err
	}
	return host, 22, nil
}

func (proxmoxLXC) Address(g *Guest) (string, int, error) {
	c, err := proxmoxClientFor(g)
	if err != nil {
		return "", 0, err
	}
	var ifaces []struct {
		Name string `json:"name"`
		Inet string `json:"inet"`
	}
	if err := c.get(c.guestPath("lxc", g.ProxmoxVMID)+"/interfaces", nil, &ifaces); err != nil {
		return "", 0, err
	}
	candidates := map[string][]string{}
	for _, i := range ifaces {
		candidates[i.Name] = append(candidates[i.Name], i.Inet)
	}
	if host, ok := pickIPv4(candidates); ok {
		return host, 22, nil
	}
	return "", 0, fmt.Errorf("container %d has no IPv4 address yet", g.ProxmoxVMID)
}

func (proxmoxLXC) State(g *Guest) (string, error)            { return proxmoxState("lxc", g) }
func (proxmoxLXC) Start(g *Guest, boot time.Duration) error  { return proxmoxStart("lxc", g, boot) }
func (proxmoxLXC) Stop(g *Guest) error                       { return proxmoxStop("lxc", g) }
func (proxmoxLXC) Destroy(g *Guest) error                    { return proxmoxDestroy("lxc", g) }
func (proxmoxLXC) Prebuild(*PrebuildRequest) (string, error) { return "", nil }

// Linux VMs, cloned from a template VM with cloud-init and the QEMU guest agent.
type proxmoxVM struct{}

func (proxmoxVM) Kind() string  { return "VM" }
func (proxmoxVM) Ensure() error { return nil }

// proxmoxTemplateID finds the template VM by VMID or name.
func proxmoxTemplateID(c *proxmoxClient, ref string) (int, error) {
	if id, err := strconv.Atoi(ref); err == nil {
		return id, nil
	}
	var vms []struct {
		VMID     int    `json:"vmid"`
		Name     string `json:"name"`
		Template int    `json:"template"`
	}
	if err := c.get(c.nodePath()+"/qemu", nil, &vms); err != nil {
		return 0, err
	}
	for _, vm := range vms {
		if vm.Name == ref && vm.Template == 1 {
			return vm.VMID, nil
		}
	}
	return 0, fmt.Errorf("No template VM named %s on %s", ref, c.node)
}

var proxmoxDiskKey = regexp.MustCompile(`^(scsi|virtio|sata|ide)\d+$`)

// bootDisk is the VM's first boot disk and its size in GB (0 when unknown).
func bootDisk(cfg map[string]any) (string, int) {
	var disk string
	if boot, _ := cfg["boot"].(string); strings.HasPrefix(boot, "order=") {
		for _, d := range strings.Split(strings.TrimPrefix(boot, "order="), ";") {
			if proxmoxDiskKey.MatchString(d) {
				if v, _ := cfg[d].(string); v != "" && !strings.Contains(v, "media=cdrom") {
					disk = d
					break
				}
			}
		}
	}
	if disk == "" {
		disk, _ = cfg["bootdisk"].(string)
	}
	if disk == "" {
		for _, d := range []string{"scsi0", "virtio0", "sata0", "ide0"} {
			if _, ok := cfg[d]; ok {
				disk = d
				break
			}
		}
	}
	value, _ := cfg[disk].(string)
	for _, part := range strings.Split(value, ",") {
		if size, ok := strings.CutPrefix(part, "size="); ok {
			return disk, sizeGB(size)
		}
	}
	return disk, 0
}

// sizeGB reads a Proxmox size such as 2252M, 8G or 1T, rounding down.
func sizeGB(size string) int {
	if size == "" {
		return 0
	}
	n, err := strconv.ParseFloat(size[:len(size)-1], 64)
	if err != nil {
		return 0
	}
	switch strings.ToUpper(size[len(size)-1:]) {
	case "K":
		return int(n / 1024 / 1024)
	case "M":
		return int(n / 1024)
	case "G":
		return int(n)
	case "T":
		return int(n * 1024)
	}
	return 0
}

func (b proxmoxVM) Launch(g *Guest, boot time.Duration, s *ui.Step) (string, int, error) {
	key, err := newLoginKey(g)
	if err != nil {
		return "", 0, err
	}
	c, err := proxmoxClientFor(g)
	if err != nil {
		return "", 0, err
	}
	template, err := proxmoxTemplateID(c, g.Image)
	if err != nil {
		return "", 0, err
	}
	s.Note(fmt.Sprintf("cloning template VM %d", template))
	_, err = c.createWithID(func(id int) { g.ProxmoxVMID = id; g.MustSave() }, func(id int) error {
		params := proxmoxParams{"newid": id, "name": g.Name, "description": proxmoxDescription(g), "full": g.ProxmoxFullClone}
		if g.ProxmoxFullClone && g.ProxmoxStorage != "" {
			params["storage"] = g.ProxmoxStorage
		}
		if g.ProxmoxPool != "" {
			params["pool"] = g.ProxmoxPool
		}
		_, err := c.task(http.MethodPost, c.guestPath("qemu", template)+"/clone", params, 30*time.Minute)
		return err
	})
	if err != nil {
		return "", 0, err
	}
	s.Note("configuring cloud-init")
	params := proxmoxParams{"ciuser": "workspace", "sshkeys": urlencodeAll(key), "ipconfig0": "ip=dhcp",
		"cores": proxmoxCPUs(g), "memory": proxmoxMegabytes(g), "agent": "enabled=1", "tags": proxmoxTag, "onboot": false}
	if g.ProxmoxBridge != "" {
		params["net0"] = proxmoxNet(g, "virtio")
	}
	if err := c.put(c.guestPath("qemu", g.ProxmoxVMID)+"/config", params); err != nil {
		return "", 0, err
	}
	if g.Disk > 0 {
		cfg, err := c.guestConfig("qemu", g.ProxmoxVMID)
		if err != nil {
			return "", 0, err
		}
		if disk, size := bootDisk(cfg); disk != "" && g.Disk > size {
			s.Note(fmt.Sprintf("growing %s to %dG", disk, g.Disk))
			if _, err := c.task(http.MethodPut, c.guestPath("qemu", g.ProxmoxVMID)+"/resize",
				proxmoxParams{"disk": disk, "size": fmt.Sprintf("%dG", g.Disk)}, 10*time.Minute); err != nil {
				return "", 0, err
			}
		}
	}
	s.Note("booting")
	if err := c.startGuest("qemu", g.ProxmoxVMID, boot); err != nil {
		return "", 0, err
	}
	s.Note("waiting for the QEMU guest agent")
	if _, err := sys.WaitFor(boot, "the VM's QEMU guest agent (install qemu-guest-agent in the template)", func() (bool, bool, error) {
		err := c.agentPing(g.ProxmoxVMID)
		return true, err == nil, err
	}); err != nil {
		return "", 0, err
	}
	host, _, err := waitAddress(b, g, boot, "the VM's IP address")
	if err != nil {
		return "", 0, err
	}
	s.Note("checking its SSH host key")
	err = pinCheckedHostKey(g, host, boot, "the VM's SSH host key", func() (string, error) {
		content, err := c.agentReadFile(g.ProxmoxVMID, "/etc/ssh/ssh_host_ed25519_key.pub")
		if err != nil {
			// Not there until cloud-init makes it.
			return "", err
		}
		return keyFingerprint(content)
	})
	if err != nil {
		return "", 0, err
	}
	s.Note("setting up the workspace user")
	if err := setupProxmoxGuest(g, host, "vm", boot); err != nil {
		return "", 0, err
	}
	return host, 22, nil
}

func (proxmoxVM) Address(g *Guest) (string, int, error) {
	c, err := proxmoxClientFor(g)
	if err != nil {
		return "", 0, err
	}
	ifaces, err := c.agentInterfaces(g.ProxmoxVMID)
	if err != nil {
		return "", 0, err
	}
	candidates := map[string][]string{}
	for _, i := range ifaces {
		for _, a := range i.Addresses {
			if a.Type == "ipv4" {
				candidates[i.Name] = append(candidates[i.Name], a.Address)
			}
		}
	}
	if host, ok := pickIPv4(candidates); ok {
		return host, 22, nil
	}
	return "", 0, fmt.Errorf("VM %d has no IPv4 address yet", g.ProxmoxVMID)
}

func (proxmoxVM) State(g *Guest) (string, error)            { return proxmoxState("qemu", g) }
func (proxmoxVM) Start(g *Guest, boot time.Duration) error  { return proxmoxStart("qemu", g, boot) }
func (proxmoxVM) Stop(g *Guest) error                       { return proxmoxStop("qemu", g) }
func (proxmoxVM) Destroy(g *Guest) error                    { return proxmoxDestroy("qemu", g) }
func (proxmoxVM) Prebuild(*PrebuildRequest) (string, error) { return "", nil }
