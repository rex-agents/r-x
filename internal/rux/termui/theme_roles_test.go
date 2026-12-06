package termui

import (
	"encoding/json"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// The library roles: Syntax from colors.syntax (TUIKit's palette when omitted), Service, and the
// selection fill (graphite's accent mixed into its background, the artboards' #1F2633 family).
func TestThemeLibraryRoles(t *testing.T) {
	var spec map[string]any
	if err := json.Unmarshal([]byte(Presets["graphite"]), &spec); err != nil {
		t.Fatal(err)
	}
	th := ResolveTheme(spec, true)
	if kw := th.Syntax.Keyword.(lipgloss.CompleteColor).TrueColor; kw != "#c9a3ff" {
		t.Errorf("graphite keyword %s", kw)
	}
	if c := th.Syntax.Comment.(lipgloss.CompleteColor).TrueColor; c == "" {
		t.Error("no comment color")
	}
	if th.Service != th.Info {
		t.Error("Service is the info hue")
	}
	if sel, ok := th.Selection.(lipgloss.Color); !ok || sel != "#262a3d" {
		t.Errorf("selection %v", th.Selection)
	}
	// No syntax seeds: the defaults, still lifted to read.
	if d := ResolveTheme(nil, true).Syntax.String.(lipgloss.CompleteColor).TrueColor; d != "#f2c97d" {
		t.Errorf("default string %s", d)
	}
}
