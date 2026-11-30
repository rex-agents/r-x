package rox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func legacyMacos() map[string]any {
	return map[string]any{"image": "rox-macos", "user": "admin", "identity": "~/.ssh/rox_vm", "host_key": "~/.ssh/rox_macos_host.pub", "cpus": float64(4)}
}

func TestMacosTemplatesMigratesLegacyConfig(t *testing.T) {
	list, err := macosTemplates(legacyMacos(), "config.json")
	if err != nil {
		t.Fatal(err)
	}
	want := []MacosTemplate{{Name: "rox-macos", HostKey: "~/.ssh/rox_macos_host.pub", Default: true}}
	if !reflect.DeepEqual(list, want) {
		t.Fatalf("got %+v, want %+v", list, want)
	}
	// No image or no host key: nothing was prepared.
	for _, section := range []map[string]any{{}, {"image": "x"}, {"host_key": "~/k"}} {
		if list, _ := macosTemplates(section, "c"); len(list) != 0 {
			t.Errorf("%v: got %+v", section, list)
		}
	}
}

func TestMacosTemplatesReadsMapDefaultFirst(t *testing.T) {
	section := map[string]any{"image": "rox-macos", "host_key": "~/.ssh/rox_macos_host.pub", "templates": map[string]any{
		"a-xcode":   map[string]any{"host_key": "~/.ssh/a.pub", "xcode": true, "base": DefaultXcodeTemplateBase},
		"rox-macos": map[string]any{"host_key": "~/.ssh/rox_macos_host.pub"},
	}}
	list, err := macosTemplates(section, "c")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "rox-macos" || !list[0].Default || list[1].Name != "a-xcode" || !list[1].Xcode || list[1].Default {
		t.Fatalf("got %+v", list)
	}
	for _, bad := range []map[string]any{
		{"templates": []any{}},
		{"templates": map[string]any{"x": "y"}},
		{"templates": map[string]any{"x": map[string]any{"xcode": "yes"}}},
		{"templates": map[string]any{"x": map[string]any{"host_key": 3.0}}},
	} {
		if _, err := macosTemplates(bad, "c"); err == nil {
			t.Errorf("%v: want an error", bad)
		}
	}
}

func TestRecordMacosTemplateKeepsDefault(t *testing.T) {
	section := legacyMacos()
	xcode := MacosTemplate{Name: "rox-macos-xcode", Base: DefaultXcodeTemplateBase, HostKey: "~/.ssh/rox_macos_xcode_host.pub", Xcode: true}
	isDefault, err := recordMacosTemplate(section, xcode, false, "c")
	if err != nil {
		t.Fatal(err)
	}
	if isDefault {
		t.Error("a second, named template became the default")
	}
	// The default and its host key are untouched, so rox up macos still starts rox-macos.
	if section["image"] != "rox-macos" || section["host_key"] != "~/.ssh/rox_macos_host.pub" || section["cpus"] != float64(4) {
		t.Fatalf("section changed: %v", section)
	}
	templates := section["templates"].(map[string]any)
	wantTemplates := map[string]any{
		"rox-macos":       map[string]any{"host_key": "~/.ssh/rox_macos_host.pub"},
		"rox-macos-xcode": map[string]any{"host_key": "~/.ssh/rox_macos_xcode_host.pub", "base": DefaultXcodeTemplateBase, "xcode": true},
	}
	if !reflect.DeepEqual(templates, wantTemplates) {
		t.Fatalf("templates %v, want %v", templates, wantTemplates)
	}
	for image, want := range map[string]string{"rox-macos": "~/.ssh/rox_macos_host.pub", "rox-macos-xcode": "~/.ssh/rox_macos_xcode_host.pub", "hand-made": "~/.ssh/rox_macos_host.pub"} {
		if got, _ := macosHostKey(section, image, "c"); got != want {
			t.Errorf("host key for %s = %q, want %q", image, got, want)
		}
	}

	// --default moves the default, and the legacy host_key with it.
	if isDefault, _ = recordMacosTemplate(section, xcode, true, "c"); !isDefault || section["image"] != "rox-macos-xcode" || section["host_key"] != "~/.ssh/rox_macos_xcode_host.pub" {
		t.Fatalf("--default: %v %v", isDefault, section)
	}
	// Preparing the default again keeps it the default.
	if isDefault, _ = recordMacosTemplate(section, xcode, false, "c"); !isDefault {
		t.Error("re-preparing the default made it not the default")
	}
	// Rebuilding the old one doesn't take the default back.
	if isDefault, _ = recordMacosTemplate(section, MacosTemplate{Name: "rox-macos", HostKey: "~/.ssh/rox_macos_host.pub"}, false, "c"); isDefault || section["image"] != "rox-macos-xcode" {
		t.Fatalf("rebuilding rox-macos: %v %v", isDefault, section)
	}
}

func TestRecordMacosTemplateFirstIsDefault(t *testing.T) {
	section := map[string]any{}
	isDefault, err := recordMacosTemplate(section, MacosTemplate{Name: "rox-macos-xcode", HostKey: "~/k.pub", Xcode: true}, false, "c")
	if err != nil || !isDefault || section["image"] != "rox-macos-xcode" || section["host_key"] != "~/k.pub" {
		t.Fatalf("%v %v %v", isDefault, err, section)
	}
}

func TestRecordMacosTemplateKeepsUnknownEntryKeys(t *testing.T) {
	section := map[string]any{"image": "a", "templates": map[string]any{"a": map[string]any{"host_key": "~/a.pub", "note": "mine", "xcode": true}}}
	if _, err := recordMacosTemplate(section, MacosTemplate{Name: "a", HostKey: "~/a.pub"}, false, "c"); err != nil {
		t.Fatal(err)
	}
	entry := section["templates"].(map[string]any)["a"].(map[string]any)
	if entry["note"] != "mine" || entry["xcode"] != nil {
		t.Fatalf("entry %v", entry)
	}
}

func TestMacosTemplateChoice(t *testing.T) {
	legacy := legacyMacos()
	list, _ := macosTemplates(legacy, "c")
	withXcode := legacyMacos()
	_, _ = recordMacosTemplate(withXcode, MacosTemplate{Name: "ios", Base: "ghcr.io/me/mac:1", HostKey: "~/i.pub", Xcode: true}, false, "c")
	xlist, _ := macosTemplates(withXcode, "c")
	for _, c := range []struct {
		what     string
		o        TemplateOptions
		settings map[string]any
		list     []MacosTemplate
		name     string
		base     string
		xcode    bool
	}{
		{"fresh", TemplateOptions{}, map[string]any{}, nil, DefaultTemplateName, DefaultTemplateBase, false},
		{"default again", TemplateOptions{}, legacy, list, "rox-macos", DefaultTemplateBase, false},
		{"--xcode", TemplateOptions{Xcode: true}, legacy, list, DefaultXcodeTemplateName, DefaultXcodeTemplateBase, true},
		{"--xcode finds the recorded one", TemplateOptions{Xcode: true}, withXcode, xlist, "ios", "ghcr.io/me/mac:1", true},
		{"named again keeps its base and xcode", TemplateOptions{Name: "ios"}, withXcode, xlist, "ios", "ghcr.io/me/mac:1", true},
		{"base name says xcode", TemplateOptions{Name: "x", Base: "ghcr.io/cirruslabs/macos-tahoe-xcode:26.1"}, legacy, list, "x", "ghcr.io/cirruslabs/macos-tahoe-xcode:26.1", true},
		{"other base", TemplateOptions{Name: "x", Base: "ghcr.io/cirruslabs/macos-sequoia-base:latest"}, legacy, list, "x", "ghcr.io/cirruslabs/macos-sequoia-base:latest", false},
	} {
		name, base, xcode := macosTemplateChoice(&c.o, c.settings, c.list)
		if name != c.name || base != c.base || xcode != c.xcode {
			t.Errorf("%s: got %s %s %v, want %s %s %v", c.what, name, base, xcode, c.name, c.base, c.xcode)
		}
	}
}

func TestIsXcodeBaseAndCloneSize(t *testing.T) {
	for base, want := range map[string]bool{
		"ghcr.io/cirruslabs/macos-tahoe-xcode:latest": true,
		"ghcr.io/cirruslabs/macos-tahoe-xcode:26.1":   true,
		"ghcr.io/cirruslabs/macos-tahoe-base:latest":  false,
		"ghcr.io/xcode-fans/macos-base:latest":        false, // only the image's own name counts
		"local-Xcode-vm":                              true,
	} {
		if got := isXcodeBase(base); got != want {
			t.Errorf("isXcodeBase(%s) = %v", base, got)
		}
	}
	if s := macosCloneSize(DefaultTemplateBase, false); s != "about 30 GB" {
		t.Errorf("base: %s", s)
	}
	if s := macosCloneSize(DefaultXcodeTemplateBase, true); strings.Contains(s, "about 30 GB") || !strings.Contains(s, "Xcode") {
		t.Errorf("xcode: %s", s)
	}
	if templateHostKeyPath("rox-macos") != "~/.ssh/rox_macos_host.pub" {
		t.Error("the default template's host key path changed, which would orphan existing pins")
	}
}

func TestTemplateLsJSON(t *testing.T) {
	out, _ := isolate(t)
	path := ConfigLocation("")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	data, _ := json.Marshal(map[string]any{"macos": legacyMacos(), "linux": map[string]any{"image": "rox-ubuntu"}})
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Main("test", []string{"template", "ls", "--json"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	var got TemplateList
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	want := TemplateList{Schema: 1, Macos: []MacosTemplate{{Name: "rox-macos", HostKey: "~/.ssh/rox_macos_host.pub", Default: true}}, Linux: "rox-ubuntu"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestTemplateFlagsCheckedPerBackend(t *testing.T) {
	isolate(t)
	if code := Main("test", []string{"template", "macos", "--json"}); code == 0 {
		t.Error("--json without ls should fail")
	}
	if code := Main("test", []string{"template", "nope"}); code == 0 {
		t.Error("an unknown backend should fail")
	}
}

func TestProjectCantSetMacosTemplates(t *testing.T) {
	if _, err := CheckProjectSettings(map[string]any{"macos": map[string]any{"templates": map[string]any{}}}, ".rox.json"); err == nil || !strings.Contains(err.Error(), "launch machine") {
		t.Fatalf("got %v", err)
	}
	if _, err := CheckProjectSettings(map[string]any{"macos": map[string]any{"image": "rox-macos-xcode"}}, ".rox.json"); err != nil {
		t.Fatalf("a project may pick the Xcode template: %v", err)
	}
}

// rox up macos --image picks that template's host key, and without --image the default's. The
// launch stops when it looks for tart, which this test machine needn't have, so only the error
// before that is checked.
func TestUpResolvesTemplateHostKey(t *testing.T) {
	_, errs := isolate(t)
	home, _ := os.UserHomeDir()
	_ = os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	for _, f := range []string{"rox_vm", "rox_macos_xcode_host.pub"} {
		_ = os.WriteFile(filepath.Join(home, ".ssh", f), []byte("x\n"), 0o600)
	}
	section := legacyMacos()
	_, _ = recordMacosTemplate(section, MacosTemplate{Name: "rox-macos-xcode", HostKey: "~/.ssh/rox_macos_xcode_host.pub", Xcode: true}, false, "c")
	path := ConfigLocation("")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	data, _ := json.Marshal(map[string]any{"macos": section})
	_ = os.WriteFile(path, data, 0o644)
	t.Setenv("PATH", t.TempDir()) // no tart, ssh or git

	Main("test", []string{"up", "macos", "--no-project", "--image", "rox-macos-xcode"})
	// Its key exists, so the launch gets as far as looking for ssh.
	if !strings.Contains(errs.String(), "Install ssh") || strings.Contains(errs.String(), "rox_macos_host") {
		t.Fatalf("the Xcode template should use its own host key: %s", errs)
	}
	errs.Reset()
	// The default template's key file doesn't exist here, so rox up macos must complain about it.
	Main("test", []string{"up", "macos", "--no-project"})
	if !strings.Contains(errs.String(), "rox_macos_host.pub") {
		t.Fatalf("the default template should use macos.host_key: %s", errs)
	}
}
