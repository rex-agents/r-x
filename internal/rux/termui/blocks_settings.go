package termui

// ThemeStudio in the terminal: the theme presets as a list, each with its colours; enter applies
// one to the whole app (applyThemePreset, scope app), as a new workspace version. Fine-grained
// editing stays in /next, or the design chat ("a green accent").

import (
	"encoding/json"
	"sort"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func init() {
	register("ThemeStudio", block{render: renderThemeStudio, focus: true, key: keyThemeStudio})
}

func presetNames() []string {
	var ns []string
	for n := range Presets {
		ns = append(ns, n)
	}
	sort.Strings(ns)
	return ns
}

func renderThemeStudio(c *Ctx, n *node, w, h int) []string {
	ns := presetNames()
	cur := min(c.Local[n.id], len(ns)-1)
	focused := c.Focus == n.id
	out := []string{c.bold("Theme presets"), c.muted(ansi.Truncate("enter applies one to every workspace · ctrl+e for anything finer", w, "…")), ""}
	for i, name := range ns {
		var spec map[string]any
		json.Unmarshal([]byte(Presets[name]), &spec)
		th := ResolveTheme(spec, true)
		sw := ""
		for _, col := range []lipgloss.TerminalColor{th.Accent, th.Text, th.Success, th.Warning, th.Danger} {
			sw += lipgloss.NewStyle().Foreground(col).Render("██")
		}
		mark, st := "  ", lipgloss.NewStyle()
		if focused && i == cur {
			mark, st = c.accent("▸ "), st.Bold(true).Foreground(c.Theme.Accent)
		}
		label := th.Name
		if label == "" {
			label = name
		}
		out = append(out, spread(mark+st.Render(label)+c.muted(" "+th.Mode), sw, w))
	}
	return out
}

func keyThemeStudio(c *Ctx, n *node, k string) (bool, []Action) {
	ns := presetNames()
	cur, ok, enter := listKey(c.Local[n.id], len(ns), k)
	c.Local[n.id] = cur
	if enter {
		return true, []Action{{Name: "applyThemePreset", Params: map[string]any{"preset": ns[cur], "scope": "app"}}}
	}
	return ok, nil
}
