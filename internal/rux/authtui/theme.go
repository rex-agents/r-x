package authtui

import (
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The theme (GET /api/theme): the TUI takes the palette from it at start, and again whenever the
// feed sends a "theme" event, so a change made anywhere (the web app, `rux theme`, an agent)
// repaints this screen.

// Theme is GET /api/theme.
func (c *Client) Theme() (authapi.ThemeInfo, error) {
	var t authapi.ThemeInfo
	err := c.do("GET", "/api/theme", nil, &t)
	return t, err
}

// SetTheme is PUT /api/theme.
func (c *Client) SetTheme(u authapi.ThemeUpdate) (authapi.ThemeInfo, error) {
	var t authapi.ThemeInfo
	err := c.do("PUT", "/api/theme", u, &t)
	return t, err
}

type themeMsg struct {
	t   authapi.ThemeInfo
	err error
}
