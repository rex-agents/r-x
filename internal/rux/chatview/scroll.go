package chatview

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// scroll is the transcript's viewport: its lines, and the window of them in view. It does what
// the view used bubbles' viewport for, without the cost that made long transcripts lag:
// viewport.SetContent measures the width of every line of the content each time it's set, and the
// view sets it on every spinner frame. scroll only splits the lines, and View measures just the
// ones in view.
type scroll struct {
	Width, Height int
	YOffset       int
	lines         []string
}

// SetContent replaces what's scrolled, keeping the offset where it can.
func (s *scroll) SetContent(c string) {
	s.lines = strings.Split(strings.ReplaceAll(c, "\r\n", "\n"), "\n")
	if s.YOffset > len(s.lines)-1 {
		s.GotoBottom()
	}
}

func (s *scroll) maxYOffset() int { return max(0, len(s.lines)-s.Height) }

// AtBottom reports whether the last line is in view.
func (s *scroll) AtBottom() bool { return s.YOffset >= s.maxYOffset() }

// SetYOffset scrolls to line n, as far as there are lines.
func (s *scroll) SetYOffset(n int) { s.YOffset = min(max(n, 0), s.maxYOffset()) }

func (s *scroll) GotoTop()       { s.SetYOffset(0) }
func (s *scroll) GotoBottom()    { s.SetYOffset(s.maxYOffset()) }
func (s *scroll) LineUp(n int)   { s.SetYOffset(s.YOffset - n) }
func (s *scroll) LineDown(n int) { s.SetYOffset(s.YOffset + n) }
func (s *scroll) HalfViewUp()    { s.LineUp(s.Height / 2) }
func (s *scroll) HalfViewDown()  { s.LineDown(s.Height / 2) }

// wheel is how many lines a turn of the mouse wheel scrolls, as bubbles' viewport does.
const wheel = 3

// View draws the lines in view, Width×Height.
func (s *scroll) View() string {
	var shown []string
	if len(s.lines) > 0 {
		top := max(0, s.YOffset)
		shown = s.lines[top:min(max(top+s.Height, top), len(s.lines))]
	}
	return lipgloss.NewStyle().Width(s.Width).Height(s.Height).MaxHeight(s.Height).MaxWidth(s.Width).
		Render(strings.Join(shown, "\n"))
}
