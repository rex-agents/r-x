package kit

// The nav blocks' half of the bridge (termui/blocks_nav.go KitNavPainter): the TabStrip and
// Rail draw as Tabs (18), the StatusBar and AgentPath as the StatusLine (27).

import "github.com/rex-agents/r-x/internal/rux/termui"

func (painter) Tabs(t termui.Theme, x termui.KitTabs, w int) []string {
	return Tabs{Labels: x.Labels, Active: x.Active, Rule: x.Rule}.Render(NewStyle(t), w)
}

func (painter) StatusLine(t termui.Theme, x termui.KitStatusLine, w int) string {
	l := StatusLine{Mode: x.Mode, Branch: x.Branch, Folder: x.Folder, Needs: x.Needs, Tokens: x.Tokens, Host: x.Host}
	for _, p := range x.Path {
		l.Path = append(l.Path, PathPart{Role: p.Role, Status: p.Status, Name: p.Name, Tag: p.Tag})
	}
	return l.Render(NewStyle(t), w)
}
