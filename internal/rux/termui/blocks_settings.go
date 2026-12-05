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

// ThemePresets is the theme presets: guide.json's, else the built-in copy.
func (c *Ctx) ThemePresets() map[string]string {
	if c.Guide == nil || len(c.Guide.Presets) == 0 {
		return Presets
	}
	out := map[string]string{}
	for k, v := range c.Guide.Presets {
		out[k] = string(v)
	}
	return out
}

func presetNames(ps map[string]string) []string {
	var ns []string
	for n := range ps {
		ns = append(ns, n)
	}
	sort.Strings(ns)
	return ns
}

func renderThemeStudio(c *Ctx, n *node, w, h int) []string {
	ps := c.ThemePresets()
	ns := presetNames(ps)
	cur := min(c.Local[n.id], len(ns)-1)
	focused := c.Focus == n.id
	c.rows(n, 3, 1, 0)
	// The workspace's header (the title's place) and actions (at the title row's end).
	acts, _ := c.slotInline(n, "actions", w/2)
	title, ok := c.slotInline(n, "header", max(w-ansi.StringWidth(acts)-1, 1))
	if !ok {
		title = c.bold("Theme presets")
	}
	if acts != "" {
		title = spread(title, acts, w)
	}
	out := []string{title, c.muted(ansi.Truncate("enter applies one to every workspace · ctrl+e for anything finer", w, "…")), ""}
	for i, name := range ns {
		var spec map[string]any
		json.Unmarshal([]byte(ps[name]), &spec)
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
	ns := presetNames(c.ThemePresets())
	cur, ok, enter := listKey(c.Local[n.id], len(ns), k)
	c.Local[n.id] = cur
	if enter {
		return true, []Action{{Name: "applyThemePreset", Params: map[string]any{"preset": ns[cur], "scope": "app"}}}
	}
	return ok, nil
}
