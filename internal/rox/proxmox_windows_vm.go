package rox

// proxmox-windows: Windows VMs on Proxmox VE, through the same API client as the other
// proxmox backends. A guest is either installed from Microsoft's ISO with an answer disc rox
// writes (internal/rox/winunattend), or cloned from a template VM that such an install
// generalized with sysprep, which is much faster. Either way the answer disc's first-logon
// script installs the QEMU guest agent and OpenSSH Server and authorizes the launch key, and
// rox learns the host key through the guest agent before it trusts the network's.
//
// Unverified on real hardware: see docs/rox/proxmox-windows.md.

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/rex-agents/r-x/internal/rox/winunattend"
	"github.com/rex-agents/r-x/internal/sys"
	"github.com/rex-agents/r-x/internal/ui"
)

const (
	proxmoxWindowsName = "proxmox-windows"
	// Windows wants more than a Linux guest: 64 GB is Windows 11's minimum disk, 4 GB its RAM.
	windowsDefaultDisk   = 64
	windowsDefaultMemory = "8G"
	windowsDefaultCPUs   = 4
	// x86-64-v2-AES has the POPCNT and SSE4.2 that Windows 11 24H2 requires; kvm64 lacks them.
	windowsDefaultCPU        = "x86-64-v2-AES"
	windowsDefaultISOStorage = "local"
	windowsInstallTimeout    = 90 * time.Minute
	windowsUser              = "workspace"
	// Drives on the VM: the Windows ISO where Proxmox puts a CD, then virtio-win and the answer disc.
	windowsInstallDrive = "ide2"
	windowsVirtIODrive  = "sata0"
	windowsAnswerDrive  = "sata1"
)

// GuestOS values. Empty means the backend's usual Unix.
const osWindows = "windows"

func init() {
	registerProxmox(proxmoxWindowsName, proxmoxWindows{})
	CloudKeys[proxmoxWindowsName] = append(append([]string{}, proxmoxKeys...), windowsKeys...)
}

// windowsKeys are the proxmox-windows section's settings, beside the shared proxmox ones.
var windowsKeys = []string{"windows_iso", "virtio_iso", "iso_storage", "windows_template", "edition", "image_index",
	"product_key", "ostype", "shell", "virtio_version", "locale", "timezone", "bypass_checks", "openssh_msi", "cpu",
	"tpm", "install_timeout"}

// WindowsGuest is what a Windows guest was made with, in its record.
type WindowsGuest struct {
	// ISO is the Windows install media's volume, such as local:iso/Win11_24H2_English_x64.iso.
	// Template is a generalized template VM's VMID or name; when set, the guest is cloned from it.
	ISO      string `json:"iso,omitempty"`
	Template string `json:"template,omitempty"`
	// VirtIOISO is the virtio-win ISO's volume. ISOStorage is where answer discs are uploaded.
	VirtIOISO  string `json:"virtio_iso,omitempty"`
	ISOStorage string `json:"iso_storage,omitempty"`
	// Answer is the guest's uploaded answer disc, deleted once the guest is set up.
	Answer string `json:"answer,omitempty"`
	// Install settings, as winunattend.Config takes them.
	ImageName     string `json:"edition,omitempty"`
	ImageIndex    int    `json:"image_index,omitempty"`
	ProductKey    string `json:"product_key,omitempty"`
	OSType        string `json:"ostype,omitempty"`
	Shell         string `json:"shell,omitempty"`
	VirtIOVersion string `json:"virtio_version,omitempty"`
	Locale        string `json:"locale,omitempty"`
	TimeZone      string `json:"timezone,omitempty"`
	BypassChecks  bool   `json:"bypass_checks,omitempty"`
	OpenSSHMSI    string `json:"openssh_msi,omitempty"`
	CPU           string `json:"cpu,omitempty"`
	TPM           bool   `json:"tpm,omitempty"`
	// InstallTimeout is how long an install or a clone's first boot may take, in seconds.
	InstallTimeout int `json:"install_timeout,omitempty"`
}

var proxmoxVolume = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]*:iso/[^/\s,=]+\.iso$`)

// windowsSettings reads the proxmox-windows settings. image is --image, a template VM to clone.
func windowsSettings(p *ProxmoxSettings, image, where string) (*WindowsGuest, error) {
	raw := p.Raw
	text := func(key string) (string, error) {
		v, present := raw[key]
		if _, isNumber := v.(float64); isNumber && key == "windows_template" {
			return "", nil // a VMID, read below
		}
		s, ok := v.(string)
		if present && v != nil && (!ok || strings.HasPrefix(s, "-")) {
			return "", fmt.Errorf("Expected text for %s.%s in %s", proxmoxWindowsName, key, where)
		}
		return strings.TrimSpace(s), nil
	}
	w := &WindowsGuest{TPM: true}
	var err error
	for key, dst := range map[string]*string{"windows_iso": &w.ISO, "virtio_iso": &w.VirtIOISO, "iso_storage": &w.ISOStorage,
		"windows_template": &w.Template, "edition": &w.ImageName, "product_key": &w.ProductKey, "ostype": &w.OSType,
		"shell": &w.Shell, "virtio_version": &w.VirtIOVersion, "locale": &w.Locale, "timezone": &w.TimeZone,
		"openssh_msi": &w.OpenSSHMSI, "cpu": &w.CPU} {
		if *dst, err = text(key); err != nil {
			return nil, err
		}
	}
	if n, ok := raw["windows_template"].(float64); ok {
		w.Template = strconv.Itoa(int(n))
	}
	w.Template = firstNonEmpty(image, w.Template)
	for key, dst := range map[string]*bool{"bypass_checks": &w.BypassChecks, "tpm": &w.TPM} {
		if v, present := raw[key]; present && v != nil {
			b, ok := v.(bool)
			if !ok {
				return nil, fmt.Errorf("Expected true or false for %s.%s in %s", proxmoxWindowsName, key, where)
			}
			*dst = b
		}
	}
	for key, dst := range map[string]*int{"image_index": &w.ImageIndex, "install_timeout": &w.InstallTimeout} {
		if v, present := raw[key]; present && v != nil {
			n, ok := intSetting(v)
			if _, isBool := v.(bool); !ok || isBool || n < 1 {
				return nil, fmt.Errorf("Expected a whole number for %s.%s in %s", proxmoxWindowsName, key, where)
			}
			*dst = n
		}
	}
	w.OSType = firstNonEmpty(w.OSType, "win11")
	if !contains([]string{"win11", "win10", "win8", "win7"}, w.OSType) {
		return nil, fmt.Errorf("Expected win11 or win10 for %s.ostype in %s", proxmoxWindowsName, where)
	}
	w.ISOStorage = firstNonEmpty(w.ISOStorage, windowsDefaultISOStorage)
	w.CPU = firstNonEmpty(w.CPU, windowsDefaultCPU)
	if !proxmoxStoragePattern.MatchString(w.ISOStorage) {
		return nil, fmt.Errorf("Expected a storage name for %s.iso_storage in %s", proxmoxWindowsName, where)
	}
	if w.Template == "" {
		if !proxmoxVolume.MatchString(w.ISO) || !proxmoxVolume.MatchString(w.VirtIOISO) {
			return nil, fmt.Errorf("Set %s.windows_iso and %s.virtio_iso to ISO volumes such as local:iso/virtio-win.iso, "+
				"or %s.windows_template (or --image) to a generalized template VM, in %s. See docs/rox/proxmox-windows.md",
				proxmoxWindowsName, proxmoxWindowsName, proxmoxWindowsName, where)
		}
	}
	// The answer file checks the rest; check it now so a bad setting fails before a VM exists.
	probe := w.unattend("rv-check", "x-placeholder-password", []string{"ssh-ed25519 AAAA probe"}, false)
	if err := probe.Validate(); err != nil {
		return nil, fmt.Errorf("%s settings in %s: %w", proxmoxWindowsName, where, err)
	}
	return w, nil
}

func (w *WindowsGuest) unattend(computer, password string, keys []string, template bool) *winunattend.Config {
	return &winunattend.Config{ComputerName: computer, User: windowsUser, Password: password, AuthorizedKeys: keys,
		ImageName: w.ImageName, ImageIndex: w.ImageIndex, ProductKey: w.ProductKey, VirtIOVersion: w.VirtIOVersion,
		BypassChecks: w.BypassChecks, Shell: w.Shell, Locale: w.Locale, TimeZone: w.TimeZone, OpenSSHMSI: w.OpenSSHMSI,
		Template: template, Specialize: w.Template != "" && !template}
}

func (w *WindowsGuest) installTimeout() time.Duration {
	if w.InstallTimeout > 0 {
		return time.Duration(w.InstallTimeout) * time.Second
	}
	return windowsInstallTimeout
}

// applyWindows records the Windows settings on a new guest.
func applyWindows(g *Guest, w *WindowsGuest) {
	g.OS, g.Windows, g.User = osWindows, w, windowsUser
	if g.Disk == proxmoxDefaultDisk {
		g.Disk = windowsDefaultDisk
	}
	if g.CPUs == 0 {
		g.CPUs = windowsDefaultCPUs
	}
	g.Memory = firstNonEmpty(g.Memory, windowsDefaultMemory)
}

// windowsComputerName is the guest's NetBIOS name: rv- and its 12-hex id, 15 characters.
func windowsComputerName(name string) string {
	return "rv-" + name[strings.LastIndexByte(name, '-')+1:]
}

// windowsPassword is a random password with each character class, which Windows Server's
// complexity policy wants. rox logs in with keys; the password is for the console.
func windowsPassword() (string, error) {
	classes := []string{"ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "-_.+"}
	all := strings.Join(classes, "")
	pick := func(set string) (byte, error) {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(set))))
		if err != nil {
			return 0, err
		}
		return set[n.Int64()], nil
	}
	out := make([]byte, 0, 24)
	for i := 0; i < 24; i++ {
		set := all
		if i < len(classes) {
			set = classes[i]
		}
		ch, err := pick(set)
		if err != nil {
			return "", err
		}
		out = append(out, ch)
	}
	return string(out), nil
}

// windowsPasswordFile keeps the guest user's password beside its record, for the console and RDP.
func windowsPasswordFile(g *Guest) string { return g.Log("windows-password") }

// uploadISO uploads an ISO image to storage and returns its volume. Proxmox copies the upload
// into place in a task, which this waits for.
func (c *proxmoxClient) uploadISO(storage, filename string, data []byte) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	sum := sha256.Sum256(data)
	// The file goes in the "filename" part, as curl -F filename=@x.iso sends it; its name names the volume.
	for k, v := range map[string]string{"content": "iso",
		"checksum": hex.EncodeToString(sum[:]), "checksum-algorithm": "sha256"} {
		if err := w.WriteField(k, v); err != nil {
			return "", err
		}
	}
	part, err := w.CreateFormFile("filename", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	path := c.nodePath() + "/storage/" + url.PathEscape(storage) + "/upload"
	req, err := http.NewRequest(http.MethodPost, c.base+path, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("Could not reach the Proxmox API: %w", err)
	}
	defer resp.Body.Close()
	reply, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		reason := strings.TrimSpace(strings.TrimPrefix(resp.Status, strconv.Itoa(resp.StatusCode)))
		return "", &ProxmoxError{Method: http.MethodPost, Path: path, Status: resp.StatusCode, Message: reason}
	}
	var upid string
	if i := bytes.Index(reply, []byte(`"UPID:`)); i >= 0 {
		end := bytes.IndexByte(reply[i+1:], '"')
		if end > 0 {
			upid = string(reply[i+1 : i+1+end])
		}
	}
	if upid != "" {
		if err := c.waitTask(upid, 10*time.Minute); err != nil {
			return "", err
		}
	}
	return storage + ":iso/" + filename, nil
}

// deleteVolume removes a volume from storage. A volume that's already gone is skipped.
func (c *proxmoxClient) deleteVolume(volume string) error {
	storage, _, ok := strings.Cut(volume, ":")
	if !ok {
		return fmt.Errorf("Expected a Proxmox volume such as local:iso/x.iso, not %q", volume)
	}
	_, err := c.task(http.MethodDelete, c.nodePath()+"/storage/"+url.PathEscape(storage)+"/content/"+url.PathEscape(volume), nil, 5*time.Minute)
	if proxmoxMissing(err) {
		return nil
	}
	return err
}

// sendKey presses a key on the VM's keyboard, as qm sendkey does.
func (c *proxmoxClient) sendKey(vmid int, key string) error {
	return c.put(c.guestPath("qemu", vmid)+"/sendkey", proxmoxParams{"key": key})
}

// windowsKeyPresses is how often and how long Launch presses Enter after the first boot.
// Windows' UEFI boot loader asks to "Press any key to boot from CD or DVD" and gives up after a
// few seconds; with an empty disk first in the boot order, Proxmox reaches the CD only then.
var windowsKeyPresses = struct {
	Every time.Duration
	Count int
}{time.Second, 20}

type proxmoxWindows struct{}

func (proxmoxWindows) Kind() string  { return "VM" }
func (proxmoxWindows) Ensure() error { return nil }

func (b proxmoxWindows) Launch(g *Guest, boot time.Duration, s *ui.Step) (string, int, error) {
	w := g.Windows
	if w == nil {
		return "", 0, errors.New("This guest's record has no Windows settings")
	}
	key, err := newLoginKey(g)
	if err != nil {
		return "", 0, err
	}
	c, err := proxmoxClientFor(g)
	if err != nil {
		return "", 0, err
	}
	password, err := windowsPassword()
	if err != nil {
		return "", 0, err
	}
	if err := sys.WritePrivate(windowsPasswordFile(g), password+"\n"); err != nil {
		return "", 0, err
	}
	cfg := w.unattend(windowsComputerName(g.Name), password, []string{key}, false)
	if err := b.create(c, g, cfg, s); err != nil {
		return "", 0, err
	}
	s.Note("booting")
	if err := c.startGuest("qemu", g.ProxmoxVMID, boot); err != nil {
		return "", 0, err
	}
	if w.Template == "" {
		pressBootKey(c, g.ProxmoxVMID)
	}
	if err := waitWindowsSetup(c, g, w.installTimeout(), s, "ok"); err != nil {
		return "", 0, err
	}
	host, _, err := waitAddress(b, g, boot, "the VM's IP address")
	if err != nil {
		return "", 0, err
	}
	s.Note("checking its SSH host key")
	err = pinCheckedHostKey(g, host, boot, "the VM's SSH host key", func() (string, error) {
		content, err := c.agentReadFile(g.ProxmoxVMID, winunattend.HostKeyFile)
		if err != nil {
			return "", err
		}
		return keyFingerprint(content)
	})
	if err != nil {
		return "", 0, err
	}
	s.Note("ejecting the install discs")
	if err := ejectWindowsDiscs(c, g); err != nil {
		ui.Warn("Could not eject %s's install discs: %v", g.Name, err)
	}
	return host, 22, nil
}

// create makes the VM, by install or by clone, with the answer disc attached.
func (proxmoxWindows) create(c *proxmoxClient, g *Guest, cfg *winunattend.Config, s *ui.Step) error {
	w := g.Windows
	s.Note("writing the answer disc")
	iso, err := cfg.ISO(time.Now())
	if err != nil {
		return err
	}
	answerName := "rox-answer-" + g.Name[strings.LastIndexByte(g.Name, '-')+1:] + ".iso"
	if w.Answer, err = c.uploadISO(w.ISOStorage, answerName, iso); err != nil {
		return fmt.Errorf("Uploading the answer disc to %s failed (the storage must allow ISO images): %w", w.ISOStorage, err)
	}
	g.MustSave()
	storage := firstNonEmpty(g.ProxmoxStorage, proxmoxDefaultStore)
	common := proxmoxParams{"name": g.Name, "description": proxmoxDescription(g), "tags": proxmoxTag,
		"cores": proxmoxCPUs(g), "memory": proxmoxMegabytes(g), "agent": "enabled=1", "onboot": false,
		windowsAnswerDrive: w.Answer + ",media=cdrom"}
	if w.Template != "" {
		template, err := proxmoxTemplateID(c, w.Template)
		if err != nil {
			return err
		}
		s.Note(fmt.Sprintf("cloning template VM %d", template))
		if _, err := c.createWithID(func(id int) { g.ProxmoxVMID = id; g.MustSave() }, func(id int) error {
			params := proxmoxParams{"newid": id, "name": g.Name, "description": proxmoxDescription(g), "full": g.ProxmoxFullClone}
			if g.ProxmoxFullClone && g.ProxmoxStorage != "" {
				params["storage"] = g.ProxmoxStorage
			}
			if g.ProxmoxPool != "" {
				params["pool"] = g.ProxmoxPool
			}
			_, err := c.task(http.MethodPost, c.guestPath("qemu", template)+"/clone", params, 30*time.Minute)
			return err
		}); err != nil {
			return err
		}
		delete(common, "name")
		delete(common, "description")
		if g.ProxmoxBridge != "" {
			common["net0"] = proxmoxNet(g, "virtio")
		}
		if err := c.put(c.guestPath("qemu", g.ProxmoxVMID)+"/config", common); err != nil {
			return err
		}
		cfgNow, err := c.guestConfig("qemu", g.ProxmoxVMID)
		if err != nil {
			return err
		}
		if disk, size := bootDisk(cfgNow); disk != "" && g.Disk > size && size > 0 {
			s.Note(fmt.Sprintf("growing %s to %dG", disk, g.Disk))
			// Windows doesn't extend C: by itself; the setup script's Extra could, see the docs.
			if _, err := c.task(http.MethodPut, c.guestPath("qemu", g.ProxmoxVMID)+"/resize",
				proxmoxParams{"disk": disk, "size": fmt.Sprintf("%dG", g.Disk)}, 10*time.Minute); err != nil {
				return err
			}
		}
		return nil
	}
	s.Note("creating the VM")
	_, err = c.createWithID(func(id int) { g.ProxmoxVMID = id; g.MustSave() }, func(id int) error {
		params := windowsVMParams(g, storage)
		for k, v := range common {
			params[k] = v
		}
		params["vmid"] = id
		if g.ProxmoxPool != "" {
			params["pool"] = g.ProxmoxPool
		}
		_, err := c.task(http.MethodPost, c.nodePath()+"/qemu", params, 10*time.Minute)
		return err
	})
	return err
}

// windowsVMParams are a new Windows VM's hardware: q35 with UEFI (OVMF, Microsoft's Secure Boot
// keys enrolled) and a TPM 2.0 as Windows 11 needs, VirtIO SCSI with an IO thread, VirtIO
// network, and the install and driver ISOs. The empty disk boots first so that later reboots
// skip the CD's "press any key" prompt.
func windowsVMParams(g *Guest, storage string) proxmoxParams {
	w := g.Windows
	p := proxmoxParams{
		"ostype": w.OSType, "machine": "q35", "bios": "ovmf", "cpu": w.CPU, "sockets": 1,
		"efidisk0":          storage + ":1,efitype=4m,pre-enrolled-keys=1",
		"scsihw":            "virtio-scsi-single",
		"scsi0":             fmt.Sprintf("%s:%d,iothread=1,discard=on", storage, max(g.Disk, windowsDefaultDisk)),
		"net0":              proxmoxNet(g, "virtio"),
		"boot":              "order=scsi0;" + windowsInstallDrive,
		windowsInstallDrive: w.ISO + ",media=cdrom",
		windowsVirtIODrive:  w.VirtIOISO + ",media=cdrom",
	}
	if w.TPM {
		p["tpmstate0"] = storage + ":1,version=v2.0"
	}
	return p
}

// pressBootKey presses Enter for a while in the background, for the CD's boot prompt.
func pressBootKey(c *proxmoxClient, vmid int) {
	go func() {
		for i := 0; i < windowsKeyPresses.Count; i++ {
			_ = c.sendKey(vmid, "ret")
			time.Sleep(windowsKeyPresses.Every)
		}
	}()
}

// waitWindowsSetup waits for the setup script's ready marker to say want, showing its steps.
// The guest agent only answers once the script installed it, so errors before then are expected.
func waitWindowsSetup(c *proxmoxClient, g *Guest, timeout time.Duration, s *ui.Step, want string) error {
	s.Note("installing Windows; this takes a while")
	last, seen := "", false
	_, err := sys.WaitFor(timeout, "Windows setup in "+g.Name, func() (bool, bool, error) {
		status, err := c.guestStatus("qemu", g.ProxmoxVMID)
		// A template's script ends in sysprep, which shuts the VM down, maybe before rox reads the marker.
		if err == nil && status == "stopped" && want == "template" && seen {
			return true, true, nil
		}
		if err == nil && status == "stopped" {
			return false, false, &sys.Fatal{Err: fmt.Errorf("VM %d stopped during Windows setup. Open its console in Proxmox to see why", g.ProxmoxVMID)}
		}
		if err := c.agentPing(g.ProxmoxVMID); err != nil {
			return false, false, nil
		}
		seen = true
		if failed, err := c.agentReadFile(g.ProxmoxVMID, `C:\ProgramData\rox\failed`); err == nil && strings.TrimSpace(failed) != "" {
			return false, false, &sys.Fatal{Err: fmt.Errorf("Windows setup failed in %s: %s. See C:\\ProgramData\\rox\\setup.log", g.Name, strings.TrimSpace(failed))}
		}
		if step, err := c.agentReadFile(g.ProxmoxVMID, `C:\ProgramData\rox\step`); err == nil && strings.TrimSpace(step) != last {
			last = strings.TrimSpace(step)
			s.Note(last)
		}
		ready, err := c.agentReadFile(g.ProxmoxVMID, winunattend.ReadyMarker)
		return true, err == nil && strings.TrimSpace(ready) == want, nil
	})
	return err
}

// ejectWindowsDiscs empties the CD drives and deletes the answer disc, which holds the password.
func ejectWindowsDiscs(c *proxmoxClient, g *Guest) error {
	params := proxmoxParams{"delete": windowsAnswerDrive + "," + windowsVirtIODrive}
	if g.Windows.Template == "" {
		params[windowsInstallDrive] = "none,media=cdrom"
	}
	if err := c.put(c.guestPath("qemu", g.ProxmoxVMID)+"/config", params); err != nil {
		return err
	}
	return deleteAnswer(c, g)
}

func deleteAnswer(c *proxmoxClient, g *Guest) error {
	if g.Windows == nil || g.Windows.Answer == "" {
		return nil
	}
	if err := c.deleteVolume(g.Windows.Answer); err != nil {
		return err
	}
	g.Windows.Answer = ""
	g.MustSave()
	return nil
}

func (proxmoxWindows) Address(g *Guest) (string, int, error)     { return proxmoxVM{}.Address(g) }
func (proxmoxWindows) State(g *Guest) (string, error)            { return proxmoxState("qemu", g) }
func (proxmoxWindows) Start(g *Guest, boot time.Duration) error  { return proxmoxStart("qemu", g, boot) }
func (proxmoxWindows) Stop(g *Guest) error                       { return proxmoxStop("qemu", g) }
func (proxmoxWindows) Prebuild(*PrebuildRequest) (string, error) { return "", nil }

func (proxmoxWindows) Destroy(g *Guest) error {
	if err := proxmoxDestroy("qemu", g); err != nil {
		return err
	}
	if g.Windows != nil && g.Windows.Answer != "" && g.ProxmoxURL != "" {
		c, err := proxmoxClientFor(g)
		if err != nil {
			return err
		}
		return deleteAnswer(c, g)
	}
	return nil
}

// BuildWindowsTemplate installs Windows from the ISO into a new VM, generalizes it with sysprep
// and turns it into a template VM that proxmox-windows guests clone. It returns the VMID.
func BuildWindowsTemplate(g *Guest, s *ui.Step) (int, error) {
	w := g.Windows
	c, err := proxmoxClientFor(g)
	if err != nil {
		return 0, err
	}
	// The template's own login key and password are thrown away by sysprep and the clean-up.
	password, err := windowsPassword()
	if err != nil {
		return 0, err
	}
	cfg := w.unattend(windowsComputerName(g.Name), password, []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIHRlbXBsYXRl rox-template"}, true)
	if err := (proxmoxWindows{}).create(c, g, cfg, s); err != nil {
		return 0, err
	}
	if err := c.startGuest("qemu", g.ProxmoxVMID, 5*time.Minute); err != nil {
		return 0, err
	}
	pressBootKey(c, g.ProxmoxVMID)
	if err := waitWindowsSetup(c, g, w.installTimeout(), s, "template"); err != nil {
		return 0, err
	}
	s.Note("waiting for sysprep to shut the VM down")
	if _, err := sys.WaitFor(30*time.Minute, "sysprep to shut down "+g.Name, func() (bool, bool, error) {
		status, err := c.guestStatus("qemu", g.ProxmoxVMID)
		return true, err == nil && status == "stopped", nil
	}); err != nil {
		return 0, err
	}
	if err := ejectWindowsDiscs(c, g); err != nil {
		return 0, err
	}
	s.Note("converting it to a template")
	if _, err := c.task(http.MethodPost, c.guestPath("qemu", g.ProxmoxVMID)+"/template", nil, 10*time.Minute); err != nil {
		return 0, err
	}
	return g.ProxmoxVMID, nil
}

// PrepareWindowsTemplate is rox template proxmox-windows: it installs Windows from the
// configured ISOs into a new VM, generalizes it into a template VM, and points
// proxmox-windows.windows_template at it, so later launches clone it in minutes.
func PrepareWindowsTemplate(o *TemplateOptions) error {
	config, err := LoadConfig(o.Config)
	if err != nil {
		return err
	}
	section, err := proxmoxSection(config, proxmoxWindowsName)
	if err != nil {
		return err
	}
	p, err := proxmoxSettings(section, config.Path)
	if err != nil {
		return err
	}
	// The template installs from the ISOs, whatever windows_template says now.
	delete(p.Raw, "windows_template")
	w, err := windowsSettings(p, "", config.Path)
	if err != nil {
		return err
	}
	if err := checkProxmox(p); err != nil {
		return err
	}
	name := firstNonEmpty(o.Name, "rox-"+w.OSType)
	if !lowerName.MatchString(name) || len(name) > 40 {
		return fmt.Errorf("Expected a lowercase template name such as rox-win11, not %q", name)
	}
	g := templateGuest(name, proxmoxWindowsName, windowsUser, "")
	if _, err := sys.PrivateDir(g.Directory()); err != nil {
		return err
	}
	p.applyTo(g)
	applyWindows(g, w)
	var id int
	err = ui.Run("Building the Windows template "+name, "Built the Windows template "+name, func(s *ui.Step) error {
		id, err = BuildWindowsTemplate(g, s)
		return err
	})
	if err != nil {
		ui.Hint(fmt.Sprintf("The VM is kept for a look at its console: VMID %d on %s", g.ProxmoxVMID, g.ProxmoxNode))
		return err
	}
	if err := UpdateConfig(config.Path, func(data map[string]any) error {
		own, _ := data[proxmoxWindowsName].(map[string]any)
		if own == nil {
			own = map[string]any{}
		}
		own["windows_template"] = id
		data[proxmoxWindowsName] = own
		return nil
	}); err != nil {
		return err
	}
	ui.Info("%s.windows_template is now %d in %s", proxmoxWindowsName, id, config.Path)
	return nil
}
