package rox

import (
	"fmt"
	"sort"
	"strings"

	"github.com/rex-agents/r-x/internal/ui"
)

// A config can hold several macOS templates, such as the default one and one with Xcode for the
// iOS Simulator. Each Tart VM made from a base image gets its own SSH host key, so each template
// keeps its own pinned key in macos.templates:
//
//	"macos": {
//	  "image": "rox-macos",                       // the default for rox up macos
//	  "user": "admin", "identity": "~/.ssh/rox_vm", // one login for every template
//	  "host_key": "~/.ssh/rox_macos_host.pub",     // the default template's, for older rox
//	  "templates": {
//	    "rox-macos":       {"base": "ghcr.io/cirruslabs/macos-tahoe-base:latest", "host_key": "~/.ssh/rox_macos_host.pub"},
//	    "rox-macos-xcode": {"base": "ghcr.io/cirruslabs/macos-tahoe-xcode:latest", "host_key": "~/.ssh/rox_macos_xcode_host.pub", "xcode": true}
//	  }
//	}
//
// A config from before templates (image and host_key only) reads as one template, image, with
// that host key, and is rewritten that way the next time rox template macos saves.

const (
	// DefaultXcodeTemplateBase is Cirrus Labs' macOS image with Xcode and the iOS Simulator.
	DefaultXcodeTemplateBase = "ghcr.io/cirruslabs/macos-tahoe-xcode:latest"
	DefaultXcodeTemplateName = "rox-macos-xcode"
)

// MacosTemplate is one entry of macos.templates.
type MacosTemplate struct {
	Name    string `json:"name"`
	Base    string `json:"base,omitempty"`
	HostKey string `json:"host_key,omitempty"`
	// Xcode says the template has Xcode and the iOS Simulator (rux's macos:xcode guests).
	Xcode   bool `json:"xcode"`
	Default bool `json:"default"`
}

// macosTemplates reads macos.templates, adding the template a pre-templates config describes
// with image and host_key. The default template comes first, then the rest by name.
func macosTemplates(section map[string]any, configPath string) ([]MacosTemplate, error) {
	var out []MacosTemplate
	image := str(section["image"])
	seen := map[string]bool{}
	if raw, ok := section["templates"]; ok && raw != nil {
		m, ok := raw.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("Expected an object of templates by name for macos.templates in %s", configPath)
		}
		for _, name := range sortedKeys(m) {
			entry, ok := m[name].(map[string]any)
			if !ok {
				return nil, fmt.Errorf("Expected an object for macos.templates.%s in %s", name, configPath)
			}
			xcode := false
			if v, ok := entry["xcode"]; ok {
				if xcode, ok = v.(bool); !ok {
					return nil, fmt.Errorf("Expected true or false for macos.templates.%s.xcode in %s", name, configPath)
				}
			}
			for _, key := range []string{"base", "host_key"} {
				if _, ok := entry[key].(string); entry[key] != nil && !ok {
					return nil, fmt.Errorf("Expected a string for macos.templates.%s.%s in %s", name, key, configPath)
				}
			}
			out = append(out, MacosTemplate{Name: name, Base: str(entry["base"]), HostKey: str(entry["host_key"]), Xcode: xcode, Default: name == image})
			seen[name] = true
		}
	}
	if image != "" && !seen[image] && str(section["host_key"]) != "" {
		// Before templates: the one image and its host key.
		out = append(out, MacosTemplate{Name: image, HostKey: str(section["host_key"]), Default: true})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Default != out[j].Default {
			return out[i].Default
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func findMacosTemplate(list []MacosTemplate, name string) (MacosTemplate, bool) {
	for _, t := range list {
		if t.Name == name {
			return t, true
		}
	}
	return MacosTemplate{}, false
}

// macosHostKey is the host_key setting that pins image's guests: its template's, else macos.host_key
// (a template rox didn't record, or a config from before templates).
func macosHostKey(section map[string]any, image, configPath string) (string, error) {
	list, err := macosTemplates(section, configPath)
	if err != nil {
		return "", err
	}
	if t, ok := findMacosTemplate(list, image); ok && t.HostKey != "" {
		return t.HostKey, nil
	}
	return str(section["host_key"]), nil
}

// recordMacosTemplate saves t in a macos section, moving a pre-templates config's image into
// templates first. t becomes the default when there's none yet, when it already is, or when
// makeDefault says so; the default's host key is also kept in macos.host_key for older rox.
func recordMacosTemplate(section map[string]any, t MacosTemplate, makeDefault bool, configPath string) (isDefault bool, err error) {
	list, err := macosTemplates(section, configPath)
	if err != nil {
		return false, err
	}
	templates := map[string]any{}
	for _, old := range list {
		if old.Name != t.Name {
			templates[old.Name] = templateEntry(old, section, old.Name)
		}
	}
	templates[t.Name] = templateEntry(t, section, t.Name)
	section["templates"] = templates
	current := str(section["image"])
	isDefault = current == "" || current == t.Name || makeDefault
	if isDefault {
		section["image"], section["host_key"] = t.Name, t.HostKey
	}
	return isDefault, nil
}

// templateEntry is t as JSON, keeping settings rox doesn't know from the entry it replaces.
func templateEntry(t MacosTemplate, section map[string]any, name string) map[string]any {
	entry := map[string]any{}
	if m, ok := section["templates"].(map[string]any); ok {
		if old, ok := m[name].(map[string]any); ok {
			for k, v := range old {
				entry[k] = v
			}
		}
	}
	entry["host_key"] = t.HostKey
	if t.Base != "" {
		entry["base"] = t.Base
	}
	if t.Xcode {
		entry["xcode"] = true
	} else {
		delete(entry, "xcode")
	}
	return entry
}

// isXcodeBase reports whether a Tart image's name says it has Xcode, as Cirrus Labs names
// theirs (ghcr.io/cirruslabs/macos-tahoe-xcode:26.1).
func isXcodeBase(base string) bool {
	repo := base[strings.LastIndex(base, "/")+1:]
	repo, _, _ = strings.Cut(repo, "@")
	repo, _, _ = strings.Cut(repo, ":")
	return strings.Contains(strings.ToLower(repo), "xcode")
}

// macosCloneSize is what a first pull of base downloads, for the clone step's note.
func macosCloneSize(base string, xcode bool) string {
	switch {
	case base == DefaultTemplateBase:
		return "about 30 GB"
	case xcode:
		return "far more than the 30 GB base image, since it holds Xcode and simulator runtimes. Check the Mac's free disk space first"
	default:
		return "as much as " + base + " holds (the macOS base image is about 30 GB)"
	}
}

// templateHostKeyPath is the default host_key setting for a new template.
func templateHostKeyPath(name string) string {
	return "~/.ssh/" + strings.NewReplacer("-", "_", ".", "_").Replace(name) + "_host.pub"
}

// TemplateList is rox template ls --json.
type TemplateList struct {
	Schema int             `json:"schema"`
	Macos  []MacosTemplate `json:"macos"`
	// Linux is linux.image, the default Linux template; rox doesn't record the others.
	Linux string `json:"linux,omitempty"`
}

// ListTemplates prints the config's templates.
func ListTemplates(configValue string, asJSON bool) error {
	config, err := LoadConfig(configValue)
	if err != nil {
		return err
	}
	macos, err := config.Section("macos")
	if err != nil {
		return err
	}
	linux, err := config.Section("linux")
	if err != nil {
		return err
	}
	list, err := macosTemplates(macos, config.Path)
	if err != nil {
		return err
	}
	out := TemplateList{Schema: 1, Macos: list, Linux: str(linux["image"])}
	if out.Macos == nil {
		out.Macos = []MacosTemplate{}
	}
	if asJSON {
		RecordJSON(out)
		return nil
	}
	if len(list) == 0 && out.Linux == "" {
		ui.Info("No templates in %s. Run %s", config.Path, ui.Code("rox template macos"))
		return nil
	}
	var rows [][]string
	for _, t := range list {
		var notes []string
		if t.Default {
			notes = append(notes, "default")
		}
		if t.Xcode {
			notes = append(notes, "xcode")
		}
		rows = append(rows, []string{"macos", t.Name, firstNonEmpty(t.Base, "-"), strings.Join(notes, ", ")})
	}
	if out.Linux != "" {
		rows = append(rows, []string{"linux", out.Linux, "-", "default"})
	}
	ui.Table([]string{"BACKEND", "TEMPLATE", "BASE", ""}, rows)
	return nil
}
