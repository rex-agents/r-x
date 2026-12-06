package termui

// The kit bridge for the nav blocks (as KitPainter in blocks_data.go): the kit's painter
// (kit/termui_nav.go) draws TabStrip and Rail as kit Tabs (18) and the StatusBar and AgentPath as
// its StatusLine (27). Without the kit linked, blocks_nav.go draws the same look itself.

// KitTabs is kit.Tabs: the numbered tab strip.
type KitTabs struct {
	Labels []string
	Active int
	Rule   bool
}

// KitPathPart is kit.PathPart: an agent in a status line's path.
type KitPathPart struct{ Role, Status, Name, Tag string }

// KitStatusLine is kit.StatusLine: the bottom bar.
type KitStatusLine struct {
	Mode           string
	Path           []KitPathPart
	Branch, Folder string
	Needs          int
	Tokens, Host   string
}

// KitNavPainter draws the nav blocks' kit twins; the kit's painter implements it alongside
// KitPainter.
type KitNavPainter interface {
	Tabs(t Theme, x KitTabs, w int) []string
	StatusLine(t Theme, x KitStatusLine, w int) string
}

func navKit() KitNavPainter {
	k, _ := kitPainter.(KitNavPainter)
	return k
}

// kitPath is a crumb path as the status line's parts.
func kitPath(path []crumb) []KitPathPart {
	var out []KitPathPart
	for _, p := range path {
		part := KitPathPart{Role: string(p.level), Status: string(p.status), Name: p.label}
		if p.level == LevelManager {
			part.Tag = cmpOr(p.glyph, glyphOf(p.label))
		}
		out = append(out, part)
	}
	return out
}
