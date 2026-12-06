package authtui

import (
	"github.com/rex-agents/r-x/internal/rux/authapi"
)

// The authority's name, for the chat's header (GET /api/persona).

// Persona is GET /api/persona.
func (c *Client) Persona() (authapi.Persona, error) {
	var p authapi.Persona
	err := c.do("GET", "/api/persona", nil, &p)
	return p, err
}

type personaMsg struct {
	p   authapi.Persona
	err error
}
