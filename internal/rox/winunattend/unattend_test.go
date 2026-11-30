package winunattend

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func testConfig() *Config {
	return &Config{ComputerName: "rv-web-3f2a9c", Password: "S3cret&<pw>", ImageName: "Windows 11 Pro",
		AuthorizedKeys: []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample rox-login"}}
}

// unattendDoc is the slice of autounattend.xml the tests read back.
type unattendDoc struct {
	Settings []struct {
		Pass       string `xml:"pass,attr"`
		Components []struct {
			Name  string `xml:"name,attr"`
			Inner string `xml:",innerxml"`
		} `xml:"component"`
	} `xml:"settings"`
}

func parse(t *testing.T, data []byte) unattendDoc {
	t.Helper()
	var doc unattendDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("autounattend.xml is not well-formed: %v\n%s", err, data)
	}
	return doc
}

func component(doc unattendDoc, pass, name string) string {
	for _, s := range doc.Settings {
		for _, c := range s.Components {
			if s.Pass == pass && c.Name == name {
				return c.Inner
			}
		}
	}
	return ""
}

func TestUnattendPasses(t *testing.T) {
	data, err := testConfig().Unattend()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("\r\n")) || bytes.Contains(bytes.ReplaceAll(data, []byte("\r\n"), nil), []byte("\n")) {
		t.Error("expected CRLF line endings throughout")
	}
	doc := parse(t, data)
	var passes []string
	for _, s := range doc.Settings {
		passes = append(passes, s.Pass)
	}
	if strings.Join(passes, ",") != "windowsPE,specialize,oobeSystem" {
		t.Fatalf("passes = %v", passes)
	}
	setup := component(doc, "windowsPE", "Microsoft-Windows-Setup")
	for _, want := range []string{"<Type>EFI</Type>", "<Type>MSR</Type>", "<Extend>true</Extend>", "<Format>FAT32</Format>",
		"<Key>/IMAGE/NAME</Key>", "<Value>Windows 11 Pro</Value>", "<PartitionID>3</PartitionID>", "<AcceptEula>true</AcceptEula>"} {
		if !strings.Contains(setup, want) {
			t.Errorf("windowsPE setup lacks %s", want)
		}
	}
	if strings.Contains(setup, "<ProductKey>") || strings.Contains(setup, "LabConfig") {
		t.Error("no product key or LabConfig bypass was asked for")
	}
	drivers := component(doc, "windowsPE", "Microsoft-Windows-PnpCustomizationsWinPE")
	for _, want := range []string{`D:\vioscsi\w11\amd64`, `I:\NetKVM\w11\amd64`, `E:\viostor\w11\amd64`} {
		if !strings.Contains(drivers, want) {
			t.Errorf("driver paths lack %s", want)
		}
	}
	if n := strings.Count(drivers, "wcm:keyValue="); n != len(driveLetters)*len(winPEDrivers) {
		t.Errorf("expected a unique key per driver path, got %d", n)
	}
	if !strings.Contains(component(doc, "specialize", "Microsoft-Windows-Shell-Setup"), "<ComputerName>rv-web-3f2a9c</ComputerName>") {
		t.Error("specialize lacks the computer name")
	}
	oobe := component(doc, "oobeSystem", "Microsoft-Windows-Shell-Setup")
	for _, want := range []string{"<Name>workspace</Name>", "<Group>Administrators</Group>", "<LogonCount>1</LogonCount>",
		"<HideOnlineAccountScreens>true</HideOnlineAccountScreens>", `-File %d:\rox-setup.ps1 -Media %d:`, "<PlainText>false</PlainText>"} {
		if !strings.Contains(oobe, want) {
			t.Errorf("oobeSystem lacks %s", want)
		}
	}
	if strings.Contains(string(data), "S3cret") {
		t.Error("the password appears in plain text")
	}
}

func TestPasswordEncoding(t *testing.T) {
	data, _ := testConfig().Unattend()
	doc := parse(t, data)
	oobe := component(doc, "oobeSystem", "Microsoft-Windows-Shell-Setup")
	i := strings.Index(oobe, "<Value>") + len("<Value>")
	raw, err := base64.StdEncoding.DecodeString(oobe[i : i+strings.Index(oobe[i:], "<")])
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(raw)/2)
	_ = binary.Read(bytes.NewReader(raw), binary.LittleEndian, u)
	if got := string(utf16.Decode(u)); got != "S3cret&<pw>Password" {
		t.Errorf("decoded password = %q", got)
	}
}

func TestOptions(t *testing.T) {
	c := testConfig()
	c.ImageName, c.ImageIndex, c.ProductKey, c.BypassChecks, c.VirtIOVersion = "", 6, "AAAAA-BBBBB-CCCCC-DDDDD-EEEEE", true, "2k22"
	data, err := c.Unattend()
	if err != nil {
		t.Fatal(err)
	}
	setup := component(parse(t, data), "windowsPE", "Microsoft-Windows-Setup")
	for _, want := range []string{"<Key>/IMAGE/INDEX</Key>", "<Value>6</Value>", "<Key>AAAAA-BBBBB-CCCCC-DDDDD-EEEEE</Key>", "BypassTPMCheck"} {
		if !strings.Contains(setup, want) {
			t.Errorf("windowsPE setup lacks %s", want)
		}
	}
	if !bytes.Contains(data, []byte(`\vioscsi\2k22\amd64`)) {
		t.Error("expected the 2k22 driver folder")
	}

	clone := testConfig()
	clone.Specialize = true
	data, _ = clone.Unattend()
	if doc := parse(t, data); len(doc.Settings) != 2 || doc.Settings[0].Pass != "specialize" {
		t.Error("a clone's answer file has only specialize and oobeSystem")
	}
}

func TestValidate(t *testing.T) {
	for name, mutate := range map[string]func(*Config){
		"long computer name": func(c *Config) { c.ComputerName = "this-name-is-too-long" },
		"administrator":      func(c *Config) { c.User = "Administrator" },
		"short password":     func(c *Config) { c.Password = "short" },
		"no keys":            func(c *Config) { c.AuthorizedKeys = nil },
		"key with newline":   func(c *Config) { c.AuthorizedKeys = []string{"ssh-ed25519 AAAA\nssh-rsa BBBB"} },
		"shell":              func(c *Config) { c.Shell = "zsh" },
		"bash without git":   func(c *Config) { c.Shell, c.SkipGit = ShellGitBash, true },
		"product key":        func(c *Config) { c.ProductKey = "nope" },
		"template clone":     func(c *Config) { c.Template, c.Specialize = true, true },
		"virtio":             func(c *Config) { c.VirtIOVersion = `..\x` },
	} {
		c := testConfig()
		mutate(c)
		if err := c.Validate(); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestScript(t *testing.T) {
	c := testConfig()
	c.AuthorizedKeys = append(c.AuthorizedKeys, "ssh-rsa AAAAB3Nza it's-mine")
	c.Shell = ShellPwsh
	data, err := c.Script()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("\ufeff")) {
		t.Error("expected a UTF-8 BOM for Windows PowerShell 5.1")
	}
	s := string(data)
	for _, want := range []string{
		`'ssh-rsa AAAAB3Nza it''s-mine'`,
		`administrators_authorized_keys`,
		`*S-1-5-32-544:F`,
		`-Value 'C:\Program Files\PowerShell\7\pwsh.exe'`,
		`Install-Msi (Download 'https://github.com/PowerShell/PowerShell`,
		`OpenSSH.Server~~~~0.0.1.0`,
		`-LocalPort 22`,
		`Git for Windows`,
		`Set-Content -Path "$rox\ready" -Value 'ok'`,
		`Test-Path 'C:\ProgramData\ssh\ssh_host_ed25519_key.pub'`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("setup script lacks %s", want)
		}
	}
	if strings.Contains(s, "sysprep") {
		t.Error("only a template's script runs sysprep")
	}
	if strings.Contains(strings.ToLower(s), "$home =") {
		t.Error("$HOME is read-only in PowerShell")
	}

	c.Template, c.SkipGit, c.Shell = true, true, ShellCmd
	data, _ = c.Script()
	s = string(data)
	if !strings.Contains(s, "sysprep.exe\" /generalize /oobe /shutdown") || strings.Contains(s, "git-setup.exe") || strings.Contains(s, "pwsh.msi") {
		t.Error("expected a template script that generalizes, without Git or PowerShell 7")
	}
}

// TestScriptParses checks the PowerShell syntax when pwsh is installed, as it is on a developer's Mac.
func TestScriptParses(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh is not installed")
	}
	for _, template := range []bool{false, true} {
		c := testConfig()
		c.Template, c.Extra = template, "Write-Host extra"
		data, _ := c.Script()
		path := filepath.Join(t.TempDir(), "s.ps1")
		_ = os.WriteFile(path, data, 0o644)
		check := `$e = $null; [void][System.Management.Automation.Language.Parser]::ParseFile(` + psString(path) + `, [ref]$null, [ref]$e); if ($e) { $e | % { $_.ToString() }; exit 1 }`
		if out, err := exec.Command(pwsh, "-NoProfile", "-Command", check).CombinedOutput(); err != nil {
			t.Errorf("template=%v: %s", template, out)
		}
	}
}

func TestISO(t *testing.T) {
	when := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	iso, err := testConfig().ISO(when)
	if err != nil {
		t.Fatal(err)
	}
	if len(iso)%sector != 0 || string(iso[16*sector+1:16*sector+6]) != "CD001" || string(iso[17*sector+88:17*sector+91]) != "%/E" {
		t.Fatal("expected a primary and a Joliet volume descriptor")
	}
	if total := binary.LittleEndian.Uint32(iso[16*sector+80:]); int(total)*sector != len(iso) {
		t.Errorf("volume size %d sectors, image %d bytes", total, len(iso))
	}
	again, _ := testConfig().ISO(when)
	if !bytes.Equal(iso, again) {
		t.Error("expected the same image for the same input")
	}
	files := readJoliet(t, iso)
	xmlData, _ := testConfig().Unattend()
	if !bytes.Equal(files["autounattend.xml"], xmlData) {
		t.Errorf("autounattend.xml not found intact in the Joliet tree: %v", keys(files))
	}
	if _, ok := files[SetupScript]; !ok {
		t.Errorf("%s not found in the Joliet tree", SetupScript)
	}

	// bsdtar reads ISO 9660 and Joliet independently of this package's reader.
	if bsdtar, err := exec.LookPath("bsdtar"); err == nil {
		path := filepath.Join(t.TempDir(), "a.iso")
		_ = os.WriteFile(path, iso, 0o644)
		out, err := exec.Command(bsdtar, "-xOf", path, "autounattend.xml").Output()
		if err != nil || !bytes.Equal(out, xmlData) {
			t.Errorf("bsdtar could not read autounattend.xml back: %v", err)
		}
	}
}

func TestISOManyFiles(t *testing.T) {
	var files []File
	for i := 0; i < 60; i++ {
		files = append(files, File{Name: strings.Repeat("x", 20) + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".txt", Data: []byte{byte(i)}})
	}
	var b bytes.Buffer
	if err := BuildISO(&b, "many", files, time.Time{}); err == nil {
		t.Fatal("expected 8.3 names to collide")
	}
	files = files[:0]
	for i := 0; i < 60; i++ {
		files = append(files, File{Name: string(rune('a'+i%26)) + string(rune('a'+i/26)) + strings.Repeat("y", 6) + "-long-name.txt", Data: bytes.Repeat([]byte{byte(i)}, 3000)})
	}
	if err := BuildISO(&b, "many", files, time.Time{}); err != nil {
		t.Fatal(err)
	}
	got := readJoliet(t, b.Bytes())
	if len(got) != 60 || !bytes.Equal(got[files[59].Name], files[59].Data) {
		t.Errorf("read back %d files; a directory over one sector must keep every record", len(got))
	}
}

func readJoliet(t *testing.T, iso []byte) map[string][]byte {
	t.Helper()
	svd := iso[17*sector:]
	root := svd[156:]
	lba, size := binary.LittleEndian.Uint32(root[2:]), binary.LittleEndian.Uint32(root[10:])
	dir := iso[int(lba)*sector : int(lba)*sector+int(size)]
	files := map[string][]byte{}
	for pos := 0; pos < len(dir); {
		n := int(dir[pos])
		if n == 0 {
			pos += sector - pos%sector
			continue
		}
		r := dir[pos : pos+n]
		idLen := int(r[32])
		if r[25]&2 == 0 {
			id := r[33 : 33+idLen]
			u := make([]uint16, idLen/2)
			_ = binary.Read(bytes.NewReader(id), binary.BigEndian, u)
			start, length := binary.LittleEndian.Uint32(r[2:]), binary.LittleEndian.Uint32(r[10:])
			files[string(utf16.Decode(u))] = iso[int(start)*sector : int(start)*sector+int(length)]
		}
		pos += n
	}
	return files
}

func keys(m map[string][]byte) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
