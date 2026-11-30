// Package winunattend writes the answer disc an unattended Windows install on Proxmox VE reads:
// autounattend.xml for Windows Setup and the first-logon PowerShell script that turns the
// fresh install into a rox guest (VirtIO tools and the QEMU guest agent, OpenSSH Server,
// the login key, a firewall rule, and a ready marker rox reads through the guest agent).
//
// Nothing here talks to Proxmox. The output follows Microsoft's unattend reference
// (https://learn.microsoft.com/windows-hardware/customize/desktop/unattend/) but is not yet
// verified against a real install: see docs/rox/proxmox-windows.md.
package winunattend

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/template"
	"time"
	"unicode/utf16"
)

// Shells the guest's OpenSSH server can start for logins.
const (
	ShellPowerShell = "powershell" // Windows PowerShell 5.1, always installed
	ShellPwsh       = "pwsh"       // PowerShell 7, installed by the setup script
	ShellCmd        = "cmd"
	ShellGitBash    = "bash" // Git for Windows' bash, installed by the setup script
)

// Shells lists the accepted DefaultShell values.
var Shells = []string{ShellPowerShell, ShellPwsh, ShellCmd, ShellGitBash}

// ShellPath is the program OpenSSH's DefaultShell registry value names for shell.
func ShellPath(shell string) string {
	return map[string]string{
		ShellPowerShell: `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`,
		ShellPwsh:       `C:\Program Files\PowerShell\7\pwsh.exe`,
		ShellCmd:        `C:\Windows\System32\cmd.exe`,
		ShellGitBash:    `C:\Program Files\Git\bin\bash.exe`,
	}[shell]
}

// ReadyMarker is the file the setup script writes last. rox reads it through the guest agent.
const ReadyMarker = `C:\ProgramData\rox\ready`

// HostKeyFile is the SSH host key rox pins, read through the guest agent like the marker.
const HostKeyFile = `C:\ProgramData\ssh\ssh_host_ed25519_key.pub`

// SetupScript is the first-logon script's name on the answer disc.
const SetupScript = "rox-setup.ps1"

// Config describes one unattended install.
type Config struct {
	// ComputerName is the NetBIOS name, at most 15 letters, digits and dashes.
	ComputerName string
	// User is the local administrator rox logs in as. Password is its password, used for the
	// one automatic logon that runs the setup script and for the console.
	User, Password string
	// AuthorizedKeys are OpenSSH public keys that may log in as User.
	AuthorizedKeys []string
	// ImageName picks the edition in install.wim by name, such as "Windows 11 Pro" or
	// "Windows 11 Enterprise Evaluation". ImageIndex picks it by number instead when set.
	ImageName  string
	ImageIndex int
	// ProductKey is entered during setup. Leave it empty for evaluation media, which takes
	// none; retail media without a key or ei.cfg stops at the key page.
	ProductKey string
	// VirtIOVersion is the virtio-win driver folder, w11, w10, 2k22, 2k25 and so on.
	VirtIOVersion string
	// BypassChecks sets LabConfig's TPM, Secure Boot and RAM bypasses in Windows PE, for
	// Windows 11 on a VM without a TPM. Proxmox gives the VM a TPM, so it's normally off.
	BypassChecks bool
	// Shell is OpenSSH's default shell, one of Shells.
	Shell string
	// Locale (such as en-US) and TimeZone (a Windows zone such as "UTC") for the install.
	Locale, TimeZone string
	// OpenSSHMSI is a URL of a Win32-OpenSSH MSI, used when the OpenSSH.Server capability
	// can't be added (no Windows Update access, or an edition without it).
	OpenSSHMSI string
	// SkipGit leaves out Git for Windows, which Claude Code's Bash tool needs. GitInstaller and
	// PwshMSI are the Git for Windows installer and PowerShell 7 MSI URLs; files of the same
	// names on the answer disc (git-setup.exe, pwsh.msi, openssh.msi) are used instead when present.
	SkipGit               bool
	GitInstaller, PwshMSI string
	// Template makes the script finish by generalizing the install with sysprep and
	// shutting down, for a Proxmox template that clones boot from.
	Template bool
	// Specialize leaves out the windowsPE pass, for the answer disc of a clone of a
	// generalized template, which runs only specialize and oobeSystem.
	Specialize bool
	// Extra is PowerShell run at the end of the setup script, before the ready marker.
	Extra string
}

var computerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,14}$`)
var userName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,19}$`)
var virtioVersion = regexp.MustCompile(`^[a-z0-9]{2,8}$`)
var locale = regexp.MustCompile(`^[a-z]{2,3}-[A-Z]{2}$`)

// DefaultOpenSSHMSI is a pinned Win32-OpenSSH release, the fallback when the capability fails.
const DefaultOpenSSHMSI = "https://github.com/PowerShell/Win32-OpenSSH/releases/download/v9.8.1.0p1-Preview/OpenSSH-Win64-v9.8.1.0.msi"

// DefaultGitInstaller and DefaultPwshMSI are pinned releases of Git for Windows and PowerShell 7 LTS.
const (
	DefaultGitInstaller = "https://github.com/git-for-windows/git/releases/download/v2.47.1.windows.1/Git-2.47.1-64-bit.exe"
	DefaultPwshMSI      = "https://github.com/PowerShell/PowerShell/releases/download/v7.4.6/PowerShell-7.4.6-win-x64.msi"
)

func (c *Config) defaults() {
	c.User = firstNonEmpty(c.User, "workspace")
	c.VirtIOVersion = firstNonEmpty(c.VirtIOVersion, "w11")
	c.Shell = firstNonEmpty(c.Shell, ShellPowerShell)
	c.Locale = firstNonEmpty(c.Locale, "en-US")
	c.TimeZone = firstNonEmpty(c.TimeZone, "UTC")
	c.OpenSSHMSI = firstNonEmpty(c.OpenSSHMSI, DefaultOpenSSHMSI)
	c.GitInstaller = firstNonEmpty(c.GitInstaller, DefaultGitInstaller)
	c.PwshMSI = firstNonEmpty(c.PwshMSI, DefaultPwshMSI)
	if c.ImageName == "" && c.ImageIndex == 0 {
		c.ImageIndex = 1
	}
}

// Validate fills in defaults and checks the config.
func (c *Config) Validate() error {
	c.defaults()
	switch {
	case !computerName.MatchString(c.ComputerName):
		return fmt.Errorf("Expected a Windows computer name of at most 15 letters, digits and dashes, not %q", c.ComputerName)
	case !userName.MatchString(c.User) || strings.EqualFold(c.User, "administrator"):
		return fmt.Errorf("Expected a Windows user name other than Administrator, not %q", c.User)
	case len(c.Password) < 8:
		return errors.New("The Windows user needs a password of at least 8 characters")
	case len(c.AuthorizedKeys) == 0:
		return errors.New("The Windows guest needs at least one SSH public key")
	case !virtioVersion.MatchString(c.VirtIOVersion):
		return fmt.Errorf("Expected a virtio-win folder name such as w11 or 2k22, not %q", c.VirtIOVersion)
	case ShellPath(c.Shell) == "":
		return fmt.Errorf("Expected a shell of %s, not %q", strings.Join(Shells, ", "), c.Shell)
	case !locale.MatchString(c.Locale):
		return fmt.Errorf("Expected a locale such as en-US, not %q", c.Locale)
	case c.Shell == ShellGitBash && c.SkipGit:
		return errors.New("The bash shell is Git for Windows' bash, which SkipGit leaves out")
	case c.Template && c.Specialize:
		return errors.New("A template's install can't also be a clone's")
	case c.ProductKey != "" && !regexp.MustCompile(`^([A-Z0-9]{5}-){4}[A-Z0-9]{5}$`).MatchString(c.ProductKey):
		return errors.New("Expected a product key such as XXXXX-XXXXX-XXXXX-XXXXX-XXXXX")
	}
	for _, k := range c.AuthorizedKeys {
		if f := strings.Fields(k); len(f) < 2 || strings.ContainsAny(k, "\r\n") {
			return fmt.Errorf("Expected one OpenSSH public key per entry, not %q", k)
		}
	}
	return nil
}

// Files are the answer disc's files: autounattend.xml and the setup script.
func (c *Config) Files() ([]File, error) {
	xml, err := c.Unattend()
	if err != nil {
		return nil, err
	}
	script, err := c.Script()
	if err != nil {
		return nil, err
	}
	return []File{{Name: "autounattend.xml", Data: xml}, {Name: SetupScript, Data: script}}, nil
}

// ISO is the answer disc as an ISO image.
func (c *Config) ISO(when time.Time) ([]byte, error) {
	files, err := c.Files()
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	err = BuildISO(&b, "ROX_ANSWER", files, when)
	return b.Bytes(), err
}

//go:embed autounattend.xml.tmpl
var unattendTemplate string

//go:embed rox-setup.ps1.tmpl
var scriptTemplate string

// Unattend is autounattend.xml.
func (c *Config) Unattend() ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	t := template.Must(template.New("unattend").Funcs(template.FuncMap{
		"x": xmlText,
		// Unattend's "PlainText false" form is base64 of UTF-16LE password+suffix: obfuscation, not secrecy.
		"password": func(pw, suffix string) string { return base64.StdEncoding.EncodeToString(utf16le(pw + suffix)) },
		"drives":   func() []string { return driveLetters },
		"drivers":  func() []string { return winPEDrivers },
		"script":   func() string { return SetupScript },
		"add":      func(a, b int) int { return a + b },
	}).Parse(unattendTemplate))
	var b bytes.Buffer
	if err := t.Execute(&b, c); err != nil {
		return nil, err
	}
	return crlf(b.Bytes()), nil
}

// Script is the first-logon PowerShell script.
func (c *Config) Script() ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	t := template.Must(template.New("script").Funcs(template.FuncMap{
		"ps":        psString,
		"shellPath": ShellPath,
	}).Parse(scriptTemplate))
	var b bytes.Buffer
	if err := t.Execute(&b, c); err != nil {
		return nil, err
	}
	// Windows PowerShell 5.1 reads a BOM-less script as the ANSI code page, so mark it UTF-8.
	return append([]byte("\ufeff"), crlf(b.Bytes())...), nil
}

// Windows PE gives CD drives letters from D in an order that depends on the VM, so the driver
// search lists each likely letter. Setup skips paths that don't exist.
var driveLetters = []string{"D", "E", "F", "G", "H", "I"}

// winPEDrivers are the virtio-win folders Windows PE needs: the disk (SCSI or block) and the network.
var winPEDrivers = []string{"vioscsi", "viostor", "NetKVM"}

// HostKeyFile is HostKeyFile, for the script template.
func (c *Config) HostKeyFile() string { return HostKeyFile }

func xmlText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// psString is s as a single-quoted PowerShell literal.
func psString(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func utf16le(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 2*len(u))
	for i, v := range u {
		out[2*i], out[2*i+1] = byte(v), byte(v>>8)
	}
	return out
}

func crlf(b []byte) []byte {
	return bytes.ReplaceAll(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
